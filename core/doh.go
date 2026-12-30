package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DNS record type numbers used by NetMode.
const (
	TypeA     = 1
	TypeAAAA  = 28
	TypeSVCB  = 64
	TypeHTTPS = 65
)

// DNSRecord is one answer record from a DNS-over-HTTPS JSON query.
type DNSRecord struct {
	Name string `json:"name"`
	Type int    `json:"type"`
	TTL  int    `json:"ttl"`
	Data string `json:"data"`
}

// DNSError reports a non-zero DNS response code (for example NXDOMAIN = 3).
type DNSError struct {
	Name  string
	Type  int
	RCode int
}

func (e *DNSError) Error() string {
	return fmt.Sprintf("DNS query for %s (type %d) failed with rcode %d (%s)", e.Name, e.Type, e.RCode, rcodeName(e.RCode))
}

func rcodeName(rcode int) string {
	switch rcode {
	case 0:
		return "NOERROR"
	case 1:
		return "FORMERR"
	case 2:
		return "SERVFAIL"
	case 3:
		return "NXDOMAIN"
	case 4:
		return "NOTIMP"
	case 5:
		return "REFUSED"
	default:
		return "UNKNOWN"
	}
}

type dohJSONResponse struct {
	Status int         `json:"Status"`
	Answer []DNSRecord `json:"Answer"`
}

// DoHResolver queries DNS records over HTTPS using the RFC 8484 JSON API
// (application/dns-json, as served by Cloudflare, Google and Quad9).
type DoHResolver struct {
	Endpoint string
	Client   *http.Client
}

// NewDoHResolver creates a resolver for the given JSON DoH endpoint.
func NewDoHResolver(endpoint string) *DoHResolver {
	return &DoHResolver{
		Endpoint: endpoint,
		Client:   &http.Client{Timeout: 8 * time.Second},
	}
}

// SetSocketProtector replaces the resolver's HTTP client with one whose
// outbound sockets are passed to protect before they connect. A nil protect
// function leaves the resolver unchanged.
func (r *DoHResolver) SetSocketProtector(protect func(fd int) bool) {
	control := protectControl(protect)
	if control == nil {
		return
	}
	dialer := &net.Dialer{
		Timeout:   6 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   control,
	}
	r.Client = &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          16,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
	}
}

// Query asks the DoH endpoint for records of qtype belonging to name.
func (r *DoHResolver) Query(ctx context.Context, name string, qtype int) ([]DNSRecord, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("empty DNS name")
	}
	u, err := url.Parse(r.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid DoH URL: %w", err)
	}
	q := u.Query()
	q.Set("name", name)
	q.Set("type", strconv.Itoa(qtype))
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/dns-json")

	client := r.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("DoH query for %s (type %d): %w", name, qtype, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read DoH response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("DoH server returned HTTP %d", resp.StatusCode)
	}

	var out dohJSONResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode DoH JSON response: %w", err)
	}
	if out.Status != 0 {
		return nil, &DNSError{Name: name, Type: qtype, RCode: out.Status}
	}
	return out.Answer, nil
}

// LookupIP resolves host to A and AAAA addresses. Literal IP addresses are
// returned unchanged without a network query.
func (r *DoHResolver) LookupIP(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}

	var ips []net.IP
	var firstErr error
	for _, qtype := range []int{TypeA, TypeAAAA} {
		records, err := r.Query(ctx, host, qtype)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, rec := range records {
			if ip := net.ParseIP(strings.TrimSpace(rec.Data)); ip != nil {
				ips = append(ips, ip)
			}
		}
	}
	if len(ips) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, fmt.Errorf("no A/AAAA records found for %s", host)
	}
	return ips, nil
}
