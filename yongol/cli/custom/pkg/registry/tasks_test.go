package registry

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/tongmun/tongmun/go/pkg/tongmun"
	"slices"
	"strings"
	"testing"
)

func taskFixture(t *testing.T) (event, mission, []byte) {
	items := demo(t)
	items[0].Versions[0].Publish = []string{"task.requested"}
	e := event{Name: "demo", Generation: 2, Revision: 1, State: "running", Action: "install", Release: items[0].Versions[0]}
	m := mission{"demo", "summarize", e.Release.Version, "registry.example/task", testDigest("c"), "250m", "128Mi"}
	data, _ := json.Marshal(map[string]any{"items": items, "missions": []mission{m}})
	return e, m, data
}
func TestTaskScope(t *testing.T) {
	e, m, data := taskFixture(t)
	target := "trman"
	msg := tongmun.Message{ID: "task-1", Publisher: "demo", Kind: "command", Recipient: &target, Topic: "task.requested", Payload: []byte(`{"mission":"summarize","generation":2}`)}
	q, ok := taskMessage(msg)
	if !ok {
		t.Fatal("command")
	}
	if s, ok := missionFor(e, q, data); !ok || s != m {
		t.Fatal("scope")
	}
	for _, bad := range []string{`{"mission":"summarize","generation":2,"args":[]}`, `{"mission":"summarize","generation":0}`} {
		msg.Payload = []byte(bad)
		if _, ok = taskMessage(msg); ok {
			t.Fatal("invalid command")
		}
	}
	q.Generation = 1
	if _, ok = missionFor(e, q, data); ok {
		t.Fatal("stale")
	}
	q.Generation = 2
	if _, ok = missionFor(e, q, []byte(strings.ReplaceAll(string(data), m.Digest, e.Release.Digest))); ok {
		t.Fatal("server image")
	}
	m.CPU = "500m"
	if s, _ := missionFor(e, q, data); s.hash() == m.hash() {
		t.Fatal("CPU not bound")
	}
}
func TestTaskOrder(t *testing.T) {
	e, m, _ := taskFixture(t)
	for _, tc := range []struct {
		fail     string
		expected []string
	}{
		{"none", []string{"check", "decide", "authorized", "create", "created"}},
		{"policy", []string{"check", "denied"}},
		{"deny", []string{"check", "decide", "denied"}},
		{"stale", []string{"check", "decide", "denied"}},
		{"storage", []string{"check", "decide", "authorized"}},
		{"api", []string{"check", "decide", "authorized", "create", "unknown"}},
	} {
		var calls []string
		a := (&plant{connected: true}).hooks()
		a.confirm = func(context.Context, string, int64, []string, []string) (int64, error) {
			calls = append(calls, "check")
			if tc.fail == "policy" {
				return 0, errors.New("offline")
			}
			return 4, nil
		}
		record := func(state string, v int64) error {
			calls = append(calls, state)
			if tc.fail == "storage" {
				return errors.New("storage")
			}
			return nil
		}
		decide := func(_ context.Context, n, mi, hash, id string, g int64) (int64, error) {
			if n != "demo" || mi != m.Mission || hash != m.hash() || id != "job-1" || g != 2 {
				t.Fatal("scope")
			}
			calls = append(calls, "decide")
			if tc.fail == "stale" {
				return 3, nil
			}
			if tc.fail == "deny" {
				return 0, errors.New("deny")
			}
			return 4, nil
		}
		create := func(_ context.Context, n, i, d, c, mem, h string) error {
			if i != m.Image || d != m.Digest || h != fingerprint("job-1") {
				t.Fatal("image")
			}
			calls = append(calls, "create")
			if tc.fail == "api" {
				return errors.New("api")
			}
			return nil
		}
		_ = executeTask(t.Context(), e, "job-1", m, record, a, decide, create)
		if !slices.Equal(calls, tc.expected) {
			t.Fatal(tc, calls)
		}
	}
}
func TestPreflight(t *testing.T) {
	e, _, _ := taskFixture(t)
	p := new(plant)
	a := p.hooks()
	a.confirm = func(context.Context, string, int64, []string, []string) (int64, error) {
		return 0, errors.New("policy")
	}
	_ = a.execute(t.Context(), event{}, &e, func(event) error { return nil })
	if len(p.calls) != 0 || e.State != "failed" || e.Stage != "policy" {
		t.Fatal("deployed before authorization")
	}
}
