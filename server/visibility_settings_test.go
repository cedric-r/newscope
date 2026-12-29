package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/umputun/newscope/pkg/domain"
	"github.com/umputun/newscope/server/mocks"
)

func TestServer_VisibilityToggleHandlers(t *testing.T) {
	saved := map[string]string{}
	database := &mocks.DatabaseMock{
		SetSettingFunc: func(_ context.Context, key, value string) error {
			saved[key] = value
			return nil
		},
	}
	srv := testServer(t, hardeningConfig(false, false), database, &mocks.SchedulerMock{})

	cases := []struct {
		name       string
		handler    func(http.ResponseWriter, *http.Request)
		key        string
		enabledFn  func() bool
		checkedBy1 bool
	}{
		{name: "hide read", handler: srv.hideReadToggleHandler, key: domain.SettingHideRead, enabledFn: srv.hideReadEnabled},
		{name: "hide voted", handler: srv.hideVotedToggleHandler, key: domain.SettingHideVoted, enabledFn: srv.hideVotedEnabled},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			tt.handler(w, httptest.NewRequest(http.MethodPost, "/api/v1/settings/toggle", http.NoBody))
			require.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, "true", saved[tt.key])
			assert.True(t, tt.enabledFn())
			assert.Contains(t, w.Body.String(), `id="visibility-settings"`)
			assert.Contains(t, w.Body.String(), "checked")

			w = httptest.NewRecorder()
			tt.handler(w, httptest.NewRequest(http.MethodPost, "/api/v1/settings/toggle", http.NoBody))
			require.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, "false", saved[tt.key])
			assert.False(t, tt.enabledFn())
		})
	}
}

func TestServer_VisibilityTogglePersistsError(t *testing.T) {
	database := &mocks.DatabaseMock{
		SetSettingFunc: func(_ context.Context, _, _ string) error { return fmt.Errorf("db write failed") },
	}
	srv := testServer(t, hardeningConfig(false, false), database, &mocks.SchedulerMock{})
	w := httptest.NewRecorder()
	srv.hideReadToggleHandler(w, httptest.NewRequest(http.MethodPost, "/api/v1/settings/hide-read", http.NoBody))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.False(t, srv.hideReadEnabled(), "failed write must not change in-memory state")
}

func TestServer_LoadVisibilitySettings(t *testing.T) {
	t.Run("persisted values override config defaults", func(t *testing.T) {
		database := &mocks.DatabaseMock{
			GetSettingFunc: func(_ context.Context, key string) (string, error) {
				switch key {
				case domain.SettingHideRead:
					return "false", nil
				case domain.SettingHideVoted:
					return "true", nil
				default:
					return "", nil
				}
			},
		}
		srv := testServer(t, hardeningConfig(true, false), database, &mocks.SchedulerMock{})
		srv.LoadVisibilitySettings(context.Background())
		assert.False(t, srv.hideReadEnabled())
		assert.True(t, srv.hideVotedEnabled())
	})

	t.Run("missing persisted values keep config defaults", func(t *testing.T) {
		database := &mocks.DatabaseMock{
			GetSettingFunc: func(_ context.Context, _ string) (string, error) { return "", nil },
		}
		srv := testServer(t, hardeningConfig(true, true), database, &mocks.SchedulerMock{})
		srv.LoadVisibilitySettings(context.Background())
		assert.True(t, srv.hideReadEnabled())
		assert.True(t, srv.hideVotedEnabled())
	})
}

func TestServer_SettingsPageIncludesVisibilityToggles(t *testing.T) {
	database := &mocks.DatabaseMock{
		GetSettingFunc: func(_ context.Context, _ string) (string, error) { return "", nil },
		GetTopicsFunc:  func(_ context.Context) ([]string, error) { return []string{"technology"}, nil },
	}
	srv := testServer(t, hardeningConfig(true, false), database, &mocks.SchedulerMock{})
	srv.setHideReadEnabled(true)
	srv.setHideVotedEnabled(false)
	req := httptest.NewRequest(http.MethodGet, "/settings", http.NoBody)
	w := httptest.NewRecorder()
	srv.settingsHandler(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, "Article Visibility")
	assert.Contains(t, body, `hx-post="/api/v1/settings/hide-read"`)
	assert.Contains(t, body, `hx-post="/api/v1/settings/hide-voted"`)
	assert.Contains(t, body, "Hide read articles")
	assert.Contains(t, body, "Hide voted articles")
	// the read toggle is checked, voted is not
	readIdx := strings.Index(body, `hx-post="/api/v1/settings/hide-read"`)
	require.Greater(t, readIdx, 0)
	window := body[readIdx-200 : readIdx]
	assert.Contains(t, window, "checked")
}

func TestServer_RuntimeVisibilitySettingsAffectRSS(t *testing.T) {
	var got domain.ArticlesRequest
	database := &mocks.DatabaseMock{
		GetClassifiedItemsWithFiltersFunc: func(_ context.Context, req domain.ArticlesRequest) ([]domain.ClassifiedItem, error) {
			got = req
			return nil, nil
		},
	}
	srv := testServer(t, hardeningConfig(false, false), database, &mocks.SchedulerMock{})
	srv.setHideReadEnabled(true)
	srv.setHideVotedEnabled(true)
	w := httptest.NewRecorder()
	srv.rssHandler(w, httptest.NewRequest(http.MethodGet, "/rss", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, got.HideRead)
	assert.True(t, got.HideVoted)
}
