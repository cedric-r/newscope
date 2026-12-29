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

	"github.com/cedric-r/newscope/pkg/domain"
	"github.com/cedric-r/newscope/server/mocks"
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
		name      string
		handler   func(http.ResponseWriter, *http.Request)
		key       string
		enabledFn func() bool
	}{
		{name: "hide read", handler: srv.hideReadToggleHandler, key: domain.SettingHideRead, enabledFn: srv.hideReadEnabled},
		{name: "hide voted", handler: srv.hideVotedToggleHandler, key: domain.SettingHideVoted, enabledFn: srv.hideVotedEnabled},
		{name: "hide visited", handler: srv.hideVisitedToggleHandler, key: domain.SettingHideVisited, enabledFn: srv.hideVisitedEnabled},
		{name: "mark read visited", handler: srv.markReadVisitedToggleHandler, key: domain.SettingMarkReadVisited, enabledFn: srv.markReadVisitedEnabled},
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
				case domain.SettingHideVisited:
					return "true", nil
				case domain.SettingMarkReadVisited:
					return "false", nil
				default:
					return "", nil
				}
			},
		}
		srv := testServer(t, hardeningConfig(true, false), database, &mocks.SchedulerMock{})
		srv.setMarkReadVisitedEnabled(true)
		srv.LoadVisibilitySettings(context.Background())
		assert.False(t, srv.hideReadEnabled())
		assert.True(t, srv.hideVotedEnabled())
		assert.True(t, srv.hideVisitedEnabled())
		assert.False(t, srv.markReadVisitedEnabled())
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
	srv.setHideVisitedEnabled(true)
	req := httptest.NewRequest(http.MethodGet, "/settings", http.NoBody)
	w := httptest.NewRecorder()
	srv.settingsHandler(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, "Article Visibility")
	assert.Contains(t, body, `hx-post="/api/v1/settings/hide-read"`)
	assert.Contains(t, body, `hx-post="/api/v1/settings/hide-voted"`)
	assert.Contains(t, body, `hx-post="/api/v1/settings/hide-visited"`)
	assert.Contains(t, body, `hx-post="/api/v1/settings/mark-read-visited"`)
	assert.Contains(t, body, "Hide read articles")
	assert.Contains(t, body, "Hide voted articles")
	assert.Contains(t, body, "Hide visited articles")
	assert.Contains(t, body, "Mark visited articles as read")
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
	srv.setHideVisitedEnabled(true)
	w := httptest.NewRecorder()
	srv.rssHandler(w, httptest.NewRequest(http.MethodGet, "/rss", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, got.HideRead)
	assert.True(t, got.HideVoted)
	assert.True(t, got.HideVisited)
}

type visitedAwareDB struct {
	*mocks.DatabaseMock
	markedID      int64
	markedVisited bool
}

func (v *visitedAwareDB) MarkItemVisited(_ context.Context, itemID int64, visited bool) error {
	v.markedID, v.markedVisited = itemID, visited
	return nil
}

func TestServer_MarkVisitedHandler(t *testing.T) {
	db := &visitedAwareDB{DatabaseMock: &mocks.DatabaseMock{}}
	srv := testServer(t, hardeningConfig(false, false), db, &mocks.SchedulerMock{})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/articles/42/visit", http.NoBody)
	req.SetPathValue("id", "42")
	srv.markVisitedHandler(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, int64(42), db.markedID)
	assert.True(t, db.markedVisited)

	// With mark_read_visited on, visiting also marks the article read
	readCalls := []int64{}
	db.MarkItemReadFunc = func(_ context.Context, itemID int64, read bool) error {
		if read {
			readCalls = append(readCalls, itemID)
		}
		return nil
	}
	srv.setMarkReadVisitedEnabled(true)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/articles/43/visit", http.NoBody)
	req.SetPathValue("id", "43")
	w = httptest.NewRecorder()
	srv.markVisitedHandler(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, int64(43), db.markedID)
	assert.Equal(t, []int64{43}, readCalls)

	// With mark_read_visited off, visiting does not mark the article read
	srv.setMarkReadVisitedEnabled(false)
	readCalls = nil
	req = httptest.NewRequest(http.MethodPost, "/api/v1/articles/44/visit", http.NoBody)
	req.SetPathValue("id", "44")
	w = httptest.NewRecorder()
	srv.markVisitedHandler(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Empty(t, readCalls)

	// HTMX with hide_visited enabled removes the card with an empty response
	srv.setHideVisitedEnabled(true)
	srv.setMarkReadVisitedEnabled(true)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/articles/43/visit", http.NoBody)
	req.SetPathValue("id", "43")
	req.Header.Set("HX-Request", "true")
	w = httptest.NewRecorder()
	srv.markVisitedHandler(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Empty(t, w.Body.String())
	assert.Equal(t, int64(43), db.markedID)

	// invalid ID
	req = httptest.NewRequest(http.MethodPost, "/api/v1/articles/nope/visit", http.NoBody)
	req.SetPathValue("id", "nope")
	w = httptest.NewRecorder()
	srv.markVisitedHandler(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestServer_VisitedTemplatesAndSettings(t *testing.T) {
	db := &mocks.DatabaseMock{
		GetSettingFunc: func(_ context.Context, _ string) (string, error) { return "", nil },
		GetTopicsFunc:  func(_ context.Context) ([]string, error) { return nil, nil },
		GetClassifiedItemsWithFiltersFunc: func(_ context.Context, _ domain.ArticlesRequest) ([]domain.ClassifiedItem, error) {
			return nil, nil
		},
		GetClassifiedItemsCountFunc: func(_ context.Context, _ domain.ArticlesRequest) (int, error) { return 0, nil },
		GetTopicsFilteredFunc:       func(_ context.Context, _ float64) ([]string, error) { return nil, nil },
		GetActiveFeedNamesFunc:      func(_ context.Context, _ float64) ([]string, error) { return nil, nil },
	}
	srv := testServer(t, hardeningConfig(false, false), db, &mocks.SchedulerMock{})
	srv.setHideVisitedEnabled(true)
	w := httptest.NewRecorder()
	srv.settingsHandler(w, httptest.NewRequest(http.MethodGet, "/settings", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Hide Visited Articles")
	assert.Contains(t, w.Body.String(), `hx-post="/api/v1/settings/hide-visited"`)

	// article page carries the hide-visited data marker used by the click handler
	req := httptest.NewRequest(http.MethodGet, "/articles", http.NoBody)
	w = httptest.NewRecorder()
	srv.articlesHandler(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `data-hide-visited="true"`)
	assert.Contains(t, w.Body.String(), `data-mark-read-visited="`)
}
