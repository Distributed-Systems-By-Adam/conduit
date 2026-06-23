package config

import "testing"

func TestParseBytesValid(t *testing.T) {
	cases := map[string]Bytes{
		`"64kb"`:  65536,
		`"16mb"`:  16777216,
		`"1gb"`:   1073741824,
		`"1024b"`: 1024,
		`"16MB"`:  16777216,
		`"16mb "`: 16777216,
		`"0.5mb"`: 524288,
		`"1.5kb"`: 1536,
		`"0.1mb"`: 104857, // 0.1 * 1mb = 104857.6, floored
		`5000`:    5000,
		`1`:       1,
	}

	for input, want := range cases {
		var parsed Bytes
		if err := parsed.UnmarshalJSON([]byte(input)); err != nil {
			t.Errorf("UnmarshalJSON(%s) unexpected error = %v", input, err)
			continue
		}
		if parsed != want {
			t.Errorf("UnmarshalJSON(%s) = %d, want %d", input, parsed, want)
		}
	}
}

func TestParseBytesInvalid(t *testing.T) {
	inputs := []string{
		`-1`,
		`"-1kb"`,
		`0`,
		`"0b"`,
		`"10tb"`,
		`"5mbps"`,
		`"16 mb"`,
		`"mb16"`,
		`"16mbytes"`,
		`""`,
		`"   "`,
		`"0.4b"`, // floors to 0, below the 1-byte minimum
		`"2gb"`,  // exceeds the 1gb hard cap
	}

	for _, input := range inputs {
		var parsed Bytes
		if err := parsed.UnmarshalJSON([]byte(input)); err == nil {
			t.Errorf("UnmarshalJSON(%s) expected error, got %d", input, parsed)
		}
	}
}

func TestParseBytesHardCapBoundary(t *testing.T) {
	var parsed Bytes
	if err := parsed.UnmarshalJSON([]byte(`"1gb"`)); err != nil {
		t.Fatalf("UnmarshalJSON unexpected error = %v", err)
	}
	if parsed != 1073741824 {
		t.Fatalf(`"1gb" = %d, want 1073741824`, parsed)
	}
}
