package registry

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func signedDemo(t *testing.T, items []Item) (string, func(string)) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	v := &items[0].Versions[1]
	v.Image = "ghcr.io/tongmun/demo"
	root := t.TempDir()
	t.Setenv("TRMAN_CATALOG", filepath.Join(root, "catalog.json"))
	folder := filepath.Join(root, "releases", "demo", v.Version)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	put := func(raw string) {
		t.Helper()
		file := filepath.Join(folder, "release.json")
		if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file+".sig", ed25519.Sign(priv, []byte(raw)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(signedText(*v, "{}"))
	return base64.StdEncoding.EncodeToString(pub), put
}

func signedText(v Version, requires string) string {
	return `{"schema":1,"name":"demo","version":"` + v.Version + `","images":["` + v.Image + "@" + v.Digest + `"],"requires":` + requires + `,"metadata":{"optional":true}}`
}

func updateMark(t *testing.T, items []Item, entries map[string]event, a adapters) string {
	t.Helper()
	out, err := process(t.Context(), "admin", items, entries, nil, a, func(event) error { t.Fatal("GET wrote an approval"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	first := out["items"].([]any)[0].(map[string]any)
	for _, v := range first["versions"].([]reviewedVersion) {
		if v.Version.Version == items[0].Versions[1].Version {
			return v.Approval
		}
	}
	return ""
}
func reviewUpdate(t *testing.T, items []Item, entries map[string]event, a adapters) *command {
	t.Helper()
	mark := updateMark(t, items, entries, a)
	if mark == "" {
		t.Fatal("expected update candidate")
	}
	return &command{Name: "demo", Action: "update", Version: items[0].Versions[1].Version, Approval: mark, Revision: entries["demo"].Revision, Confirmed: true}
}

func TestOfficialApprovalRecheck(t *testing.T) {
	for _, mode := range []string{"unsigned", "tampered", "republished", "wrong-key", "lost-runtime", "wrong-id", "wrong-digest", "parts", "oversize", "wrong-schema", "unobserved", "outside", "down", "same", "unconfirmed", "changed permissions"} {
		t.Run(mode, func(t *testing.T) {
			items := demo(t)
			key, put := signedDemo(t, items)
			v := items[0].Versions[1]
			current := event{Name: "demo", Action: "install", Generation: 2, Revision: 1, Release: items[0].Versions[0], State: "running", Approval: "previous"}
			entries := map[string]event{"demo": current}
			p := &plant{managed: true, pod: true, connected: true, releaseKey: key}
			cmd := reviewUpdate(t, items, entries, p.hooks())
			raw := signedText(v, "{}")
			file := filepath.Join(filepath.Dir(os.Getenv("TRMAN_CATALOG")), "releases", "demo", v.Version, "release.json")
			var err error
			switch mode {
			case "unsigned":
				err = os.WriteFile(file+".sig", []byte("not a signature"), 0600)
			case "tampered":
				err = os.WriteFile(file, []byte(raw+" "), 0600)
			case "republished":
				put(raw + " ")
			case "wrong-key":
				p.releaseKey = officialKey
			case "lost-runtime":
				p.pod = false
			case "wrong-id":
				put(strings.Replace(raw, `"demo"`, `"other"`, 1))
			case "wrong-digest":
				put(strings.Replace(raw, v.Digest, testDigest("a"), 1))
			case "parts":
				put(strings.Replace(raw, `"metadata"`, `"parts":{"demo":{"version":"0.0.1","images":[]}},"metadata"`, 1))
			case "wrong-schema":
				put(strings.Replace(raw, `"schema":1`, `"schema":2`, 1))
			case "oversize":
				put(raw + strings.Repeat(" ", 65536))
			case "unobserved":
				put(signedText(v, `{"tongmun":"=0.1.0"}`))
			case "outside":
				put(signedText(v, `{"demo":">=0.1.0 <1.0.0"}`))
			case "down":
				current.Release.Version = "3.0.0"
				entries["demo"] = current
			case "same":
				current.Release.Version = "v2.0.0"
				entries["demo"] = current
			case "unconfirmed":
				cmd.Confirmed = false
			case "changed permissions":
				items[0].Versions[1].Permissions = []string{"extra"}
			}
			if err != nil {
				t.Fatal(err)
			}
			mark := updateMark(t, items, entries, p.hooks())
			if mode != "unconfirmed" && mode != "republished" && mode != "changed permissions" && mark != "" {
				t.Fatal("invalid release listed")
			}
			_, err = process(t.Context(), "admin", items, entries, cmd, p.hooks(), func(event) error { t.Fatal("unexpected write"); return nil })
			if err == nil || len(p.calls) > 0 {
				t.Fatal("stale authorization accepted", p.calls)
			}
		})
	}
}

func TestRequiresObservedRelease(t *testing.T) {
	items := demo(t)
	key, put := signedDemo(t, items)
	v := items[0].Versions[1]
	current := event{Name: "demo", Generation: 2, Revision: 1, Release: items[0].Versions[0], State: "running", Approval: "previous"}
	entries := map[string]event{"demo": current}
	dep := current
	dep.Name = "dependency"
	dep.Release.Version = "0.1.10"
	items = append(items, Item{Name: dep.Name, Title: "dep", Description: "dep", Versions: []Version{dep.Release}})
	a := (&plant{managed: true, pod: true, connected: true, releaseKey: key}).hooks()
	put(signedText(v, `{"dependency":">=0.1.9 <0.2.0"}`))
	if updateMark(t, items, entries, a) != "" {
		t.Fatal("catalog alone is not runtime")
	}
	entries[dep.Name] = dep
	if updateMark(t, items, entries, a) == "" {
		t.Fatal("valid range")
	}
	put(signedText(v, `{"dependency":"=0.1.10"}`))
	if updateMark(t, items, entries, a) == "" {
		t.Fatal("exact version")
	}
	for _, requires := range []string{`{"dependency":"=0.1.10","dependency":"=0.1.10"}`, `null`, `{"dependency":">=0.1.0 <0.1.10"}`, `{"dependency":">=0.01.10 <0.2.0"}`, `{"dependency":"*"}`, `{"dependency":"=0.1.10-rc.1"}`} {
		put(signedText(v, requires))
		if updateMark(t, items, entries, a) != "" {
			t.Fatal(requires)
		}
	}
	put(signedText(v, `{"dependency":"=0.1.10"}`))
	dep.State = "stopped"
	entries[dep.Name] = dep
	if updateMark(t, items, entries, a) != "" {
		t.Fatal("stopped dependency")
	}
}

func TestSameVersionReissue(t *testing.T) {
	for _, mode := range []string{"valid", "missing observed", "bad digest", "same digest", "stale revision", "prior approval", "reissued again", "reused for stop", "prior stop", "wrong signature", "unobserved dependency", "approval missing", "generation unknown"} {
		t.Run(mode, func(t *testing.T) {
			items := demo(t)
			items[0].Versions[1].Version = "0.0.1"
			key, put := signedDemo(t, items)
			v := items[0].Versions[1]
			items[0].Versions = []Version{v}
			old := v
			old.Digest = testDigest("a")
			e := event{Name: "demo", Revision: 3, Generation: 6, Action: "install", Actor: "admin", Approval: "approved", Release: old, State: "running"}
			p := &plant{managed: true, pod: true, connected: true, releaseKey: key}
			switch mode {
			case "bad digest":
				e.Release.Digest = ""
			case "same digest":
				e.Release.Digest = v.Digest
			case "missing observed":
				p.pod = false
			case "generation unknown":
				e.Generation = 0
			case "wrong signature":
				p.releaseKey = officialKey
			case "approval missing":
				e.Approval = ""
			case "unobserved dependency":
				put(signedText(v, `{"tongmun":"=0.0.1"}`))
			}
			entries := map[string]event{"demo": e}
			result, err := process(t.Context(), "admin", items, entries, nil, p.hooks(), func(event) error { t.Fatal("GET changed"); return nil })
			if err != nil || len(p.calls) > 0 {
				t.Fatal(err, p.calls)
			}
			row := result["items"].([]any)[0].(map[string]any)
			versions := row["versions"].([]reviewedVersion)
			if len(versions) != 1 || versions[0].Version.Digest != e.Release.Digest {
				t.Fatal("lost current version")
			}
			offer, has := row["reissue"].(reviewedVersion)
			switch mode {
			case "bad digest", "same digest", "missing observed", "generation unknown", "wrong signature", "approval missing", "unobserved dependency":
				if has {
					t.Fatal("ineligible release listed")
				}
				return
			}
			if !has || offer.Version.Digest != v.Digest || offer.Approval == "" || offer.Approval == versions[0].Approval {
				t.Fatal("invalid offer")
			}
			cmd := &command{Name: "demo", Version: "0.0.1", Action: "update", Revision: 3, Approval: offer.Approval, Confirmed: true}
			switch mode {
			case "stale revision":
				cmd.Revision = 1
			case "prior approval":
				cmd.Approval = versions[0].Approval
			case "reissued again":
				put(signedText(v, "{}") + " ")
			case "reused for stop":
				cmd.Action = "stop"
			case "prior stop":
				cmd.Action = "stop"
				cmd.Approval = versions[0].Approval
			}
			writes := 0
			_, err = process(t.Context(), "admin", items, entries, cmd, p.hooks(), func(x event) error { writes++; entries["demo"] = x; return nil })
			switch mode {
			case "valid":
				if err != nil || writes == 0 || entries["demo"].Release.Digest != v.Digest || entries["demo"].Generation != 8 {
					t.Fatal(err, entries["demo"])
				}
			case "prior stop":
				if err != nil || entries["demo"].Release.Digest != old.Digest || entries["demo"].State != "stopped" {
					t.Fatal(err)
				}
			default:
				if err == nil || writes > 0 || len(p.calls) > 0 {
					t.Fatal("unauthorized action")
				}
			}
		})
	}
}
