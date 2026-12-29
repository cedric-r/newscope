package repository

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cedric-r/newscope/pkg/domain"
)

func TestRepositories_Integration(t *testing.T) {
	// setup test database
	cfg := Config{
		DSN:             ":memory:",
		MaxOpenConns:    1,
		MaxIdleConns:    1,
		ConnMaxLifetime: 30 * time.Second,
	}

	repos, err := NewRepositories(context.Background(), cfg)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, repos.Close())
	}()

	// test ping
	require.NoError(t, repos.Ping(context.Background()))

	// test feed operations
	t.Run("feed operations", func(t *testing.T) {
		testFeed := &domain.Feed{
			URL:           "https://example.com/feed.xml",
			Title:         "Test Feed",
			Description:   "A test feed",
			FetchInterval: 3600,
			Enabled:       true,
		}

		// create feed
		err := repos.Feed.CreateFeed(context.Background(), testFeed)
		require.NoError(t, err)
		assert.NotZero(t, testFeed.ID)

		// get feed
		retrievedFeed, err := repos.Feed.GetFeed(context.Background(), testFeed.ID)
		require.NoError(t, err)
		assert.Equal(t, testFeed.URL, retrievedFeed.URL)
		assert.Equal(t, testFeed.Title, retrievedFeed.Title)

		// get all feeds
		feeds, err := repos.Feed.GetFeeds(context.Background(), false)
		require.NoError(t, err)
		assert.Len(t, feeds, 1)
		assert.Equal(t, testFeed.ID, feeds[0].ID)

		// update feed status
		err = repos.Feed.UpdateFeedStatus(context.Background(), testFeed.ID, false)
		require.NoError(t, err)

		// verify status update
		updatedFeed, err := repos.Feed.GetFeed(context.Background(), testFeed.ID)
		require.NoError(t, err)
		assert.False(t, updatedFeed.Enabled)

		// test item operations with the feed
		testItem := &domain.Item{
			FeedID:      testFeed.ID,
			GUID:        "test-guid-1",
			Title:       "Test Item",
			Link:        "https://example.com/item1",
			Description: "Test item description",
			Content:     "Test content",
			Author:      "Test Author",
			Published:   time.Now(),
		}

		// create item
		err = repos.Item.CreateItem(context.Background(), testItem)
		require.NoError(t, err)
		assert.NotZero(t, testItem.ID)

		// check item exists
		exists, err := repos.Item.ItemExists(context.Background(), testFeed.ID, testItem.GUID)
		require.NoError(t, err)
		assert.True(t, exists)

		// get item
		retrievedItem, err := repos.Item.GetItem(context.Background(), testItem.ID)
		require.NoError(t, err)
		assert.Equal(t, testItem.Title, retrievedItem.Title)
		assert.Equal(t, testItem.GUID, retrievedItem.GUID)

		// test classification operations
		classification := &domain.Classification{
			GUID:        testItem.GUID,
			Score:       8.5,
			Explanation: "Test classification",
			Topics:      []string{"tech", "news"},
			Summary:     "Test summary",
		}

		// update item with classification
		err = repos.Item.UpdateItemClassification(context.Background(), testItem.ID, classification)
		require.NoError(t, err)

		// test settings
		err = repos.Setting.SetSetting(context.Background(), "test_key", "test_value")
		require.NoError(t, err)

		value, err := repos.Setting.GetSetting(context.Background(), "test_key")
		require.NoError(t, err)
		assert.Equal(t, "test_value", value)

		// delete feed (should cascade to items)
		err = repos.Feed.DeleteFeed(context.Background(), testFeed.ID)
		require.NoError(t, err)

		// verify feed is deleted
		_, err = repos.Feed.GetFeed(context.Background(), testFeed.ID)
		assert.Error(t, err)
	})
}

func TestNewRepositories_InvalidDSN(t *testing.T) {
	cfg := Config{
		DSN: "invalid://database/url",
	}

	_, err := NewRepositories(context.Background(), cfg)
	assert.Error(t, err)
}

func TestRepositories_Close(t *testing.T) {
	cfg := Config{
		DSN:             ":memory:",
		MaxOpenConns:    1,
		MaxIdleConns:    1,
		ConnMaxLifetime: 30 * time.Second,
	}

	repos, err := NewRepositories(context.Background(), cfg)
	require.NoError(t, err)

	// close should not error
	assert.NoError(t, repos.Close())

	// second close should not error
	assert.NoError(t, repos.Close())
}

func TestCriticalError(t *testing.T) {
	originalErr := fmt.Errorf("test error message")
	critErr := &criticalError{err: originalErr}

	assert.Equal(t, "test error message", critErr.Error())
	assert.Equal(t, originalErr.Error(), critErr.Error())
}

func TestIsLockError(t *testing.T) {
	t.Run("nil error", func(t *testing.T) {
		assert.False(t, isLockError(nil))
	})

	t.Run("sqlite busy error", func(t *testing.T) {
		err := fmt.Errorf("SQLITE_BUSY: database is busy")
		assert.True(t, isLockError(err))
	})

	t.Run("database locked error", func(t *testing.T) {
		err := fmt.Errorf("database is locked")
		assert.True(t, isLockError(err))
	})

	t.Run("table locked error", func(t *testing.T) {
		err := fmt.Errorf("database table is locked")
		assert.True(t, isLockError(err))
	})

	t.Run("non-lock error", func(t *testing.T) {
		err := fmt.Errorf("syntax error")
		assert.False(t, isLockError(err))
	})

	t.Run("empty error message", func(t *testing.T) {
		err := fmt.Errorf("")
		assert.False(t, isLockError(err))
	})
}

