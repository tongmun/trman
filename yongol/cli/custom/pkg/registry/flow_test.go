package registry

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"testing"
	"trman/pkg/installer"
)

type plant struct {
	releaseKey                       string
	managed, pod, connected, foreign bool
	fail                             string
	calls                            []string
}

func (p *plant) record(op string) error {
	p.calls = append(p.calls, op)
	if p.fail == op {
		return errors.New("synthetic")
	}
	return nil
}
func (p *plant) hooks() adapters {
	return adapters{
		releaseKey: p.releaseKey,
		web:        func(context.Context, event) status { return status{"active", "ready", "", true} },
		confirm:    func(context.Context, string, int64, []string, []string) (int64, error) { return 3, nil },
		managed: func(context.Context, string) (bool, error) {
			if p.foreign {
				return false, installer.ErrUnmanaged
			}
			return p.managed, nil
		},
		deploy: func(_ context.Context, action, _, _, _, _ string, _ []string) error {
			p.managed = true
			return p.record("deploy:" + action)
		},
		pod: func(context.Context, string, string, string, string, ...[]string) (bool, error) { return p.pod, nil },
		register: func(_ context.Context, action, _ string, _ int64, _, _ []string) error {
			return p.record("register:" + action)
		},
		connected: func(context.Context, string, int64) (bool, error) { return p.connected, nil },
	}
}

