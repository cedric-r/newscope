-- Simplified schema for LLM-based classification

-- Feed sources
CREATE TABLE IF NOT EXISTS feeds (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    url TEXT NOT NULL UNIQUE,
    title TEXT DEFAULT '',
    description TEXT DEFAULT '',
    last_fetched DATETIME,
    next_fetch DATETIME,
    fetch_interval INTEGER DEFAULT 1800, -- 30 minutes
    error_count INTEGER DEFAULT 0,
    last_error TEXT DEFAULT '',
    enabled BOOLEAN DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- Articles with LLM classification
CREATE TABLE IF NOT EXISTS items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    feed_id INTEGER NOT NULL,
    guid TEXT NOT NULL,
    title TEXT NOT NULL,
    link TEXT NOT NULL,
    description TEXT DEFAULT '',
    content TEXT DEFAULT '',        -- Original RSS content
    author TEXT DEFAULT '',
    published DATETIME,
    
    -- Extracted content
    extracted_content TEXT DEFAULT '',   -- Full article text
    extracted_rich_content TEXT DEFAULT '',  -- HTML formatted content
    extracted_at DATETIME,
    extraction_error TEXT DEFAULT '',
    
    -- LLM classification results
    relevance_score REAL DEFAULT 0,     -- 0-10 score from LLM
    explanation TEXT DEFAULT '',         -- Why this score
    topics JSON DEFAULT '[]',             -- Detected topics/tags
    summary TEXT DEFAULT '',             -- Article summary
    classified_at DATETIME,
    
    -- User feedback
    user_feedback TEXT DEFAULT '',      -- 'like', 'dislike', 'spam', empty
    feedback_at DATETIME,

    -- Read state (used by the optional hide-once-read feature)
    read_at DATETIME,

    -- Visited state (used by the optional hide-visited feature)
    visited_at DATETIME,
    
    -- Metadata
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    
    UNIQUE(feed_id, guid),
    FOREIGN KEY (feed_id) REFERENCES feeds(id) ON DELETE CASCADE
);

-- User preferences and settings
CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_items_published ON items(published DESC);
CREATE INDEX IF NOT EXISTS idx_items_score ON items(relevance_score DESC);
CREATE INDEX IF NOT EXISTS idx_items_feedback ON items(user_feedback, feedback_at DESC);
CREATE INDEX IF NOT EXISTS idx_feeds_next ON feeds(next_fetch);

-- Additional performance indexes
CREATE INDEX IF NOT EXISTS idx_items_feed_published ON items(feed_id, published DESC);
CREATE INDEX IF NOT EXISTS idx_items_classification ON items(classified_at, relevance_score DESC);
CREATE INDEX IF NOT EXISTS idx_items_extraction ON items(extracted_at);
CREATE INDEX IF NOT EXISTS idx_items_score_feedback ON items(relevance_score DESC) WHERE user_feedback = '';
CREATE INDEX IF NOT EXISTS idx_feeds_enabled_next ON feeds(enabled, next_fetch) WHERE enabled = 1;

-- Topic-related indexes for JSON column
CREATE INDEX IF NOT EXISTS idx_items_topics_json ON items(json_extract(topics, '$'));
CREATE INDEX IF NOT EXISTS idx_items_score_classified ON items(relevance_score DESC, classified_at) WHERE classified_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_items_classified_score ON items(classified_at, relevance_score DESC) WHERE classified_at IS NOT NULL;

-- Full-text search support
CREATE VIRTUAL TABLE IF NOT EXISTS items_fts USING fts5(
    title,
    description,
    content,
    extracted_content,
    summary,
    content=items,
    content_rowid=id,
    tokenize='porter unicode61'
);

-- Triggers to keep FTS index in sync
CREATE TRIGGER IF NOT EXISTS items_fts_insert AFTER INSERT ON items BEGIN
    INSERT INTO items_fts(rowid, title, description, content, extracted_content, summary)
    VALUES (new.id, 
            COALESCE(new.title, ''), 
            COALESCE(new.description, ''), 
            COALESCE(new.content, ''), 
            COALESCE(new.extracted_content, ''), 
            COALESCE(new.summary, ''));
END;

CREATE TRIGGER IF NOT EXISTS items_fts_delete AFTER DELETE ON items BEGIN
    DELETE FROM items_fts WHERE rowid = old.id;
END;

-- Recreated on every startup so existing databases receive the trigger conditions.
DROP TRIGGER IF EXISTS items_fts_update;
CREATE TRIGGER items_fts_update AFTER UPDATE ON items
WHEN new.title IS NOT old.title
  OR new.description IS NOT old.description
  OR new.content IS NOT old.content
  OR new.extracted_content IS NOT old.extracted_content
  OR new.summary IS NOT old.summary
BEGIN
    INSERT OR REPLACE INTO items_fts(rowid, title, description, content, extracted_content, summary)
    VALUES (new.id, 
            COALESCE(new.title, ''), 
            COALESCE(new.description, ''), 
            COALESCE(new.content, ''), 
            COALESCE(new.extracted_content, ''), 
            COALESCE(new.summary, ''));
END;

-- Update timestamp only when data changes, not for read_at-only updates.
DROP TRIGGER IF EXISTS items_updated_at;
CREATE TRIGGER items_updated_at AFTER UPDATE ON items
WHEN new.feed_id IS NOT old.feed_id
  OR new.guid IS NOT old.guid
  OR new.title IS NOT old.title
  OR new.link IS NOT old.link
  OR new.description IS NOT old.description
  OR new.content IS NOT old.content
  OR new.author IS NOT old.author
  OR new.published IS NOT old.published
  OR new.extracted_content IS NOT old.extracted_content
  OR new.extracted_rich_content IS NOT old.extracted_rich_content
  OR new.extracted_at IS NOT old.extracted_at
  OR new.extraction_error IS NOT old.extraction_error
  OR new.relevance_score IS NOT old.relevance_score
  OR new.explanation IS NOT old.explanation
  OR new.topics IS NOT old.topics
  OR new.summary IS NOT old.summary
  OR new.classified_at IS NOT old.classified_at
  OR new.user_feedback IS NOT old.user_feedback
  OR new.feedback_at IS NOT old.feedback_at
BEGIN
    UPDATE items SET updated_at = CURRENT_TIMESTAMP WHERE id = new.id;
END;

CREATE TRIGGER IF NOT EXISTS settings_updated_at AFTER UPDATE ON settings BEGIN
    UPDATE settings SET updated_at = CURRENT_TIMESTAMP WHERE key = new.key;
END;