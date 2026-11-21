// Package meter counts what model requests cost: the tokens of every answer
// that passes the egress, priced per model, and summed per run and per
// credential.
package meter

import "strings"

// Price is what a model's tokens cost, in US dollars per million tokens.
type Price struct {
	Input      float64
	CacheWrite float64 // a write to the 5-minute cache
	CacheHour  float64 // a write to the 1-hour cache
	CacheRead  float64
	Output     float64
	// Fast multiplies every price when the request ran in fast mode; zero
	// where the model has no fast mode.
	Fast float64
	// Above, when set, is the price for prompts of more than Threshold
	// input tokens, cache reads and writes included.
	Above     *Price
	Threshold int64
}

// Model is what is known of a model: its prices and its context window
// in tokens.
type Model struct {
	Price  Price
	Window int64
}

// Models are the Anthropic models by the start of their id, as the pricing
// page listed them on 2026-11-21:
// https://platform.claude.com/docs/en/about-claude/pricing
// The longest matching start wins, so a dated id finds its model.
var Models = map[string]Model{
	"claude-fable-5-2":  {Price{8, 10, 16, 0.20, 40, 2, nil, 0}, 1_000_000},
	"claude-mythos-5-2": {Price{8, 10, 16, 0.20, 40, 2, nil, 0}, 1_000_000},
	"claude-fable-5-1":  {Price{10, 12.5, 20, 0.25, 50, 0, nil, 0}, 1_000_000},
	"claude-mythos-5-1": {Price{10, 12.5, 20, 0.25, 50, 0, nil, 0}, 1_000_000},
	"claude-fable-5":    {Price{10, 12.5, 20, 1, 50, 0, nil, 0}, 1_000_000},
	"claude-mythos-5":   {Price{10, 12.5, 20, 1, 50, 0, nil, 0}, 1_000_000},
	"claude-opus-5-5":   {Price{4, 5, 8, 0.20, 20, 2, nil, 0}, 1_000_000},
	"claude-opus-5":     {Price{5, 6.25, 10, 0.50, 25, 2, nil, 0}, 1_000_000},
	"claude-opus-4-8":   {Price{5, 6.25, 10, 0.50, 25, 2, nil, 0}, 1_000_000},
	"claude-opus-4-7":   {Price{5, 6.25, 10, 0.50, 25, 0, nil, 0}, 1_000_000},
	"claude-opus-4-6":   {Price{5, 6.25, 10, 0.50, 25, 0, nil, 0}, 1_000_000},
	"claude-opus-4-5":   {Price{5, 6.25, 10, 0.50, 25, 0, nil, 0}, 200_000},
	"claude-opus-4":     {Price{15, 18.75, 30, 1.50, 75, 0, nil, 0}, 200_000},
	"claude-sonnet-5-5": {Price{2, 2.5, 4, 0.10, 10, 0, nil, 0}, 1_000_000},
	"claude-sonnet-5":   {Price{2, 2.5, 4, 0.20, 10, 0, nil, 0}, 1_000_000},
	"claude-sonnet-4-6": {Price{3, 3.75, 6, 0.30, 15, 0, nil, 0}, 1_000_000},
	"claude-sonnet-4":   {Price{3, 3.75, 6, 0.30, 15, 0, nil, 0}, 200_000},
	"claude-haiku-5-5": {Price{0.10, 0.125, 0.20, 0.01, 0.50, 0,
		&Price{0.50, 0.625, 1, 0.05, 2.50, 0, nil, 0}, 100_000}, 1_000_000},
	"claude-haiku-4-5": {Price{1, 1.25, 2, 0.10, 5, 0, nil, 0}, 200_000},
}

// Lookup finds a model by its id.
func Lookup(id string) (Model, bool) {
	best := ""
	for start := range Models {
		if strings.HasPrefix(id, start) && len(start) > len(best) {
			best = start
		}
	}
	m, ok := Models[best]
	return m, ok
}

// Tokens are the tokens of one or more answers, by kind.
type Tokens struct {
	Input      int64 `json:"input"`
	CacheWrite int64 `json:"cacheWrite"`          // to the 5-minute cache
	CacheHour  int64 `json:"cacheHour,omitempty"` // to the 1-hour cache
	CacheRead  int64 `json:"cacheRead"`
	Output     int64 `json:"output"`
}

// Prompt is everything the model read: the size of the context the request
// sent.
func (t Tokens) Prompt() int64 { return t.Input + t.CacheWrite + t.CacheHour + t.CacheRead }

// Total is every token, read and written.
func (t Tokens) Total() int64 { return t.Prompt() + t.Output }

func (t *Tokens) add(o Tokens) {
	t.Input += o.Input
	t.CacheWrite += o.CacheWrite
	t.CacheHour += o.CacheHour
	t.CacheRead += o.CacheRead
	t.Output += o.Output
}

// Answer is the use one answer reports.
type Answer struct {
	Model  string
	Tokens Tokens
	Fast   bool   // the request ran in fast mode
	Geo    string // where inference ran, when the request pinned it
}

// Cost is what an answer costs at the list prices, in US dollars. It is
// false for a model without a known price.
func Cost(a Answer) (float64, bool) {
	m, ok := Lookup(a.Model)
	if !ok {
		return 0, false
	}
	p := m.Price
	if p.Above != nil && a.Tokens.Prompt() > p.Threshold {
		p = *p.Above
	}
	t := a.Tokens
	usd := (float64(t.Input)*p.Input + float64(t.CacheWrite)*p.CacheWrite + float64(t.CacheHour)*p.CacheHour +
		float64(t.CacheRead)*p.CacheRead + float64(t.Output)*p.Output) / 1e6
	if a.Fast && p.Fast > 0 {
		usd *= p.Fast
	}
	// Inference kept in the US costs a tenth more on the models that offer
	// it.
	if a.Geo == "us" {
		usd *= 1.1
	}
	return usd, true
}
