package installer

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// decoded는 API 서버 응답과 같은 숫자 형식과 기본값을 갖춘 사본을 만든다.
func decoded(t *testing.T, d object) object {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var got object
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	for _, v := range rows(section(got, "spec", "template", "spec"), "volumes") {
		if cm := section(v.(object), "configMap"); cm != nil && cm["defaultMode"] == nil {
			cm["defaultMode"] = json.Number("420")
		}
	}
	return got
}

func named(t *testing.T, list []any, name string) object {
	t.Helper()
	for _, v := range list {
		if o := v.(object); text(o, "name") == name {
			return o
		}
	}
	t.Fatalf("missing %s", name)
	return nil
}

func TestCertmanMounts(t *testing.T) {
	r := release{"0.1.0", "registry.example/certman", "sha256:" + strings.Repeat("a", 64), []string{"cpu=100m", "memory=64Mi"}}
	want := deployment("certman", r)
	parts := func(d object) (vols, mounts []any) {
		pod := section(d, "spec", "template", "spec")
		return rows(pod, "volumes"), rows(rows(pod, "containers")[0].(object), "volumeMounts")
	}
	got := decoded(t, want)
	if !matches(got, want) {
		t.Fatal("approved deployment rejected")
	}
	vols, mounts := parts(got)
	if len(vols) != 6 || len(mounts) != 6 {
		t.Fatalf("volumes=%d mounts=%d", len(vols), len(mounts))
	}
	for name, path := range map[string]string{"config": "/run/certman", "origin-tls": "/run/origin-tls", "origin-ssh": "/run/origin-ssh"} {
		if m := named(t, mounts, name); text(m, "mountPath") != path || m["readOnly"] != true {
			t.Errorf("%s: %v", name, m)
		}
	}
	for name, secret := range map[string]string{"origin-tls": "certman-origin-tls", "origin-ssh": "certman-origin-ssh"} {
		if s := section(named(t, vols, name), "secret"); text(s, "secretName") != secret || s["defaultMode"] != json.Number("288") {
			t.Errorf("%s: %v", name, s)
		}
	}

	for name, change := range map[string]func(vols, mounts []any){
		"secret name":    func(v, _ []any) { section(named(t, v, "origin-tls"), "secret")["secretName"] = "other" },
		"config name":    func(v, _ []any) { section(named(t, v, "config"), "configMap")["name"] = "other" },
		"file mode":      func(v, _ []any) { section(named(t, v, "origin-ssh"), "secret")["defaultMode"] = json.Number("420") },
		"optional":       func(v, _ []any) { section(named(t, v, "origin-ssh"), "secret")["optional"] = true },
		"selected items": func(v, _ []any) { section(named(t, v, "origin-tls"), "secret")["items"] = []any{} },
		"writable":       func(_, m []any) { delete(named(t, m, "origin-tls"), "readOnly") },
		"path":           func(_, m []any) { named(t, m, "origin-ssh")["mountPath"] = "/run/other" },
		"subPath":        func(_, m []any) { named(t, m, "origin-tls")["subPath"] = "tls.crt" },
	} {
		t.Run(name, func(t *testing.T) {
			d := decoded(t, want)
			change(parts(d))
			if matches(d, want) {
				t.Error("changed deployment accepted")
			}
		})
	}
	extra := decoded(t, want)
	pod := section(extra, "spec", "template", "spec")
	pod["volumes"] = append(rows(pod, "volumes"), object{"name": "extra", "secret": object{"secretName": "extra"}})
	if matches(extra, want) {
		t.Error("extra volume accepted")
	}
}

func TestCertmanMountsStayExclusive(t *testing.T) {
	r := release{"1", "registry.example/demo", "sha256:" + strings.Repeat("a", 64), []string{"cpu=100m", "memory=64Mi"}}
	for _, name := range []string{"demo", "certman2", "certman-origin"} {
		raw, err := json.Marshal(deployment(name, r))
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range []string{"certman-config", "certman-origin-tls", "certman-origin-ssh", "/run/origin-", "/run/certman"} {
			if strings.Contains(string(raw), v) {
				t.Errorf("%s contains %s", name, v)
			}
		}
	}
}
