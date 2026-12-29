package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/cedric-r/newscope/pkg/domain"
	"github.com/cedric-r/newscope/pkg/repository"
	"github.com/cedric-r/newscope/pkg/safehttp"
)

// markReadHandler marks an article as read.
func (s *Server) markReadHandler(w http.ResponseWriter, r *http.Request) {
	s.setReadStatus(w, r, true)
}

// unmarkReadHandler marks an article as unread.
func (s *Server) unmarkReadHandler(w http.ResponseWriter, r *http.Request) {
	s.setReadStatus(w, r, false)
}

func (s *Server) setReadStatus(w http.ResponseWriter, r *http.Request, read bool) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		s.respondWithError(w, http.StatusBadRequest, "Invalid article ID", err)
		return
	}

	if err := s.db.MarkItemRead(r.Context(), id, read); err != nil {
		if errors.Is(err, repository.ErrItemNotFound) {
			s.respondWithError(w, http.StatusNotFound, "Article not found", err)
			return
		}
		s.respondWithError(w, http.StatusInternalServerError, "Failed to update read status", err)
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		if s.hideReadEnabled() {
			// empty 200 body with outerHTML swap removes the card from the list
			w.WriteHeader(http.StatusOK)
			return
		}
		// Without hide_read the card stays; return the updated card so the
		// read marker reflects the new state.
		if article, err := s.db.GetClassifiedItem(r.Context(), id); err == nil {
			s.renderArticleCard(w, article)
			return
		}
		// 204 tells HTMX to keep the existing card when the reload fails
		w.WriteHeader(http.StatusNoContent)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// markVisitedHandler marks an article as visited.
func (s *Server) markVisitedHandler(w http.ResponseWriter, r *http.Request) {
	s.setVisitedStatus(w, r, true)
}

// unmarkVisitedHandler marks an article as unvisited.
func (s *Server) unmarkVisitedHandler(w http.ResponseWriter, r *http.Request) {
	s.setVisitedStatus(w, r, false)
}

type itemVisitedMarker interface {
	MarkItemVisited(ctx context.Context, itemID int64, visited bool) error
}

func (s *Server) setVisitedStatus(w http.ResponseWriter, r *http.Request, visited bool) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		s.respondWithError(w, http.StatusBadRequest, "Invalid article ID", err)
		return
	}

	marker, ok := s.db.(itemVisitedMarker)
	if !ok {
		s.respondWithError(w, http.StatusInternalServerError, "Visited tracking is not supported", nil)
		return
	}
	if err := marker.MarkItemVisited(r.Context(), id, visited); err != nil {
		if errors.Is(err, repository.ErrItemNotFound) {
			s.respondWithError(w, http.StatusNotFound, "Article not found", err)
			return
		}
		s.respondWithError(w, http.StatusInternalServerError, "Failed to update visited status", err)
		return
	}

	// Optionally treat a visit as a read; when disabled, visiting alone
	// leaves the article unread.
	if visited && s.markReadVisitedEnabled() {
		if err := s.db.MarkItemRead(r.Context(), id, true); err != nil {
			if errors.Is(err, repository.ErrItemNotFound) {
				s.respondWithError(w, http.StatusNotFound, "Article not found", err)
				return
			}
			s.respondWithError(w, http.StatusInternalServerError, "Failed to mark visited article as read", err)
			return
		}
	}

	if r.Header.Get("HX-Request") == "true" {
		if s.hideVisitedEnabled() || (s.hideReadEnabled() && s.markReadVisitedEnabled()) {
			w.WriteHeader(http.StatusOK)
			return
		}
		if article, err := s.db.GetClassifiedItem(r.Context(), id); err == nil {
			s.renderArticleCard(w, article)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// markAllReadHandler marks all unread articles matching the posted filters as read.
func (s *Server) markAllReadHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.respondWithError(w, http.StatusBadRequest, "Invalid form data", err)
		return
	}

	minScore, err := parseScore(r.FormValue("score"), 0)
	if err != nil {
		s.respondWithError(w, http.StatusBadRequest, "Invalid score filter", err)
		return
	}

	filter := &domain.ItemFilter{
		MinScore:      minScore,
		Topic:         r.FormValue("topic"),
		FeedName:      r.FormValue("feed"),
		ShowLikedOnly: r.FormValue("liked") == "true" || r.FormValue("liked") == "on",
		HideRead:      s.hideReadEnabled(),
		HideVoted:     s.hideVotedEnabled(),
		HideVisited:   s.hideVisitedEnabled(),
	}

	count, err := s.db.MarkAllRead(r.Context(), filter)
	if err != nil {
		s.respondWithError(w, http.StatusInternalServerError, "Failed to mark articles as read", err)
		return
	}

	renderJSON(w, r, http.StatusOK, map[string]any{"marked": count})
}

