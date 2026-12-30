package core

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// recordingConn captures every Write call made through it.
type recordingConn struct {
	net.Conn
	mu     sync.Mutex
	writes [][]byte
	failAt int // 1-based write index that fails; 0 disables failure injection
}

func (c *recordingConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failAt > 0 && len(c.writes)+1 == c.failAt {
		return 0, errors.New("injected write failure")
	}
	if c.Conn != nil {
		n, err := c.Conn.Write(p)
		if err != nil || n != len(p) {
			return n, err
		}
	}
	c.writes = append(c.writes, append([]byte(nil), p...))
	return len(p), nil
}

func (c *recordingConn) snapshot() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([][]byte, len(c.writes))
	for i, w := range c.writes {
		out[i] = append([]byte(nil), w...)
	}
	return out
}

// memoryConn is an in-memory net.Conn stub used to drive relaySplitTunnel.
type memoryConn struct {
	net.Conn
	r      io.Reader
	writes [][]byte
}

func (c *memoryConn) Read(p []byte) (int, error) {
	if c.r == nil {
		return 0, io.EOF
	}
	return c.r.Read(p)
}

func (c *memoryConn) Write(p []byte) (int, error) {
	c.writes = append(c.writes, append([]byte(nil), p...))
	return len(p), nil
}

func (c *memoryConn) Close() error { return nil }

// captureGoClientHello produces a genuine ClientHello from crypto/tls for the
// given SNI host name by running the write half of a handshake against a pipe.
func captureGoClientHello(t *testing.T, serverName string) []byte {
	t.Helper()
	clientRaw, serverRaw := net.Pipe()
	captured := make(chan []byte, 1)
	go func() {
		defer serverRaw.Close()
		header := make([]byte, 5)
		if _, err := io.ReadFull(serverRaw, header); err != nil {
			captured <- nil
			return
		}
		recLen := int(binary.BigEndian.Uint16(header[3:5]))
		body := make([]byte, recLen)
		if _, err := io.ReadFull(serverRaw, body); err != nil {
			captured <- nil
			return
		}
		captured <- append(header, body...)
	}()

	tlsConn := tls.Client(clientRaw, &tls.Config{ServerName: serverName, InsecureSkipVerify: true})
	_ = tlsConn.Handshake()
	_ = tlsConn.Close()
	_ = clientRaw.Close()

	hello := <-captured
	if len(hello) == 0 {
		t.Fatal("failed to capture a TLS ClientHello")
	}
	return hello
}

func generateTestCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "split.example"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"split.example"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestParseClientHelloSNI(t *testing.T) {
	hello := captureGoClientHello(t, "split.example")
	host, err := ParseClientHelloSNI(hello)
	if err != nil {
		t.Fatalf("ParseClientHelloSNI: %v", err)
	}
	if host != "split.example" {
		t.Fatalf("SNI = %q, want %q", host, "split.example")
	}
	h2, start, end, err := parseClientHelloSNI(hello)
	if err != nil {
		t.Fatalf("parseClientHelloSNI: %v", err)
	}
	if h2 != host {
		t.Errorf("host mismatch: %q vs %q", h2, host)
	}
	if string(hello[start:end]) != host {
		t.Errorf("offsets [%d:%d] = %q, want %q", start, end, string(hello[start:end]), host)
	}
	if recLen := int(binary.BigEndian.Uint16(hello[3:5])); recLen != len(hello)-5 {
		t.Errorf("record length = %d, actual payload = %d", recLen, len(hello)-5)
	}
}

