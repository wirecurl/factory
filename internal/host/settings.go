package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Duration is a time span that reads and writes as text such as "15m", "2h",
// "7d" or "never". Never is stored as a negative value.
type Duration time.Duration

const Never Duration = -1

func ParseDuration(s string) (Duration, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "never" {
		return Never, nil
	}
	if strings.HasSuffix(s, "d") {
		days, err := strconv.ParseFloat(strings.TrimSuffix(s, "d"), 64)
		if err != nil || days < 0 {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return Duration(days * 24 * float64(time.Hour)), nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("invalid duration %q, use forms like 0s, 15m, 2h, 7d or never", s)
	}
	return Duration(d), nil
}

func (d Duration) String() string {
	switch {
	case d < 0:
		return "never"
	case d == 0:
		return "0s"
	case d%Duration(24*time.Hour) == 0:
		return strconv.FormatInt(int64(d/Duration(24*time.Hour)), 10) + "d"
	}
	s := time.Duration(d).String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

func (d Duration) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return errors.New("a duration must be text such as \"15m\"")
	}
	v, err := ParseDuration(s)
	if err != nil {
		return err
	}
	*d = v
	return nil
}

// Settings are the host-wide defaults an administrator can change while the
// service runs. A run can override IdleTimeout and Keep for itself.
type Settings struct {
	// IdleTimeout is how long a sandbox stays awake after a turn.
	// "0s" puts it to sleep right away, "never" keeps it until stopped.
	IdleTimeout Duration `json:"idleTimeout"`
	// MaxLifetime is the hard limit for one sandbox, however busy.
	MaxLifetime Duration `json:"maxLifetime"`
	// MaxTurnRuntime is the hard limit for one turn.
	MaxTurnRuntime Duration `json:"maxTurnRuntime"`
	// Keep is how long a run's work state stays after its last turn.
	Keep Duration `json:"keep"`
	// CompactAt: a sandbox about to sleep first has its agent compact the
	// context when it holds at least this many tokens; 0 never. The prompt
	// cache is still warm then, so the compaction is cheap, and the next
	// message after the sleep does not pay for the whole context again.
	CompactAt int `json:"compactAt"`
	// HandOverAt: after a turn that leaves the worker's context with at
	// least this many tokens, the worker writes a handover and the run goes
	// on in a fresh session that starts from it; 0 never. A fresh session
	// with a briefing costs less per step than a full one.
	HandOverAt int `json:"handOverAt"`
	// StandingEvents is how long a standing run keeps its events; older
	// turns are dropped whole.
	StandingEvents Duration `json:"standingEvents"`
}

func DefaultSettings() Settings {
	return Settings{
		IdleTimeout:    Duration(15 * time.Minute),
		MaxLifetime:    Duration(12 * time.Hour),
		MaxTurnRuntime: Duration(2 * time.Hour),
		Keep:           Duration(7 * 24 * time.Hour),
		CompactAt:      200_000,
		HandOverAt:     400_000,
		StandingEvents: Duration(30 * 24 * time.Hour),
	}
}

func (s Settings) Validate() error {
	switch {
	case s.MaxLifetime <= 0:
		return errors.New("maxLifetime must be a positive duration")
	case s.MaxTurnRuntime <= 0:
		return errors.New("maxTurnRuntime must be a positive duration")
	case s.Keep <= 0:
		return errors.New("keep must be a positive duration")
	case s.StandingEvents < Duration(24*time.Hour):
		return errors.New("standingEvents must be a day or more")
	case s.CompactAt < 0 || s.CompactAt > 0 && s.CompactAt < 10_000:
		return errors.New("compactAt must be 0 (never) or at least 10000 tokens")
	case s.HandOverAt < 0 || s.HandOverAt > 0 && s.HandOverAt < 10_000:
		return errors.New("handOverAt must be 0 (never) or at least 10000 tokens")
	}
	return nil
}

func (s Store) settingsPath() string { return filepath.Join(s.Dir, "settings.json") }

// LoadSettings returns the stored settings, or the defaults for anything
// that is not stored.
func (s Store) LoadSettings() Settings {
	set := DefaultSettings()
	if b, err := os.ReadFile(s.settingsPath()); err == nil {
		_ = json.Unmarshal(b, &set)
	}
	if set.Validate() != nil {
		return DefaultSettings()
	}
	return set
}

func (s Store) SaveSettings(set Settings) error {
	if err := set.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(set, "", "  ")
	tmp := s.settingsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.settingsPath())
}
