package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cedric-r/newscope/pkg/config"
	"github.com/cedric-r/newscope/pkg/domain"
	"github.com/cedric-r/newscope/server/mocks"
)

func TestServer_feedbackHandler_HideVoted(t *testing.T) {
	makeCfg := func(hideVoted bool) *mocks.ConfigProviderMock {
		var c config.Config
		c.Server.HideVoted = hideVoted
		return &mocks.ConfigProviderMock{
			GetServerConfigFunc: func() (string, time.Duration) { return ":8080", 30 * time.Second },
			GetFullConfigFunc:   func() *config.Config { return &c },
		}
	}
	newDB := func() *mocks.DatabaseMock {
		return &mocks.DatabaseMock{
			UpdateItemFeedbackFunc: func(_ context.Context, _ int64, _ string) error { return nil },
			GetClassifiedItemFunc: func(_ context.Context, itemID int64) (*domain.ClassifiedItem, error) {
				return &domain.ClassifiedItem{
					Item:           &domain.Item{ID: itemID, Title: "Voted Article", Link: "https://example.com"},
					FeedName:       "Test Feed",
					Classification: &domain.Classification{Score: 7.5},
				}, nil
			},
		}
	}
	scheduler := &mocks.SchedulerMock{TriggerPreferenceUpdateFunc: func() {}}

	t.Run("hide voted enabled removes card", func(t *testing.T) {
		srv := testServer(t, makeCfg(true), newDB(), scheduler)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/feedback/1/like", http.NoBody)
		req.SetPathValue("id", "1")
		req.SetPathValue("action", "like")
		req.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()
		srv.feedbackHandler(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, w.Body.String())
	})

	t.Run("hide voted disabled returns updated card", func(t *testing.T) {
		srv := testServer(t, makeCfg(false), newDB(), scheduler)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/feedback/1/like", http.NoBody)
		req.SetPathValue("id", "1")
		req.SetPathValue("action", "like")
		req.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()
		srv.feedbackHandler(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		require.True(t, strings.Contains(w.Body.String(), "Voted Article"))
	})
}
