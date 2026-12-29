package server

import (
	"log"
	"net/http"

	"github.com/cedric-r/newscope/pkg/domain"
	"github.com/cedric-r/newscope/pkg/feed"
)

// rssHandler serves RSS feed for articles
// Supports both /rss/{topic} and /rss?topic=... patterns
func (s *Server) rssHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// get topic from path or query params
	topic := r.PathValue("topic")
	if topic == "" {
		topic = r.URL.Query().Get("topic")
	}
	if err := validateTopicParam(topic); err != nil {
		http.Error(w, "Invalid topic", http.StatusBadRequest)
		return
	}

	// get min score from query params, default to 5.0
	minScore, err := parseScore(r.URL.Query().Get("min_score"), defaultMinScore)
	if err != nil {
		http.Error(w, "Invalid min_score", http.StatusBadRequest)
		return
	}

	// get base URL from config
	cfg := s.config.GetFullConfig()
	baseURL := cfg.Server.BaseURL

	// get classified items (hide read articles when configured)
	items, err := s.db.GetClassifiedItemsWithFilters(ctx, domain.ArticlesRequest{
		MinScore:    minScore,
		Topic:       topic,
		SortBy:      "published",
		Limit:       defaultRSSLimit,
		HideRead:    s.hideReadEnabled(),
		HideVoted:   s.hideVotedEnabled(),
		HideVisited: s.hideVisitedEnabled(),
	})
	if err != nil {
		log.Printf("[ERROR] failed to get items for RSS: %v", err)
		http.Error(w, "Failed to generate RSS feed", http.StatusInternalServerError)
		return
	}

	// create feed generator
	generator := feed.NewGenerator(baseURL)

	// generate RSS feed
	rss, err := generator.GenerateRSS(items, topic, minScore)
	if err != nil {
		log.Printf("[ERROR] failed to generate RSS feed: %v", err)
		http.Error(w, "Failed to generate RSS feed", http.StatusInternalServerError)
		return
	}

	// set content type and write RSS
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	if _, err := w.Write([]byte(rss)); err != nil {
		log.Printf("[ERROR] failed to write RSS response: %v", err)
	}
}
