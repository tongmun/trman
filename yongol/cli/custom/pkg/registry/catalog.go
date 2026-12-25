package registry

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

type webContract struct {
	Port    int    `json:"port"`
	OpenAPI string `json:"openapi_sha256"`
	Policy  string `json:"policy_sha256"`
}

func (w webContract) valid() bool {
	return w.Port > 0 && w.Port <= 65535 && validDigest.MatchString(w.OpenAPI) && validDigest.MatchString(w.Policy)
}

type Version struct {
	Web          webContract `json:"web"`
	Version      string      `json:"version"`
	Image        string      `json:"image"`
	Digest       string      `json:"digest"`
	Resources    []string    `json:"resources"`
	Dependencies []string    `json:"dependencies"`
	Permissions  []string    `json:"permissions"`
	Publish      []string    `json:"publish"`
	Subscribe    []string    `json:"subscribe"`
}
type Item struct {
	Name        string    `json:"name"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Versions    []Version `json:"versions"`
}
type command struct {
	Name, Version, Action, Approval string
	Revision                        int64
	Confirmed                       bool
}

var (
	invalid      = errors.New("허용 목록 형식 오류")
	validName    = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,48}[a-z0-9])?$`)
	validRelease = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,62}$`)
	validImage   = regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)*(:[0-9]{1,5})?(/[a-z0-9]+([._-][a-z0-9]+)*)+$`)
	validDigest  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	resource     = regexp.MustCompile(`^(cpu=[1-9][0-9]{0,6}m|(memory|storage)=[1-9][0-9]{0,6}(Mi|Gi)|storage=0)$`)
)

func validTarget(name string) bool {
	switch name {
	case "front", "api", "ws", "v1", "health", "trman", "roleman", "tongmun", "msgman", "postgres", "registry", "cert-manager", "default":
		return false
	}
	return validName.MatchString(name) && !strings.HasPrefix(name, "kube-")
}
func validList(items []string) bool {
	if items == nil {
		return false
	}
	seen := map[string]bool{}
	for _, s := range items {
		if s == "" || len(s) > 256 || strings.TrimSpace(s) != s || seen[s] || strings.ContainsAny(s, "\x00\r\n") {
			return false
		}
		seen[s] = true
	}
	return true
}
func validVersion(v Version) bool {
	if !v.Web.valid() || !validRelease.MatchString(v.Version) || !validImage.MatchString(v.Image) || !validDigest.MatchString(v.Digest) {
		return false
	}
	for _, a := range [][]string{v.Permissions, v.Publish, v.Subscribe, v.Dependencies, v.Resources} {
		if !validList(a) {
			return false
		}
	}
	fields := map[string]bool{}
	for _, s := range v.Resources {
		k, _, _ := strings.Cut(s, "=")
		if !resource.MatchString(s) || fields[k] {
			return false
		}
		fields[k] = true
	}
	for _, dep := range v.Dependencies {
		if !validTarget(dep) {
			return false
		}
	}
	return fields["cpu"] && fields["memory"]
}

func parseCatalog(raw []byte) ([]Item, error) {
	var catalog struct {
		Items    []Item    `json:"items"`
		Missions []mission `json:"missions"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if !utf8.Valid(raw) || d.Decode(&catalog) != nil || d.Decode(new(any)) != io.EOF || catalog.Items == nil {
		return nil, invalid
	}
	graph := map[string][]string{}
	for _, i := range catalog.Items {
		_, duplicate := graph[i.Name]
		if duplicate || !validTarget(i.Name) || i.Title == "" || i.Description == "" || len(i.Versions) == 0 {
			return nil, invalid
		}
		graph[i.Name] = nil
		versions := map[string]bool{}
		for _, v := range i.Versions {
			if versions[v.Version] || !validVersion(v) {
				return nil, invalid
			}
			versions[v.Version] = true
			graph[i.Name] = append(graph[i.Name], v.Dependencies...)
		}
	}
	colors := map[string]int{}
	if !validMissions(catalog.Missions, catalog.Items) {
		return nil, invalid
	}
	var cyclic func(string) bool
	cyclic = func(name string) bool {
		if colors[name] != 0 {
			return colors[name] == 1
		}
		colors[name] = 1
		for _, dep := range graph[name] {
			if cyclic(dep) {
				return true
			}
		}
		colors[name] = 2
		return false
	}
	for name := range graph {
		if cyclic(name) {
			return nil, invalid
		}
	}
	return catalog.Items, nil
}

func loadCatalog() ([]Item, error) {
	data, err := catalogBytes()
	if err != nil {
		return nil, err
	}
	return parseCatalog(data)
}
func catalogBytes() ([]byte, error) {
	f, err := os.Open(os.Getenv("TRMAN_CATALOG"))
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil || len(raw) > 4<<20 {
		return nil, invalid
	}
	return raw, nil
}

// 승인 지문은 열람자, 검토한 목록 전체, 선택 판, 장부 세대를 결합한다.
func fingerprint(args ...any) string {
	b, _ := json.Marshal(args)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func (i Item) find(version string) (Version, bool) {
	for _, v := range i.Versions {
		if v.Version == version {
			return v, true
		}
	}
	return Version{}, false
}
