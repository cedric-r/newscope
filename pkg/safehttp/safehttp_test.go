package safehttp

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPolicy_ValidateURL(t *testing.T) {
	policy := Policy{}
	tests := []struct {
		name    string
		url     string
		wantErr bool
	}{
		{name: "public https", url: "https://example.com/feed", wantErr: false},
		{name: "public http", url: "http://93.184.216.34/feed", wantErr: false},
		{name: "localhost", url: "http://localhost:8080/feed", wantErr: false}, // hostname resolved at dial time
		{name: "loopback IP", url: "http://127.0.0.1:8080/feed", wantErr: true},
		{name: "private IP", url: "http://10.0.0.1/feed", wantErr: true},
		{name: "link local IP", url: "http://169.254.169.254/latest/meta-data", wantErr: true},
		{name: "CGNAT IP", url: "http://100.64.0.1/feed", wantErr: true},
		{name: "file scheme", url: "file:///etc/passwd", wantErr: true},
		{name: "missing host", url: "https:///feed", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := policy.ValidateURL(tt.url)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestNewClient_BlocksPrivateAddresses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewClient(5*time.Second, false)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, http.NoBody)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.ErrorContains(t, err, ErrBlockedAddress.Error())
}

func TestNewClient_AllowsPrivateWhenEnabled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewClient(5*time.Second, true)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, http.NoBody)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestIsPublicIP(t *testing.T) {
	assert.False(t, IsPublicIP(nil))
	assert.False(t, IsPublicIP([]byte{0, 0, 0, 0}))
	assert.True(t, IsPublicIP([]byte{93, 184, 216, 34}))

	blockedV4 := []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1",
		"192.0.0.1", "192.0.2.1", "192.31.196.1", "192.52.193.1", "192.175.48.1", "198.18.0.1", "198.51.100.1",
		"203.0.113.1", "192.88.99.1", "224.0.0.1", "255.255.255.255"}
	for _, raw := range blockedV4 {
		ip := net.ParseIP(raw)
		require.NotNil(t, ip, raw)
		assert.False(t, IsPublicIP(ip), raw)
	}

	blockedV6 := []string{"64:ff9b::7f00:1", "64:ff9b:1::1", "::127.0.0.1", "::ffff:0:7f00:1", "2002:7f00:1::1",
		"2001::1", "2001:db8::1", "3fff::1", "3fff:fff:ffff::1", "100::1", "fe80::1", "fc00::1", "fec0::1", "::1"}
	for _, raw := range blockedV6 {
		addr := netip.MustParseAddr(raw)
		slice := addr.AsSlice()
		ip := net.IP(slice)
		assert.False(t, IsPublicIP(ip), raw)
	}

	for _, raw := range []string{"2606:4700:4700::1111", "2001:4860:4860::8888", "2a00:1450:4001:80b::200e"} {
		addr := netip.MustParseAddr(raw)
		ip := net.IP(addr.AsSlice())
		assert.True(t, IsPublicIP(ip), raw)
	}
}
