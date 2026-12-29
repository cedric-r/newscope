package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cedric-r/newscope/pkg/config"
	"github.com/cedric-r/newscope/pkg/domain"
	"github.com/cedric-r/newscope/pkg/repository"
	"github.com/cedric-r/newscope/server/mocks"
)

func hardeningConfig(hideRead, hideVoted bool) *mocks.ConfigProviderMock {
	var c config.Config
	c.Server.HideRead = hideRead
	c.Server.HideVoted = hideVoted
	c.Server.PageSize = 50
	c.Server.BaseURL = "http://localhost:8080"
	return &mocks.ConfigProviderMock{
		GetServerConfigFunc: func() (string, time.Duration) { return ":8080", 30 * time.Second },
		GetFullConfigFunc:   func() *config.Config { return &c },
	}
}

func TestServer_MarkAllReadHandler_InvalidScore(t *testing.T) {
	for _, score := range []string{"abc", "NaN", "Inf", "-1", "11"} {
		t.Run(score, func(t *testing.T) {
			called := false
			database := &mocks.DatabaseMock{
				MarkAllReadFunc: func(_ context.Context, _ *domain.ItemFilter) (int64, error) {
					called = true
					return 0, nil
				},
			}
			srv := testServer(t, hardeningConfig(true, true), database, &mocks.SchedulerMock{})
			form := url.Values{"score": {score}}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/articles/read-all", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			srv.markAllReadHandler(w, req)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.False(t, called)
		})
	}
}

func TestServer_MarkReadHandler_NotFound(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			database := &mocks.DatabaseMock{
				MarkItemReadFunc: func(_ context.Context, itemID int64, _ bool) error {
					return fmt.Errorf("%w: item %d", repository.ErrItemNotFound, itemID)
				},
			}
			srv := testServer(t, hardeningConfig(false, false), database, &mocks.SchedulerMock{})
			req := httptest.NewRequest(method, "/api/v1/articles/99/read", http.NoBody)
			req.SetPathValue("id", "99")
			w := httptest.NewRecorder()
			srv.setReadStatus(w, req, method == http.MethodPost)
			assert.Equal(t, http.StatusNotFound, w.Code)
		})
	}
}

