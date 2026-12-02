package host

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"factory/internal/event"
)

// A person can ask about lines of the code while the worker goes on: the
// runner answers in a session that only reads, one per thread, and the
// answer stays with the lines. Nothing of it reaches the worker unless the
// person hands it over as a note with their next message.

const (
	maxAsideText    = 8000  // characters of a question
	maxAsideSnippet = 20000 // characters of the lines it is about
	maxAsideEarlier = 24000 // characters of a thread's earlier questions and answers in a preface
)

// Ask puts a question about lines of the run's code to a session that
// only reads, starting the run's sandbox if it sleeps. It returns the
// question with its id and thread; the answer comes as an event.
func (m *Manager) Ask(ctx context.Context, o TurnOptions, q event.Aside) (event.Aside, error) {
	q.Text = strings.TrimSpace(q.Text)
	switch {
	case o.RunID == "":
		return q, errors.New("a question needs a run")
	case q.Text == "":
		return q, errors.New("a question needs text")
	case len(q.Text) > maxAsideText:
		return q, fmt.Errorf("a question has at most %d characters", maxAsideText)
	case q.Path == "" || q.From < 1 || q.To < q.From:
		return q, errors.New("a question needs a file and its lines")
	}
	if len(q.Snippet) > maxAsideSnippet {
		q.Snippet = q.Snippet[:maxAsideSnippet] + "\n…"
	}
	if q.Side != "old" {
		q.Side = "new"
	}
	q.ID = newAsideID()
	events := m.Store.EventsPath(o.RunID)
	earlier := []asideTurn(nil)
	if q.Thread == "" {
		q.Thread = q.ID
	} else {
		first, turns := asideThread(events, q.Thread)
		if first == nil {
			return q, fmt.Errorf("no thread %s in this run", q.Thread)
		}
		// A follow-up is about the thread's lines.
		q.Path, q.From, q.To, q.Side, q.Lang, q.Snippet = first.Path, first.From, first.To, first.Side, first.Lang, first.Snippet
		earlier = turns
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	sb, err := m.acquire(ctx, o)
	if err != nil {
		return q, err
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if sb.idleTimer != nil {
		sb.idleTimer.Stop()
	}
	sb.asides++
	sb.record(event.New(event.AsideAsked, q))
	sb.send(event.Command{Type: "aside", Aside: &q, Text: asideText(q, len(earlier) > 0), Preface: asidePreface(events, earlier), Config: sb.run.Config})
	return q, nil
}

// asideDoneLocked takes an answer, or why there is none. The sandbox may
// sleep once nothing else keeps it awake.
func (sb *sandbox) asideDoneLocked() {
	if sb.asides > 0 {
		sb.asides--
	}
	if sb.asides == 0 && !sb.busy() && !sb.adv.busy && sb.hand.turn == 0 {
		sb.armIdleLocked(false)
	}
}

// asideText is the question as the session reads it.
func asideText(q event.Aside, followUp bool) string {
	if followUp {
		return q.Text
	}
	what := "lines"
	if q.Side == "old" {
		what = "lines the run removed from"
	}
	lines := fmt.Sprintf("%d", q.From)
	if q.To != q.From {
		lines = fmt.Sprintf("%d-%d", q.From, q.To)
	}
	by := q.By
	if by == "" {
		by = "The person"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s asks about %s %s:%s.\n", by, what, q.Path, lines)
	if q.Snippet != "" {
		fence := "```"
		if strings.Contains(q.Snippet, "```") {
			fence = "~~~~"
		}
		fmt.Fprintf(&b, "\n%s%s\n%s\n%s\n", fence, q.Lang, q.Snippet, fence)
	}
	b.WriteString("\n" + q.Text)
	return b.String()
}

// asidePreface is what a session new to a thread reads first: the run's
// task, and the thread so far when its session is gone, as after a sleep.
func asidePreface(events string, earlier []asideTurn) string {
	var b strings.Builder
	if task := firstPrompt(events); task != "" {
		if len(task) > maxTask {
			task = task[:maxTask] + "…"
		}
		b.WriteString("The agent working here was given this task:\n" + task + "\n")
	}
	if len(earlier) > 0 {
		var t strings.Builder
		for _, x := range earlier {
			t.WriteString(x.question + "\n\nYou answered:\n" + x.answer + "\n\n")
		}
		s := strings.TrimSpace(t.String())
		if len(s) > maxAsideEarlier {
			s = "[earlier part cut]\n" + s[len(s)-maxAsideEarlier:]
		}
		b.WriteString("\nEarlier in this thread:\n" + s)
	}
	return strings.TrimSpace(b.String())
}

type asideTurn struct{ question, answer string }

// asideThread reads a thread from a run's log: its first question, and
// each question with its answer, as the session read them.
func asideThread(path, thread string) (*event.Aside, []asideTurn) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	var first *event.Aside
	var turns []asideTurn
	asked := map[string]int{} // question id to its place in turns
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"aside.`)) && bytes.Contains(line, []byte(thread)) {
			var e struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			if json.Unmarshal(line, &e) == nil {
				switch e.Type {
				case event.AsideAsked:
					var q event.Aside
					if json.Unmarshal(e.Data, &q) == nil && q.Thread == thread {
						if first == nil {
							c := q
							first = &c
						}
						asked[q.ID] = len(turns)
						turns = append(turns, asideTurn{question: asideText(q, len(turns) > 0)})
					}
				case event.AsideAnswered:
					var a event.AsideAnswer
					if json.Unmarshal(e.Data, &a) == nil && a.Thread == thread {
						if i, ok := asked[a.ID]; ok {
							turns[i].answer = a.Text
						}
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	// Questions that got no answer are left out.
	kept := turns[:0]
	for _, t := range turns {
		if t.answer != "" {
			kept = append(kept, t)
		}
	}
	return first, kept
}

func newAsideID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "a" + hex.EncodeToString(b)
}
