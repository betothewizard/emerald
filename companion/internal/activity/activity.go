// Package activity merges local CLI hooks and T3 runs. IDs stay in memory.
package activity

import "time"

type Event struct {
	Provider string `json:"provider"`
	Session  string `json:"session"`
	Turn     string `json:"turn"`
	State    string `json:"state"`
	Run      string `json:"run,omitempty"`
}

type Summary struct {
	Providers map[string]int `json:"providers"`
	Running   int            `json:"running"`
	Waiting   int            `json:"waiting"`
	Done      int            `json:"done"`
	Failed    bool           `json:"failed"`
}

type key struct{ provider, session string }

func (e Event) key() key { return key{e.Provider, e.Session} }

type timed struct {
	Event
	at time.Time
}

// A session can start a second turn before the first Stop hook arrives.
type identity struct {
	key
	turn, run string
}

func (e Event) identity() identity { return identity{e.key(), e.Turn, e.Run} }

type Tracker struct {
	cli     map[key]timed
	recent  map[identity]timed
	pending []timed
}

func New() *Tracker { return &Tracker{cli: make(map[key]timed), recent: make(map[identity]timed)} }

func (t *Tracker) Hook(e Event, now time.Time) {
	k := e.key()
	switch e.State {
	case "running", "waiting":
		t.cli[k] = timed{e, now}
	case "done", "cancel":
		if active, ok := t.cli[k]; ok && matches(active.Event, e) {
			delete(t.cli, k)
		}
		if e.State == "done" {
			t.pending = append(t.pending, timed{e, now})
		}
	}
}

// Claude and agy do not always supply a turn ID. Their native session
// identifies one foreground turn at a time. Never merge by provider alone.
func matches(a, b Event) bool {
	return a.Session != "" && a.key() == b.key() && (a.Turn == "" || b.Turn == "" || a.Turn == b.Turn)
}

func (t *Tracker) alreadyReported(e Event) bool {
	for _, old := range t.recent {
		if e.Run != "" && old.Run != "" {
			if old.Run == e.Run && old.State == "done" {
				return true
			}
			continue
		}
		if matches(e, old.Event) && (old.Run != "" || e.Run != "" || e.Turn != "") {
			return true
		}
	}
	return false
}

func (t *Tracker) Sample(runs []Event, now time.Time) Summary {
	s := Summary{Providers: map[string]int{}}
	count := func(e Event) {
		s.Providers[e.Provider]++
		if e.State == "waiting" {
			s.Waiting++
		} else {
			s.Running++
		}
	}
	for k, v := range t.recent {
		if now.Sub(v.at) > 15*time.Second {
			delete(t.recent, k)
		}
	}
	for _, r := range runs {
		k := r.key()
		if c, ok := t.cli[k]; ok && matches(c.Event, r) {
			delete(t.cli, k)
		}
		switch r.State {
		case "running", "waiting":
			count(r)
		case "done":
			if !t.alreadyReported(r) {
				s.Done++
			}
		case "failed":
			s.Failed = true
		}
		if r.Run != "" {
			t.recent[r.identity()] = timed{r, now}
		}
	}
	for k, c := range t.cli {
		if now.Sub(c.at) > time.Hour {
			delete(t.cli, k)
			continue
		}
		count(c.Event)
	}
	// Give the reader one more sample to see an in-flight T3 turn.
	pending := t.pending[:0]
	for _, h := range t.pending {
		if t.alreadyReported(h.Event) {
			continue
		}
		if now.Sub(h.at) < time.Second {
			pending = append(pending, h)
			continue
		}
		s.Done++
		t.recent[h.identity()] = h
	}
	t.pending = pending
	return s
}