func TestServer_ArticlesAndSearchPassVisibilityFlags(t *testing.T) {
	var articleReq domain.ArticlesRequest
	database := &mocks.DatabaseMock{
		GetClassifiedItemsWithFiltersFunc: func(_ context.Context, req domain.ArticlesRequest) ([]domain.ClassifiedItem, error) {
			articleReq = req
			return nil, nil
		},
		GetClassifiedItemsCountFunc: func(_ context.Context, _ domain.ArticlesRequest) (int, error) { return 0, nil },
		GetTopicsFilteredFunc:       func(_ context.Context, _ float64) ([]string, error) { return nil, nil },
		GetActiveFeedNamesFunc:      func(_ context.Context, _ float64) ([]string, error) { return nil, nil },
	}
	srv := testServer(t, hardeningConfig(true, true), database, &mocks.SchedulerMock{})
	srv.setHideVisitedEnabled(true)
	w := httptest.NewRecorder()
	srv.articlesHandler(w, httptest.NewRequest(http.MethodGet, "/articles", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, articleReq.HideRead)
	assert.True(t, articleReq.HideVoted)
	assert.True(t, articleReq.HideVisited)

	var searchReq domain.ArticlesRequest
	database.SearchItemsFunc = func(_ context.Context, _ string, req domain.ArticlesRequest) ([]domain.ClassifiedItem, error) {
		searchReq = req
		return nil, nil
	}
	database.GetSearchItemsCountFunc = func(_ context.Context, _ string, req domain.ArticlesRequest) (int, error) {
		assert.True(t, req.HideRead)
		assert.True(t, req.HideVoted)
		return 0, nil
	}
	w = httptest.NewRecorder()
	srv.searchHandler(w, httptest.NewRequest(http.MethodGet, "/search?q=needle", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, searchReq.HideRead)
	assert.True(t, searchReq.HideVoted)
	assert.True(t, searchReq.HideVisited)
}

type filterAwareDB struct {
	*mocks.DatabaseMock
	topicMinScore  float64
	topicHideRead  bool
	topicHideVote  bool
	feedMinScore   float64
	feedHideRead   bool
	feedHideVote   bool
	topicHideVisit bool
	feedHideVisit  bool
}

func (f *filterAwareDB) GetTopicsFilteredWithFilter(_ context.Context, minScore float64, hideRead, hideVoted, hideVisited bool) ([]string, error) {
	f.topicMinScore, f.topicHideRead, f.topicHideVote, f.topicHideVisit = minScore, hideRead, hideVoted, hideVisited
	return nil, nil
}

func (f *filterAwareDB) GetActiveFeedNamesWithFilter(_ context.Context, minScore float64, hideRead, hideVoted, hideVisited bool) ([]string, error) {
	f.feedMinScore, f.feedHideRead, f.feedHideVote, f.feedHideVisit = minScore, hideRead, hideVoted, hideVisited
	return nil, nil
}

func TestServer_DropdownsUseVisibilityFilters(t *testing.T) {
	db := &filterAwareDB{DatabaseMock: &mocks.DatabaseMock{
		GetClassifiedItemsWithFiltersFunc: func(_ context.Context, _ domain.ArticlesRequest) ([]domain.ClassifiedItem, error) {
			return nil, nil
		},
		GetClassifiedItemsCountFunc: func(_ context.Context, _ domain.ArticlesRequest) (int, error) { return 0, nil },
	}}
	srv := testServer(t, hardeningConfig(true, true), db, &mocks.SchedulerMock{})
	srv.setHideVisitedEnabled(true)
	w := httptest.NewRecorder()
	srv.articlesHandler(w, httptest.NewRequest(http.MethodGet, "/articles?score=5", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 5.0, db.topicMinScore)
	assert.True(t, db.topicHideRead)
	assert.True(t, db.topicHideVote)
	assert.True(t, db.topicHideVisit)
	assert.True(t, db.feedHideRead)
	assert.True(t, db.feedHideVote)
	assert.True(t, db.feedHideVisit)
}

func TestServer_RSSHandlerPassesVisibilityFlags(t *testing.T) {
	var gotReq domain.ArticlesRequest
	database := &mocks.DatabaseMock{
		GetClassifiedItemsWithFiltersFunc: func(_ context.Context, req domain.ArticlesRequest) ([]domain.ClassifiedItem, error) {
			gotReq = req
			return nil, nil
		},
	}
	srv := testServer(t, hardeningConfig(true, true), database, &mocks.SchedulerMock{})
	w := httptest.NewRecorder()
	srv.rssHandler(w, httptest.NewRequest(http.MethodGet, "/rss", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, gotReq.HideRead)
	assert.True(t, gotReq.HideVoted)
}

func TestServer_HXValuesAreSafeJSON(t *testing.T) {
	article := &domain.ClassifiedItem{
		Item:           &domain.Item{ID: 1, Title: "Safe JSON", Link: "https://example.com/1"},
		FeedName:       "Feed \"Quoted\" \\ Name",
		Classification: &domain.Classification{Score: 8, Topics: []string{`x","liked":"true","y":"`}},
	}
	srv := testServer(t, hardeningConfig(true, false), &mocks.DatabaseMock{}, &mocks.SchedulerMock{})
	w := httptest.NewRecorder()
	srv.renderArticleCard(w, article)
	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()

	re := regexp.MustCompile(`hx-vals='([^']*)'`)
	matches := re.FindAllStringSubmatch(body, -1)
	require.NotEmpty(t, matches)
	foundTopic := false
	for _, match := range matches {
		var values map[string]string
		raw := html.UnescapeString(match[1])
		require.NoError(t, json.Unmarshal([]byte(raw), &values), "hx-vals=%q", raw)
		if values["topic"] == `x","liked":"true","y":"` {
			foundTopic = true
			assert.NotContains(t, values, "liked")
			assert.Len(t, values, 1)
		}
		if values["feed"] == article.FeedName {
			assert.Len(t, values, 1)
		}
	}
	assert.True(t, foundTopic, "sanitized topic hx-vals should decode to original topic")
}

func TestServer_SearchHTMXPreservesSearchContextInOOBControls(t *testing.T) {
	database := &mocks.DatabaseMock{
		SearchItemsFunc: func(_ context.Context, _ string, _ domain.ArticlesRequest) ([]domain.ClassifiedItem, error) {
			return nil, nil
		},
		GetSearchItemsCountFunc: func(_ context.Context, _ string, _ domain.ArticlesRequest) (int, error) { return 0, nil },
		GetTopicsFilteredFunc:   func(_ context.Context, _ float64) ([]string, error) { return nil, nil },
		GetActiveFeedNamesFunc:  func(_ context.Context, _ float64) ([]string, error) { return nil, nil },
	}
	srv := testServer(t, hardeningConfig(true, true), database, &mocks.SchedulerMock{})
	req := httptest.NewRequest(http.MethodGet, "/search?q=needle", http.NoBody)
	req.Header.Set("HX-Request", "true")
	w := httptest.NewRecorder()
	srv.searchHandler(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, `hx-get="/search"`)
	assert.Contains(t, body, `#search-query`)
}

func TestRateLimitMiddlewareBlocksBurst(t *testing.T) {
	handler := rateLimitMiddleware(0, 2)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for i, want := range []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests} {
		req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "192.0.2.1:1234"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		assert.Equal(t, want, w.Code, "request %d", i)
	}
}

func TestSecurityHeadersMiddleware(t *testing.T) {
	srv := testServer(t, hardeningConfig(false, false), &mocks.DatabaseMock{}, &mocks.SchedulerMock{})
	w := httptest.NewRecorder()
	srv.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", http.NoBody))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "DENY", w.Header().Get("X-Frame-Options"))
	assert.Contains(t, w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'")
}

func TestServer_CreateFeedRejectsNonPublicURL(t *testing.T) {
	created := false
	database := &mocks.DatabaseMock{
		CreateFeedFunc: func(_ context.Context, _ *domain.Feed) error {
			created = true
			return nil
		},
	}
	srv := testServer(t, hardeningConfig(false, false), database, &mocks.SchedulerMock{})
	for _, feedURL := range []string{"file:///etc/passwd", "http://127.0.0.1/feed", "http://10.0.0.1/feed"} {
		form := url.Values{"url": {feedURL}}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/feeds", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		srv.createFeedHandler(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code, feedURL)
	}
	assert.False(t, created)
}

func TestServer_LocalHTMXStaticIsServed(t *testing.T) {
	srv := testServer(t, hardeningConfig(false, false), &mocks.DatabaseMock{}, &mocks.SchedulerMock{})
	w := httptest.NewRecorder()
	srv.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/static/js/htmx.min.js", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "htmx")
}

func TestServer_ScoreValidationAcrossEndpoints(t *testing.T) {
	badScores := []string{"abc", "NaN", "Inf", "-1", "11"}
	database := &mocks.DatabaseMock{
		GetClassifiedItemsWithFiltersFunc: func(_ context.Context, _ domain.ArticlesRequest) ([]domain.ClassifiedItem, error) { return nil, nil },
		GetClassifiedItemsCountFunc:       func(_ context.Context, _ domain.ArticlesRequest) (int, error) { return 0, nil },
		SearchItemsFunc: func(_ context.Context, _ string, _ domain.ArticlesRequest) ([]domain.ClassifiedItem, error) {
			return nil, nil
		},
		GetSearchItemsCountFunc: func(_ context.Context, _ string, _ domain.ArticlesRequest) (int, error) { return 0, nil },
		GetTopicsFilteredFunc:   func(_ context.Context, _ float64) ([]string, error) { return nil, nil },
		GetActiveFeedNamesFunc:  func(_ context.Context, _ float64) ([]string, error) { return nil, nil },
		UpdateItemFeedbackFunc:  func(_ context.Context, _ int64, _ string) error { return nil },
		GetClassifiedItemFunc: func(_ context.Context, id int64) (*domain.ClassifiedItem, error) {
			return &domain.ClassifiedItem{Item: &domain.Item{ID: id}}, nil
		},
	}
	srv := testServer(t, hardeningConfig(false, false), database, &mocks.SchedulerMock{TriggerPreferenceUpdateFunc: func() {}})

	for _, score := range badScores {
		t.Run("articles "+score, func(t *testing.T) {
			w := httptest.NewRecorder()
			srv.articlesHandler(w, httptest.NewRequest(http.MethodGet, "/articles?score="+url.QueryEscape(score), http.NoBody))
			assert.Equal(t, http.StatusBadRequest, w.Code)
		})
		t.Run("search "+score, func(t *testing.T) {
			w := httptest.NewRecorder()
			srv.searchHandler(w, httptest.NewRequest(http.MethodGet, "/search?q=go&score="+url.QueryEscape(score), http.NoBody))
			assert.Equal(t, http.StatusBadRequest, w.Code)
		})
		t.Run("rss "+score, func(t *testing.T) {
			w := httptest.NewRecorder()
			srv.rssHandler(w, httptest.NewRequest(http.MethodGet, "/rss?min_score="+url.QueryEscape(score), http.NoBody))
			assert.Equal(t, http.StatusBadRequest, w.Code)
		})
		t.Run("rss builder "+score, func(t *testing.T) {
			w := httptest.NewRecorder()
			srv.rssBuilderHandler(w, httptest.NewRequest(http.MethodGet, "/api/v1/rss-builder?score="+url.QueryEscape(score), http.NoBody))
			assert.Equal(t, http.StatusBadRequest, w.Code)
		})
		t.Run("feedback "+score, func(t *testing.T) {
			form := url.Values{"score": {score}}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/feedback/1/like", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetPathValue("id", "1")
			req.SetPathValue("action", "like")
			w := httptest.NewRecorder()
			srv.feedbackHandler(w, req)
			assert.Equal(t, http.StatusBadRequest, w.Code)
		})
	}
}

func TestRateLimitMiddleware_TrustedProxyUsesXFF(t *testing.T) {
	handler := rateLimitMiddleware(0, 1)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	call := func(remote, xff string) int {
		req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = remote
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}
	assert.Equal(t, http.StatusOK, call("127.0.0.1:5000", "203.0.113.10"))
	assert.Equal(t, http.StatusTooManyRequests, call("127.0.0.1:5000", "203.0.113.10"))
	assert.Equal(t, http.StatusTooManyRequests, call("127.0.0.1:5000", "198.51.100.99, 203.0.113.10"), "spoofed leftmost XFF must not change the bucket")
	assert.Equal(t, http.StatusOK, call("127.0.0.1:5000", "203.0.113.11"), "trusted proxy clients get separate buckets")

	untrusted := rateLimitMiddleware(0, 1)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req.RemoteAddr = "192.0.2.50:5000"
	req.Header.Set("X-Forwarded-For", "203.0.113.20")
	w := httptest.NewRecorder()
	untrusted.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	req2 := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req2.RemoteAddr = "192.0.2.50:5000"
	req2.Header.Set("X-Forwarded-For", "203.0.113.21")
	w2 := httptest.NewRecorder()
	untrusted.ServeHTTP(w2, req2)
	assert.Equal(t, http.StatusTooManyRequests, w2.Code, "untrusted clients cannot spoof XFF")
}

func TestServer_TemplatesAvoidHXOnAndAppJSIsServed(t *testing.T) {
	files, err := filepath.Glob("templates/*.html")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "hx-on", file)
	}
	srv := testServer(t, hardeningConfig(false, false), &mocks.DatabaseMock{}, &mocks.SchedulerMock{})
	w := httptest.NewRecorder()
	srv.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/static/js/app.js", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "htmx:afterRequest")
}

func TestServer_RSSBuilderHandler(t *testing.T) {
	srv := testServer(t, hardeningConfig(false, false), &mocks.DatabaseMock{}, &mocks.SchedulerMock{})
	tests := []struct {
		name   string
		target string
		status int
		body   string
	}{
		{name: "default", target: "/api/v1/rss-builder", status: http.StatusOK, body: "/rss"},
		{name: "topic and score", target: "/api/v1/rss-builder?topic=machine+learning&score=7.5", status: http.StatusOK, body: "/rss/machine%20learning?min_score=7.5"},
		{name: "invalid topic", target: "/api/v1/rss-builder?topic=%3Cimg+src%3Dx+onerror%3D1%3E", status: http.StatusBadRequest},
		{name: "invalid score", target: "/api/v1/rss-builder?score=11", status: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			srv.rssBuilderHandler(w, httptest.NewRequest(http.MethodGet, tt.target, http.NoBody))
			assert.Equal(t, tt.status, w.Code)
			if tt.body != "" {
				assert.Equal(t, tt.body, w.Body.String())
			}
		})
	}
	rssHelp, err := os.ReadFile("templates/rss-help.html")
	require.NoError(t, err)
	assert.Contains(t, string(rssHelp), `hx-swap="textContent"`)
	assert.Contains(t, string(rssHelp), `<code id="generated-rss-url">/rss</code>`)
	assert.NotContains(t, string(rssHelp), `hx-target="#generated-rss-url"
                            hx-swap="innerHTML"`)
}

func TestServer_NotFoundErrorMapping(t *testing.T) {
	t.Run("feedback missing item from update", func(t *testing.T) {
		database := &mocks.DatabaseMock{
			UpdateItemFeedbackFunc: func(_ context.Context, id int64, _ string) error {
				return fmt.Errorf("%w: item %d", repository.ErrItemNotFound, id)
			},
		}
		srv := testServer(t, hardeningConfig(false, false), database, &mocks.SchedulerMock{})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/feedback/99/like", http.NoBody)
		req.SetPathValue("id", "99")
		req.SetPathValue("action", "like")
		w := httptest.NewRecorder()
		srv.feedbackHandler(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
	t.Run("feedback missing item from reload", func(t *testing.T) {
		database := &mocks.DatabaseMock{
			UpdateItemFeedbackFunc: func(_ context.Context, _ int64, _ string) error { return nil },
			GetClassifiedItemFunc: func(_ context.Context, id int64) (*domain.ClassifiedItem, error) {
				return nil, fmt.Errorf("%w: item %d", repository.ErrItemNotFound, id)
			},
		}
		srv := testServer(t, hardeningConfig(false, false), database, &mocks.SchedulerMock{TriggerPreferenceUpdateFunc: func() {}})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/feedback/99/like", http.NoBody)
		req.SetPathValue("id", "99")
		req.SetPathValue("action", "like")
		w := httptest.NewRecorder()
		srv.feedbackHandler(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
	t.Run("extract missing item", func(t *testing.T) {
		database := &mocks.DatabaseMock{}
		scheduler := &mocks.SchedulerMock{ExtractContentNowFunc: func(_ context.Context, id int64) error {
			return fmt.Errorf("get item %d: %w", id, fmt.Errorf("%w: item %d", repository.ErrItemNotFound, id))
		}}
		srv := testServer(t, hardeningConfig(false, false), database, scheduler)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/extract/99", http.NoBody)
		req.SetPathValue("id", "99")
		w := httptest.NewRecorder()
		srv.extractHandler(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
	t.Run("delete missing feed", func(t *testing.T) {
		database := &mocks.DatabaseMock{DeleteFeedFunc: func(_ context.Context, id int64) error {
			return fmt.Errorf("%w: feed %d", repository.ErrFeedNotFound, id)
		}}
		srv := testServer(t, hardeningConfig(false, false), database, &mocks.SchedulerMock{})
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/feeds/99", http.NoBody)
		req.SetPathValue("id", "99")
		w := httptest.NewRecorder()
		srv.deleteFeedHandler(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
	t.Run("content internal error is 500", func(t *testing.T) {
		database := &mocks.DatabaseMock{GetClassifiedItemFunc: func(_ context.Context, _ int64) (*domain.ClassifiedItem, error) {
			return nil, errors.New("db unavailable")
		}}
		srv := testServer(t, hardeningConfig(false, false), database, &mocks.SchedulerMock{})
		req := httptest.NewRequest(http.MethodGet, "/api/v1/articles/99/content", http.NoBody)
		req.SetPathValue("id", "99")
		w := httptest.NewRecorder()
		srv.articleContentHandler(w, req)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestRateLimitMiddleware_LRUCapAndKeyNormalization(t *testing.T) {
	call := func(handler http.Handler, remote, xff string) int {
		req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = remote
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}
	makeHandler := func(max int) http.Handler {
		return rateLimitMiddlewareWithMax(0, 1, max)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
	}

	t.Run("oldest bucket is evicted at cap", func(t *testing.T) {
		handler := makeHandler(2)
		assert.Equal(t, http.StatusOK, call(handler, "127.0.0.1:5000", "203.0.113.1"))
		assert.Equal(t, http.StatusTooManyRequests, call(handler, "127.0.0.1:5000", "203.0.113.1"))
		assert.Equal(t, http.StatusOK, call(handler, "127.0.0.1:5000", "203.0.113.2"))
		assert.Equal(t, http.StatusOK, call(handler, "127.0.0.1:5000", "203.0.113.3"), "this evicts 203.0.113.1")
		assert.Equal(t, http.StatusOK, call(handler, "127.0.0.1:5000", "203.0.113.1"), "evicted key starts with a fresh bucket")
	})

	t.Run("IPv6 forms normalize to one bucket", func(t *testing.T) {
		handler := makeHandler(10)
		assert.Equal(t, http.StatusOK, call(handler, "127.0.0.1:5000", "2001:db8::1"))
		assert.Equal(t, http.StatusTooManyRequests, call(handler, "127.0.0.1:5000", "2001:0db8:0:0:0:0:0:1"))
	})

	t.Run("invalid XFF falls back to peer address", func(t *testing.T) {
		handler := makeHandler(10)
		assert.Equal(t, http.StatusOK, call(handler, "127.0.0.1:5000", "not-an-ip"))
		assert.Equal(t, http.StatusTooManyRequests, call(handler, "127.0.0.1:5000", "also-not-an-ip"))
	})
}

func TestServer_RSSHandlerRejectsInvalidTopic(t *testing.T) {
	srv := testServer(t, hardeningConfig(false, false), &mocks.DatabaseMock{}, &mocks.SchedulerMock{})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/rss/%3Cimg%3E", http.NoBody)
	req.SetPathValue("topic", "<img>")
	srv.rssHandler(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}
