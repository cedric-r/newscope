package safehttp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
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

// IsPublicIP reports whether ip is a globally routable unicast address.
func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
		if v4[0] == 0 || v4[0] >= 240 {
			return false
		}
		if v4[0] == 100 && v4[1]&0xc0 == 64 { // 100.64.0.0/10 CGNAT
			return false
		}
		if v4[0] == 192 && v4[1] == 0 && v4[2] == 0 { // 192.0.0.0/24
			return false
		}
		if v4[0] == 198 && v4[1]&0xfe == 18 { // 198.18.0.0/15 benchmarking
			return false
		}
	}
	if len(ip) == net.IPv6len && ip[0] == 0xfe && ip[1]&0xc0 == 0xc0 { // fec0::/10 site-local
		return false
	}
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return false
	}
	return ip.IsGlobalUnicast()
}
