package core

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// Proxy is a loopback HTTP proxy: CONNECT tunnels plus plain HTTP forwarding.
type Proxy struct {
	Resolver *Resolver
	Split    bool // fragment the TLS ClientHello

	once      sync.Once
	transport *http.Transport
}

// Dial resolves the host and races its addresses: a new attempt starts every
// 200 ms (or as soon as one fails) and the first to connect wins.
func (p *Proxy) Dial(ctx context.Context, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := p.Resolver.Lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	c, err := race(ctx, ips, port)
	if err == nil || !p.Resolver.forget(host) {
		return c, err
	}
	// The saved address may be out of date: look it up again, once.
	if ips, err = p.Resolver.Lookup(ctx, host); err != nil {
		return nil, err
	}
	return race(ctx, ips, port)
}

func race(ctx context.Context, ips []net.IP, port string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	type result struct {
		c   net.Conn
		err error
	}
	results := make(chan result)
	var d net.Dialer
	next, pending := 0, 0
	start := func() {
		ip := ips[next]
		next++
		pending++
		go func() {
			c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
			select {
			case results <- result{c, err}:
			case <-ctx.Done():
				if c != nil {
					c.Close()
				}
			}
		}()
	}
	if len(ips) == 0 {
		return nil, errors.New("no address to dial")
	}
	start()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	var last error
	for {
		select {
		case r := <-results:
			pending--
			if r.err == nil {
				return r.c, nil
			}
			last = r.err
			if next < len(ips) {
				start()
			} else if pending == 0 {
				return nil, last
			}
		case <-tick.C:
			if next < len(ips) {
				start()
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// ServeHTTP implements http.Handler.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodConnect {
		p.tunnel(w, req)
		return
	}
	if req.URL.Scheme != "http" || req.URL.Host == "" {
		http.Error(w, "not a proxy request", http.StatusBadRequest)
		return
	}
	out := req.Clone(req.Context())
	out.RequestURI = ""
	out.Header.Del("Proxy-Connection")
	out.Header.Del("Proxy-Authorization")
	res, err := p.roundTripper().RoundTrip(out)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	for k, v := range res.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, res.Body)
}

func (p *Proxy) tunnel(w http.ResponseWriter, req *http.Request) {
	server, err := p.Dial(req.Context(), req.Host)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer server.Close()
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "tunneling unsupported", http.StatusInternalServerError)
		return
	}
	client, buf, err := hj.Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	if _, err := io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	p.relay(client, buf.Reader, server)
}

// relay copies both directions; r holds anything already read from client.
func (p *Proxy) relay(client net.Conn, r *bufio.Reader, server net.Conn) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(client, server)
		closeWrite(client)
	}()
	if err := p.sendHello(server, r); err == nil {
		// Drain what is already buffered, then copy socket to socket.
		if n := r.Buffered(); n > 0 {
			_, err = io.CopyN(server, r, int64(n))
		}
		if err == nil {
			_, _ = io.Copy(server, client)
		}
	}
	closeWrite(server)
	<-done
}

// sendHello forwards the first TLS record, fragmented when Split is on.
func (p *Proxy) sendHello(server net.Conn, r *bufio.Reader) error {
	if !p.Split {
		return nil
	}
	head, err := r.Peek(5)
	if err != nil || head[0] != 22 {
		return nil // not TLS: relay untouched
	}
	n := int(binary.BigEndian.Uint16(head[3:]))
	if n > 16384 {
		return fmt.Errorf("oversized TLS record")
	}
	rec := make([]byte, 5+n)
	if _, err := io.ReadFull(r, rec); err != nil {
		return err
	}
	first, second, ok := Fragment(rec)
	if !ok {
		_, err = server.Write(rec)
		return err
	}
	if _, err := server.Write(first); err != nil {
		return err
	}
	time.Sleep(time.Millisecond) // keep the two halves in separate segments
	_, err = server.Write(second)
	return err
}

func closeWrite(c net.Conn) {
	if t, ok := c.(interface{ CloseWrite() error }); ok {
		_ = t.CloseWrite()
	}
}

func (p *Proxy) roundTripper() *http.Transport {
	p.once.Do(func() {
		p.transport = &http.Transport{
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				return p.Dial(ctx, addr)
			},
			MaxIdleConnsPerHost: 8,
			IdleConnTimeout:     90 * time.Second,
		}
	})
	return p.transport
}
