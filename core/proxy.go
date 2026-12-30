package core

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Proxy is NetMode's local HTTP CONNECT proxy. Config.Mode selects how
// upstream connections are resolved, inspected and relayed.
type Proxy struct {
	cfg       Config
	resolver  *DoHResolver
	logger    *log.Logger
	splitOpts SplitOptions

	mu       sync.Mutex
	echCache map[string]ECHInfo
}

// NewProxy validates cfg and builds a proxy. A nil logger discards logs.
func NewProxy(cfg Config, logger *log.Logger) (*Proxy, error) {
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	resolver := NewDoHResolver(cfg.DoHURL)
	resolver.SetSocketProtector(cfg.Protect)
	return &Proxy{
		cfg:       cfg,
		resolver:  resolver,
		logger:    logger,
		splitOpts: SplitOptions{Segments: cfg.SplitSize, Delay: cfg.SplitDelay},
		echCache:  make(map[string]ECHInfo),
	}, nil
}

// Config returns a copy of the proxy configuration.
func (p *Proxy) Config() Config {
	return p.cfg
}

// ListenAndServe listens on cfg.Listen and serves until ctx is canceled or
// the server fails.
func (p *Proxy) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", p.cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen %s: %w", p.cfg.Listen, err)
	}
	return p.Serve(ctx, ln)
}

// Serve serves the proxy on an existing listener until ctx is canceled.
func (p *Proxy) Serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{
		Handler:           p,
		ReadHeaderTimeout: 15 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errCh <- err
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		<-errCh
		return nil
	case err := <-errCh:
		return err
	}
}

// ServeHTTP handles HTTP CONNECT requests. Plain HTTP proxy requests are
// rejected with a short explanatory message.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect {
		http.Error(w, "NetMode is an HTTP CONNECT proxy. Configure it as an HTTPS proxy, for example: curl -x http://127.0.0.1:8080 https://example.com", http.StatusMethodNotAllowed)
		return
	}

	host, port := connectTarget(r)
	if host == "" || !validPort(port) {
		http.Error(w, "invalid CONNECT target: "+r.Host, http.StatusBadRequest)
		return
	}

	if p.cfg.Mode == ModeECH {
		p.reportECH(r.Context(), host)
	}

	dialCtx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	upstream, err := p.dialUpstream(dialCtx, host, port)
	if err != nil {
		p.logger.Printf("[%s] %s:%s connection failed: %v", p.cfg.Mode, host, port, err)
		http.Error(w, "NetMode upstream connection failed: "+err.Error(), http.StatusBadGateway)
		return
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = upstream.Close()
		http.Error(w, "CONNECT hijacking is not supported by this server", http.StatusInternalServerError)
		return
	}
	clientConn, rw, err := hj.Hijack()
	if err != nil {
		_ = upstream.Close()
		return
	}
	if _, err := rw.WriteString("HTTP/1.1 200 Connection Established\r\nProxy-Agent: NetMode/" + Version + "\r\n\r\n"); err != nil {
		_ = upstream.Close()
		_ = clientConn.Close()
		return
	}
	if err := rw.Flush(); err != nil {
		_ = upstream.Close()
		_ = clientConn.Close()
		return
	}

	client := &bufferedConn{Conn: clientConn, r: rw.Reader}
	p.logger.Printf("[%s] CONNECT %s:%s", p.cfg.Mode, host, port)
	p.relay(client, clientConn, upstream)
}

func (p *Proxy) dialUpstream(ctx context.Context, host, port string) (net.Conn, error) {
	ips, err := p.resolver.LookupIP(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("DoH resolve %s: %w", host, err)
	}
	dialer := &net.Dialer{
		Timeout:   6 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   protectControl(p.cfg.Protect),
	}
	var lastErr error
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("all resolved addresses for %s failed: %w", host, lastErr)
}

func (p *Proxy) relay(client net.Conn, rawClient net.Conn, upstream net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if p.cfg.Mode == ModeSplit {
			_ = relaySplitTunnel(client, upstream, p.splitOpts)
		} else {
			_, _ = io.Copy(upstream, client)
		}
		closeWrite(upstream)
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(client, upstream)
		closeWrite(rawClient)
	}()
	wg.Wait()
	_ = upstream.Close()
	_ = rawClient.Close()
}

func (p *Proxy) reportECH(ctx context.Context, host string) {
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return
	}
	p.mu.Lock()
	info, ok := p.echCache[host]
	p.mu.Unlock()
	if ok {
		p.logger.Printf("[ech] %s", info.Summary())
		return
	}

	checkCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	info, err := CheckECH(checkCtx, p.resolver, host)
	if err != nil {
		p.logger.Printf("[ech] %s: ECH lookup failed (%v) -> connecting with standard TLS", host, err)
		return
	}
	p.mu.Lock()
	p.echCache[host] = info
	p.mu.Unlock()
	if info.AdvertisesECH {
		p.logger.Printf("[ech] %s: ECH advertised in HTTPS record (ech=%s...) -> v0.1 only reports the advertisement and connects with standard TLS", host, shortValue(info.ECHConfigList, 24))
	} else {
		p.logger.Printf("[ech] %s: no ECH advertised in HTTPS/SVCB records -> connecting with standard TLS", host)
	}
}

func connectTarget(r *http.Request) (host, port string) {
	target := r.Host
	if target == "" {
		target = r.URL.Host
	}
	if h, p, err := net.SplitHostPort(target); err == nil {
		return strings.Trim(h, "[]"), p
	}
	// No port in the CONNECT target: assume the standard TLS port.
	return strings.Trim(target, "[]"), "443"
}

func closeWrite(conn net.Conn) {
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}
