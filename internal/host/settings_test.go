package host

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDurationTextRoundTrip(t *testing.T) {
	cases := map[string]Duration{
		"0s":    0,
		"45s":   Duration(45 * time.Second),
		"15m":   Duration(15 * time.Minute),
		"2h":    Duration(2 * time.Hour),
		"1h30m": Duration(90 * time.Minute),
		"7d":    Duration(7 * 24 * time.Hour),
		"never": Never,
	}
	for text, want := range cases {
		got, err := ParseDuration(text)
		if err != nil || got != want {
			t.Errorf("ParseDuration(%q) = %v, %v; want %v", text, got, err, want)
		}
		if got.String() != text {
			t.Errorf("Duration(%v).String() = %q, want %q", time.Duration(want), got.String(), text)
		}
	}
}

func TestParseDurationAcceptsEquivalentForms(t *testing.T) {
	for text, want := range map[string]string{"168h": "7d", " NEVER ": "never", "0.5d": "12h", "900s": "15m"} {
		got, err := ParseDuration(text)
		if err != nil || got.String() != want {
			t.Errorf("ParseDuration(%q) = %q, %v; want %q", text, got, err, want)
		}
	}
}

func TestParseDurationRejectsNonsense(t *testing.T) {
	for _, text := range []string{"", "abc", "-5m", "-1d", "10", "d"} {
		if _, err := ParseDuration(text); err == nil {
			t.Errorf("ParseDuration(%q) succeeded, want an error", text)
		}
	}
}

func TestDurationJSON(t *testing.T) {
	b, err := json.Marshal(struct {
		D Duration `json:"d"`
	}{Duration(90 * time.Minute)})
	if err != nil || string(b) != `{"d":"1h30m"}` {
		t.Fatalf("marshal = %s, %v", b, err)
	}
	var v struct {
		D Duration `json:"d"`
	}
	if err := json.Unmarshal([]byte(`{"d":"never"}`), &v); err != nil || v.D != Never {
		t.Fatalf("unmarshal never = %v, %v", v.D, err)
	}
	if err := json.Unmarshal([]byte(`{"d":900}`), &v); err == nil {
		t.Fatal("a bare number was accepted as a duration")
	}
}

func TestSettingsAreStoredAndValidated(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if got := s.LoadSettings(); got != DefaultSettings() {
		t.Fatalf("settings without a file = %+v, want the defaults", got)
	}

	set := DefaultSettings()
	set.IdleTimeout = 0
	set.Keep = Duration(24 * time.Hour)
	if err := s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if got := s.LoadSettings(); got != set {
		t.Fatalf("loaded %+v, want %+v", got, set)
	}

	for name, bad := range map[string]func(*Settings){
		"zero retention":    func(x *Settings) { x.Keep = 0 },
		"endless lifetime":  func(x *Settings) { x.MaxLifetime = Never },
		"zero turn runtime": func(x *Settings) { x.MaxTurnRuntime = 0 },
	} {
		invalid := DefaultSettings()
		bad(&invalid)
		if err := s.SaveSettings(invalid); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if got := s.LoadSettings(); got != set {
		t.Fatalf("a rejected save changed the stored settings to %+v", got)
	}
}
