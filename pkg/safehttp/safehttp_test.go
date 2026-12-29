package safehttp

import (
	"context"
	"net/http"
	"net/http/httptest"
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
}