// statusHandler returns server status
func (s *Server) statusHandler(w http.ResponseWriter, r *http.Request) {
	status := map[string]any{
		"status":  "ok",
		"version": s.version,
		"time":    time.Now().UTC(),
	}
	renderJSON(w, r, http.StatusOK, status)
}

// feedbackHandler handles user feedback (like/dislike)
func (s *Server) feedbackHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	idStr := r.PathValue("id")
	action := r.PathValue("action")

	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		renderError(w, r, fmt.Errorf("invalid item ID"), http.StatusBadRequest)
		return
	}

	// validate action
	if action != "like" && action != "dislike" {
		renderError(w, r, fmt.Errorf("invalid action"), http.StatusBadRequest)
		return
	}

	minScore, err := parseScore(r.FormValue("score"), 0)
	if err != nil {
		s.respondWithError(w, http.StatusBadRequest, "Invalid score filter", err)
		return
	}

	// update feedback
	if err := s.db.UpdateItemFeedback(ctx, id, action); err != nil {
		if errors.Is(err, repository.ErrItemNotFound) {
			s.respondWithError(w, http.StatusNotFound, "Article not found", err)
			return
		}
		log.Printf("[ERROR] failed to update feedback: %v", err)
		renderError(w, r, err, http.StatusInternalServerError)
		return
	}

	// trigger preference summary update in background
	s.scheduler.TriggerPreferenceUpdate()

	// get the updated article
	article, err := s.db.GetClassifiedItem(ctx, id)
	if err != nil {
		if errors.Is(err, repository.ErrItemNotFound) {
			s.respondWithError(w, http.StatusNotFound, "Article not found", err)
			return
		}
		log.Printf("[ERROR] failed to get article after feedback: %v", err)
		http.Error(w, "Failed to reload article", http.StatusInternalServerError)
		return
	}

	// check if this is an HTMX request
	if r.Header.Get("HX-Request") == "true" {
		// remove the card when it no longer meets the score threshold, or when
		// the hide_voted option is enabled
		hideVoted := s.hideVotedEnabled()
		if article.GetRelevanceScore() < minScore || hideVoted {
			// return empty response to remove the article from the list
			w.WriteHeader(http.StatusOK)
			return
		}
	}

	// return the updated article card HTML
	s.renderArticleCard(w, article)
}

// extractHandler triggers content extraction for an item
func (s *Server) extractHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		renderError(w, r, fmt.Errorf("invalid item ID"), http.StatusBadRequest)
		return
	}

	// trigger extraction
	if err := s.scheduler.ExtractContentNow(ctx, id); err != nil {
		if errors.Is(err, repository.ErrItemNotFound) {
			s.respondWithError(w, http.StatusNotFound, "Article not found", err)
			return
		}
		log.Printf("[ERROR] failed to extract content: %v", err)
		renderError(w, r, err, http.StatusInternalServerError)
		return
	}

	// get the updated article
	article, err := s.db.GetClassifiedItem(ctx, id)
	if err != nil {
		if errors.Is(err, repository.ErrItemNotFound) {
			s.respondWithError(w, http.StatusNotFound, "Article not found", err)
			return
		}
		log.Printf("[ERROR] failed to get article after extraction: %v", err)
		http.Error(w, "Failed to reload article", http.StatusInternalServerError)
		return
	}

	// for HTMX, return the updated article card HTML
	s.renderArticleCard(w, article)
}

