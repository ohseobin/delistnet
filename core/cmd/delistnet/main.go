// Command delistnet runs the local proxy engine.
package main

import (
	"flag"
	"log"
	"net"

	"github.com/ohseobin/delistnet/core"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8080", "loopback address to listen on")
	doh := flag.String("doh", "https://cloudflare-dns.com/dns-query", "DNS-over-HTTPS URL")
	split := flag.Bool("split", false, "fragment the TLS ClientHello")
	flag.Parse()

	host, _, err := net.SplitHostPort(*listen)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		log.Fatal("-listen must be a loopback address such as 127.0.0.1:8080")
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	p := &core.Proxy{Resolver: core.NewResolver(*doh), Split: *split}
	log.Printf("DelistNet: HTTP and SOCKS5 proxy on %s", l.Addr())
	log.Fatal(p.Serve(l))
}
