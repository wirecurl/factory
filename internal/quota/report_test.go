package quota

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestAReportTakesTheSessionsTimeOnlyWhenTheClocksAgree(t *testing.T) {
	s, c := open(t)
	tok, secret, err := s.NewToken(cred, "u-1", "laptop")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := s.ByToken(secret); !ok || got.ID != tok.ID || got.Credential != cred {
		t.Fatalf("by token = %+v %v", got, ok)
	}
	if _, ok := s.ByToken("fx_" + secret[4:]); ok {
		t.Fatal("a token with another prefix was taken")
	}
	used := 10.0
	cases := []struct {
		name     string
		observed func(now time.Time) string
		at       func(now time.Time) time.Time
		kept     bool // whether observed_at is kept raw
	}{
		{"seconds", func(n time.Time) string { return fmt.Sprint(n.Add(-30 * time.Second).Unix()) },
			func(n time.Time) time.Time { return n.Add(-30 * time.Second) }, false},
		{"milliseconds", func(n time.Time) string { return fmt.Sprint(n.Add(-30 * time.Second).UnixMilli()) },
			func(n time.Time) time.Time { return n.Add(-30 * time.Second) }, false},
		{"RFC 3339", func(n time.Time) string { return `"` + n.Add(-time.Minute).Format(time.RFC3339) + `"` },
			func(n time.Time) time.Time { return n.Add(-time.Minute) }, false},
		{"a little ahead", func(n time.Time) string { return `"` + n.Add(30*time.Second).Format(time.RFC3339) + `"` },
			func(n time.Time) time.Time { return n }, false},
		{"an hour behind", func(n time.Time) string { return `"` + n.Add(-time.Hour).Format(time.RFC3339) + `"` },
			func(n time.Time) time.Time { return n }, true},
		{"a day ahead", func(n time.Time) string { return fmt.Sprint(n.Add(24 * time.Hour).Unix()) },
			func(n time.Time) time.Time { return n }, true},
		{"none", func(time.Time) string { return "" }, func(n time.Time) time.Time { return n }, false},
	}
	for _, k := range cases {
		t.Run(k.name, func(t *testing.T) {
			now := c.add(ReportEvery)
			r := Report{FiveHour: &ReportWindow{UsedPercentage: &used}, ObservedAt: json.RawMessage(k.observed(now))}
			x, err := s.Accept(tok, r)
			if err != nil {
				t.Fatal(err)
			}
			if want := k.at(now); !x.At.Equal(want) || (x.Other["observed_at"] != nil) != k.kept {
				t.Fatalf("sample at %s, other %v; want %s", x.At, x.Other, want)
			}
		})
	}
	c.add(ReportEvery)
	full := 100.0
	x, err := s.Accept(tok, Report{SevenDay: &ReportWindow{UsedPercentage: &full}})
	if err != nil || x.Week == nil || !x.Week.Full || x.Five != nil {
		t.Fatalf("a full week = %+v, %v", x.Week, err)
	}
	if _, err := s.Accept(tok, Report{SevenDay: &ReportWindow{UsedPercentage: &full}}); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("again at once: %v", err)
	}
	if err := s.RevokeToken(cred, tok.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.ByToken(secret); ok {
		t.Fatal("a revoked token was taken")
	}
	if err := s.RevokeToken(cred, tok.ID); !errors.Is(err, ErrNoToken) {
		t.Fatalf("revoking again: %v", err)
	}
}
