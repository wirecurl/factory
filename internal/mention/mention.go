// Package mention finds what people name in a run's conversation: other
// runs, and issues and pull requests on GitHub. An index of it tells, for
// a run, what it names, and, for a run or an issue, which runs name it.
package mention

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"factory/internal/event"
)

// Ref is something a conversation names: a run, or an issue or pull
// request of a repository. GitHub numbers both in one series, so the two
// are one kind here.
type Ref struct {
	Kind   string `json:"kind"` // "run" or "issue"
	Run    string `json:"run,omitempty"`
	Repo   string `json:"repo,omitempty"` // owner/name
	Number int    `json:"number,omitempty"`
}

// Key names a ref in one string, as the index keeps it and the API takes
// it: "run:<id>" or "issue:owner/name#12".
func (r Ref) Key() string {
	if r.Kind == "run" {
		return "run:" + r.Run
	}
	return "issue:" + r.Repo + "#" + strconv.Itoa(r.Number)
}

// ParseKey reads a key back.
func ParseKey(key string) (Ref, bool) {
	if id, ok := strings.CutPrefix(key, "run:"); ok && runID.MatchString(id) {
		return Ref{Kind: "run", Run: id}, true
	}
	if rest, ok := strings.CutPrefix(key, "issue:"); ok {
		name, num, ok := strings.Cut(rest, "#")
		n, err := strconv.Atoi(num)
		if ok && err == nil && n > 0 && repoName.MatchString(name) {
			return Ref{Kind: "issue", Repo: name, Number: n}, true
		}
	}
	return Ref{}, false
}

var (
	runID    = regexp.MustCompile(`^[0-9a-f][0-9a-f-]{7,63}$`)
	repoName = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
	// What is code is not looked into: fenced blocks and inline code.
	fenced = regexp.MustCompile("(?s)(```|~~~~).*?(```|~~~~|$)")
	inline = regexp.MustCompile("`[^`\n]*`")
	// A run is named by its address: /runs/<id>, on any server.
	runLink = regexp.MustCompile(`(?:^|[\s(\[<"'])(?:https?://[^\s/]+)?/runs/([0-9a-f][0-9a-f-]{7,63})\b`)
	ghLink  = regexp.MustCompile(`https://github\.com/([\w.-]+/[\w.-]+)/(?:issues|pull)/(\d+)\b`)
	fullRef = regexp.MustCompile(`(?:^|[\s(\[,;:])([\w.-]+/[\w.-]+)#(\d+)\b`)
	bareRef = regexp.MustCompile(`(?:^|[\s(\[,;:])#(\d+)\b`)
)

// Find lists, in order and each once, what a person wrote names. repo is
// the repository of the run it was written in, for "#12"; self is that
// run, which does not name itself.
func Find(text, repo, self string) []Ref {
	text = fenced.ReplaceAllString(text, " ")
	text = inline.ReplaceAllString(text, " ")
	type hit struct {
		at  int
		ref Ref
	}
	var hits []hit
	for _, m := range runLink.FindAllStringSubmatchIndex(text, -1) {
		if id := text[m[2]:m[3]]; id != self {
			hits = append(hits, hit{m[2], Ref{Kind: "run", Run: id}})
		}
	}
	// GitHub's addresses are taken out first, so their "owner/name" is not
	// read again as a reference of its own.
	for _, m := range ghLink.FindAllStringSubmatchIndex(text, -1) {
		n, _ := strconv.Atoi(text[m[4]:m[5]])
		hits = append(hits, hit{m[0], Ref{Kind: "issue", Repo: text[m[2]:m[3]], Number: n}})
	}
	text = ghLink.ReplaceAllStringFunc(text, func(s string) string { return strings.Repeat(" ", len(s)) })
	for _, m := range fullRef.FindAllStringSubmatchIndex(text, -1) {
		n, _ := strconv.Atoi(text[m[4]:m[5]])
		hits = append(hits, hit{m[2], Ref{Kind: "issue", Repo: text[m[2]:m[3]], Number: n}})
	}
	if repo != "" {
		for _, m := range bareRef.FindAllStringSubmatchIndex(text, -1) {
			n, _ := strconv.Atoi(text[m[2]:m[3]])
			hits = append(hits, hit{m[2], Ref{Kind: "issue", Repo: repo, Number: n}})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].at < hits[j].at })
	var out []Ref
	seen := map[string]bool{}
	for _, h := range hits {
		if h.ref.Kind == "issue" && h.ref.Number <= 0 {
			continue
		}
		if k := h.ref.Key(); !seen[k] {
			seen[k] = true
			out = append(out, h.ref)
		}
	}
	return out
}

