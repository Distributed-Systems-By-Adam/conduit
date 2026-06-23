package config

import "testing"

func TestParseDurationMSValid(t *testing.T) {
	cases := map[string]DurationMS{
		`"10s"`:     10_000,
		`"60s"`:     60_000,
		`"2m"`:      120_000,
		`"1h"`:      3_600_000,
		`"1500ms"`:  1500,
		`"1.5s"`:    1500,
		`"0.1s"`:    100,
		`"0.01s"`:   10,
		`"0.0001s"`: 1, // below 1ms rounds up to the minimum resolution
		`"  60s  "`: 60_000,
		`5000`:      5000,
		`1`:         1,
	}

	for input, want := range cases {
		var parsed DurationMS
		if err := parsed.UnmarshalJSON([]byte(input)); err != nil {
			t.Errorf("UnmarshalJSON(%s) unexpected error = %v", input, err)
			continue
		}
		if parsed != want {
			t.Errorf("UnmarshalJSON(%s) = %d, want %d", input, parsed, want)
		}
	}
}

func TestParseDurationMSInvalid(t *testing.T) {
	inputs := []string{
		`"-1s"`,
		`-500`,
		`0`,
		`"0s"`,
		`"10d"`,
		`"5weeks"`,
		`"10ss"`,
		`"ms10"`,
		`"abc"`,
		`""`,
		`"   "`,
		`"10 s"`,
	}

	for _, input := range inputs {
		var parsed DurationMS
		if err := parsed.UnmarshalJSON([]byte(input)); err == nil {
			t.Errorf("UnmarshalJSON(%s) expected error, got %d", input, parsed)
		}
	}
}

func TestParseDurationMSNoMagnitudeScaling(t *testing.T) {
	var parsed DurationMS
	if err := parsed.UnmarshalJSON([]byte(`"0.1s"`)); err != nil {
		t.Fatalf("UnmarshalJSON unexpected error = %v", err)
	}
	if parsed != 100 {
		t.Fatalf(`"0.1s" = %d, want 100 (must never be reinterpreted as 100s)`, parsed)
	}
}

func TestDurationMSToDuration(t *testing.T) {
	if got := DurationMS(1500).Duration().Milliseconds(); got != 1500 {
		t.Fatalf("Duration().Milliseconds() = %d, want 1500", got)
	}
}
