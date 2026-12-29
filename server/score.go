package server

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// parseScore validates an optional score filter. Empty input returns def.
func parseScore(raw string, def float64) (float64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, nil
	}
	score, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 10 {
		return 0, fmt.Errorf("score must be a finite number between 0 and 10")
	}
	return score, nil
}

// validateTopicParam keeps topic filters safe across the RSS handler and builder.
// It allows legacy topics with punctuation but rejects control/HTML characters and overlong input.
func validateTopicParam(topic string) error {
	if len(topic) > 100 {
		return fmt.Errorf("topic must be at most 100 characters")
	}
	if strings.ContainsAny(topic, "\r\n\x00<>\"'") {
		return fmt.Errorf("topic contains invalid characters")
	}
	return nil
}
