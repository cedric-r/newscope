package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/umputun/newscope/pkg/config"
	"github.com/umputun/newscope/pkg/domain"
	"github.com/umputun/newscope/server/mocks"
)

func TestServer_MarkReadHandlers(t *testing.T) {
	cfg := &mocks.ConfigProviderMock{
		GetServerConfigFunc: func() (string, time.Duration) {
			return ":8080", 30 * time.Second
		},
		GetFullConfigFunc: func() *config.Config {
			return &config.Config{}
		},
	}

	type call struct {
		id   int64
		read bool
	}
	var calls []call
	database := &mocks.DatabaseMock{
		MarkItemReadFunc: func(_ context.Context, itemID int64, read bool) error {
			calls = append(calls, call{id: itemID, read: read})
			return nil
		},
	}
	srv := testServer(t, cfg, database, &mocks.SchedulerMock{})

	t.Run("mark read", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/articles/42/read", http.NoBody)
		req.SetPathValue("id", "42")
		w := httptest.NewRecorder()
		srv.markReadHandler(w, req)
		assert.Equal(t, http.StatusNoContent, w.Code)
		require.Len(t, calls, 1)
		assert.Equal(t, call{id: 42, read: true}, calls[0])
	})

	t.Run("mark unread", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/articles/42/read", http.NoBody)
		req.SetPathValue("id", "42")
		w := httptest.NewRecorder()
		srv.unmarkReadHandler(w, req)
		assert.Equal(t, http.StatusNoContent, w.Code)
		require.Len(t, calls, 2)
		assert.Equal(t, call{id: 42, read: false}, calls[1])
	})

	t.Run("invalid id", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/articles/nope/read", http.NoBody)
		req.SetPathValue("id", "nope")
		w := httptest.NewRecorder()
		srv.markReadHandler(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestServer_MarkReadButtonVisibility(t *testing.T) {
	article := &domain.ClassifiedItem{
		Item:           &domain.Item{ID: 7, Title: "Button Article", Link: "https://example.com/7"},
		Classification: &domain.Classification{Score: 7.5},
	}

	render := func(hideRead bool) string {
		var c config.Config
		c.Server.HideRead = hideRead
		cfg := &mocks.ConfigProviderMock{
			GetServerConfigFunc: func() (string, time.Duration) { return ":8080", 30 * time.Second },
			GetFullConfigFunc:   func() *config.Config { return &c },
		}
		srv := testServer(t, cfg, &mocks.DatabaseMock{}, &mocks.SchedulerMock{})
		w := httptest.NewRecorder()
		srv.renderArticleCard(w, article)
		require.Equal(t, http.StatusOK, w.Code)
		return w.Body.String()
	}

	hidden := render(true)
	assert.Contains(t, hidden, `class="btn-mark-read"`)
	assert.Contains(t, hidden, `class="btn-mark-read-small"`)
	assert.Contains(t, hidden, `hx-post="/api/v1/articles/7/read"`)

	shown := render(false)
	assert.NotContains(t, shown, "btn-mark-read")
}

func TestServer_MarkReadHandler_HTMX(t *testing.T) {
	cfg := &mocks.ConfigProviderMock{
		GetServerConfigFunc: func() (string, time.Duration) { return ":8080", 30 * time.Second },
		GetFullConfigFunc:   func() *config.Config { return &config.Config{} },
	}
	var called bool
	database := &mocks.DatabaseMock{
		MarkItemReadFunc: func(_ context.Context, itemID int64, read bool) error {
			called = true
			assert.Equal(t, int64(9), itemID)
			assert.True(t, read)
			return nil
		},
	}
	srv := testServer(t, cfg, database, &mocks.SchedulerMock{})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/articles/9/read", http.NoBody)
	req.SetPathValue("id", "9")
	req.Header.Set("HX-Request", "true")
	w := httptest.NewRecorder()
	srv.markReadHandler(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Empty(t, w.Body.String())
	assert.True(t, called)
}

func TestServer_MarkAllReadHandler(t *testing.T) {
	cfg := &mocks.ConfigProviderMock{
		GetServerConfigFunc: func() (string, time.Duration) { return ":8080", 30 * time.Second },
		GetFullConfigFunc: func() *config.Config {
			var c config.Config
			c.Server.HideRead = true
			c.Server.HideVoted = true
			return &c
		},
	}
	var got *domain.ItemFilter
	database := &mocks.DatabaseMock{
		MarkAllReadFunc: func(_ context.Context, filter *domain.ItemFilter) (int64, error) {
			got = filter
			return 3, nil
		},
	}
	srv := testServer(t, cfg, database, &mocks.SchedulerMock{})
	form := url.Values{"score": {"7.5"}, "topic": {"tech"}, "feed": {"BBC"}, "liked": {"on"}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/articles/read-all", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	srv.markAllReadHandler(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, got)
	assert.Equal(t, 7.5, got.MinScore)
	assert.Equal(t, "tech", got.Topic)
	assert.Equal(t, "BBC", got.FeedName)
	assert.True(t, got.ShowLikedOnly)
	assert.True(t, got.HideRead)
	assert.True(t, got.HideVoted)
	assert.JSONEq(t, `{"marked":3}`, w.Body.String())
}

func TestServer_MarkAllReadButtonVisibility(t *testing.T) {
	render := func(hideRead bool) string {
		var c config.Config
		c.Server.HideRead = hideRead
		c.Server.PageSize = 50
		cfg := &mocks.ConfigProviderMock{
			GetServerConfigFunc: func() (string, time.Duration) { return ":8080", 30 * time.Second },
			GetFullConfigFunc:   func() *config.Config { return &c },
		}
		database := &mocks.DatabaseMock{
			GetClassifiedItemsWithFiltersFunc: func(_ context.Context, _ domain.ArticlesRequest) ([]domain.ClassifiedItem, error) {
				return nil, nil
			},
			GetClassifiedItemsCountFunc: func(_ context.Context, _ domain.ArticlesRequest) (int, error) { return 0, nil },
			GetTopicsFilteredFunc:       func(_ context.Context, _ float64) ([]string, error) { return nil, nil },
			GetActiveFeedNamesFunc:      func(_ context.Context, _ float64) ([]string, error) { return nil, nil },
		}
		srv := testServer(t, cfg, database, &mocks.SchedulerMock{})
		req := httptest.NewRequest(http.MethodGet, "/articles", http.NoBody)
		w := httptest.NewRecorder()
		srv.articlesHandler(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		return w.Body.String()
	}

	assert.Contains(t, render(true), `id="mark-all-read"`)
	assert.NotContains(t, render(false), `id="mark-all-read"`)
}