func TestParseClientHelloSNIRejectsInvalid(t *testing.T) {
	hello := captureGoClientHello(t, "split.example")

	notHandshake := append([]byte(nil), hello...)
	notHandshake[0] = 0x17

	notClientHello := append([]byte(nil), hello...)
	notClientHello[5] = 0x02

	truncated := append([]byte(nil), hello...)
	binary.BigEndian.PutUint16(truncated[3:5], uint16(binary.BigEndian.Uint16(truncated[3:5])+1))

	cases := []struct {
		name       string
		in         []byte
		wantSubstr string
	}{
		{"too short", []byte{0x16, 0x03, 0x01}, "shorter than"},
		{"empty", nil, "shorter than"},
		{"not handshake", notHandshake, "not a handshake record"},
		{"not client hello", notClientHello, "not a ClientHello"},
		{"truncated record", truncated, "incomplete handshake record"},
	}
	for _, tc := range cases {
		_, err := ParseClientHelloSNI(tc.in)
		if err == nil {
			t.Errorf("%s: expected error", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.wantSubstr) {
			t.Errorf("%s: error %q does not contain %q", tc.name, err, tc.wantSubstr)
		}
	}
}

func TestSplitHelloTwoSegments(t *testing.T) {
	hello := captureGoClientHello(t, "split.example")
	chunks := SplitHello(hello, 2)
	if len(chunks) != 2 {
		t.Fatalf("got %d chunks, want 2", len(chunks))
	}
	if !bytes.Equal(bytes.Join(chunks, nil), hello) {
		t.Fatal("chunks do not reassemble into the original ClientHello")
	}
	host, start, end, err := parseClientHelloSNI(hello)
	if err != nil {
		t.Fatalf("parseClientHelloSNI: %v", err)
	}
	cut := len(chunks[0])
	if cut <= start || cut >= end {
		t.Errorf("two-segment cut at %d should fall inside SNI host %q [%d,%d)", cut, host, start, end)
	}
	if bytes.Contains(chunks[0], []byte(host)) {
		t.Error("first segment must not contain the complete SNI host name")
	}
	if bytes.Contains(chunks[1], []byte(host)) {
		t.Error("second segment must not contain the complete SNI host name")
	}
}

func TestSplitHelloFineSegments(t *testing.T) {
	hello := captureGoClientHello(t, "split.example")
	for _, segments := range []int{3, 4, 8, 16} {
		chunks := SplitHello(hello, segments)
		if len(chunks) != segments {
			t.Fatalf("segments=%d: got %d chunks", segments, len(chunks))
		}
		if !bytes.Equal(bytes.Join(chunks, nil), hello) {
			t.Fatalf("segments=%d: chunks do not reassemble", segments)
		}
		maxSize := (len(hello) + segments - 1) / segments
		for i, chunk := range chunks {
			if len(chunk) == 0 {
				t.Errorf("segments=%d: chunk %d is empty", segments, i)
			}
			if len(chunk) > maxSize {
				t.Errorf("segments=%d: chunk %d is %d bytes, want <= %d", segments, i, len(chunk), maxSize)
			}
		}
	}
}

func TestSplitHelloEdgeCases(t *testing.T) {
	if got := SplitHello(nil, 2); got != nil {
		t.Errorf("SplitHello(nil) = %v, want nil", got)
	}
	plain := []byte("0123456789")
	chunks := SplitHello(plain, 2)
	if len(chunks) != 2 || string(chunks[0]) != "01234" || string(chunks[1]) != "56789" {
		t.Errorf("non-TLS split = %q / %q", chunks[0], chunks[1])
	}
	// A segment count below the minimum falls back to the standard two-segment split.
	chunks = SplitHello(plain, 1)
	if len(chunks) != 2 {
		t.Errorf("segments=1 produced %d chunks, want 2", len(chunks))
	}
	// More segments than bytes produces single-byte chunks.
	chunks = SplitHello([]byte("abcd"), 10)
	if len(chunks) != 4 {
		t.Errorf("4 bytes with 10 segments produced %d chunks, want 4", len(chunks))
	}
	// Segment counts above the maximum are clamped.
	big := bytes.Repeat([]byte{0xaa}, 200)
	if got := SplitHello(big, 1000); len(got) != MaxSplitSize {
		t.Errorf("200 bytes with 1000 segments produced %d chunks, want %d", len(got), MaxSplitSize)
	}
}

func TestSplitConnChunksFirstWriteOnly(t *testing.T) {
	hello := captureGoClientHello(t, "split.example")
	mock := &recordingConn{}
	sc := NewSplitConn(mock, SplitOptions{Segments: 2})

	n, err := sc.Write(hello)
	if err != nil || n != len(hello) {
		t.Fatalf("first Write = (%d, %v), want (%d, nil)", n, err, len(hello))
	}
	writes := mock.snapshot()
	if len(writes) != 2 {
		t.Fatalf("first Write produced %d underlying writes, want 2", len(writes))
	}
	if !bytes.Equal(bytes.Join(writes, nil), hello) {
		t.Fatal("underlying writes do not reassemble into the ClientHello")
	}
	if len(writes[0]) >= len(hello) {
		t.Errorf("first chunk = %d bytes, want shorter than %d", len(writes[0]), len(hello))
	}

	if _, err := sc.Write([]byte("second-write")); err != nil {
		t.Fatalf("second Write: %v", err)
	}
	writes = mock.snapshot()
	if len(writes) != 3 {
		t.Fatalf("total underlying writes = %d, want 3", len(writes))
	}
	if string(writes[2]) != "second-write" {
		t.Errorf("second write passed through as %q", writes[2])
	}
}

func TestSplitConnPropagatesWriteErrors(t *testing.T) {
	hello := captureGoClientHello(t, "split.example")
	mock := &recordingConn{failAt: 2}
	sc := NewSplitConn(mock, SplitOptions{Segments: 2})

	n, err := sc.Write(hello)
	if err == nil {
		t.Fatal("expected the injected write error")
	}
	firstChunk := SplitHello(hello, 2)[0]
	if n != len(firstChunk) {
		t.Errorf("partial byte count = %d, want first chunk length %d", n, len(firstChunk))
	}

	mock2 := &recordingConn{}
	sc2 := NewSplitConn(mock2, SplitOptions{Segments: 1})
	if _, err := sc2.Write([]byte("abc")); err != nil {
		t.Fatalf("empty-ish write: %v", err)
	}
	if _, err := sc2.Write(nil); err != nil {
		t.Fatalf("nil write: %v", err)
	}
}

func TestSplitConnRealTLSHandshake(t *testing.T) {
	cert := generateTestCertificate(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}
	defer ln.Close()

	serverErr := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			serverErr <- err
			return
		}
		defer conn.Close()
		tlsConn := conn.(*tls.Conn)
		if err := tlsConn.Handshake(); err != nil {
			serverErr <- err
			return
		}
		buf := make([]byte, 4)
		_, err = io.ReadFull(tlsConn, buf)
		if err == nil && string(buf) != "ping" {
			err = errors.New("unexpected payload: " + string(buf))
		}
		serverErr <- err
	}()

	raw, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	rec := &recordingConn{Conn: raw}
	sc := NewSplitConn(rec, SplitOptions{Segments: 2})
	client := tls.Client(sc, &tls.Config{InsecureSkipVerify: true, ServerName: "split.example"})
	if err := client.Handshake(); err != nil {
		t.Fatalf("TLS handshake over SplitConn failed: %v", err)
	}
	if _, err := client.Write([]byte("ping")); err != nil {
		t.Fatalf("client.Write: %v", err)
	}
	if err := <-serverErr; err != nil {
		t.Fatalf("server: %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("client.Close: %v", err)
	}

	writes := rec.snapshot()
	if len(writes) < 2 {
		t.Fatalf("expected at least 2 writes, got %d", len(writes))
	}
	if len(writes[0]) < 5 || writes[0][0] != tlsRecordTypeHandshake {
		t.Fatalf("first write does not start with a TLS handshake record: % x", writes[0][:min(len(writes[0]), 8)])
	}
	fullLen := 5 + int(binary.BigEndian.Uint16(writes[0][3:5]))
	if len(writes[0]) >= fullLen {
		t.Fatalf("first write (%d bytes) was not shorter than the ClientHello (%d bytes)", len(writes[0]), fullLen)
	}
	joined := append(append([]byte(nil), writes[0]...), writes[1]...)
	if len(joined) < fullLen {
		t.Fatalf("first two writes (%d bytes) did not cover the ClientHello (%d bytes)", len(joined), fullLen)
	}
	host, err := ParseClientHelloSNI(joined[:fullLen])
	if err != nil {
		t.Fatalf("captured ClientHello: %v", err)
	}
	if host != "split.example" {
		t.Errorf("captured SNI = %q, want %q", host, "split.example")
	}
}

