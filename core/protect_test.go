package core

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestProtectControlAllowsAndRejects(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()

	var mu sync.Mutex
	var fds []int
	allow := &net.Dialer{
		Timeout: 3 * time.Second,
		Control: protectControl(func(fd int) bool {
			mu.Lock()
			fds = append(fds, fd)
			mu.Unlock()
			return true
		}),
	}
	conn, err := allow.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial with allowing protector: %v", err)
	}
	_ = conn.Close()

	mu.Lock()
	calls := len(fds)
	mu.Unlock()
	if calls == 0 {
		t.Fatal("protect was not called for the outbound socket")
	}

	reject := &net.Dialer{
		Timeout: 3 * time.Second,
		Control: protectControl(func(fd int) bool { return false }),
	}
	if _, err := reject.Dial("tcp", ln.Addr().String()); !errors.Is(err, errProtectRejected) {
		t.Fatalf("dial with rejecting protector: got %v, want %v", err, errProtectRejected)
	}
}

func TestProtectControlNilKeepsDefaultDialer(t *testing.T) {
	if protectControl(nil) != nil {
		t.Fatal("protectControl(nil) must return nil so the default dialer is unchanged")
	}
}

func TestProxyUsesSocketProtector(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "protected ok")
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
		if qtype == TypeA {
			return 0, []DNSRecord{{Name: name, Type: TypeA, TTL: 60, Data: "127.0.0.1"}}
		}
		return 0, nil
	})

	var protected int32
	cfg := DefaultConfig()
	cfg.Mode = ModeDoH
	cfg.DoHURL = fakeDoH.URL + "/dns-query"
	cfg.SplitDelay = 0
	cfg.Protect = func(fd int) bool {
		if fd <= 0 {
			t.Errorf("protect called with invalid fd %d", fd)
		}
		atomic.AddInt32(&protected, 1)
		return true
	}

	proxyAddr := startTestProxy(t, cfg, nil)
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
	resp, err := client.Get("https://netmode.test:" + originPort + "/check")
	if err != nil {
		t.Fatalf("request through proxy: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "protected ok" {
		t.Fatalf("unexpected body %q", string(body))
	}
	if got := atomic.LoadInt32(&protected); got < 2 {
		t.Fatalf("protect called %d times, want at least 2 (DoH query and upstream dial)", got)
	}
}

func TestProxyRejectsWhenProtectorRefuses(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "should not reach")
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
		if qtype == TypeA {
			return 0, []DNSRecord{{Name: name, Type: TypeA, TTL: 60, Data: "127.0.0.1"}}
		}
		return 0, nil
	})

	cfg := DefaultConfig()
	cfg.Mode = ModeDoH
	cfg.DoHURL = fakeDoH.URL + "/dns-query"
	cfg.Protect = func(fd int) bool { return false }

	proxyAddr := startTestProxy(t, cfg, nil)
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
	if resp, err := client.Get("https://netmode.test:" + originPort + "/check"); err == nil {
		_ = resp.Body.Close()
		t.Fatal("expected the request to fail when the protector refuses sockets")
	}
}
