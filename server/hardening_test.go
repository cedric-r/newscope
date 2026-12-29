package server

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/umputun/newscope/pkg/config"
	"github.com/umputun/newscope/pkg/domain"
	"github.com/umputun/newscope/pkg/repository"
	"github.com/umputun/newscope/server/mocks"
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
	w := httptest.NewRecorder()
	srv.articlesHandler(w, httptest.NewRequest(http.MethodGet, "/articles", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, articleReq.HideRead)
	assert.True(t, articleReq.HideVoted)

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
}

type filterAwareDB struct {
	*mocks.DatabaseMock
	topicMinScore float64
	topicHideRead bool
	topicHideVote bool
	feedMinScore  float64
	feedHideRead  bool
	feedHideVote  bool
}

func (f *filterAwareDB) GetTopicsFilteredWithFilter(_ context.Context, minScore float64, hideRead, hideVoted bool) ([]string, error) {
	f.topicMinScore, f.topicHideRead, f.topicHideVote = minScore, hideRead, hideVoted
	return nil, nil
}

func (f *filterAwareDB) GetActiveFeedNamesWithFilter(_ context.Context, minScore float64, hideRead, hideVoted bool) ([]string, error) {
	f.feedMinScore, f.feedHideRead, f.feedHideVote = minScore, hideRead, hideVoted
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
	w := httptest.NewRecorder()
	srv.articlesHandler(w, httptest.NewRequest(http.MethodGet, "/articles?score=5", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 5.0, db.topicMinScore)
	assert.True(t, db.topicHideRead)
	assert.True(t, db.topicHideVote)
	assert.True(t, db.feedHideRead)
	assert.True(t, db.feedHideVote)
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