// createFeedHandler handles feed creation
func (s *Server) createFeedHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// parse form data
	err := r.ParseForm()
	if err != nil {
		renderError(w, r, fmt.Errorf("invalid form data"), http.StatusBadRequest)
		return
	}

	url := r.FormValue("url")
	if url == "" {
		renderError(w, r, fmt.Errorf("feed URL is required"), http.StatusBadRequest)
		return
	}
	if err := (safehttp.Policy{}).ValidateURL(url); err != nil {
		renderError(w, r, fmt.Errorf("feed URL is not allowed"), http.StatusBadRequest)
		return
	}

	// parse fetch interval
	fetchInterval := 30 * time.Minute // default 30 minutes
	if intervalStr := r.FormValue("fetch_interval"); intervalStr != "" {
		if minutes, err := strconv.Atoi(intervalStr); err == nil {
			fetchInterval = time.Duration(minutes) * time.Minute
		}
	}

	feed := &domain.Feed{
		URL:           url,
		Title:         r.FormValue("title"),
		FetchInterval: fetchInterval,
		Enabled:       true,
	}

	// create feed in database
	if err := s.db.CreateFeed(ctx, feed); err != nil {
		log.Printf("[ERROR] failed to create feed: %v", err)
		renderError(w, r, err, http.StatusInternalServerError)
		return
	}

	// trigger immediate fetch
	go func() {
		if err := s.scheduler.UpdateFeedNow(context.Background(), feed.ID); err != nil {
			log.Printf("[ERROR] failed to fetch new feed: %v", err)
		}
	}()

	// return the feed card HTML for HTMX
	s.renderFeedCard(w, feed)
}

// updateFeedHandler updates feed title and interval
func (s *Server) updateFeedHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		renderError(w, r, fmt.Errorf("invalid feed ID"), http.StatusBadRequest)
		return
	}

	// parse form data
	err = r.ParseForm()
	if err != nil {
		renderError(w, r, fmt.Errorf("invalid form data"), http.StatusBadRequest)
		return
	}

	title := r.FormValue("title")

	// parse fetch interval
	fetchInterval := 30 * time.Minute // default 30 minutes
	if intervalStr := r.FormValue("fetch_interval"); intervalStr != "" {
		if minutes, err := strconv.Atoi(intervalStr); err == nil {
			fetchInterval = time.Duration(minutes) * time.Minute
		}
	}

	// update feed
	if err := s.db.UpdateFeed(ctx, id, title, fetchInterval); err != nil {
		log.Printf("[ERROR] failed to update feed: %v", err)
		renderError(w, r, err, http.StatusInternalServerError)
		return
	}

	// get updated feed
	feeds, err := s.db.GetAllFeeds(ctx)
	if err != nil {
		http.Error(w, "Failed to reload feed", http.StatusInternalServerError)
		return
	}

	// find the updated feed
	for _, feed := range feeds {
		if feed.ID == id {
			s.renderFeedCard(w, &feed)
			return
		}
	}

	http.Error(w, "Feed not found", http.StatusNotFound)
}

// enableFeedHandler enables a feed
func (s *Server) enableFeedHandler(w http.ResponseWriter, r *http.Request) {
	s.updateFeedStatus(w, r, true)
}

// disableFeedHandler disables a feed
func (s *Server) disableFeedHandler(w http.ResponseWriter, r *http.Request) {
	s.updateFeedStatus(w, r, false)
}

