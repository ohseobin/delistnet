package core

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// ECHInfo reports whether a domain advertises Encrypted Client Hello (ECH)
// support through HTTPS/SVCB DNS records.
type ECHInfo struct {
	Domain         string
	AdvertisesECH  bool
	ECHConfigList  string
	HTTPSRecords   []DNSRecord
	RecordTypeUsed int // TypeHTTPS (65) or TypeSVCB (64) fallback
}

// echParamPattern matches the SVCB/HTTPS "ech" SvcParam in presentation
// format, either quoted (ech="AEn+...") or unquoted (ech=AEn+...).
var echParamPattern = regexp.MustCompile(`(?i)(?:^|\s)ech=("[^"]*"|[^\s]+)`)

// ParseECHFromHTTPSRecord extracts the ech parameter from an HTTPS/SVCB
// record's presentation-format data string.
func ParseECHFromHTTPSRecord(data string) (string, bool) {
	m := echParamPattern.FindStringSubmatch(data)
	if m == nil {
		return "", false
	}
	value := m[1]
	if strings.HasPrefix(value, `"`) {
		if len(value) < 2 || !strings.HasSuffix(value, `"`) {
			return "", false
		}
		value = value[1 : len(value)-1]
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false
	}
	return value, true
}

// CheckECH queries HTTPS (type 65) records for domain and reports whether an
// ech parameter is advertised. If the resolver does not answer HTTPS records,
// it falls back to legacy SVCB (type 64) records. A missing record is not an
// error: it simply means ECH is not advertised.
func CheckECH(ctx context.Context, resolver *DoHResolver, domain string) (ECHInfo, error) {
	domain = strings.TrimSpace(domain)
	info := ECHInfo{Domain: domain}
	if domain == "" {
		return info, fmt.Errorf("empty domain")
	}
	if resolver == nil {
		return info, fmt.Errorf("nil DoH resolver")
	}

	records, err := resolver.Query(ctx, domain, TypeHTTPS)
	if err == nil {
		info.HTTPSRecords = records
		info.RecordTypeUsed = TypeHTTPS
		info.ECHConfigList, info.AdvertisesECH = findECHParam(records)
		return info, nil
	}
	httpsErr := err

	svcb, svcbErr := resolver.Query(ctx, domain, TypeSVCB)
	if svcbErr != nil {
		return info, fmt.Errorf("HTTPS record query failed (%v); SVCB fallback also failed (%v)", httpsErr, svcbErr)
	}
	info.HTTPSRecords = svcb
	info.RecordTypeUsed = TypeSVCB
	info.ECHConfigList, info.AdvertisesECH = findECHParam(svcb)
	return info, nil
}

func findECHParam(records []DNSRecord) (string, bool) {
	for _, rec := range records {
		if cfg, ok := ParseECHFromHTTPSRecord(rec.Data); ok {
			return cfg, true
		}
	}
	return "", false
}

// Summary returns a one-line human readable description of the result.
func (i ECHInfo) Summary() string {
	if i.AdvertisesECH {
		return fmt.Sprintf("%s: ECH advertised (ech=%s...)", i.Domain, shortValue(i.ECHConfigList, 24))
	}
	return fmt.Sprintf("%s: no ECH advertised in HTTPS/SVCB records", i.Domain)
}

func shortValue(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
