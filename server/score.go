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
