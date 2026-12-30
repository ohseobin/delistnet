package core

import (
	"context"
	"strings"
	"testing"
)

func TestParseECHFromHTTPSRecord(t *testing.T) {
	cases := []struct {
		name   string
		data   string
		want   string
		wantOK bool
	}{
		{
			name:   "quoted ech parameter",
			data:   `1 . alpn=h3,h2 ipv4hint=104.16.132.229 ech="AEn+DQBFKwAgACABWIHUGj4u+SB0WQ9w"`,
			want:   "AEn+DQBFKwAgACABWIHUGj4u+SB0WQ9w",
			wantOK: true,
		},
		{
			name:   "unquoted ech parameter",
			data:   `1 . ech=AEn+UNQUOTED123 alpn=h2`,
			want:   "AEn+UNQUOTED123",
			wantOK: true,
		},
		{
			name:   "ech at end of record",
			data:   `1 . alpn=h2 ech="AEn+ATEND"`,
			want:   "AEn+ATEND",
			wantOK: true,
		},
		{
			name:   "no ech parameter",
			data:   `1 . alpn=h3,h2 ipv4hint=104.16.132.229,104.16.133.229`,
			wantOK: false,
		},
		{
			name:   "empty ech parameter",
			data:   `1 . ech="" alpn=h2`,
			wantOK: false,
		},
		{
			name:   "empty record data",
			data:   "",
			wantOK: false,
		},
		{
			name:   "similar parameter name is ignored",
			data:   `1 . alpn=h2 echo="not-ech"`,
			wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseECHFromHTTPSRecord(tc.data)
			if ok != tc.wantOK {
				t.Fatalf("ParseECHFromHTTPSRecord(%q) ok = %v, want %v", tc.data, ok, tc.wantOK)
			}
			if got != tc.want {
				t.Errorf("ParseECHFromHTTPSRecord(%q) = %q, want %q", tc.data, got, tc.want)
			}
		})
	}
}

func TestCheckECHAdvertises(t *testing.T) {
	srv := newFakeDoHServer(t, func(name string, qtype int) (int, []DNSRecord) {
		if qtype == TypeHTTPS {
			return 0, []DNSRecord{{
				Name: name,
				Type: TypeHTTPS,
				TTL:  300,
				Data: `1 . alpn=h3,h2 ech="AEn+DQBFKwAgACABWIHUGj4u+SB0WQ9w"`,
			}}
		}
		return 0, nil
	})
	resolver := NewDoHResolver(srv.URL + "/dns-query")

	info, err := CheckECH(context.Background(), resolver, "example.test")
	if err != nil {
		t.Fatalf("CheckECH: %v", err)
	}
	if !info.AdvertisesECH {
		t.Fatal("expected ECH to be advertised")
	}
	if info.ECHConfigList != "AEn+DQBFKwAgACABWIHUGj4u+SB0WQ9w" {
		t.Errorf("ECHConfigList = %q", info.ECHConfigList)
	}
	if info.RecordTypeUsed != TypeHTTPS {
		t.Errorf("RecordTypeUsed = %d, want %d", info.RecordTypeUsed, TypeHTTPS)
	}
	if len(info.HTTPSRecords) != 1 {
		t.Errorf("HTTPSRecords = %+v", info.HTTPSRecords)
	}
	if !strings.Contains(info.Summary(), "ECH advertised") {
		t.Errorf("Summary() = %q", info.Summary())
	}
}

func TestCheckECHNotAdvertised(t *testing.T) {
	srv := newFakeDoHServer(t, func(name string, qtype int) (int, []DNSRecord) {
		if qtype == TypeHTTPS {
			return 0, []DNSRecord{{
				Name: name,
				Type: TypeHTTPS,
				TTL:  300,
				Data: `1 . alpn=h3,h2 ipv4hint=104.16.132.229`,
			}}
		}
		return 0, nil
	})
	resolver := NewDoHResolver(srv.URL + "/dns-query")

	info, err := CheckECH(context.Background(), resolver, "noech.test")
	if err != nil {
		t.Fatalf("CheckECH: %v", err)
	}
	if info.AdvertisesECH || info.ECHConfigList != "" {
		t.Errorf("expected no ECH advertisement, got %+v", info)
	}
	if len(info.HTTPSRecords) != 1 {
		t.Errorf("HTTPSRecords = %+v", info.HTTPSRecords)
	}
	if !strings.Contains(info.Summary(), "no ECH advertised") {
		t.Errorf("Summary() = %q", info.Summary())
	}
}

func TestCheckECHNoHTTPSRecords(t *testing.T) {
	srv := newFakeDoHServer(t, func(name string, qtype int) (int, []DNSRecord) {
		return 0, nil
	})
	resolver := NewDoHResolver(srv.URL + "/dns-query")

	info, err := CheckECH(context.Background(), resolver, "plain.test")
	if err != nil {
		t.Fatalf("CheckECH: %v", err)
	}
	if info.AdvertisesECH {
		t.Error("expected no ECH advertisement")
	}
	if len(info.HTTPSRecords) != 0 {
		t.Errorf("HTTPSRecords = %+v", info.HTTPSRecords)
	}
}

func TestCheckECHFallsBackToSVCB(t *testing.T) {
	srv := newFakeDoHServer(t, func(name string, qtype int) (int, []DNSRecord) {
		switch qtype {
		case TypeHTTPS:
			return 4, nil // NOTIMP: resolver cannot answer type 65
		case TypeSVCB:
			return 0, []DNSRecord{{
				Name: name,
				Type: TypeSVCB,
				TTL:  300,
				Data: `1 . alpn=h2 ech="AEn+SVCBFALLBACK"`,
			}}
		}
		return 0, nil
	})
	resolver := NewDoHResolver(srv.URL + "/dns-query")

	info, err := CheckECH(context.Background(), resolver, "svcb.test")
	if err != nil {
		t.Fatalf("CheckECH: %v", err)
	}
	if !info.AdvertisesECH || info.ECHConfigList != "AEn+SVCBFALLBACK" {
		t.Errorf("expected SVCB fallback to find ECH, got %+v", info)
	}
	if info.RecordTypeUsed != TypeSVCB {
		t.Errorf("RecordTypeUsed = %d, want %d", info.RecordTypeUsed, TypeSVCB)
	}
}

func TestCheckECHErrors(t *testing.T) {
	srv := newFakeDoHServer(t, func(name string, qtype int) (int, []DNSRecord) {
		return 2, nil // SERVFAIL for both type 65 and type 64
	})
	resolver := NewDoHResolver(srv.URL + "/dns-query")

	if _, err := CheckECH(context.Background(), resolver, "broken.test"); err == nil {
		t.Error("expected an error when HTTPS and SVCB queries both fail")
	}
	if _, err := CheckECH(context.Background(), resolver, "   "); err == nil {
		t.Error("expected an error for an empty domain")
	}
	if _, err := CheckECH(context.Background(), nil, "example.test"); err == nil {
		t.Error("expected an error for a nil resolver")
	}
}