// updateFeedStatus updates feed enabled status
func (s *Server) updateFeedStatus(w http.ResponseWriter, r *http.Request, enabled bool) {
	ctx := r.Context()

	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		renderError(w, r, fmt.Errorf("invalid feed ID"), http.StatusBadRequest)
		return
	}

	// update status
	if err := s.db.UpdateFeedStatus(ctx, id, enabled); err != nil {
		log.Printf("[ERROR] failed to update feed status: %v", err)
		renderError(w, r, err, http.StatusInternalServerError)
		return
	}

	// get updated feed
	feeds, err := s.db.GetAllFeeds(ctx)
	if err != nil {
		http.Error(w, "Failed to reload feed", http.StatusInternalServerError)
		return
	}

	// find the updated feed
	for _, feed := range feeds {
		if feed.ID == id {
			s.renderFeedCard(w, &feed)
			return
		}
	}

	http.Error(w, "Feed not found", http.StatusNotFound)
}

// fetchFeedHandler triggers immediate feed fetch
func (s *Server) fetchFeedHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		renderError(w, r, fmt.Errorf("invalid feed ID"), http.StatusBadRequest)
		return
	}

	// trigger fetch with background context to avoid cancellation when HTTP request completes
	if err := s.scheduler.UpdateFeedNow(context.Background(), id); err != nil {
		log.Printf("[ERROR] failed to fetch feed: %v", err)
		renderError(w, r, err, http.StatusInternalServerError)
		return
	}

	// get updated feed to show new fetch time
	feeds, err := s.db.GetAllFeeds(ctx)
	if err != nil {
		log.Printf("[ERROR] failed to get feed after fetch: %v", err)
		w.WriteHeader(http.StatusOK)
		return
	}

	// find the updated feed
	for _, feed := range feeds {
		if feed.ID == id {
			s.renderFeedCard(w, &feed)
			return
		}
	}

	w.WriteHeader(http.StatusOK)
}

// deleteFeedHandler deletes a feed
func (s *Server) deleteFeedHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		renderError(w, r, fmt.Errorf("invalid feed ID"), http.StatusBadRequest)
		return
	}

	// delete feed
	if err := s.db.DeleteFeed(ctx, id); err != nil {
		if errors.Is(err, repository.ErrFeedNotFound) {
			s.respondWithError(w, http.StatusNotFound, "Feed not found", err)
			return
		}
		log.Printf("[ERROR] failed to delete feed: %v", err)
		renderError(w, r, err, http.StatusInternalServerError)
		return
	}

	// return empty response for HTMX to remove the element
	w.WriteHeader(http.StatusOK)
}

// rssBuilderHandler handles HTMX requests for RSS URL building
func (s *Server) rssBuilderHandler(w http.ResponseWriter, r *http.Request) {
	topic := r.URL.Query().Get("topic")
	if err := validateTopicParam(topic); err != nil {
		http.Error(w, "Invalid topic", http.StatusBadRequest)
		return
	}
	scoreValue, err := parseScore(r.URL.Query().Get("score"), defaultMinScore)
	if err != nil {
		http.Error(w, "Invalid score", http.StatusBadRequest)
		return
	}

	rssURL := "/rss"
	if topic != "" {
		rssURL = "/rss/" + url.PathEscape(topic)
	}
	if scoreValue != defaultMinScore {
		rssURL += "?min_score=" + url.QueryEscape(strconv.FormatFloat(scoreValue, 'f', -1, 64))
	}

	// return text for HTMX to insert with textContent
	w.Header().Set("Content-Type", "text/plain")
	_, _ = fmt.Fprint(w, rssURL)
}

// getPreferencesHandler returns current preference summary and metadata
func (s *Server) getPreferencesHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// get preference summary
	summary, err := s.db.GetSetting(ctx, domain.SettingPreferenceSummary)
	if err != nil {
		log.Printf("[WARN] failed to get preference summary: %v", err)
		renderError(w, r, err, http.StatusInternalServerError)
		return
	}

	// get enabled status
	enabledStr, _ := s.db.GetSetting(ctx, domain.SettingPreferenceSummaryEnabled)
	enabled := enabledStr != "false" // default to true if not set

	// get feedback count
	countStr, _ := s.db.GetSetting(ctx, domain.SettingLastSummaryFeedbackCount)
	feedbackCount := int64(0)
	if countStr != "" {
		feedbackCount, _ = strconv.ParseInt(countStr, 10, 64)
	}

	// get last update time
	lastUpdateStr, _ := s.db.GetSetting(ctx, domain.SettingPreferenceSummaryLastUpdate)
	var lastUpdate *time.Time
	if lastUpdateStr != "" {
		if t, err := time.Parse(time.RFC3339, lastUpdateStr); err == nil {
			lastUpdate = &t
		}
	}

	response := map[string]any{
		"summary":        summary,
		"enabled":        enabled,
		"feedback_count": feedbackCount,
		"last_update":    lastUpdate,
	}

	renderJSON(w, r, http.StatusOK, response)
}

