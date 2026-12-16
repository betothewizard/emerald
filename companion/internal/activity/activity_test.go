package activity

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMerge(t *testing.T) {
	t0 := time.Now()
	for _, provider := range []string{"codex", "claude", "agy"} {
		t.Run(provider, func(t *testing.T) {
			tracker := New()
			native := Event{Provider: provider, Session: "abc", State: "running", Run: "1"}
			if provider == "codex" {
				native.Turn = "turn-1"
			}
			hook := native
			hook.Run = ""
			independent := hook
			independent.Session = "xyz"
			tracker.Hook(hook, t0)
			tracker.Hook(independent, t0)
			got := tracker.Sample([]Event{native}, t0)
			if got.Running != 2 || got.Providers[provider] != 2 {
				t.Fatal(got)
			}
			native.State = "waiting"
			got = tracker.Sample([]Event{native}, t0)
			if got.Running != 1 || got.Waiting != 1 {
				t.Fatal(got)
			}
			hook.State = "done"
			tracker.Hook(hook, t0)
			if got = tracker.Sample([]Event{native}, t0); got.Done != 0 {
				t.Fatal(got)
			}
			native.State = "done"
			if got = tracker.Sample([]Event{native}, t0); got.Done != 1 || got.Running != 1 {
				t.Fatal(got)
			}
			tracker.Hook(hook, t0)
			independent.State = "done"
			tracker.Hook(independent, t0)
			if got = tracker.Sample(nil, t0.Add(2*time.Second)); got.Done != 1 || got.Running != 0 {
				t.Fatal(got)
			}
			if got = tracker.Sample(nil, t0.Add(3*time.Second)); got.Done != 0 {
				t.Fatal(got)
			}
		})
	}
}
func TestConcurrentAndCancelled(t *testing.T) {
	now := time.Now()
	tr := New()
	tr.Hook(Event{Provider: "codex", Session: "c", Turn: "1", State: "done"}, now)
	tr.Hook(Event{Provider: "codex", Session: "c", Turn: "2", State: "running"}, now)
	tr.Hook(Event{Provider: "codex", Session: "c", Turn: "1", State: "cancel"}, now)
	tr.Hook(Event{Provider: "agy", Session: "a", State: "running"}, now)
	tr.Hook(Event{Provider: "agy", Session: "a", State: "cancel"}, now)
	got := tr.Sample([]Event{{Provider: "claude", Run: "x", State: "failed"}, {Provider: "claude", Run: "y", State: "cancel"}, {Provider: "claude", Run: "z", State: "done"}}, now.Add(2*time.Second))
	if got.Done != 2 || got.Running != 1 || !got.Failed {
		t.Fatal(got)
	}
	if tr.Sample(nil, now.Add(2*time.Hour)).Running != 0 {
		t.Fatal("stale CLI")
	}
}
func TestHookInput(t *testing.T) {
	ch := make(chan Event, 1)
	for _, payload := range []string{
		`{"provider":"claude","state":"running","session":"a","prompt":"private"}`,
		`{"provider":"codex","state":"done","session":"x","run":"fake"}`,
		`{"provider":"agy","state":"done"}`,
		`{"provider":"agy","state":"done","session":"a"}`,
	} {
		w := httptest.NewRecorder()
		handler(ch)(w, httptest.NewRequest("POST", "/hook", strings.NewReader(payload)))
		if (w.Code == 204) != (len(ch) == 1) || (w.Code != 400 && w.Code != 204) {
			t.Fatal(w.Code)
		}
	}
	if len(ch) != 1 || (<-ch).Session != "a" {
		t.Fatal("bad delivery")
	}
}

func TestLateHookAfterNextTurnStarts(t *testing.T) {
	tr := New()
	now := time.Now()
	first := Event{Provider: "codex", Session: "same", Run: "run1", Turn: "turn1", State: "done"}
	next := Event{Provider: "codex", Session: "same", Run: "run2", Turn: "turn2", State: "running"}
	if got := tr.Sample([]Event{first}, now); got.Done != 1 {
		t.Fatal(got)
	}
	first.Run = ""
	tr.Hook(first, now)
	got := tr.Sample([]Event{next}, now.Add(2*time.Second))
	if got.Done != 0 || got.Running != 1 {
		t.Fatalf("late hook replayed: %+v", got)
	}
}

func TestRepeatedTerminalSnapshot(t *testing.T) {
	tr := New()
	now := time.Now()
	runs := []Event{{Provider: "codex", Session: "abc", Run: "run", Turn: "turn", State: "done"}}
	if tr.Sample(runs, now).Done != 1 || tr.Sample(runs, now.Add(time.Second)).Done != 0 {
		t.Fatal("repeated run chimed twice")
	}
}
