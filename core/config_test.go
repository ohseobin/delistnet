package core

import (
	"strings"
	"testing"
	"time"
)

func TestParseMode(t *testing.T) {
	cases := map[string]Mode{
		"doh":   ModeDoH,
		"SPLIT": ModeSplit,
		" ech ": ModeECH,
	}
	for in, want := range cases {
		got, err := ParseMode(in)
		if err != nil {
			t.Fatalf("ParseMode(%q) returned error: %v", in, err)
		}
		if got != want {
			t.Errorf("ParseMode(%q) = %q, want %q", in, got, want)
		}
	}
	for _, bad := range []string{"", "http", "vpn", "wireguard", "doh split", "dns"} {
		if _, err := ParseMode(bad); err == nil {
			t.Errorf("ParseMode(%q) expected an error", bad)
		}
	}
	errText := func() string {
		_, err := ParseMode("vpn")
		if err == nil {
			return ""
		}
		return err.Error()
	}()
	if !strings.Contains(errText, "doh, split, ech") {
		t.Errorf("ParseMode error should list the three modes, got %q", errText)
	}
}

func TestAllModesHasExactlyThreeRealModes(t *testing.T) {
	modes := AllModes()
	want := []Mode{ModeDoH, ModeSplit, ModeECH}
	if len(modes) != len(want) {
		t.Fatalf("AllModes() has %d modes (%v), want %d", len(modes), modes, len(want))
	}
	for i, w := range want {
		if modes[i] != w {
			t.Errorf("AllModes()[%d] = %q, want %q", i, modes[i], w)
		}
		if !w.Valid() {
			t.Errorf("mode %q should be valid", w)
		}
		if strings.TrimSpace(w.Label()) == "" {
			t.Errorf("mode %q has an empty label", w)
		}
	}
	if Mode("vpn").Valid() {
		t.Error("vpn mode must not exist")
	}
	if Mode("unknown").Valid() {
		t.Error("unknown mode should not be valid")
	}
	if Mode("unknown").Label() != "unknown" {
		t.Errorf("unknown mode label = %q", Mode("unknown").Label())
	}
}

func TestDefaultConfigIsValid(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultConfig().Validate() = %v", err)
	}
	if cfg.Mode != ModeDoH {
		t.Errorf("default mode = %q, want %q", cfg.Mode, ModeDoH)
	}
	if cfg.Listen != DefaultListen {
		t.Errorf("default listen = %q, want %q", cfg.Listen, DefaultListen)
	}
	if cfg.DoHURL != DefaultDoHURL {
		t.Errorf("default DoH URL = %q, want %q", cfg.DoHURL, DefaultDoHURL)
	}
	if cfg.SplitSize != DefaultSplitSize {
		t.Errorf("default split size = %d, want %d", cfg.SplitSize, DefaultSplitSize)
	}
	if cfg.SplitDelay != DefaultSplitDelay {
		t.Errorf("default split delay = %s, want %s", cfg.SplitDelay, DefaultSplitDelay)
	}
}

func TestNormalizeFillsDefaults(t *testing.T) {
	cfg := Config{}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("normalized zero Config should be valid, got %v", err)
	}
	if cfg.Mode != ModeDoH || cfg.Listen != DefaultListen || cfg.DoHURL != DefaultDoHURL || cfg.SplitSize != DefaultSplitSize {
		t.Errorf("Normalize did not fill defaults: %+v", cfg)
	}
}

func TestConfigValidateErrors(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{"invalid mode", func(c *Config) { c.Mode = "bogus" }},
		{"removed vpn mode", func(c *Config) { c.Mode = "vpn" }},
		{"listen without port", func(c *Config) { c.Listen = "127.0.0.1" }},
		{"listen port out of range", func(c *Config) { c.Listen = "127.0.0.1:70000" }},
		{"listen non numeric port", func(c *Config) { c.Listen = "127.0.0.1:http" }},
		{"doh wrong scheme", func(c *Config) { c.DoHURL = "ftp://dns.example/dns-query" }},
		{"doh missing host", func(c *Config) { c.DoHURL = "https:///dns-query" }},
		{"doh unparsable", func(c *Config) { c.DoHURL = "://bad" }},
		{"split size below minimum", func(c *Config) { c.SplitSize = 1 }},
		{"split size above maximum", func(c *Config) { c.SplitSize = MaxSplitSize + 1 }},
		{"negative split delay", func(c *Config) { c.SplitDelay = -time.Millisecond }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			tc.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("expected validation error for %s, config=%+v", tc.name, cfg)
			}
		})
	}
}
