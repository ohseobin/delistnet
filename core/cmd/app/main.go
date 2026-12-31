//go:build windows || darwin || linux

// Command app is the one-button DelistNet app: it runs the proxy and serves
// its control screen to the local browser.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/ohseobin/delistnet/core"
)

const (
	uiAddr    = "127.0.0.1:47800"
	proxyPort = "47801"
)

//go:embed ui.html
var page []byte

var (
	mu        sync.Mutex
	connected bool
)

func backupPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	dir = filepath.Join(dir, "DelistNet2")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Fatal(err)
	}
	return filepath.Join(dir, "proxy-backup.json")
}

// disconnect restores the saved settings; it also recovers after a crash.
func disconnect() error {
	data, err := os.ReadFile(backupPath())
	if os.IsNotExist(err) {
		connected = false
		return nil
	}
	if err != nil {
		return err
	}
	var s []saved
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	if err := restore(s, proxyPort); err != nil {
		return err
	}
	connected = false
	return os.Remove(backupPath())
}

func connect() error {
	if err := disconnect(); err != nil {
		return err
	}
	s, err := snapshot()
	if err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.WriteFile(backupPath(), data, 0o600); err != nil {
		return err
	}
	if err := apply(s, proxyPort); err != nil {
		_ = disconnect()
		return err
	}
	connected = true
	return nil
}

func main() {
	ui, err := net.Listen("tcp", uiAddr)
	if err != nil { // already running: just show it
		showWindow("http://"+uiAddr, nil)
		return
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+proxyPort)
	if err != nil {
		log.Fatal(err)
	}
	if err := disconnect(); err != nil {
		log.Print(err)
	}
	p := &core.Proxy{Resolver: core.NewResolver("https://1.1.1.1/dns-query"), Split: true}
	go func() { log.Fatal(p.Serve(l)) }()
	// Open the DNS connection now so the first page does not pay for it.
	go p.Resolver.Lookup(context.Background(), "one.one.one.one")

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)

	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Host and custom-header checks keep other web pages from driving us.
		if r.Host != uiAddr {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Write(page)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodPost {
			if r.Header.Get("X-DelistNet") != "1" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			var err error
			switch r.URL.Path {
			case "/connect":
				err = connect()
			case "/disconnect":
				err = disconnect()
			case "/quit":
				quit <- os.Interrupt
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		json.NewEncoder(w).Encode(map[string]bool{"connected": connected})
	})
	go func() { log.Fatal(http.Serve(ui, h)) }()
	showWindow("http://"+uiAddr, quit) // returns when the app should exit

	mu.Lock()
	defer mu.Unlock()
	if err := disconnect(); err != nil {
		log.Fatal(err)
	}
}
