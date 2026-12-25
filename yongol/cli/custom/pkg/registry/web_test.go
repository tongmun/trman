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
	html, csp, err := renderStatus(rows, initialSetup{})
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
			html, _, err := renderStatus(x.rows, initialSetup{})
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

func initialJSON(version string, names ...string) string {
	rows := []map[string]string{}
	for _, name := range names {
		rows = append(rows, map[string]string{"name": name, "version": version})
	}
	raw, _ := json.Marshal(map[string]any{"items": rows})
	return string(raw)
}

func TestInitialSetupContent(t *testing.T) {
	full := initialJSON("0.0.1", initialNames...)
	reversed := slices.Clone(initialNames)
	slices.Reverse(reversed)
	for _, x := range []struct {
		name, raw string
		items     int
		problem   bool
	}{
		{"complete", full, 7, false},
		{"any order", initialJSON("0.0.1", reversed...), 7, false},
		{"prerelease and build", initialJSON("1.2.3-rc.1+build.05", initialNames...), 7, false},
		{"empty items", `{"items":[]}`, 0, false},
		{"size limit", full + strings.Repeat(" ", initialLimit-len(full)), 7, false},
		{"over size limit", full + strings.Repeat(" ", initialLimit-len(full)+1), 0, true},
		{"empty file", "", 0, true},
		{"non utf8", full + "\xff", 0, true},
		{"invalid version type", strings.Replace(full, `"0.0.1"`, "null", 1), 0, true},
		{"broken json", `{"items":[`, 0, true},
		{"trailing value", full + `{}`, 0, true},
		{"missing items", `{}`, 0, true},
		{"null items", `{"items":null}`, 0, true},
		{"unknown field", strings.Replace(full, `{"items"`, `{"extra":1,"items"`, 1), 0, true},
		{"unknown item field", strings.Replace(full, `{"name"`, `{"extra":1,"name"`, 1), 0, true},
		{"duplicate key", strings.Replace(full, `{"name"`, `{"name":"trman","name"`, 1), 0, true},
		{"partial", initialJSON("0.0.1", initialNames[:6]...), 0, true},
		{"duplicate", initialJSON("0.0.1", append(slices.Clone(initialNames), "trman")...), 0, true},
		{"duplicate replaces missing", initialJSON("0.0.1", append(slices.Clone(initialNames[:6]), initialNames[0])...), 0, true},
		{"not allowed", initialJSON("0.0.1", append(slices.Clone(initialNames), "certman")...), 0, true},
		{"v prefix", initialJSON("v0.0.1", initialNames...), 0, true},
		{"short version", initialJSON("0.1", initialNames...), 0, true},
		{"leading zero", initialJSON("0.01.0", initialNames...), 0, true},
		{"empty version", initialJSON("", initialNames...), 0, true},
		{"one bad version", strings.Replace(full, "0.0.1", "v0.0.1", 1), 0, true},
	} {
		t.Run(x.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TRMAN_CATALOG", dir+"/catalog.json")
			if err := os.WriteFile(dir+"/installed.json", []byte(x.raw), 0600); err != nil {
				t.Fatal(err)
			}
			if got := loadInitial(); len(got.Items) != x.items || got.Problem != x.problem {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestInitialSetupFile(t *testing.T) {
	full := []byte(initialJSON("0.0.1", initialNames...))
	for _, x := range []struct {
		name    string
		prepare func(dir string) error
		items   int
		problem bool
	}{
		{"missing", func(string) error { return nil }, 0, false},
		{"directory", func(dir string) error { return os.Mkdir(dir+"/installed.json", 0700) }, 0, true},
		{"dangling link", func(dir string) error { return os.Symlink("..data/installed.json", dir+"/installed.json") }, 0, true},
		{"config map links", func(dir string) error {
			if err := os.Mkdir(dir+"/..2026_12_26", 0700); err != nil {
				return err
			}
			if err := os.WriteFile(dir+"/..2026_12_26/installed.json", full, 0600); err != nil {
				return err
			}
			if err := os.Symlink("..2026_12_26", dir+"/..data"); err != nil {
				return err
			}
			return os.Symlink("..data/installed.json", dir+"/installed.json")
		}, 7, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TRMAN_CATALOG", dir+"/catalog.json")
			if err := x.prepare(dir); err != nil {
				t.Fatal(err)
			}
			if got := loadInitial(); len(got.Items) != x.items || got.Problem != x.problem {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestInitialSetupPage(t *testing.T) {
	const (
		heading = "초기 설치 구성</h2>"
		live    = "실시간 미확인"
		problem = "초기 설치 구성 파일(installed.json)에 오류가 있어"
		count   = "전체 1 · 확인 필요 0"
	)
	row := status{"active", "ready", "", true}.output(1)
	row["title"], row["version"], row["generation"] = "예제", "0.2.0", int64(1)
	items, ok := parseInitial([]byte(initialJSON("0.0.1", initialNames...)))
	if !ok {
		t.Fatal("valid setup rejected")
	}
	empty, _, err := renderStatus(nil, initialSetup{Items: items})
	if err != nil || strings.Count(empty, live) != 7 || !strings.Contains(empty, "전체 0 · 확인 필요 0") || strings.Contains(empty, "여기에 표시되지 않습니다") {
		t.Fatal("initial roster must stay separate from empty catalog")
	}
	for _, x := range []struct {
		name    string
		initial initialSetup
		heading bool
		live    int
		problem bool
	}{
		{"omitted", initialSetup{}, false, 0, false},
		{"shown", initialSetup{Items: items}, true, 7, false},
		{"problem", initialSetup{Problem: true}, true, 0, true},
	} {
		t.Run(x.name, func(t *testing.T) {
			html, _, err := renderStatus([]any{row}, x.initial)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(html, heading) != x.heading || strings.Count(html, live) != x.live || strings.Contains(html, problem) != x.problem {
				t.Error("unexpected initial setup section")
			}
			if !strings.Contains(html, count) {
				t.Error("initial setup changed the totals")
			}
			if x.heading && strings.Index(html, heading) > strings.Index(html, count) {
				t.Error("initial setup must precede the installed list")
			}
			for _, item := range x.initial.Items {
				if !strings.Contains(html, "<b>"+item.Name+"</b><span>0.0.1</span>") {
					t.Errorf("%s missing", item.Name)
				}
			}
		})
	}
}
