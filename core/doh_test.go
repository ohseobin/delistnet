package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

type dohHandlerFunc func(name string, qtype int) (status int, answer []DNSRecord)

// newFakeDoHServer serves Cloudflare-style application/dns-json responses.
func newFakeDoHServer(t *testing.T, handler dohHandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dns-query" {
			http.Error(w, "unexpected path", http.StatusNotFound)
			return
		}
		if got := r.Header.Get("Accept"); got != "application/dns-json" {
			t.Errorf("DoH Accept header = %q, want application/dns-json", got)
		}
		name := r.URL.Query().Get("name")
		qtype, err := strconv.Atoi(r.URL.Query().Get("type"))
		if err != nil {
			http.Error(w, "bad type", http.StatusBadRequest)
			return
		}
		status, answer := handler(name, qtype)
		if answer == nil {
			answer = []DNSRecord{}
		}
		w.Header().Set("Content-Type", "application/dns-json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Status":   status,
			"Question": []map[string]any{{"name": name, "type": qtype}},
			"Answer":   answer,
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDoHResolverQueryAndLookupIP(t *testing.T) {
	srv := newFakeDoHServer(t, func(name string, qtype int) (int, []DNSRecord) {
		if name != "example.test" {
			return 3, nil
		}
		switch qtype {
		case TypeA:
			return 0, []DNSRecord{{Name: name, Type: TypeA, TTL: 60, Data: "203.0.113.10"}}
		case TypeAAAA:
			return 0, []DNSRecord{{Name: name, Type: TypeAAAA, TTL: 60, Data: "2001:db8::1"}}
		}
		return 0, nil
	})
	resolver := NewDoHResolver(srv.URL + "/dns-query")

	records, err := resolver.Query(context.Background(), "example.test", TypeA)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(records) != 1 || records[0].Data != "203.0.113.10" {
		t.Fatalf("Query records = %+v", records)
	}

	ips, err := resolver.LookupIP(context.Background(), "example.test")
	if err != nil {
		t.Fatalf("LookupIP: %v", err)
	}
	if len(ips) != 2 {
		t.Fatalf("LookupIP returned %d addresses, want 2: %v", len(ips), ips)
	}
	if ips[0].String() != "203.0.113.10" || ips[1].String() != "2001:db8::1" {
		t.Errorf("LookupIP addresses = %v", ips)
	}
}

func TestDoHResolverLiteralIPSkipsQuery(t *testing.T) {
	queries := 0
	srv := newFakeDoHServer(t, func(name string, qtype int) (int, []DNSRecord) {
		queries++
		return 0, nil
	})
	resolver := NewDoHResolver(srv.URL + "/dns-query")

	for _, literal := range []string{"127.0.0.1", "::1", "[::1]"} {
		ips, err := resolver.LookupIP(context.Background(), literal)
		if err != nil {
			t.Fatalf("LookupIP(%q): %v", literal, err)
		}
		if len(ips) != 1 {
			t.Fatalf("LookupIP(%q) = %v, want one IP", literal, ips)
		}
	}
	if queries != 0 {
		t.Errorf("literal IPs triggered %d DoH queries, want 0", queries)
	}
}

func TestDoHResolverErrors(t *testing.T) {
	srv := newFakeDoHServer(t, func(name string, qtype int) (int, []DNSRecord) {
		switch name {
		case "nxdomain.test":
			return 3, nil
		case "empty.test":
			return 0, nil
		default:
			return 0, []DNSRecord{{Name: name, Type: qtype, TTL: 60, Data: "not-an-ip"}}
		}
	})
	resolver := NewDoHResolver(srv.URL + "/dns-query")

	_, err := resolver.Query(context.Background(), "nxdomain.test", TypeA)
	var dnsErr *DNSError
	if !errors.As(err, &dnsErr) || dnsErr.RCode != 3 {
		t.Fatalf("expected DNSError rcode 3, got %v", err)
	}
	if _, err := resolver.Query(context.Background(), "", TypeA); err == nil {
		t.Error("empty DNS name should fail")
	}
	if _, err := resolver.LookupIP(context.Background(), "empty.test"); err == nil {
		t.Error("LookupIP with no addresses should fail")
	}
	if _, err := resolver.LookupIP(context.Background(), "junk.test"); err == nil {
		t.Error("LookupIP with unparsable answers should fail")
	}

	bad := NewDoHResolver(srv.URL + "/wrong-path")
	if _, err := bad.Query(context.Background(), "example.test", TypeA); err == nil {
		t.Error("non-200 DoH response should fail")
	}
	invalid := NewDoHResolver("://bad-url")
	if _, err := invalid.Query(context.Background(), "example.test", TypeA); err == nil {
		t.Error("invalid DoH URL should fail")
	}
}
