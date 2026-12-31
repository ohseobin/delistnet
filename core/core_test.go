package core

import (
	"bytes"
	"context"
	"crypto/tls"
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

func fakeDoH(t *testing.T, hits *atomic.Int32) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		q, _ := io.ReadAll(r.Body)
		q[2] = 0x81
		if q[len(q)-3] == typeA {
			q[7] = 1
			q = append(q, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 127, 0, 0, 1)
		}
		w.Write(q)
	}))
	t.Cleanup(s.Close)
	return s
}

func TestLookupIsCachedAndShared(t *testing.T) {
	var hits atomic.Int32
	r := NewResolver(fakeDoH(t, &hits).URL)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ips, err := r.Lookup(context.Background(), "Example.test.")
			if err != nil || len(ips) != 1 || ips[0].String() != "127.0.0.1" {
				t.Errorf("got %v %v", ips, err)
			}
		}()
	}
	wg.Wait()
	if n := hits.Load(); n != 2 { // one A and one AAAA
		t.Fatalf("DoH hits = %d, want 2", n)
	}
}

func TestRaceSkipsDeadAddress(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	start := time.Now()
	c, err := race(context.Background(), []net.IP{net.ParseIP("192.0.2.1"), net.ParseIP("127.0.0.1")}, port)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %s", d)
	}
}

// A real TLS handshake through the proxy, with and without fragmentation.
func TestTunnelTLS(t *testing.T) {
	var hits atomic.Int32
	doh := fakeDoH(t, &hits)
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello")
	}))
	defer site.Close()
	su, _ := url.Parse(site.URL)

	for _, split := range []bool{false, true} {
		p := httptest.NewServer(&Proxy{Resolver: NewResolver(doh.URL), Split: split})
		pu, _ := url.Parse(p.URL)
		client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
			Proxy:           http.ProxyURL(pu),
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "site.example"},
		}}
		res, err := client.Get("https://site.test:" + su.Port())
		if err != nil {
			t.Fatalf("split=%v: %v", split, err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		client.CloseIdleConnections()
		p.Close()
		if string(body) != "hello" {
			t.Fatalf("split=%v body %q", split, body)
		}
	}
}

func TestFragmentCutsServerName(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	go tls.Client(a, &tls.Config{ServerName: "blocked.example.com"}).Handshake()
	head := make([]byte, 5)
	io.ReadFull(b, head)
	rec := append(head, make([]byte, int(head[3])<<8|int(head[4]))...)
	io.ReadFull(b, rec[5:])
	a.Close()

	first, second, ok := Fragment(rec)
	if !ok {
		t.Fatal("no SNI found")
	}
	if bytes.Contains(first, []byte("blocked.example.com")) || bytes.Contains(second, []byte("blocked.example.com")) {
		t.Fatal("server name not split")
	}
	if !bytes.Equal(append(bytes.Clone(first[5:]), second[5:]...), rec[5:]) {
		t.Fatal("payload changed")
	}
}

func TestSOCKS5AndHTTPShareAPort(t *testing.T) {
	var hits atomic.Int32
	doh := fakeDoH(t, &hits)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello")
	}))
	defer site.Close()
	su, _ := url.Parse(site.URL)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go (&Proxy{Resolver: NewResolver(doh.URL), Split: true}).Serve(l)

	for _, scheme := range []string{"http", "socks5"} {
		client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
			Proxy: http.ProxyURL(&url.URL{Scheme: scheme, Host: l.Addr().String()}),
		}}
		res, err := client.Get("http://site.test:" + su.Port())
		if err != nil {
			t.Fatalf("%s: %v", scheme, err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		client.CloseIdleConnections()
		if string(body) != "hello" {
			t.Fatalf("%s: body %q", scheme, body)
		}
	}
}

func TestExpiredAnswerIsServedWhileRefreshing(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	res := NewResolver(srv.URL)
	res.cache["old.test"] = entry{[]net.IP{net.IPv4(127, 0, 0, 1)}, time.Now().Add(-time.Minute)}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if ips, err := res.Lookup(ctx, "old.test"); err != nil || len(ips) != 1 {
		t.Fatal(ips, err)
	}
}

func TestSlowSecondFamilyDoesNotBlock(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, _ := io.ReadAll(r.Body)
		if q[len(q)-3] == typeAAAA {
			<-release
		} else {
			q[7] = 1
			q = append(q, 0xc0, 12, 0, 1, 0, 1, 0, 0, 1, 44, 0, 4, 127, 0, 0, 1)
		}
		q[2] = 0x81
		w.Write(q)
	}))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if ips, err := NewResolver(srv.URL).Lookup(ctx, "slow.test"); err != nil || len(ips) != 1 {
		t.Fatal(ips, err)
	}
}

func TestOutdatedSavedAddressIsLookedUpAgain(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, _ := io.ReadAll(r.Body)
		if q[len(q)-3] == typeA {
			q[7] = 1
			q = append(q, 0xc0, 12, 0, 1, 0, 1, 0, 0, 1, 44, 0, 4, 127, 0, 0, 1)
		}
		q[2] = 0x81
		w.Write(q)
	}))
	defer srv.Close()
	res := NewResolver(srv.URL)
	// Nothing listens on 127.0.0.2.
	res.cache["moved.test"] = entry{[]net.IP{net.IPv4(127, 0, 0, 2)}, time.Now().Add(-2 * time.Hour)}
	c, err := (&Proxy{Resolver: res}).Dial(context.Background(), net.JoinHostPort("moved.test", port))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}
