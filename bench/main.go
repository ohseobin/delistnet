package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"time"
)

func main() {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	t := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "bench"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, DNSNames: []string{"localhost"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, _ := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	os.WriteFile("ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}

	// Fake DoH: both JSON and wire format, 30 ms per query.
	doh := &http.Server{TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(30 * time.Millisecond)
		if name := r.URL.Query().Get("name"); name != "" {
			ans := []any{}
			if q := r.URL.Query().Get("type"); q == "A" || q == "1" {
				ans = append(ans, map[string]any{"name": name, "type": 1, "TTL": 300, "data": "127.0.0.1"})
			}
			w.Header().Set("Content-Type", "application/dns-json")
			if q := r.URL.Query().Get("type"); q == "AAAA" || q == "28" {
				ans = append(ans, map[string]any{"name": name, "type": 28, "TTL": 300, "data": "::1"})
			}
			json.NewEncoder(w).Encode(map[string]any{"Status": 0, "Answer": ans})
			return
		}
		q, _ := io.ReadAll(r.Body)
		q[2] = 0x81
		if q[len(q)-3] == 1 {
			q[7] = 1
			q = append(q, 0xc0, 12, 0, 1, 0, 1, 0, 0, 1, 44, 0, 4, 127, 0, 0, 1)
		}
		if q[len(q)-3] == 28 {
			q[7] = 1
			q = append(q, 0xc0, 12, 0, 28, 0, 1, 0, 0, 1, 44, 0, 16)
			q = append(q, net.IPv6loopback...)
		}
		w.Header().Set("Content-Type", "application/dns-message")
		w.Write(q)
	})}
	dl, _ := net.Listen("tcp", "127.0.0.1:18443")
	go doh.ServeTLS(dl, "", "")

	site, _ := tls.Listen("tcp", ":0", &tls.Config{Certificates: []tls.Certificate{cert}})
	go func() {
		for {
			c, err := site.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				b := make([]byte, 1)
				if _, err := c.Read(b); err != nil {
					return
				}
				if b[0] == 'D' {
					chunk := make([]byte, 64<<10)
					for i := 0; i < 8192; i++ { // 512 MiB
						if _, err := c.Write(chunk); err != nil {
							return
						}
					}
					return
				}
				c.Write(b)
			}()
		}
	}()
	_, port, _ := net.SplitHostPort(site.Addr().String())

	dial := func(host string) (*tls.Conn, error) {
		c, err := net.DialTimeout("tcp", "127.0.0.1:18080", 5*time.Second)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(c, "CONNECT %s:%s HTTP/1.1\r\nHost: %s:%s\r\n\r\n", host, port, host, port)
		br := bufio.NewReader(c)
		res, err := http.ReadResponse(br, &http.Request{Method: "CONNECT"})
		if err != nil {
			c.Close()
			return nil, err
		}
		if res.StatusCode != 200 {
			c.Close()
			return nil, fmt.Errorf("status %s", res.Status)
		}
		tc := tls.Client(c, &tls.Config{ServerName: host, InsecureSkipVerify: true})
		return tc, tc.Handshake()
	}
	median := func(host func(int) string) string {
		var d []time.Duration
		for i := 0; i < 41; i++ {
			s := time.Now()
			c, err := dial(host(i))
			if err != nil {
				return err.Error()
			}
			c.Write([]byte("x"))
			if _, err := io.ReadFull(c, make([]byte, 1)); err != nil {
				return err.Error()
			}
			d = append(d, time.Since(s))
			c.Close()
		}
		sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
		return fmt.Sprintf("%.1f ms", float64(d[20].Microseconds())/1000)
	}

	url := "https://127.0.0.1:18443/dns-query"
	for _, run := range [][]string{
		{"theirs doh", "../theirs", "--mode", "doh", "--listen", "127.0.0.1:18080", "--doh-url", url, "--no-update-check"},
		{"ours", "../ours", "-listen", "127.0.0.1:18080", "-doh", url},
		{"theirs split", "../theirs", "--mode", "split", "--listen", "127.0.0.1:18080", "--doh-url", url, "--no-update-check"},
		{"ours split", "../ours", "-split", "-listen", "127.0.0.1:18080", "-doh", url},
	} {
		cmd := exec.Command(run[1], run[2:]...)
		cmd.Env = append(os.Environ(), "SSL_CERT_FILE=ca.pem")
		if err := cmd.Start(); err != nil {
			panic(err)
		}
		time.Sleep(500 * time.Millisecond)
		n := 0
		cold := median(func(i int) string { n++; return fmt.Sprintf("h%d.bench.test", n) })
		warm := median(func(int) string { return "same.bench.test" })
		var rates []float64
		for i := 0; i < 5; i++ {
			c, err := dial("same.bench.test")
			if err != nil {
				fmt.Println(err)
				break
			}
			s := time.Now()
			c.Write([]byte("D"))
			got, _ := io.Copy(io.Discard, c)
			rates = append(rates, float64(got)/(1<<20)/time.Since(s).Seconds())
			c.Close()
		}
		sort.Float64s(rates)
		fmt.Printf("%-13s first=%s repeat=%s MiB/s=%.0f\n", run[0], cold, warm, rates[len(rates)/2])
		cmd.Process.Kill()
		cmd.Wait()
	}
}