func demo(t *testing.T) []Item {
	t.Helper()
	data, err := parseCatalog([]byte(testCatalog(testItem("demo", testVersion("1.0.0", testDigest("a"), ""), testVersion("2.0.0", testDigest("b"), "")))))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func approval(items []Item, n int, action string, rev int64) *command {
	v := items[0].Versions[n]
	return &command{"demo", v.Version, action, fingerprint(fingerprint(items), "admin", "demo", v, rev), rev, true}
}

func TestLifecycle(t *testing.T) {
	items := demo(t)
	p := new(plant)
	p.releaseKey, _ = signedDemo(t, items)
	entries := map[string]event{}
	apply := func(cmd *command, want string) {
		t.Helper()
		result, err := process(t.Context(), "admin", items, entries, cmd, p.hooks(), func(e event) error { entries[e.Name] = e; return nil })
		if want == "rejected" {
			if err == nil {
				t.Fatal("accepted")
			}
			return
		}
		if err != nil || result["state"] != want {
			t.Fatalf("%v %v", result, err)
		}
	}
	req := approval(items, 0, "install", 0)
	apply(req, "pending")
	apply(req, "rejected")
	p.pod = true
	if p.hooks().observe(t.Context(), "demo", entries["demo"]).ready {
		t.Fatal("not connected")
	}
	p.connected = true
	apply(reviewUpdate(t, items, entries, p.hooks()), "active")
	apply(approval(items, 1, "stop", 2), "stopped")
	apply(approval(items, 1, "resume", 3), "active")
	apply(approval(items, 1, "retire", 4), "retired")
	apply(approval(items, 1, "resume", 5), "rejected")
	expected := []string{"deploy:install", "register:install", "register:stop", "deploy:stop", "deploy:update", "register:update", "register:stop", "deploy:stop", "deploy:update", "register:install", "register:retire", "deploy:retire"}
	if !slices.Equal(p.calls, expected) {
		t.Fatal(p.calls)
	}
}

// 구독 사안은 각 토문이 접속할 때 등록한다. TRMan은 승인한 주제만 넘긴다.
func TestRegistrationTopics(t *testing.T) {
	for _, topics := range [][]string{{}, {"decision.requested"}} {
		items := demo(t)
		items[0].Versions[0].Subscribe = slices.Clone(topics)
		p := &plant{pod: true, connected: true}
		hooks := p.hooks()
		var calls []string
		hooks.register = func(_ context.Context, action, _ string, _ int64, publish, subscribe []string) error {
			if !slices.Equal(publish, []string{"demo.done"}) || !slices.Equal(subscribe, topics) {
				t.Fatalf("%s: publish=%v subscribe=%v want %v", action, publish, subscribe, topics)
			}
			calls = append(calls, action)
			return nil
		}
		entries := map[string]event{}
		for i, action := range []string{"install", "stop", "resume", "retire"} {
			cmd := approval(items, 0, action, int64(i))
			_, err := process(t.Context(), "admin", items, entries, cmd, hooks, func(e event) error {
				entries[e.Name] = e
				return nil
			})
			if err != nil {
				t.Fatalf("%s: %v", action, err)
			}
		}
		if !slices.Equal(calls, []string{"install", "stop", "install", "retire"}) {
			t.Fatal(calls)
		}
	}
}

func TestRefusal(t *testing.T) {
	for _, mode := range []string{"changed", "actor", "revision", "fingerprint", "unknown", "missing", "unconfirmed", "owner", "invalid", "journal"} {
		t.Run(mode, func(t *testing.T) {
			items := demo(t)
			req := approval(items, 0, "install", 0)
			p := new(plant)
			actor := "admin"
			switch mode {
			case "changed":
				items[0].Versions[0].Publish = []string{"other"}
			case "actor":
				actor = "other"
			case "revision":
				req.Revision++
			case "fingerprint":
				req.Approval = "x"
			case "unknown":
				req.Name = "trman"
			case "missing":
				items[0].Versions[0].Dependencies = []string{"missing"}
				req = approval(items, 0, "install", 0)
			case "unconfirmed":
				req.Confirmed = false
			case "owner":
				p.foreign = true
			case "invalid":
				req.Action = "update"
			}
			_, err := process(t.Context(), actor, items, nil, req, p.hooks(), func(event) error {
				if mode == "journal" {
					return errors.New("offline")
				}
				return nil
			})
			if err == nil || len(p.calls) > 0 {
				t.Fatal("unexpected acceptance", p.calls)
			}
		})
	}
}

func TestOrigin(t *testing.T) {
	const actor = "admin@example.test"
	r := httptest.NewRequest("POST", "https://local.test/api/trman/change", nil)
	r.Header.Set("X-Tongmun-Email", actor)
	if admin(r, actor) != "" {
		t.Fatal("origin missing")
	}
	r.Header.Set("Origin", "https://else.test")
	if admin(r, actor) != "" {
		t.Fatal("origin")
	}
	r.Header.Set("Origin", "https://local.test")
	if admin(r, actor) != actor || admin(r, "other@example.test") != "" {
		t.Fatal("admin")
	}
	r.Header.Add("X-Tongmun-Email", actor)
	if admin(r, actor) != "" {
		t.Fatal("duplicate header")
	}
}

func TestLocalOrigin(t *testing.T) {
	const actor = "admin@example.test"
	const host, local = "localhost:18080", "http://localhost:18080"
	for _, tc := range []struct {
		method, host     string
		origins, markers []string
		want             bool
	}{
		{"POST", host, []string{local}, []string{local}, true},
		{"POST", host, []string{local}, nil, false},
		{"POST", host, nil, []string{local}, false},
		{"POST", host, []string{local, local}, []string{local}, false},
		{"POST", host, []string{local}, []string{local, local}, false},
		{"POST", host, []string{local}, []string{"http://localhost:18081"}, false},
		{"POST", "localhost:18081", []string{local}, []string{local}, false},
		{"POST", host, []string{"https://" + host}, []string{local}, false},
		{"POST", "localhost:80", []string{"http://localhost:80"}, []string{"http://localhost:80"}, false},
		{"POST", "local.test", []string{"http://local.test"}, []string{"http://local.test"}, false},
		{"POST", "local.test", []string{"https://LOCAL.test"}, nil, false},
		{"GET", "local.test", nil, nil, true},
		{"GET", host, nil, []string{local}, true},
		{"GET", host, []string{local}, []string{local}, true},
		{"GET", "local.test", []string{"https://else.test"}, nil, false},
	} {
		r := httptest.NewRequest(tc.method, "/api/trman/change", nil)
		r.Host = tc.host
		r.Header.Set("X-Tongmun-Email", actor)
		r.Header["Origin"] = tc.origins
		r.Header["X-Tongmun-Local-Origin"] = tc.markers
		if got := admin(r, actor) == actor; got != tc.want {
			t.Errorf("%s host=%q origin=%q local=%q got=%v want=%v", tc.method, tc.host, tc.origins, tc.markers, got, tc.want)
		}
	}
}
