package core

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startTestProxy launches a Proxy on an ephemeral loopback listener.
func startTestProxy(t *testing.T, cfg Config, logs *syncBuffer) string {
	t.Helper()
	if logs == nil {
		logs = &syncBuffer{}
	}
	p, err := NewProxy(cfg, log.New(logs, "", 0))
	if err != nil {
		t.Fatalf("NewProxy: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve returned error: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("proxy did not shut down within 5s")
		}
	})
	return "http://" + ln.Addr().String()
}

func TestProxyModesEndToEnd(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "hello from origin")
	}))
	defer origin.Close()
	originURL, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatalf("parse origin URL: %v", err)
	}
	_, originPort, err := net.SplitHostPort(originURL.Host)
	if err != nil {
		t.Fatalf("split origin host: %v", err)
	}

	fakeDoH := newFakeDoHServer(t, func(name string, qtype int) (int, []DNSRecord) {
		if name != "netmode.test" {
			return 3, nil
		}
		switch qtype {
		case TypeA:
			return 0, []DNSRecord{{Name: name, Type: TypeA, TTL: 60, Data: "127.0.0.1"}}
		case TypeAAAA:
			return 0, nil
		case TypeHTTPS:
			return 0, []DNSRecord{{Name: name, Type: TypeHTTPS, TTL: 60, Data: `1 . alpn=h2 ech="AEn+NETMODETESTCONFIG"`}}
		}
		return 0, nil
	})

	for _, mode := range []Mode{ModeDoH, ModeSplit, ModeECH} {
		t.Run(string(mode), func(t *testing.T) {
			logs := &syncBuffer{}
			cfg := DefaultConfig()
			cfg.Mode = mode
			cfg.DoHURL = fakeDoH.URL + "/dns-query"
			cfg.SplitSize = 2
			cfg.SplitDelay = 0

			proxyAddr := startTestProxy(t, cfg, logs)
			proxyURL, err := url.Parse(proxyAddr)
			if err != nil {
				t.Fatalf("parse proxy URL: %v", err)
			}

			client := &http.Client{
				Timeout: 8 * time.Second,
				Transport: &http.Transport{
					Proxy:             http.ProxyURL(proxyURL),
					TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
					DisableKeepAlives: true,
				},
			}
			resp, err := client.Get("https://netmode.test:" + originPort + "/hello")
			if err != nil {
				t.Fatalf("GET through %s proxy: %v\nproxy logs:\n%s", mode, err, logs.String())
			}
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr != nil {
				t.Fatalf("read body: %v", readErr)
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if string(body) != "hello from origin" {
				t.Errorf("body = %q, want %q", body, "hello from origin")
			}
			logText := logs.String()
			if !strings.Contains(logText, "CONNECT netmode.test:"+originPort) {
				t.Errorf("proxy log missing CONNECT line:\n%s", logText)
			}
			if mode == ModeECH && !strings.Contains(logText, "ECH advertised") {
				t.Errorf("ech mode log missing ECH advertisement report:\n%s", logText)
			}
		})
	}
}

func TestProxyRejectsPlainHTTP(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Mode = ModeDoH
	cfg.DoHURL = "https://dns.invalid/dns-query"

	proxyAddr := startTestProxy(t, cfg, nil)
	proxyURL, _ := url.Parse(proxyAddr)
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
	}
	resp, err := client.Get("http://plain.example.test/")
	if err != nil {
		t.Fatalf("GET plain HTTP through proxy: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", resp.StatusCode)
	}
	if !strings.Contains(string(body), "CONNECT proxy") {
		t.Errorf("body = %q, want explanation about CONNECT proxy", body)
	}
}

func TestProxyUnknownDomainReturnsBadGateway(t *testing.T) {
	fakeDoH := newFakeDoHServer(t, func(name string, qtype int) (int, []DNSRecord) {
		return 3, nil // NXDOMAIN
	})
	logs := &syncBuffer{}
	cfg := DefaultConfig()
	cfg.Mode = ModeDoH
	cfg.DoHURL = fakeDoH.URL + "/dns-query"

	proxyAddr := startTestProxy(t, cfg, logs)
	proxyURL, _ := url.Parse(proxyAddr)
	client := &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(proxyURL),
			TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
			DisableKeepAlives: true,
		},
	}
	resp, err := client.Get("https://missing.test:443/")
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("expected an error for an unresolvable domain")
	}
	if !strings.Contains(logs.String(), "connection failed") {
		t.Errorf("proxy log missing connection failure:\n%s", logs.String())
	}
}

func TestNewProxyRejectsInvalidConfig(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SplitSize = 1
	if _, err := NewProxy(cfg, nil); err == nil {
		t.Fatal("expected NewProxy to reject split size 1")
	}

	cfg = DefaultConfig()
	cfg.Mode = ModeSplit
	cfg.SplitSize = 4
	cfg.DoHURL = "https://dns.example/dns-query"
	p, err := NewProxy(cfg, nil)
	if err != nil {
		t.Fatalf("NewProxy: %v", err)
	}
	if p.Config().SplitSize != 4 {
		t.Errorf("proxy config split size = %d, want 4", p.Config().SplitSize)
	}
}
