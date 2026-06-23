package config

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// DurationMS is a duration stored as a whole number of milliseconds.
//
// It accepts two JSON forms:
//   - a string with an explicit unit ("10s", "1.5s", "1500ms", "2m", "1h")
//   - a bare number, interpreted as milliseconds for backward compatibility
type DurationMS int64

const (
	millisPerSecond = 1000
	millisPerMinute = 60 * millisPerSecond
	millisPerHour   = 60 * millisPerMinute
	minDurationMS   = 1
)

// durationUnitMillis maps each supported unit to its value in milliseconds.
var durationUnitMillis = map[string]float64{
	"ms": 1,
	"s":  millisPerSecond,
	"m":  millisPerMinute,
	"h":  millisPerHour,
}

// orderedDurationUnits is ordered so "ms" is matched before the shorter "s".
var orderedDurationUnits = []string{"ms", "s", "m", "h"}

// Duration converts the stored milliseconds into a time.Duration.
func (value DurationMS) Duration() time.Duration {
	return time.Duration(value) * time.Millisecond
}

// UnmarshalJSON parses a string duration or a legacy numeric milliseconds value.
func (value *DurationMS) UnmarshalJSON(raw []byte) error {
	if isJSONNull(raw) {
		return nil
	}
	parsed, err := parseDurationMS(raw)
	if err != nil {
		return err
	}
	*value = parsed
	return nil
}

func parseDurationMS(raw []byte) (DurationMS, error) {
	if isJSONString(raw) {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0, durationError(string(raw))
		}
		return parseDurationString(text)
	}
	return parseDurationNumber(raw)
}

func parseDurationNumber(raw []byte) (DurationMS, error) {
	text := strings.TrimSpace(string(raw))
	milliseconds, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, durationError(text)
	}
	return finalizeDurationMS(milliseconds, text)
}

func parseDurationString(input string) (DurationMS, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return 0, durationError(input)
	}
	numberText, unit, matched := matchUnitSuffix(trimmed, orderedDurationUnits)
	if !matched {
		return 0, durationError(input)
	}
	amount, err := strconv.ParseFloat(numberText, 64)
	if err != nil {
		return 0, durationError(input)
	}
	return finalizeDurationMS(amount*durationUnitMillis[unit], input)
}

// finalizeDurationMS validates and floors a millisecond value. Any positive
// value below one millisecond is rounded up to the minimum resolution.
func finalizeDurationMS(milliseconds float64, original string) (DurationMS, error) {
	if math.IsNaN(milliseconds) || milliseconds <= 0 {
		return 0, durationError(original)
	}
	if milliseconds > float64(math.MaxInt64) {
		return 0, durationError(original)
	}
	rounded := int64(math.Floor(milliseconds))
	if rounded < minDurationMS {
		rounded = minDurationMS
	}
	return DurationMS(rounded), nil
}

func durationError(value string) error {
	return fmt.Errorf("invalid duration format: %s", value)
}
