package main

import (
	"regexp"
	"strconv"
	"strings"
)

// Step is a build step that was recognized in the log.
type Step struct {
	ID    string // BuildKit hash ("5"); empty for other formats
	Stage string // "builder", "stage-1", "" ...
	Cur   int
	Total int
	Desc  string
	Hint  string // "error" | "cached" | ""
}

var (
	// Classic: "Step 1/5 : FROM python:3.10"
	reStepClassic = regexp.MustCompile(`^Step (\d+)/(\d+)\s*:\s*(.+)`)
	// BuildKit plain: "#4 [builder 2/5] RUN pip install ..."
	reStepHash = regexp.MustCompile(`^#(\d+)\s+\[(?:([^\]]*?)\s+)?(\d+)/(\d+)\]\s*(.+)`)
	// BuildKit pretty: " => [2/8] RUN ..." / " => CACHED [..]" / " => ERROR [..]"
	reStepArrow = regexp.MustCompile(`^\s*=>\s+(?:(CACHED|ERROR)\s+)?\[(?:([^\]]*?)\s+)?(\d+)/(\d+)\]\s*(.+)`)
	// Error context block: " > [builder 4/6] RUN npm ci:"
	reErrHeader = regexp.MustCompile(`^\s*>\s+\[.*\].*:\s*$`)
)

func MatchStep(line string) *Step {
	if m := reStepClassic.FindStringSubmatch(line); m != nil {
		c, _ := strconv.Atoi(m[1])
		t, _ := strconv.Atoi(m[2])
		return &Step{Cur: c, Total: t, Desc: m[3]}
	}
	if m := reStepHash.FindStringSubmatch(line); m != nil {
		c, _ := strconv.Atoi(m[3])
		t, _ := strconv.Atoi(m[4])
		return &Step{ID: m[1], Stage: strings.TrimSpace(m[2]), Cur: c, Total: t, Desc: m[5]}
	}
	if m := reStepArrow.FindStringSubmatch(line); m != nil {
		c, _ := strconv.Atoi(m[3])
		t, _ := strconv.Atoi(m[4])
		hint := ""
		switch m[1] {
		case "ERROR":
			hint = "error"
		case "CACHED":
			hint = "cached"
		}
		return &Step{Stage: strings.TrimSpace(m[2]), Cur: c, Total: t, Desc: m[5], Hint: hint}
	}
	return nil
}

// Tracker computes progress across stages. A multi-stage build prints
// [builder 1/4] and then [stage-1 1/3]; the correct total is 4+3, not 3.
type Tracker struct {
	stageTotals map[string]int
	seen        map[string]bool
	ids         map[string]Step
	printed     map[string]bool
	Cur         Step
}

func NewTracker() *Tracker {
	return &Tracker{
		stageTotals: map[string]int{},
		seen:        map[string]bool{},
		ids:         map[string]Step{},
		printed:     map[string]bool{},
	}
}

// Update records a step and returns (completed, total, firstTime).
func (t *Tracker) Update(s *Step) (int, int, bool) {
	t.stageTotals[s.Stage] = s.Total
	key := s.Stage + "|" + strconv.Itoa(s.Cur)
	t.seen[key] = true
	if s.ID != "" {
		t.ids[s.ID] = *s
	}
	t.Cur = *s
	pk := key + "|" + s.ID
	first := !t.printed[pk]
	t.printed[pk] = true
	return len(t.seen), t.Total(), first
}

func (t *Tracker) Total() int {
	n := 0
	for _, v := range t.stageTotals {
		n += v
	}
	return n
}

// Label returns e.g. "[builder 2/5]" for lines that belong to a given hash.
func (t *Tracker) Label(id string) string {
	s := t.Cur
	if id != "" {
		if x, ok := t.ids[id]; ok {
			s = x
		}
	}
	if s.Total == 0 {
		return "[init]"
	}
	if s.Stage != "" {
		return "[" + s.Stage + " " + strconv.Itoa(s.Cur) + "/" + strconv.Itoa(s.Total) + "]"
	}
	return "[" + strconv.Itoa(s.Cur) + "/" + strconv.Itoa(s.Total) + "]"
}

var reAnsi = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)
