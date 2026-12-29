package server

import (
	"context"
	"log"
	"net/http"

	"github.com/umputun/newscope/pkg/domain"
)

// hideReadEnabled returns the effective runtime value for hiding read articles.
func (s *Server) hideReadEnabled() bool {
	s.visibilityMu.RLock()
	defer s.visibilityMu.RUnlock()
	return s.hideRead
}

// hideVotedEnabled returns the effective runtime value for hiding voted articles.
func (s *Server) hideVotedEnabled() bool {
	s.visibilityMu.RLock()
	defer s.visibilityMu.RUnlock()
	return s.hideVoted
}

func (s *Server) setHideReadEnabled(enabled bool) {
	s.visibilityMu.Lock()
	s.hideRead = enabled
	s.visibilityMu.Unlock()
}

func (s *Server) setHideVotedEnabled(enabled bool) {
	s.visibilityMu.Lock()
	s.hideVoted = enabled
	s.visibilityMu.Unlock()
}

// LoadVisibilitySettings loads persisted runtime visibility overrides. Missing
// DB settings leave the config.yml defaults in place.
func (s *Server) LoadVisibilitySettings(ctx context.Context) {
	cfg := s.config.GetFullConfig()
	hideRead, hideVoted := false, false
	if cfg != nil {
		hideRead = cfg.Server.HideRead
		hideVoted = cfg.Server.HideVoted
	}

	if value, err := s.db.GetSetting(ctx, domain.SettingHideRead); err != nil {
		log.Printf("[WARN] failed to load %s setting: %v", domain.SettingHideRead, err)
	} else if value != "" {
		hideRead = value == "true"
	}
	if value, err := s.db.GetSetting(ctx, domain.SettingHideVoted); err != nil {
		log.Printf("[WARN] failed to load %s setting: %v", domain.SettingHideVoted, err)
	} else if value != "" {
		hideVoted = value == "true"
	}

	s.visibilityMu.Lock()
	s.hideRead = hideRead
	s.hideVoted = hideVoted
	s.visibilityMu.Unlock()
}

// hideReadToggleHandler toggles the hide-read runtime setting and returns the
// updated settings section for HTMX outerHTML replacement.
func (s *Server) hideReadToggleHandler(w http.ResponseWriter, r *http.Request) {
	s.toggleVisibilitySetting(w, r, true)
}

// hideVotedToggleHandler toggles the hide-voted runtime setting.
func (s *Server) hideVotedToggleHandler(w http.ResponseWriter, r *http.Request) {
	s.toggleVisibilitySetting(w, r, false)
}

func (s *Server) toggleVisibilitySetting(w http.ResponseWriter, r *http.Request, hideRead bool) {
	ctx := r.Context()
	key := domain.SettingHideVoted
	newValue := !s.hideVotedEnabled()
	if hideRead {
		key = domain.SettingHideRead
		newValue = !s.hideReadEnabled()
	}

	value := "false"
	if newValue {
		value = "true"
	}
	if err := s.db.SetSetting(ctx, key, value); err != nil {
		log.Printf("[WARN] failed to update %s setting: %v", key, err)
		s.respondWithError(w, http.StatusInternalServerError, "Failed to update visibility setting", err)
		return
	}

	if hideRead {
		s.setHideReadEnabled(newValue)
	} else {
		s.setHideVotedEnabled(newValue)
	}

	data := struct {
		HideRead  bool
		HideVoted bool
	}{
		HideRead:  s.hideReadEnabled(),
		HideVoted: s.hideVotedEnabled(),
	}
	if err := s.templates.ExecuteTemplate(w, "visibility-settings", data); err != nil {
		s.respondWithError(w, http.StatusInternalServerError, "Failed to render visibility settings", err)
	}
}
