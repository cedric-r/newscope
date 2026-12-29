package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cedric-r/newscope/pkg/config"
	"github.com/cedric-r/newscope/pkg/domain"
	"github.com/cedric-r/newscope/server/mocks"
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

	for _, hideRead := range []bool{true, false} {
		body := render(hideRead)
		assert.Contains(t, body, `class="btn-mark-read"`)
		assert.Contains(t, body, `class="btn-mark-read-small"`)
		assert.Contains(t, body, `hx-post="/api/v1/articles/7/read"`)
		assert.Contains(t, body, "Mark Read")
	}

	now := time.Now()
	readArticle := &domain.ClassifiedItem{
		Item:           &domain.Item{ID: 8, Title: "Read Article", Link: "https://example.com/8", ReadAt: &now},
		Classification: &domain.Classification{Score: 7.5},
	}
	cfg := &mocks.ConfigProviderMock{
		GetServerConfigFunc: func() (string, time.Duration) { return ":8080", 30 * time.Second },
		GetFullConfigFunc:   func() *config.Config { return &config.Config{} },
	}
	srv := testServer(t, cfg, &mocks.DatabaseMock{}, &mocks.SchedulerMock{})
	w := httptest.NewRecorder()
	srv.renderArticleCard(w, readArticle)
	body := w.Body.String()
	assert.Contains(t, body, "btn-mark-read active")
	assert.Contains(t, body, "✓ Read")
}

func TestServer_MarkReadHandler_HTMX(t *testing.T) {
	t.Run("hide read enabled removes card with empty response", func(t *testing.T) {
		var c config.Config
		c.Server.HideRead = true
		cfg := &mocks.ConfigProviderMock{
			GetServerConfigFunc: func() (string, time.Duration) { return ":8080", 30 * time.Second },
			GetFullConfigFunc:   func() *config.Config { return &c },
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
	})

	t.Run("hide read disabled keeps card and marks it read", func(t *testing.T) {
		cfg := &mocks.ConfigProviderMock{
			GetServerConfigFunc: func() (string, time.Duration) { return ":8080", 30 * time.Second },
			GetFullConfigFunc:   func() *config.Config { return &config.Config{} },
		}
		now := time.Now()
		var called bool
		database := &mocks.DatabaseMock{
			MarkItemReadFunc: func(_ context.Context, itemID int64, read bool) error {
				called = true
				assert.Equal(t, int64(9), itemID)
				assert.True(t, read)
				return nil
			},
			GetClassifiedItemFunc: func(_ context.Context, itemID int64) (*domain.ClassifiedItem, error) {
				return &domain.ClassifiedItem{
					Item:           &domain.Item{ID: itemID, Title: "Kept Article", Link: "https://example.com/9", ReadAt: &now},
					Classification: &domain.Classification{Score: 7.5},
				}, nil
			},
		}
		srv := testServer(t, cfg, database, &mocks.SchedulerMock{})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/articles/9/read", http.NoBody)
		req.SetPathValue("id", "9")
		req.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()
		srv.markReadHandler(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.True(t, called)
		assert.Contains(t, w.Body.String(), "Kept Article")
		assert.Contains(t, w.Body.String(), "btn-mark-read active")
	})

	t.Run("hide read disabled falls back to 204 when reload fails", func(t *testing.T) {
		cfg := &mocks.ConfigProviderMock{
			GetServerConfigFunc: func() (string, time.Duration) { return ":8080", 30 * time.Second },
			GetFullConfigFunc:   func() *config.Config { return &config.Config{} },
		}
		database := &mocks.DatabaseMock{
			MarkItemReadFunc: func(_ context.Context, _ int64, _ bool) error { return nil },
			GetClassifiedItemFunc: func(_ context.Context, _ int64) (*domain.ClassifiedItem, error) {
				return nil, errors.New("reload failed")
			},
		}
		srv := testServer(t, cfg, database, &mocks.SchedulerMock{})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/articles/9/read", http.NoBody)
		req.SetPathValue("id", "9")
		req.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()
		srv.markReadHandler(w, req)
		assert.Equal(t, http.StatusNoContent, w.Code)
	})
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
