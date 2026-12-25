package registry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	tm "github.com/tangine/tangine/go/pkg/tangine"
	service "github.com/tangine/tangstd/go/pkg/errors"
)

var Funcs = tm.Registry{
	"RegistryPage": {Fn: RegistryPage, Usage: "in: {request: object}\nout: {content: string, policy: string}\n"},
	"CommandSet":   {Fn: CommandSet, Usage: "in: {request: object}\nout: {service: string, commands: any}\n"},
	"ReadStatus":   {Fn: ReadStatus, Usage: "in: {request: object}\nout: {service: string, version: string, state: string, stage: string, revision: number, ready: bool}\n"},
	"Open":         {Fn: Open, Usage: "in: {}\nout: {}\n"},
	"Close":        {Fn: Close, Usage: "in: {}\nout: {}\n"},
	"Catalog":      {Fn: Catalog, Usage: "in: {request: object}\nout: {items: any}\n"},
	"Change":       {Fn: Change, Usage: "in: {request: object}\nout: {state: string, stage: string, reason: string, ready: bool, revision: number}\n"},
}

// 통문은 외부 입력의 로컬 표시를 버리고 루프백 전용 리스너에서만 이 헤더를 채운다.
func sameWebOrigin(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) != 1 {
		return false
	}
	local := r.Header.Values("X-Tongmun-Local-Origin")
	if len(local) == 0 {
		return r.Host != "" && origins[0] == "https://"+r.Host
	}
	port, ok := strings.CutPrefix(r.Host, "localhost:")
	n, err := strconv.ParseUint(port, 10, 16)
	return ok && err == nil && n >= 1024 && port == strconv.FormatUint(n, 10) &&
		len(local) == 1 && local[0] == "http://"+r.Host && origins[0] == local[0]
}

func admin(r *http.Request, admins string) string {
	h := r.Header.Values("X-Tongmun-Email")
	if len(h) != 1 || h[0] == "" {
		return ""
	}
	email, err := mail.ParseAddress(h[0])
	if err != nil || email.Address != h[0] {
		return ""
	}
	if (r.Method != http.MethodGet || len(r.Header.Values("Origin")) > 0) && !sameWebOrigin(r) {
		return ""
	}
	for _, a := range strings.Split(admins, ",") {
		if strings.TrimSpace(a) == h[0] {
			return h[0]
		}
	}
	return ""
}

func Catalog(c tm.Context, b tm.Backing) error { return serve(c, b, false) }
func Change(c tm.Context, b tm.Backing) error  { return serve(c, b, true) }

func serve(c tm.Context, b tm.Backing, write bool) error {
	gc, _ := tm.GoContext(c).Value(gin.ContextKey).(*gin.Context)
	if gc == nil {
		return unavailable()
	}
	gc.Header("Cache-Control", "no-store")
	actor := admin(gc.Request, os.Getenv("TRMAN_ADMINS"))
	if actor == "" {
		return service.New(403, "forbidden", "관리자 또는 요청 출처를 확인할 수 없습니다")
	}
	var cmd *command
	if write {
		input, err := tm.Arg[map[string]any](c, b, "request")
		if err != nil {
			return err
		}
		body, err := json.Marshal(input)
		cmd = &command{}
		if err != nil || json.Unmarshal(body, cmd) != nil || !cmd.Confirmed {
			return service.New(400, "confirmation", "명시적인 승인이 필요합니다")
		}
	}
	ctx, cancel := context.WithTimeout(gc.Request.Context(), 90*time.Second)
	defer cancel()
	data, err := run(ctx, actor, cmd)
	if err != nil {
		return err
	}
	for k, v := range data {
		if err = b.Set(c, k, v); err != nil {
			return err
		}
	}
	return nil
}
func unavailable() error {
	return service.New(503, "unavailable", "카탈로그 또는 관리 상태를 확인할 수 없습니다")
}
func conflict() error {
	return service.New(409, "review", "승인 대상이나 상태가 변경됐습니다. 목록과 의존성을 다시 확인하세요")
}
