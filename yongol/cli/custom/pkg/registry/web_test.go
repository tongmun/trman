package registry

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestWebContractApproval(t *testing.T) {
	items := demo(t)
	stale := approval(items, 0, "install", 0)
	items[0].Versions[0].Web.Policy = testDigest("e")
	p := &plant{}
	if _, err := process(t.Context(), "admin", items, nil, stale, p.hooks(), func(event) error { return nil }); err == nil || len(p.calls) != 0 {
		t.Fatal("changed policy accepted")
	}
	for _, w := range []webContract{{}, {0, testDigest("a"), testDigest("c")}, {65536, testDigest("a"), testDigest("c")}, {8080, testDigest("a"), ""}, {8080, "bad", testDigest("a")}} {
		items[0].Versions[0].Web = w
		if validVersion(items[0].Versions[0]) {
			t.Fatal("invalid web contract accepted")
		}
	}
}
func TestWebPrerequisitesAndRecovery(t *testing.T) {
	items := demo(t)
	raw, _ := json.Marshal(map[string]any{"items": items})
	file := t.TempDir() + "/catalog.json"
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TRMAN_CATALOG", file)
	e := event{Name: "demo", Action: "install", Revision: 1, Generation: 2, State: "running", Release: items[0].Versions[0], Actor: "admin", Approval: "accepted"}
	p := &plant{managed: true, pod: true, connected: true}
	calls := 0
	probe := func(ctx context.Context, name string, port int) (bool, error) {
		calls++
		return name == "demo" && port == 8080, nil
	}
	run := func(ok bool) string { return webStage(t.Context(), e, ok, p.hooks(), probe) }
	if run(false) == "ready" {
		t.Fatal("no renewal")
	}
	p.connected = false
	if run(true) == "ready" {
		t.Fatal("no connection")
	}
	p.connected = true
	items[0].Versions[0].Digest = testDigest("c")
	if !approvedWebRelease(items, e) {
		t.Fatal("digest-only reissue must preserve current web contract")
	}
	items[0].Versions[0].Web.Policy = testDigest("b")
	if approvedWebRelease(items, e) {
		t.Fatal("new policy not approved")
	}
	e.Release.Web.Port = 80
	if run(true) == "ready" || calls != 0 {
		t.Fatal("catalog drift")
	}
	e.Release.Web.Port = 8080
	if run(true) != "ready" || calls != 1 {
		t.Fatal("recovery")
	}
	peers := []string{"gateman", "roleman", "tongmun", "frontman"}
	for i := range peers {
		seen := append([]string{}, peers[:i]...)
		seen = append(seen, peers[i+1:]...)
		if webVerdict(seen).ready {
			t.Fatalf("missing %s", peers[i])
		}
	}
	if !webVerdict(peers).ready {
		t.Fatal("all confirmed")
	}
}
func TestWebPendingUpgrade(t *testing.T) {
	items := demo(t)
	key, _ := signedDemo(t, items)
	entries := map[string]event{"demo": {Name: "demo", Action: "install", Revision: 1, Generation: 2, State: "running", Approval: "accepted", Release: items[0].Versions[0]}}
	p := &plant{managed: true, pod: true, connected: true}
	a := p.hooks()
	a.releaseKey = key
	a.web = func(context.Context, event) status { return webPending("web_gate") }
	out, err := process(t.Context(), "admin", items, entries, reviewUpdate(t, items, entries, a), a, func(e event) error { entries["demo"] = e; return nil })
	if err != nil || out["state"] != "pending" || entries["demo"].Generation != 4 {
		t.Fatal(out, err)
	}
}
func TestRegistryPage(t *testing.T) {
	rows := []any{}
	for _, s := range []status{{"active", "ready", "", true}, webPending("web_gate"), {"absent", "", "", false}} {
		row := s.output(2)
		row["title"] = "<x>"
		row["version"] = "0.2.0"
		row["generation"] = int64(4)
		rows = append(rows, row)
	}
	html, csp, err := renderStatus(rows)
	if err != nil || strings.Contains(html, "<x>") || strings.Contains(html, "{{TONGMUN") || !strings.Contains(html, "전체 2 · 확인 필요 1") || !strings.Contains(csp, "sha256-") || strings.Index(html, "게이트맨") > strings.Index(html, "사용 가능") {
		t.Fatal("status rendering", err)
	}
}
func TestRegistryPageEmpty(t *testing.T) {
	const (
		none      = "TRMan 설치 내역과 설치 후보가 없습니다."
		candidate = "카탈로그에 후보 2개가 있으나 TRMan 설치 내역은 없습니다."
		separate  = "초기 설치하거나 직접 배치한 토문은 카탈로그와 TRMan 기록에 없으면 여기에 표시되지 않습니다."
	)
	row := func(s status) any {
		m := s.output(0)
		m["title"], m["version"], m["generation"] = "예제", "", int64(0)
		return m
	}
	absent := status{state: "absent"}
	for _, x := range []struct {
		name string
		rows []any
		want []string
	}{
		{"no rows", nil, []string{none, separate}},
		{"absent only", []any{row(absent), row(absent)}, []string{candidate, separate}},
		{"installed and absent", []any{row(status{"active", "ready", "", true}), row(absent), row(absent)}, nil},
		{"unmanaged", []any{row(status{"unmanaged", "ownership", "관리 외부", false})}, nil},
	} {
		t.Run(x.name, func(t *testing.T) {
			html, _, err := renderStatus(x.rows)
			if err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{none, candidate, separate} {
				if want := slices.Contains(x.want, text); strings.Contains(html, text) != want {
					t.Errorf("%q: want shown=%v", text, want)
				}
			}
			if strings.Contains(html, "<details") != (x.want == nil) {
				t.Error("unexpected installed rows")
			}
		})
	}
}
