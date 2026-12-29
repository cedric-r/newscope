package safehttp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

// ErrBlockedAddress is returned when a URL resolves to or targets a non-public address.
var ErrBlockedAddress = errors.New("blocked non-public address")

// Policy controls URL validation for outbound requests.
type Policy struct {
	AllowPrivate bool
}

// ValidateURL checks that the URL uses http(s) and does not target a private IP literal.
func (p Policy) ValidateURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("parse URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported URL scheme: %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("URL is missing host")
	}
	if !p.AllowPrivate {
		if ip := net.ParseIP(host); ip != nil && !IsPublicIP(ip) {
			return fmt.Errorf("%w: %s", ErrBlockedAddress, ip)
		}
	}
	return nil
}

// NewClient creates an HTTP client whose dialer blocks private, loopback, link-local,
// multicast and unspecified addresses unless allowPrivate is set.
func NewClient(timeout time.Duration, allowPrivate bool) *http.Client {
	policy := Policy{AllowPrivate: allowPrivate}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}

	transport := &http.Transport{
		Proxy:                 nil, // direct dialing keeps the address policy authoritative
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("parse dial address: %w", err)
			}
			if ip := net.ParseIP(host); ip != nil {
				if !allowPrivate && !IsPublicIP(ip) {
					return nil, fmt.Errorf("%w: %s", ErrBlockedAddress, ip)
				}
				return dialer.DialContext(ctx, network, addr)
			}

			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("resolve host %q: %w", host, err)
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("host %q has no addresses", host)
			}
			if !allowPrivate {
				for _, ipAddr := range ips {
					if !IsPublicIP(ipAddr.IP) {
						return nil, fmt.Errorf("%w: %s", ErrBlockedAddress, ipAddr.IP)
					}
				}
			}

			var lastErr error
			for _, ipAddr := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, lastErr
		},
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return policy.ValidateURL(req.URL.String())
		},
	}
}

var (
	ipv6GlobalUnicast = netip.MustParsePrefix("2000::/3")
	blockedIPv6Ranges = []netip.Prefix{
		netip.MustParsePrefix("64:ff9b::/96"),   // NAT64
		netip.MustParsePrefix("64:ff9b:1::/48"), // local-use NAT64
		netip.MustParsePrefix("2002::/16"),      // 6to4
		netip.MustParsePrefix("2001::/32"),      // Teredo
		netip.MustParsePrefix("2001:2::/48"),    // benchmarking
		netip.MustParsePrefix("2001:10::/28"),   // ORCHID
		netip.MustParsePrefix("2001:20::/28"),   // ORCHIDv2
		netip.MustParsePrefix("2001:db8::/32"),  // documentation
		netip.MustParsePrefix("3fff::/20"),      // documentation (RFC 9637)
	}
)

// IsPublicIP reports whether ip is a globally routable unicast address.
// IPv4 special-purpose ranges are rejected individually; IPv6 is restricted to
// the global unicast block 2000::/3 and then filtered for special-purpose ranges.
func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if addr.Is4() {
		v4 := addr.As4()
		if v4[0] == 0 || v4[0] == 10 || v4[0] == 127 || v4[0] >= 224 {
			return false
		}
		if v4[0] == 100 && v4[1]&0xc0 == 64 { // 100.64.0.0/10 CGNAT
			return false
		}
		if v4[0] == 169 && v4[1] == 254 { // 169.254.0.0/16 link-local
			return false
		}
		if v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31 { // 172.16.0.0/12
			return false
		}
		if v4[0] == 192 && v4[1] == 168 { // 192.168.0.0/16
			return false
		}
		if v4[0] == 192 && v4[1] == 0 && (v4[2] == 0 || v4[2] == 2) { // 192.0.0.0/24 and 192.0.2.0/24
			return false
		}
		if v4[0] == 192 && v4[1] == 31 && v4[2] == 196 { // 192.31.196.0/24 AS112-v4
			return false
		}
		if v4[0] == 192 && v4[1] == 52 && v4[2] == 193 { // 192.52.193.0/24 AMT
			return false
		}
		if v4[0] == 192 && v4[1] == 88 && v4[2] == 99 { // 192.88.99.0/24 6to4 relay anycast
			return false
		}
		if v4[0] == 192 && v4[1] == 175 && v4[2] == 48 { // 192.175.48.0/24 AS112-v4
			return false
		}
		if v4[0] == 198 && (v4[1]&0xfe) == 18 { // 198.18.0.0/15 benchmarking
			return false
		}
		if v4[0] == 198 && v4[1] == 51 && v4[2] == 100 { // 198.51.100.0/24 documentation
			return false
		}
		if v4[0] == 203 && v4[1] == 0 && v4[2] == 113 { // 203.0.113.0/24 documentation
			return false
		}
		return true
	}
	if !addr.Is6() || !ipv6GlobalUnicast.Contains(addr) {
		return false
	}
	for _, prefix := range blockedIPv6Ranges {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}
