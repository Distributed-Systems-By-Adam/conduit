package config

import (
	"bytes"
	"strings"
)

// isJSONNull reports whether a raw JSON token is the literal null.
func isJSONNull(raw []byte) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

// isJSONString reports whether a raw JSON token is a string literal.
func isJSONString(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '"'
}

// matchUnitSuffix splits input into its numeric prefix and a trailing unit.
// orderedUnits must list ambiguous units longest-first (e.g. "ms" before "s")
// so the most specific suffix wins.
func matchUnitSuffix(input string, orderedUnits []string) (numberText string, unit string, matched bool) {
	for _, candidate := range orderedUnits {
		if strings.HasSuffix(input, candidate) {
			return strings.TrimSuffix(input, candidate), candidate, true
		}
	}
	return "", "", false
}