func TestClassificationSQL_Value(t *testing.T) {
	t.Run("nil classification", func(t *testing.T) {
		var c classificationSQL
		value, err := c.Value()
		require.NoError(t, err)
		assert.Equal(t, "[]", value)
	})

	t.Run("empty classification", func(t *testing.T) {
		c := classificationSQL{}
		value, err := c.Value()
		require.NoError(t, err)
		expectedJSON := "[]"
		assert.JSONEq(t, expectedJSON, string(value.([]byte)))
	})

	t.Run("non-empty classification", func(t *testing.T) {
		c := classificationSQL{"topic1", "topic2", "topic3"}
		value, err := c.Value()
		require.NoError(t, err)
		expectedJSON := `["topic1","topic2","topic3"]`
		assert.JSONEq(t, expectedJSON, string(value.([]byte)))
	})

	t.Run("single topic classification", func(t *testing.T) {
		c := classificationSQL{"single-topic"}
		value, err := c.Value()
		require.NoError(t, err)
		expectedJSON := `["single-topic"]`
		assert.JSONEq(t, expectedJSON, string(value.([]byte)))
	})
}

// setupTestDB creates an in-memory database for testing
func setupTestDB(t *testing.T) (repos *Repositories, cleanup func()) {
	cfg := Config{
		DSN:             ":memory:",
		MaxOpenConns:    1,
		MaxIdleConns:    1,
		ConnMaxLifetime: 30 * time.Second,
	}

	repos, err := NewRepositories(context.Background(), cfg)
	require.NoError(t, err)

	cleanup = func() {
		assert.NoError(t, repos.Close())
	}

	return repos, cleanup
}

// createTestFeed creates a test feed and stores it in the database
func createTestFeed(t *testing.T, repos *Repositories, title string) *domain.Feed {
	feed := &domain.Feed{
		URL:           "https://example.com/" + title + ".xml",
		Title:         title,
		Description:   "Test feed: " + title,
		FetchInterval: 3600,
		Enabled:       true,
	}

	err := repos.Feed.CreateFeed(context.Background(), feed)
	require.NoError(t, err)
	require.NotZero(t, feed.ID)

	return feed
}

func TestInitSchema_AddsReadAtToExistingDatabase(t *testing.T) {
	dsn := "file:" + filepath.Join(t.TempDir(), "old.db") + "?cache=shared&mode=rwc"

	// simulate an existing database created before the read_at column existed
	schema, err := schemaFS.ReadFile("schema.sql")
	require.NoError(t, err)
	oldSchema := strings.Replace(string(schema), "    read_at DATETIME,\n", "", 1)
	oldSchema = strings.Replace(oldSchema, "\n    -- Visited state (used by the optional hide-visited feature)\n    visited_at DATETIME,\n", "\n", 1)
	require.NotEqual(t, string(schema), oldSchema)

	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	_, err = db.Exec(oldSchema)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	repos, err := NewRepositories(context.Background(), Config{DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	defer func() { assert.NoError(t, repos.Close()) }()

	var count int
	err = repos.DB.Get(&count, "SELECT COUNT(*) FROM pragma_table_info('items') WHERE name = 'read_at'")
	require.NoError(t, err)
	assert.Equal(t, 1, count)
	err = repos.DB.Get(&count, "SELECT COUNT(*) FROM pragma_table_info('items') WHERE name = 'visited_at'")
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestInitSchema_IdempotentRerun(t *testing.T) {
	dsn := "file:" + filepath.Join(t.TempDir(), "rerun.db") + "?cache=shared&mode=rwc"
	for i := 0; i < 2; i++ {
		repos, err := NewRepositories(context.Background(), Config{DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
		require.NoError(t, err, "startup %d", i)
		var count int
		require.NoError(t, repos.DB.Get(&count, "SELECT COUNT(*) FROM pragma_table_info('items') WHERE name = 'read_at'"))
		assert.Equal(t, 1, count)
		require.NoError(t, repos.Close())
	}
}

func TestInitSchema_ConcurrentStartup(t *testing.T) {
	dsn := "file:" + filepath.Join(t.TempDir(), "old-concurrent.db") + "?cache=shared&mode=rwc"
	schema, err := schemaFS.ReadFile("schema.sql")
	require.NoError(t, err)
	oldSchema := strings.Replace(string(schema), "    read_at DATETIME,\n", "", 1)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	_, err = db.Exec(oldSchema)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			repos, err := NewRepositories(context.Background(), Config{DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
			if err != nil {
				errs <- err
				return
			}
			if err := repos.Close(); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	repos, err := NewRepositories(context.Background(), Config{DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	defer func() { assert.NoError(t, repos.Close()) }()
	var count int
	require.NoError(t, repos.DB.Get(&count, "SELECT COUNT(*) FROM pragma_table_info('items') WHERE name = 'read_at'"))
	assert.Equal(t, 1, count)
}

func TestReadStateDoesNotChangeUpdatedAt(t *testing.T) {
	repos, cleanup := setupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	feed := createTestFeed(t, repos, "Read Timestamp Feed")
	item := domain.Item{FeedID: feed.ID, GUID: "ts-1", Title: "Timestamp Article", Link: "https://example.com/ts-1", Published: time.Now()}
	require.NoError(t, repos.Item.CreateItem(ctx, &item))

	_, err := repos.DB.ExecContext(ctx, "UPDATE items SET updated_at = '2000-01-01 00:00:00' WHERE id = ?", item.ID)
	require.NoError(t, err)
	require.NoError(t, repos.Classification.MarkItemRead(ctx, item.ID, true))

	got, err := repos.Item.GetItem(ctx, item.ID)
	require.NoError(t, err)
	assert.True(t, got.IsRead())
	assert.Equal(t, "2000-01-01 00:00:00", got.UpdatedAt.UTC().Format("2006-01-02 15:04:05"))
}
