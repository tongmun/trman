package registry

import (
	"context"
	"testing"
)

func TestFailedInstallStopAndReapprove(t *testing.T) {
	items := demo(t)
	entries := map[string]event{}
	p := &plant{fail: "register:install", pod: true, connected: true}
	var rev int64
	issue := func(action, want string) {
		t.Helper()
		out, err := process(t.Context(), "admin", items, entries, approval(items, 0, action, rev), p.hooks(), func(e event) error { entries[e.Name] = e; return nil })
		if err != nil || out["state"] != want {
			t.Fatal(action, err, out)
		}
		rev++
	}
	issue("install", "failed")
	issue("stop", "stopped")
	p.managed = false
	p.fail = ""
	issue("resume", "active")
	p.fail = "deploy:retire"
	issue("retire", "failed")
	gen := entries["demo"].Generation
	issue("retire", "failed")
	p.fail = ""
	issue("retire", "retired")
	if gen != entries["demo"].Generation {
		t.Fatal("changed withdrawal generation")
	}
}

func TestGuardDependent(t *testing.T) {
	items := demo(t)
	entries := map[string]event{"demo": {Name: "demo", Revision: 1, Release: items[0].Versions[0], State: "running"}, "worker": {State: "running", Release: Version{Dependencies: []string{"demo"}}}}
	p := &plant{managed: true, pod: true, connected: true}
	for _, op := range []string{"stop", "update", "retire"} {
		index := 0
		if op == "update" {
			index = 1
		}
		_, err := process(context.Background(), "admin", items, entries, approval(items, index, op, 1), p.hooks(), func(event) error { return nil })
		if err == nil || len(p.calls) != 0 {
			t.Fatal(op)
		}
	}
}

func TestRemovedCatalogEntry(t *testing.T) {
	items := demo(t)
	v := items[0].Versions[0]
	old := event{Name: "demo", Revision: 1, Release: v, State: "running"}
	p := &plant{managed: true, pod: true, connected: true}
	entries := map[string]event{"demo": old}
	items = []Item{}
	cmd := command{"demo", v.Version, "stop", fingerprint(fingerprint(items), "admin", "demo", v, old.Revision), 1, true}
	_, err := process(t.Context(), "admin", items, entries, &cmd, p.hooks(), func(e event) error { entries[e.Name] = e; return nil })
	if err != nil || entries["demo"].State != "stopped" {
		t.Fatal(err)
	}
	cmd.Action, cmd.Revision = "resume", 2
	cmd.Approval = fingerprint(fingerprint(items), "admin", "demo", v, cmd.Revision)
	if _, err = process(t.Context(), "admin", items, entries, &cmd, p.hooks(), func(event) error { return nil }); err == nil {
		t.Fatal("removed version")
	}
}