func TestReadFirstTLSRecord(t *testing.T) {
	hello := captureGoClientHello(t, "split.example")

	data, isTLS, err := readFirstTLSRecord(bytes.NewReader(append(append([]byte(nil), hello...), []byte("tail")...)))
	if err != nil || !isTLS || !bytes.Equal(data, hello) {
		t.Fatalf("TLS record read = (len %d, isTLS %v, err %v)", len(data), isTLS, err)
	}

	data, isTLS, err = readFirstTLSRecord(strings.NewReader("GET / HTTP/1.1\r\nHost: x\r\n\r\n"))
	if err != nil || isTLS || string(data) != "GET /" {
		t.Fatalf("plain text peek = (%q, isTLS %v, err %v)", data, isTLS, err)
	}

	data, isTLS, err = readFirstTLSRecord(strings.NewReader("abc"))
	if !errors.Is(err, io.ErrUnexpectedEOF) || isTLS || string(data) != "abc" {
		t.Fatalf("short read = (%q, isTLS %v, err %v)", data, isTLS, err)
	}
}

func TestRelaySplitTunnel(t *testing.T) {
	hello := captureGoClientHello(t, "split.example")
	payload := append(append([]byte(nil), hello...), []byte("after-hello")...)
	client := &memoryConn{r: bytes.NewReader(payload)}
	upstream := &memoryConn{}

	if err := relaySplitTunnel(client, upstream, SplitOptions{Segments: 2}); err != nil {
		t.Fatalf("relaySplitTunnel: %v", err)
	}
	if len(upstream.writes) != 3 {
		t.Fatalf("got %d upstream writes, want 3 (2 split chunks + remainder)", len(upstream.writes))
	}
	wantFirst := SplitHello(hello, 2)[0]
	if !bytes.Equal(upstream.writes[0], wantFirst) {
		t.Errorf("first upstream write does not match first split chunk")
	}
	if got := append(append([]byte(nil), upstream.writes[0]...), upstream.writes[1]...); !bytes.Equal(got, hello) {
		t.Error("first two upstream writes do not reassemble into the ClientHello")
	}
	if string(upstream.writes[2]) != "after-hello" {
		t.Errorf("remainder write = %q, want %q", upstream.writes[2], "after-hello")
	}

	// Non-TLS streams pass through without splitting.
	plain := "PLAIN-STREAM-DATA"
	client = &memoryConn{r: strings.NewReader(plain)}
	upstream = &memoryConn{}
	if err := relaySplitTunnel(client, upstream, SplitOptions{Segments: 2}); err != nil {
		t.Fatalf("relaySplitTunnel plain: %v", err)
	}
	if got := string(bytes.Join(upstream.writes, nil)); got != plain {
		t.Errorf("plain relayed bytes = %q, want %q", got, plain)
	}
	if len(upstream.writes) != 2 || string(upstream.writes[0]) != "PLAIN" {
		t.Errorf("plain relay writes = %q", upstream.writes)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
