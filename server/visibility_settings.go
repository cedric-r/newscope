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

// hideVisitedEnabled returns the effective runtime value for hiding visited articles.
func (s *Server) hideVisitedEnabled() bool {
	s.visibilityMu.RLock()
	defer s.visibilityMu.RUnlock()
	return s.hideVisited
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

func (s *Server) setHideVisitedEnabled(enabled bool) {
	s.visibilityMu.Lock()
	s.hideVisited = enabled
	s.visibilityMu.Unlock()
}

// LoadVisibilitySettings loads persisted runtime visibility overrides. Missing
// DB settings leave the config.yml defaults in place.
func (s *Server) LoadVisibilitySettings(ctx context.Context) {
	cfg := s.config.GetFullConfig()
	hideRead, hideVoted, hideVisited := false, false, false
	if cfg != nil {
		hideRead = cfg.Server.HideRead
		hideVoted = cfg.Server.HideVoted
		hideVisited = cfg.Server.HideVisited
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
	if value, err := s.db.GetSetting(ctx, domain.SettingHideVisited); err != nil {
		log.Printf("[WARN] failed to load %s setting: %v", domain.SettingHideVisited, err)
	} else if value != "" {
		hideVisited = value == "true"
	}

	s.visibilityMu.Lock()
	s.hideRead = hideRead
	s.hideVoted = hideVoted
	s.hideVisited = hideVisited
	s.visibilityMu.Unlock()
}

// hideReadToggleHandler toggles the hide-read runtime setting and returns the
// updated settings section for HTMX outerHTML replacement.
func (s *Server) hideReadToggleHandler(w http.ResponseWriter, r *http.Request) {
	s.toggleVisibilitySetting(w, r, domain.SettingHideRead)
}

// hideVotedToggleHandler toggles the hide-voted runtime setting.
func (s *Server) hideVotedToggleHandler(w http.ResponseWriter, r *http.Request) {
	s.toggleVisibilitySetting(w, r, domain.SettingHideVoted)
}

// hideVisitedToggleHandler toggles the hide-visited runtime setting.
func (s *Server) hideVisitedToggleHandler(w http.ResponseWriter, r *http.Request) {
	s.toggleVisibilitySetting(w, r, domain.SettingHideVisited)
}

func (s *Server) toggleVisibilitySetting(w http.ResponseWriter, r *http.Request, key string) {
	ctx := r.Context()
	var current bool
	switch key {
	case domain.SettingHideRead:
		current = s.hideReadEnabled()
	case domain.SettingHideVoted:
		current = s.hideVotedEnabled()
	case domain.SettingHideVisited:
		current = s.hideVisitedEnabled()
	default:
		s.respondWithError(w, http.StatusBadRequest, "Unknown visibility setting", nil)
		return
	}
	newValue := !current
	value := "false"
	if newValue {
		value = "true"
	}
	if err := s.db.SetSetting(ctx, key, value); err != nil {
		log.Printf("[WARN] failed to update %s setting: %v", key, err)
		s.respondWithError(w, http.StatusInternalServerError, "Failed to update visibility setting", err)
		return
	}

	switch key {
	case domain.SettingHideRead:
		s.setHideReadEnabled(newValue)
	case domain.SettingHideVoted:
		s.setHideVotedEnabled(newValue)
	case domain.SettingHideVisited:
		s.setHideVisitedEnabled(newValue)
	}

	data := struct {
		HideRead    bool
		HideVoted   bool
		HideVisited bool
	}{
		HideRead:    s.hideReadEnabled(),
		HideVoted:   s.hideVotedEnabled(),
		HideVisited: s.hideVisitedEnabled(),
	}
	if err := s.templates.ExecuteTemplate(w, "visibility-settings", data); err != nil {
		s.respondWithError(w, http.StatusInternalServerError, "Failed to render visibility settings", err)
	}
}
