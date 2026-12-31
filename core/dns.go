// Package core is DelistNet's local proxy engine.
package core

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	maxStale = 24 * time.Hour
	// grace is how long the second address family may lag behind the first.
	grace = 25 * time.Millisecond

	typeA    = 1
	typeAAAA = 28
)

// Resolver looks names up over DNS-over-HTTPS (RFC 8484). It caches answers
// by TTL and shares one in-flight lookup between concurrent callers.
type Resolver struct {
	URL    string
	Backup string // tried when URL cannot be reached
	Client *http.Client

	mu     sync.Mutex
	cache  map[string]entry
	flight map[string]*call
}

type entry struct {
	ips     []net.IP
	expires time.Time
}

type call struct {
	done chan struct{}
	ips  []net.IP
	err  error
}

// NewResolver returns a Resolver that keeps its HTTPS connection to server alive.
func NewResolver(server string) *Resolver {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil // never loop back through our own system proxy
	t.MaxIdleConnsPerHost = 8
	t.IdleConnTimeout = 5 * time.Minute
	backup := ""
	if server == "https://1.1.1.1/dns-query" {
		backup = "https://1.0.0.1/dns-query"
	}
	return &Resolver{
		Backup: backup,
		URL:    server,
		Client: &http.Client{Transport: t, Timeout: 8 * time.Second},
		cache:  map[string]entry{},
		flight: map[string]*call{},
	}
}

// Lookup returns the addresses of host, IPv6 and IPv4 interleaved.
func (r *Resolver) Lookup(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))

	r.mu.Lock()
	e, ok := r.cache[host]
	age := time.Since(e.expires)
	if ok && age < 0 {
		r.mu.Unlock()
		return e.ips, nil
	}
	c, running := r.flight[host]
	if !running {
		c = &call{done: make(chan struct{})}
		r.flight[host] = c
		// Detached from ctx: other callers may be waiting on this lookup.
		go r.run(host, c)
	}
	r.mu.Unlock()
	// Recently expired: answer now and let the refresh finish on its own.
	if ok && age < maxStale {
		return e.ips, nil
	}

	select {
	case <-c.done:
		return c.ips, c.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (r *Resolver) run(host string, c *call) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	type result struct {
		ips   []net.IP
		ttl   time.Duration
		err   error
		qtype uint16
	}
	answers := make(chan result, 2)
	for _, qtype := range []uint16{typeAAAA, typeA} {
		go func() {
			ips, ttl, err := r.query(ctx, host, qtype)
			answers <- result{ips, ttl, err, qtype}
		}()
	}
	// Do not let a slow second family hold up the connection: after grace,
	// callers get what has arrived and the cache is completed afterwards.
	var a, b result
	published := false
	first := <-answers
	var second result
	if len(first.ips) > 0 {
		select {
		case second = <-answers:
		case <-time.After(grace):
			c.ips, published = first.ips, true
			close(c.done)
			second = <-answers
		}
	} else {
		second = <-answers
	}
	if a, b = first, second; a.qtype != typeAAAA {
		a, b = b, a
	}

	all := interleave(a.ips, b.ips)
	ttl := 10 * time.Minute
	for _, res := range []result{a, b} {
		if len(res.ips) > 0 && res.ttl < ttl {
			ttl = res.ttl
		}
	}
	var err error
	if len(all) == 0 {
		if err = errors.Join(a.err, b.err); err == nil {
			err = fmt.Errorf("no address for %s", host)
		}
	}
	if !published {
		c.ips, c.err = all, err
	}

	r.mu.Lock()
	delete(r.flight, host)
	if err == nil {
		if len(r.cache) >= 4096 {
			clear(r.cache)
		}
		r.cache[host] = entry{all, time.Now().Add(max(ttl, 30*time.Second))}
	}
	r.mu.Unlock()
	if !published {
		close(c.done)
	}
}

func (r *Resolver) query(ctx context.Context, host string, qtype uint16) ([]net.IP, time.Duration, error) {
	if r.Backup == "" {
		return r.ask(ctx, r.URL, host, qtype)
	}
	short, cancel := context.WithTimeout(ctx, 3*time.Second)
	ips, ttl, err := r.ask(short, r.URL, host, qtype)
	cancel()
	var unreachable *url.Error
	if errors.As(err, &unreachable) {
		return r.ask(ctx, r.Backup, host, qtype)
	}
	return ips, ttl, err
}

func (r *Resolver) ask(ctx context.Context, server, host string, qtype uint16) ([]net.IP, time.Duration, error) {
	msg, err := buildQuery(host, qtype)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server, bytes.NewReader(msg))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	res, err := r.Client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("DoH server: %s", res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 65535))
	if err != nil {
		return nil, 0, err
	}
	return parseAnswer(body)
}

func buildQuery(host string, qtype uint16) ([]byte, error) {
	msg := []byte{0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 {
			return nil, fmt.Errorf("invalid host name %q", host)
		}
		msg = append(append(msg, byte(len(label))), label...)
	}
	return append(msg, 0, byte(qtype>>8), byte(qtype), 0, 1), nil
}

var errBadDNS = errors.New("malformed DNS response")

// skipName returns the offset just past the name starting at i.
func skipName(b []byte, i int) (int, error) {
	for i < len(b) {
		n := int(b[i])
		switch {
		case n == 0:
			return i + 1, nil
		case n&0xc0 == 0xc0:
			return i + 2, nil
		}
		i += n + 1
	}
	return 0, errBadDNS
}

func parseAnswer(b []byte) ([]net.IP, time.Duration, error) {
	if len(b) < 12 {
		return nil, 0, errBadDNS
	}
	if code := b[3] & 0x0f; code != 0 {
		return nil, 0, fmt.Errorf("DNS error code %d", code)
	}
	questions := int(binary.BigEndian.Uint16(b[4:]))
	answers := int(binary.BigEndian.Uint16(b[6:]))
	i := 12
	var err error
	for range questions {
		if i, err = skipName(b, i); err != nil {
			return nil, 0, err
		}
		i += 4
	}
	var ips []net.IP
	ttl := uint32(600)
	for range answers {
		if i, err = skipName(b, i); err != nil {
			return nil, 0, err
		}
		if i+10 > len(b) {
			return nil, 0, errBadDNS
		}
		typ := binary.BigEndian.Uint16(b[i:])
		t := binary.BigEndian.Uint32(b[i+4:])
		n := int(binary.BigEndian.Uint16(b[i+8:]))
		i += 10
		if i+n > len(b) {
			return nil, 0, errBadDNS
		}
		if (typ == typeA && n == 4) || (typ == typeAAAA && n == 16) {
			ips = append(ips, net.IP(bytes.Clone(b[i:i+n])))
			ttl = min(ttl, t)
		}
		i += n
	}
	return ips, time.Duration(ttl) * time.Second, nil
}

func interleave(a, b []net.IP) []net.IP {
	out := make([]net.IP, 0, len(a)+len(b))
	for i := 0; i < len(a) || i < len(b); i++ {
		if i < len(a) {
			out = append(out, a[i])
		}
		if i < len(b) {
			out = append(out, b[i])
		}
	}
	return out
}

// forget drops a cached answer that turned out not to work, reporting whether
// there was one.
func (r *Resolver) forget(host string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.cache[host]
	delete(r.cache, host)
	return ok
}