// A Mention is a ref a run's conversation names, and when it first did.
type Mention struct {
	From string    `json:"from"`
	Ref  Ref       `json:"ref"`
	Time time.Time `json:"time"`
}

// Source is what the index reads: the runs there are, with their
// repositories, and where each run's events are.
type Source interface {
	Runs() []RunInfo
	EventsPath(id string) string
}

// RunInfo is what the index needs of a run.
type RunInfo struct {
	ID   string
	Repo string
}

// Index keeps what each run's conversation names. It reads the runs' event
// logs as they grow, from where it stopped, whenever it is asked.
type Index struct {
	src  Source
	mu   sync.Mutex
	read map[string]int64 // bytes of each log read so far
	of   map[string][]Mention
}

func NewIndex(src Source) *Index {
	return &Index{src: src, read: map[string]int64{}, of: map[string][]Mention{}}
}

// refresh reads what the logs gained since the last time.
func (x *Index) refresh() {
	live := map[string]bool{}
	for _, r := range x.src.Runs() {
		live[r.ID] = true
		x.readRun(r)
	}
	// Deleted runs name nothing any more.
	for id := range x.of {
		if !live[id] {
			delete(x.of, id)
			delete(x.read, id)
		}
	}
}

func (x *Index) readRun(r RunInfo) {
	f, err := os.Open(x.src.EventsPath(r.ID))
	if err != nil {
		return
	}
	defer f.Close()
	from := x.read[r.ID]
	if st, err := f.Stat(); err != nil || st.Size() <= from {
		return
	}
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return
	}
	br := bufio.NewReaderSize(f, 64<<10)
	seen := map[string]bool{}
	for _, m := range x.of[r.ID] {
		seen[m.Ref.Key()] = true
	}
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			// A line still being written is read next time, whole.
			break
		}
		from += int64(len(line))
		if !strings.Contains(string(line), `"`+event.UserMessage+`"`) {
			continue
		}
		var e struct {
			Type string    `json:"type"`
			Time time.Time `json:"time"`
			Data struct {
				Text    string `json:"text"`
				Advisor bool   `json:"advisor"`
			} `json:"data"`
		}
		// What the advisor sends is the agent's, not a person's.
		if json.Unmarshal(line, &e) != nil || e.Type != event.UserMessage || e.Data.Advisor {
			continue
		}
		for _, ref := range Find(e.Data.Text, r.Repo, r.ID) {
			if k := ref.Key(); !seen[k] {
				seen[k] = true
				x.of[r.ID] = append(x.of[r.ID], Mention{From: r.ID, Ref: ref, Time: e.Time})
			}
		}
	}
	x.read[r.ID] = from
}

// Of lists what a run's conversation names, in the order it first did.
func (x *Index) Of(run string) []Mention {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.refresh()
	return append([]Mention(nil), x.of[run]...)
}

// To lists the runs whose conversation names the ref with the key, the
// earliest first.
func (x *Index) To(key string) []Mention {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.refresh()
	var out []Mention
	for _, list := range x.of {
		for _, m := range list {
			if m.Ref.Key() == key {
				out = append(out, m)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}
