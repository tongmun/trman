package registry

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	tm "github.com/tangine/tangine/go/pkg/tangine"
	"github.com/tongmun/tongmun/go/pkg/ui"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed page.html
var pageSource string
var page = template.Must(template.New("status").Parse(ui.Render(pageSource)))

type display struct {
	Title, Version, Label, Reason, Detail string
	Generation                            int64
	Problem                               bool
}

const (
	initialFile  = "installed.json"
	initialLimit = 16 << 10
)

var (
	initialNames = []string{"auditman", "frontman", "gateman", "msgman", "roleman", "tongmun", "trman"}
	validSemver  = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*))*)?(\+[0-9a-zA-Z-]+(\.[0-9a-zA-Z-]+)*)?$`)
)

type initialItem struct{ Name, Version string }

// 초기 설치 구성은 표시 전용이다. 승인·조회 API·집계에는 쓰지 않는다.
type initialSetup struct {
	Items   []initialItem
	Problem bool
}

func loadInitial() initialSetup {
	broken := initialSetup{Problem: true}
	source := os.Getenv("TRMAN_CATALOG")
	if source == "" {
		return broken
	}
	// ConfigMap의 ..data 링크는 같은 폴더 안에 있으므로 os.Root로 따라갈 수 있다.
	root, err := os.OpenRoot(filepath.Dir(source))
	if err != nil {
		return broken
	}
	defer root.Close()
	// 끊어진 링크를 파일 없음으로 오인하지 않도록 링크 자체를 먼저 확인한다.
	if _, err = root.Lstat(initialFile); errors.Is(err, fs.ErrNotExist) {
		return initialSetup{}
	}
	items, ok := parseInitial(releaseFile(root, initialFile, initialLimit))
	if err != nil || !ok {
		return broken
	}
	return initialSetup{Items: items}
}

func parseInitial(raw []byte) ([]initialItem, bool) {
	fields := releaseFields(raw)
	var rows []json.RawMessage
	if !utf8.Valid(raw) || len(fields) != 1 || json.Unmarshal(fields["items"], &rows) != nil || rows == nil {
		return nil, false
	}
	if len(rows) == 0 {
		return nil, true
	}
	versions := map[string]string{}
	for _, row := range rows {
		item := releaseFields(row)
		var name, version string
		if len(item) != 2 || json.Unmarshal(item["name"], &name) != nil || json.Unmarshal(item["version"], &version) != nil ||
			versions[name] != "" || !slices.Contains(initialNames, name) || !validSemver.MatchString(version) {
			return nil, false
		}
		versions[name] = version
	}
	if len(versions) != len(initialNames) {
		return nil, false
	}
	items := []initialItem{}
	for _, name := range initialNames {
		items = append(items, initialItem{name, versions[name]})
	}
	return items, true
}

func renderStatus(rows []any, initial initialSetup) (string, string, error) {
	data := struct {
		Initial    initialSetup
		Rows       []display
		Problems   int
		Candidates int
	}{Initial: initial}
	labels := map[string]string{"active": "사용 가능", "pending": "확인 대기", "unknown": "확인 불가", "failed": "처리 실패", "stopped": "정지", "retired": "퇴역", "unmanaged": "관리 외부"}
	for _, row := range rows {
		m := row.(map[string]any)
		state := m["state"].(string)
		if state == "absent" {
			data.Candidates++
			continue
		}
		stage := m["stage"].(string)
		r := display{Title: m["title"].(string), Version: m["version"].(string), Generation: m["generation"].(int64), Reason: m["reason"].(string), Label: labels[state]}
		switch state {
		case "active":
			r.Detail = "파드와 인증서, 메시지 연결, 웹 등록이 확인됐습니다."
		case "stopped":
			r.Detail = "재개하려면 프론트맨에서 승인 내역을 확인하세요."
		case "retired":
			r.Detail = "마지막 설치 기록입니다."
		default:
			r.Problem = true
			data.Problems++
			r.Detail = "설치 상태를 확인한 다음 새로고침하세요."
			if stage == "registration" && state == "pending" {
				r.Detail = "파드와 인증서는 확인됐습니다. 메시지 연결 후 새로고침하세요."
			}
			if strings.HasPrefix(stage, "web_") {
				r.Detail = "파드와 인증서, 메시지 연결은 확인됐습니다. 웹 등록은 20초마다 다시 확인합니다."
			}
		}
		data.Rows = append(data.Rows, r)
	}
	sort.SliceStable(data.Rows, func(i, j int) bool { return data.Rows[i].Problem && !data.Rows[j].Problem })
	var buf strings.Builder
	if err := page.Execute(&buf, data); err != nil {
		return "", "", err
	}
	html := buf.String()
	_, rest, _ := strings.Cut(html, "<style>")
	css, _, _ := strings.Cut(rest, "</style>")
	sum := sha256.Sum256([]byte(css))
	return html, "default-src 'none'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; img-src data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'", nil
}
func RegistryPage(c tm.Context, b tm.Backing) error {
	r, err := commandSource(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	data, err := run(ctx, admin(r, os.Getenv("TRMAN_ADMINS")), nil)
	if err != nil {
		return err
	}
	html, csp, err := renderStatus(data["items"].([]any), loadInitial())
	if err != nil {
		return unavailable()
	}
	if err = b.Set(c, "content", html); err != nil {
		return err
	}
	return b.Set(c, "policy", csp)
}
