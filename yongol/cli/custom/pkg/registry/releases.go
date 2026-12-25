package registry

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	tm "github.com/tangine/tangine/go/pkg/tangine"
	"trman/internal/tangdown/cli/services/policy"
)

// 승인된 공식 공개키 외에는 카탈로그와 함께 온 키를 신뢰하지 않는다.
const officialKey = "g4T+VMPAswk1F76+EPqjL3GkkegEE/XfFLz7vsbv5vo="

var stableVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// 정수로 변환하지 않고 비교하여 자릿수가 큰 판도 정확히 정렬한다.
func compareStable(a, b string) (int, bool) {
	if len(a) > 63 || len(b) > 63 || !stableVersion.MatchString(a) || !stableVersion.MatchString(b) {
		return 0, false
	}
	return slices.CompareFunc(strings.Split(a, "."), strings.Split(b, "."), func(x, y string) int {
		if len(x) != len(y) {
			return len(x) - len(y)
		}
		return strings.Compare(x, y)
	}), true
}

func satisfies(version, condition string) bool {
	if exact, ok := strings.CutPrefix(condition, "="); ok {
		cmp, valid := compareStable(version, exact)
		return valid && cmp == 0
	}
	span, ok := strings.CutPrefix(condition, ">=")
	if !ok {
		return false
	}
	low, high, ok := strings.Cut(span, " <")
	a, amin := compareStable(version, low)
	b, bmax := compareStable(version, high)
	return ok && amin && bmax && a >= 0 && b < 0
}

func releaseFile(root *os.Root, path string, limit int64) []byte {
	file, err := root.Stat(path)
	if err != nil || !file.Mode().IsRegular() || file.Size() > limit {
		return nil
	}
	f, err := root.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil
	}
	return data
}

// 메타데이터에는 확장 필드를 허용하되, 판정에 쓰는 객체의 중복 키는 거절한다.
func releaseFields(data []byte) map[string]json.RawMessage {
	dec := json.NewDecoder(bytes.NewReader(data))
	first, err := dec.Token()
	if err != nil || first != json.Delim('{') {
		return nil
	}
	values := map[string]json.RawMessage{}
	for dec.More() {
		k, err := dec.Token()
		key, ok := k.(string)
		if err != nil || !ok || values[key] != nil {
			return nil
		}
		var value json.RawMessage
		if dec.Decode(&value) != nil {
			return nil
		}
		values[key] = value
	}
	end, err := dec.Token()
	if err != nil || end != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return nil
	}
	return values
}

func releaseCompatible(data []byte, name string, v Version, installed map[string]string) bool {
	if !utf8.Valid(data) {
		return false
	}
	fields := releaseFields(data)
	var title, version string
	var images []string
	if string(fields["schema"]) != "1" || json.Unmarshal(fields["name"], &title) != nil || title != name ||
		json.Unmarshal(fields["version"], &version) != nil || version != v.Version || json.Unmarshal(fields["images"], &images) != nil {
		return false
	}
	repo := "ghcr.io/tongmun/" + name
	if v.Image != repo || !validDigest.MatchString(v.Digest) || !slices.Contains(images, repo+"@"+v.Digest) {
		return false
	}
	for _, image := range images {
		if strings.HasPrefix(image, repo+"@") && image != repo+"@"+v.Digest {
			return false
		}
	}
	// 복합 설치용 parts가 있으면 담당 토문에 적힌 판과 이미지 목록도 같아야 한다.
	if raw, exists := fields["parts"]; exists {
		part := releaseFields(releaseFields(raw)[name])
		var partVersion string
		var partImages []string
		if json.Unmarshal(part["version"], &partVersion) != nil || partVersion != version || json.Unmarshal(part["images"], &partImages) != nil || !slices.Equal(images, partImages) {
			return false
		}
	}
	req := releaseFields(fields["requires"])
	if req == nil || len(req) > 32 {
		return false
	}
	for target, raw := range req {
		var condition string
		if !validName.MatchString(target) || json.Unmarshal(raw, &condition) != nil || !satisfies(installed[target], condition) {
			return false
		}
	}
	return true
}

func isUpdate(old, v Version) bool {
	cmp, valid := compareStable(v.Version, old.Version)
	return valid && (cmp > 0 || cmp == 0 && validDigest.MatchString(old.Digest) && validDigest.MatchString(v.Digest) && old.Digest != v.Digest)
}

func (a adapters) reissue(items []Item, e event, installed map[string]string, hash, actor string) (reviewedVersion, bool) {
	if e.Revision <= 0 || e.State != "running" || e.Generation <= 0 || e.Approval == "" {
		return reviewedVersion{}, false
	}
	n := slices.IndexFunc(items, func(i Item) bool { return i.Name == e.Name })
	if n < 0 {
		return reviewedVersion{}, false
	}
	v, found := items[n].find(e.Release.Version)
	if !found || !isUpdate(e.Release, v) {
		return reviewedVersion{}, false
	}
	mark := fingerprint("reissue", hash, actor, e.Name, e.Release.Digest, e.Generation, v, e.Revision)
	verified := officialApproval(a.releaseKey, e, v, installed, mark)
	return reviewedVersion{v, verified}, verified != ""
}

func officialApproval(key string, old event, v Version, installed map[string]string, mark string) string {
	if !isUpdate(old.Release, v) || !validTarget(old.Name) || old.State != "running" || installed[old.Name] != old.Release.Version {
		return ""
	}
	source := os.Getenv("TRMAN_CATALOG")
	if source == "" {
		return ""
	}
	root, err := os.OpenRoot(filepath.Dir(source))
	if err != nil {
		return ""
	}
	defer root.Close()
	ref := filepath.Join("releases", old.Name, v.Version, "release.json")
	data := releaseFile(root, ref, 64<<10)
	sig := releaseFile(root, ref+".sig", ed25519.SignatureSize)
	pub, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(pub) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, data, sig) {
		return ""
	}
	tc := tm.NewContext()
	tc.Set("release", map[string]any{"verified": true, "compatible": releaseCompatible(data, old.Name, v, installed), "upgrade": isUpdate(old.Release, v)})
	verdict, _ := policy.CheckingOfficialUpdate(tc, nil)
	if !(verdict > 0) {
		return ""
	}
	return fingerprint(mark, data)
}
