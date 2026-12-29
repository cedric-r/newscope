package server

import (
	"context"
	"net/http"
	"net/http/httptest"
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
	assert.Contains(t, hidden, "btn-mark-read")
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
