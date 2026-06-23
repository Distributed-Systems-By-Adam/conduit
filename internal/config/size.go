package config

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Bytes is a size stored as a whole number of bytes.
//
// It accepts two JSON forms:
//   - a case-insensitive string with an explicit unit ("64kb", "16mb", "1gb", "1024b")
//   - a bare number, interpreted as bytes for backward compatibility
type Bytes int64

const (
	bytesPerKilobyte = 1024
	bytesPerMegabyte = 1024 * bytesPerKilobyte
	bytesPerGigabyte = 1024 * bytesPerMegabyte
	minBytes         = 1
	maxBytes         = bytesPerGigabyte
)

// sizeUnitBytes maps each supported unit to its value in bytes (binary units).
var sizeUnitBytes = map[string]float64{
	"b":  1,
	"kb": bytesPerKilobyte,
	"mb": bytesPerMegabyte,
	"gb": bytesPerGigabyte,
}

// orderedSizeUnits is ordered so two-letter units match before the bare "b".
var orderedSizeUnits = []string{"kb", "mb", "gb", "b"}

// UnmarshalJSON parses a string size or a legacy numeric bytes value.
func (value *Bytes) UnmarshalJSON(raw []byte) error {
	if isJSONNull(raw) {
		return nil
	}
	parsed, err := parseBytes(raw)
	if err != nil {
		return err
	}
	*value = parsed
	return nil
}

func parseBytes(raw []byte) (Bytes, error) {
	if isJSONString(raw) {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0, sizeError(string(raw))
		}
		return parseSizeString(text)
	}
	return parseSizeNumber(raw)
}

func parseSizeNumber(raw []byte) (Bytes, error) {
	text := strings.TrimSpace(string(raw))
	amount, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, sizeError(text)
	}
	return finalizeBytes(amount, text)
}

func parseSizeString(input string) (Bytes, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return 0, sizeError(input)
	}
	numberText, unit, matched := matchUnitSuffix(strings.ToLower(trimmed), orderedSizeUnits)
	if !matched {
		return 0, sizeError(input)
	}
	amount, err := strconv.ParseFloat(numberText, 64)
	if err != nil {
		return 0, sizeError(input)
	}
	return finalizeBytes(amount*sizeUnitBytes[unit], input)
}

// finalizeBytes validates and floors a byte value. Sub-byte and out-of-range
// values are rejected rather than silently clamped.
func finalizeBytes(totalBytes float64, original string) (Bytes, error) {
	if math.IsNaN(totalBytes) || totalBytes <= 0 {
		return 0, sizeError(original)
	}
	if totalBytes > float64(maxBytes) {
		return 0, sizeError(original)
	}
	rounded := int64(math.Floor(totalBytes))
	if rounded < minBytes {
		return 0, sizeError(original)
	}
	return Bytes(rounded), nil
}

func sizeError(value string) error {
	return fmt.Errorf("invalid size format: %s", value)
}
