package repository

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/cedric-r/newscope/pkg/domain"
)

func TestRepositorySentinelsAndIdempotency(t *testing.T) {
	repos, cleanup := setupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	t.Run("missing item reads return ErrItemNotFound", func(t *testing.T) {
		_, err := repos.Item.GetItem(ctx, 999999)
		require.ErrorIs(t, err, ErrItemNotFound)
		_, err = repos.Item.GetItemWithExtractedContent(ctx, 999999)
		require.ErrorIs(t, err, ErrItemNotFound)
		_, err = repos.Classification.GetClassifiedItem(ctx, 999999)
		require.ErrorIs(t, err, ErrItemNotFound)
		require.ErrorIs(t, repos.Classification.MarkItemRead(ctx, 999999, true), ErrItemNotFound)
		require.ErrorIs(t, repos.Classification.UpdateItemFeedback(ctx, 999999, &domain.Feedback{Type: domain.FeedbackLike}), ErrItemNotFound)
	})

	t.Run("missing feed delete returns ErrFeedNotFound", func(t *testing.T) {
		require.ErrorIs(t, repos.Feed.DeleteFeed(ctx, 999999), ErrFeedNotFound)
	})

	t.Run("existing item operations are idempotent", func(t *testing.T) {
		feed := createTestFeed(t, repos, "Idempotency Feed")
		item := domain.Item{FeedID: feed.ID, GUID: "idem-1", Title: "Idempotent", Link: "https://example.com/idem-1", Published: time.Now()}
		require.NoError(t, repos.Item.CreateItem(ctx, &item))
		require.NoError(t, repos.Classification.MarkItemRead(ctx, item.ID, true))
		require.NoError(t, repos.Classification.MarkItemRead(ctx, item.ID, true))
		require.NoError(t, repos.Classification.UpdateItemFeedback(ctx, item.ID, &domain.Feedback{Type: domain.FeedbackLike}))
		require.NoError(t, repos.Classification.UpdateItemFeedback(ctx, item.ID, &domain.Feedback{Type: domain.FeedbackLike}))
	})
}
