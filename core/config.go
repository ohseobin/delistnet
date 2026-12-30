// Package core implements the shared configuration and networking primitives
// behind NetMode's mode-selectable local proxy.
package core

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Version is the NetMode release version reported by the CLI and proxy.
const Version = "v0.3.1"

// Mode identifies which networking behavior the local proxy uses.
type Mode string

const (
	// ModeDoH resolves every CONNECT target through DNS-over-HTTPS and dials
	// the resolved IP directly, so the system resolver is not used.
	ModeDoH Mode = "doh"
	// ModeSplit splits the TLS ClientHello of each proxied connection across
	// multiple TCP write segments.
	ModeSplit Mode = "split"
	// ModeECH checks whether target domains advertise ECH in HTTPS/SVCB
	// records before relaying the connection as standard TLS.
	ModeECH Mode = "ech"
)

// Default settings used when a Config field is left zero.
const (
	DefaultListen     = "127.0.0.1:8080"
	DefaultDoHURL     = "https://cloudflare-dns.com/dns-query"
	DefaultSplitSize  = 2
	MinSplitSize      = 2
	MaxSplitSize      = 64
	DefaultSplitDelay = 10 * time.Millisecond
)

// AllModes lists the supported modes in display order.
func AllModes() []Mode {
	return []Mode{ModeDoH, ModeSplit, ModeECH}
}

// Valid reports whether m is one of the supported modes.
func (m Mode) Valid() bool {
	for _, known := range AllModes() {
		if m == known {
			return true
		}
	}
	return false
}

// ParseMode converts a user supplied mode name into a Mode.
func ParseMode(s string) (Mode, error) {
	m := Mode(strings.ToLower(strings.TrimSpace(s)))
	if !m.Valid() {
		return "", fmt.Errorf("unknown mode %q (choose one of: doh, split, ech)", s)
	}
	return m, nil
}

// Label returns a short human readable description of the mode.
func (m Mode) Label() string {
	switch m {
	case ModeDoH:
		return "DoH (DNS-over-HTTPS)"
	case ModeSplit:
		return "SNI split (TLS ClientHello TCP chunking)"
	case ModeECH:
		return "ECH check (HTTPS/SVCB record diagnostics)"
	default:
		return string(m)
	}
}

// Config is the complete runtime configuration for NetMode.
type Config struct {
	Mode       Mode          `json:"mode"`
	Listen     string        `json:"listen"`
	DoHURL     string        `json:"doh_url"`
	SplitSize  int           `json:"split_size"`
	SplitDelay time.Duration `json:"-"`

	// Protect, when set, is called with the file descriptor of every outbound
	// socket the proxy opens (DoH queries and upstream connections) right
	// before it connects. Returning false aborts that dial. The Android app
	// uses it to protect the proxy's own sockets from its VpnService; the
	// desktop builds leave it nil.
	Protect func(fd int) bool `json:"-"`
}

// DefaultConfig returns a Config populated with NetMode's default values.
func DefaultConfig() Config {
	return Config{
		Mode:       ModeDoH,
		Listen:     DefaultListen,
		DoHURL:     DefaultDoHURL,
		SplitSize:  DefaultSplitSize,
		SplitDelay: DefaultSplitDelay,
	}
}

// Normalize fills empty fields with default values.
func (c *Config) Normalize() {
	if c.Mode == "" {
		c.Mode = ModeDoH
	}
	if c.Listen == "" {
		c.Listen = DefaultListen
	}
	if c.DoHURL == "" {
		c.DoHURL = DefaultDoHURL
	}
	if c.SplitSize == 0 {
		c.SplitSize = DefaultSplitSize
	}
}

// Validate checks that every field holds a usable value.
func (c Config) Validate() error {
	if !c.Mode.Valid() {
		return fmt.Errorf("invalid mode %q (choose one of: doh, split, ech)", c.Mode)
	}
	if err := validateListen(c.Listen); err != nil {
		return err
	}
	if err := validateDoHURL(c.DoHURL); err != nil {
		return err
	}
	if c.SplitSize < MinSplitSize || c.SplitSize > MaxSplitSize {
		return fmt.Errorf("invalid split size %d (must be between %d and %d)", c.SplitSize, MinSplitSize, MaxSplitSize)
	}
	if c.SplitDelay < 0 {
		return fmt.Errorf("invalid split delay %s (must not be negative)", c.SplitDelay)
	}
	return nil
}

func validateListen(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	if port == "" {
		return fmt.Errorf("invalid listen address %q: missing port", addr)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("invalid listen port %q", port)
	}
	return nil
}

func validateDoHURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid DoH URL %q: %w", raw, err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("invalid DoH URL %q: scheme must be https", raw)
	}
	if u.Host == "" {
		return fmt.Errorf("invalid DoH URL %q: missing host", raw)
	}
	return nil
}

// validPort reports whether port is a numeric TCP port between 1 and 65535.
func validPort(port string) bool {
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535
}
