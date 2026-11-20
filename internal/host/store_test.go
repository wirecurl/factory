package host

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"factory/internal/event"
)

func TestCatalogKeepsTheLastLimits(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	for _, data := range []string{`{"status":"allowed"}`, `{"status":"allowed_warning","resetsAt":1795000000}`} {
		e := event.Event{Time: at, Type: event.Limits, Data: json.RawMessage(data)}
		var c Catalog
		if !CatalogFrom(&c, e) {
			t.Fatal("a limits event is about the agent")
		}
		if err := s.UpdateCatalog(func(c *Catalog) { CatalogFrom(c, e) }); err != nil {
			t.Fatal(err)
		}
	}
	c := s.LoadCatalog()
	var got bytes.Buffer
	if err := json.Compact(&got, c.Limits); err != nil {
		t.Fatal(err)
	}
	if got.String() != `{"status":"allowed_warning","resetsAt":1795000000}` || !c.LimitsAt.Equal(at) {
		t.Fatalf("catalog limits = %s at %v", got.String(), c.LimitsAt)
	}
}
