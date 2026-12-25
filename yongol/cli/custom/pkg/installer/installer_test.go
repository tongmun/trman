package installer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLifecycle(t *testing.T) {
	ctx := t.Context()
	values := []string{"cpu=1000m", "memory=1024Mi", "storage=1Gi"}
	a := release{"1", "registry.example/demo", "sha256:" + strings.Repeat("a", 64), values}
	b := release{"2", a.Image, "sha256:" + strings.Repeat("b", 64), values}
	path := filepath.Join(t.TempDir(), "catalog.json")
	t.Setenv("TRMAN_CATALOG", path)
	raw, _ := json.Marshal(object{"items": []any{object{"name": "demo", "versions": []release{a, b, {"3", a.Image, a.Digest, values}}}}})
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	var mu sync.Mutex
	state := map[string]object{}
	var writes int
	var previous, conflict bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		parts := strings.Split(r.URL.Path, "/namespaces/demo/")
		if len(parts) != 2 || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("invalid request")
			w.WriteHeader(403)
			return
		}
		kind, instance, _ := strings.Cut(parts[1], "/")
		obj := state[kind]
		if kind == pods {
			if instance == "demo-task" && r.Method == "GET" {
				w.WriteHeader(404)
				return
			}
			if !strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadataList") || r.Method != "GET" {
				t.Error("expected metadata")
			}
			items := []any{}
			if previous {
				items = append(items, object{})
			}
			json.NewEncoder(w).Encode(object{"items": items})
			return
		}
		if r.Method != "POST" && instance != "demo" {
			t.Error("missing resource name")
		}
		switch r.Method {
		case "GET":
			if obj == nil {
				w.WriteHeader(404)
				return
			}
		case "POST":
			if obj != nil || kind == claims {
				t.Error("unexpected creation")
			}
			json.NewDecoder(r.Body).Decode(&obj)
			section(obj, "metadata")["resourceVersion"] = "1"
			section(obj, "metadata")["generation"] = 1
			state[kind] = obj
			writes++
		case "PATCH":
			if kind != deployments || r.Header.Get("Content-Type") != "application/json-patch+json" {
				t.Error("unexpected patch target")
			}
			var ops []object
			if json.NewDecoder(r.Body).Decode(&ops) != nil || len(ops) < 2 || ops[0]["op"] != "test" || ops[0]["path"] != "/metadata/resourceVersion" || ops[0]["value"] != "1" {
				t.Error("missing conflict guard")
				return
			}
			if conflict {
				w.WriteHeader(409)
				return
			}
			for _, op := range ops[1:] {
				switch text(op, "path") {
				case "/spec/replicas", "/spec/template":
					section(obj, "spec")[strings.TrimPrefix(text(op, "path"), "/spec/")] = op["value"]
				default:
					t.Error("unexpected patch")
				}
			}
			obj["status"] = object{"observedGeneration": 1, "replicas": section(obj, "spec")["replicas"]}
			writes++
		default:
			t.Error("unexpected operation")
		}
		json.NewEncoder(w).Encode(obj)
	}))
	defer server.Close()
	c := &client{base: server.URL, http: server.Client(), token: func() ([]byte, error) { return []byte("synthetic"), nil }}
	apply := func(action string, r release, want error) {
		t.Helper()
		err := c.apply(ctx, action, "demo", r.Version, r.Image, r.Digest, r.Resources)
		if !errors.Is(err, want) {
			t.Fatalf("%s: got %v want %v", action, err, want)
		}
	}
	edit := func(f func()) { mu.Lock(); defer mu.Unlock(); f() }
	checkWrites := func(want int) {
		t.Helper()
		edit(func() {
			if writes != want {
				t.Errorf("writes=%d want %d", writes, want)
			}
		})
	}
	apply("install", a, errConfig)
	edit(func() { previous = true })
	apply("install", a, ErrUnmanaged)
	edit(func() { previous = false })
	bad := a
	bad.Digest = b.Digest
	apply("install", bad, errConfig)
	bad = a
	bad.Resources = []string{"cpu=1m", "memory=1Mi"}
	apply("install", bad, errConfig)
	edit(func() {
		m := meta("demo")
		m["resourceVersion"] = "1"
		state[claims] = object{"metadata": m, "spec": object{"resources": object{"requests": object{"storage": "1Gi"}}}, "status": object{"phase": "Bound"}}
		state[accounts] = serviceAccount("demo")
	})
	apply("install", a, ErrUnmanaged)
	checkWrites(0)
	edit(func() { state[accounts] = nil })
	apply("install", a, nil)
	apply("install", a, nil)
	checkWrites(3)
	if ok, e := c.ready(ctx, "demo", a.Version, a.Image, a.Digest); ok || e != nil {
		t.Fatal("early ready")
	}
	edit(func() {
		state[certs]["status"] = object{"notBefore": time.Now().Add(-time.Hour).Format(time.RFC3339), "notAfter": time.Now().Add(time.Hour).Format(time.RFC3339), "conditions": []object{{"type": "Ready", "status": "True", "observedGeneration": 1}}}
		state[deployments]["status"] = object{"observedGeneration": 1, "replicas": 1, "readyReplicas": 1, "availableReplicas": 1, "updatedReplicas": 1}
	})
	if ok, e := c.ready(ctx, "demo", a.Version, a.Image, a.Digest); !ok || e != nil {
		t.Fatal("not ready", e)
	}
	// 사전 검토 중인 새 지문과 승인된 실행판의 관측은 구분한다.
	changed := a
	changed.Digest = b.Digest
	clipped, _ := json.Marshal(object{"items": []any{object{"name": "demo", "versions": []release{changed}}}})
	if err := os.WriteFile(path, clipped, 0600); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.ready(ctx, "demo", a.Version, a.Image, a.Digest, a.Resources); !ok || err != nil {
		t.Fatal("old approval must match live workload", err)
	}
	if ok, _ := c.ready(ctx, "demo", changed.Version, changed.Image, changed.Digest, changed.Resources); ok {
		t.Fatal("candidate is not running")
	}
	if ok, _ := c.ready(ctx, "demo", a.Version, a.Image, a.Digest, []string{"cpu=100m", "memory=256Mi"}); ok {
		t.Fatal("resources drift")
	}
	apply("install", a, errConfig)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if ok, e := c.ready(ctx, "demo", "3", a.Image, a.Digest); ok || e != nil {
		t.Fatal("same digest but wrong version", e)
	}
	edit(func() {
		section(state[certs], "status")["notAfter"] = time.Now().Add(-time.Minute).Format(time.RFC3339)
	})
	if ok, e := c.ready(ctx, "demo", a.Version, a.Image, a.Digest); ok || e != nil {
		t.Fatal("expired certificate accepted", e)
	}
	edit(func() { section(state[certs], "status")["notAfter"] = time.Now().Add(time.Hour).Format(time.RFC3339) })
	apply("update", b, errPending)
	edit(func() { conflict = true })
	apply("stop", b, errConflict)
	edit(func() { conflict = false; previous = true })
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if e := c.apply(short, "stop", "demo", "", "", "", nil); e != errPending {
		t.Fatal("await old pod", e)
	}
	apply("update", b, errPending)
	edit(func() { previous = false })
	apply("stop", b, nil)
	apply("resume", b, errConfig)
	apply("update", b, nil)
	apply("update", b, nil)
	apply("stop", a, nil)
	apply("resume", b, nil)
	apply("retire", a, nil)
	apply("retire", a, nil)
	checkWrites(8)
	edit(func() {
		if state[claims] == nil || state[certs] == nil || state[accounts] == nil {
			t.Fatal("lost data")
		}
		section(state[certs], "spec")["dnsNames"] = []string{"unexpected"}
	})
	apply("resume", b, ErrUnmanaged)
}

func TestTarget(t *testing.T) {
	for _, name := range []string{"trman", "default", "postgres", "kube-system", "msgman", "registry", "cert-manager", "tongmun", "a/b"} {
		if allowedName(name) {
			t.Errorf("accepted %q", name)
		}
	}
}
