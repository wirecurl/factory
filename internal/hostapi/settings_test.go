package hostapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"factory/internal/host"
)

func TestAHostTakesSettingsFromAServerThatKnowsFewerOfThem(t *testing.T) {
	st := host.Store{Dir: t.TempDir()}
	h := &Host{Store: st}
	for _, c := range []struct {
		body string
		want int
	}{
		// Without standingEvents, as a server before standing runs sends them.
		{`{"idleTimeout":"5m","maxLifetime":"6h","maxTurnRuntime":"1h","keep":"3d"}`, http.StatusNoContent},
		{`{"standingEvents":"1h"}`, http.StatusBadRequest},
	} {
		rec := httptest.NewRecorder()
		h.Handler().ServeHTTP(rec, httptest.NewRequest("PUT", "/v1/settings", strings.NewReader(c.body)))
		if rec.Code != c.want {
			t.Fatalf("%s = %d %s, want %d", c.body, rec.Code, rec.Body, c.want)
		}
	}
	set := st.LoadSettings()
	if set.Keep != host.Duration(72*time.Hour) || set.StandingEvents != host.DefaultSettings().StandingEvents {
		t.Fatalf("settings = %+v", set)
	}
}