// updatePreferencesHandler updates preference summary directly
func (s *Server) updatePreferencesHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req struct {
		Summary string `json:"summary"`
		Enabled *bool  `json:"enabled,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		renderError(w, r, fmt.Errorf("invalid request body"), http.StatusBadRequest)
		return
	}

	// validate summary length
	if len(req.Summary) > 1000 {
		renderError(w, r, fmt.Errorf("preference summary too long (max 1000 characters)"), http.StatusBadRequest)
		return
	}

	// update summary if provided
	if req.Summary != "" {
		if err := s.db.SetSetting(ctx, domain.SettingPreferenceSummary, req.Summary); err != nil {
			log.Printf("[WARN] failed to update preference summary: %v", err)
			renderError(w, r, err, http.StatusInternalServerError)
			return
		}

		// update last update time
		now := time.Now().UTC().Format(time.RFC3339)
		if err := s.db.SetSetting(ctx, domain.SettingPreferenceSummaryLastUpdate, now); err != nil {
			log.Printf("[WARN] failed to update last update time: %v", err)
		}
	}

	// update enabled status if provided
	if req.Enabled != nil {
		enabledStr := "true"
		if !*req.Enabled {
			enabledStr = "false"
		}
		if err := s.db.SetSetting(ctx, domain.SettingPreferenceSummaryEnabled, enabledStr); err != nil {
			log.Printf("[WARN] failed to update preference enabled status: %v", err)
			renderError(w, r, err, http.StatusInternalServerError)
			return
		}
	}

	renderJSON(w, r, http.StatusOK, map[string]string{"status": "ok"})
}

// deletePreferencesHandler clears preference summary and resets feedback count
func (s *Server) deletePreferencesHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// clear preference summary
	if err := s.db.SetSetting(ctx, domain.SettingPreferenceSummary, ""); err != nil {
		log.Printf("[WARN] failed to clear preference summary: %v", err)
		renderError(w, r, err, http.StatusInternalServerError)
		return
	}

	// reset feedback count
	if err := s.db.SetSetting(ctx, domain.SettingLastSummaryFeedbackCount, "0"); err != nil {
		log.Printf("[WARN] failed to reset feedback count: %v", err)
		renderError(w, r, err, http.StatusInternalServerError)
		return
	}

	// clear last update time
	if err := s.db.SetSetting(ctx, domain.SettingPreferenceSummaryLastUpdate, ""); err != nil {
		log.Printf("[WARN] failed to clear last update time: %v", err)
	}

	renderJSON(w, r, http.StatusOK, map[string]string{"status": "ok"})
}

// renderJSON sends JSON response
func renderJSON(w http.ResponseWriter, _ *http.Request, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if data != nil {
		if err := json.NewEncoder(w).Encode(data); err != nil {
			log.Printf("[ERROR] can't encode response to JSON: %v", err)
		}
	}
}

// renderError sends error response as JSON. Internal error details are logged server-side,
// while clients receive a generic message for server errors.
func renderError(w http.ResponseWriter, r *http.Request, err error, code int) {
	if err != nil {
		log.Printf("[ERROR] request failed: %v", err)
	}
	errMsg := "internal server error"
	if code < http.StatusInternalServerError {
		errMsg = "unknown error"
		if err != nil {
			errMsg = err.Error()
		}
	}
	renderJSON(w, r, code, map[string]string{"error": errMsg})
}
