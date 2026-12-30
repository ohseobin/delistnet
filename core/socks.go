package core

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
)

// Serve accepts HTTP proxy and SOCKS5 clients on the same listener.
func (p *Proxy) Serve(l net.Listener) error {
	web := &chanListener{Listener: l, conns: make(chan net.Conn), done: make(chan struct{})}
	defer close(web.done)
	go func() {
		s := &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
		_ = s.Serve(web)
	}()
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go func() {
			_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
			r := bufio.NewReader(c)
			first, err := r.Peek(1)
			if err != nil {
				c.Close()
				return
			}
			if first[0] == 5 {
				p.socks(c, r)
				return
			}
			_ = c.SetReadDeadline(time.Time{})
			select {
			case web.conns <- &peeked{c, r}:
			case <-web.done:
				c.Close()
			}
		}()
	}
}

type chanListener struct {
	net.Listener
	conns chan net.Conn
	done  chan struct{}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

type peeked struct {
	net.Conn
	r *bufio.Reader
}

func (c *peeked) Read(b []byte) (int, error) { return c.r.Read(b) }

// CloseWrite keeps half-close working through the wrapper.
func (c *peeked) CloseWrite() error {
	if t, ok := c.Conn.(*net.TCPConn); ok {
		return t.CloseWrite()
	}
	return nil
}

// socks handles one SOCKS5 CONNECT without authentication (loopback only).
func (p *Proxy) socks(client net.Conn, r *bufio.Reader) {
	defer client.Close()
	read := func(n int) []byte {
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return nil
		}
		return b
	}
	reply := func(code byte) bool {
		_, err := client.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
		return err == nil
	}
	hello := read(2)
	if hello == nil || read(int(hello[1])) == nil {
		return
	}
	if _, err := client.Write([]byte{5, 0}); err != nil {
		return
	}
	req := read(4)
	if req == nil || req[0] != 5 {
		return
	}
	if req[1] != 1 {
		reply(7) // command not supported
		return
	}
	var host string
	switch req[3] {
	case 1, 4:
		n := 4
		if req[3] == 4 {
			n = 16
		}
		ip := read(n)
		if ip == nil {
			return
		}
		host = net.IP(ip).String()
	case 3:
		n := read(1)
		if n == nil {
			return
		}
		name := read(int(n[0]))
		if name == nil {
			return
		}
		host = string(name)
	default:
		reply(8)
		return
	}
	port := read(2)
	if port == nil {
		return
	}
	_ = client.SetReadDeadline(time.Time{})
	server, err := p.Dial(context.Background(), net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(port)))))
	if err != nil {
		reply(4) // host unreachable
		return
	}
	defer server.Close()
	if reply(0) {
		p.relay(client, r, server)
	}
}
