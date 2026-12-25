package registry

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	tm "github.com/tangine/tangine/go/pkg/tangine"
	service "github.com/tangine/tangstd/go/pkg/errors"
)

// 통문과 RoleMan이 각 operationId를 확인한다. 승인 소유자의 관리자 자격도 다시 대조한다.
func commandSource(c tm.Context) (*http.Request, error) {
	gc, _ := tm.GoContext(c).Value(gin.ContextKey).(*gin.Context)
	if gc == nil {
		return nil, unavailable()
	}
	gc.Header("Cache-Control", "no-store")
	r := gc.Request
	if r.Method != http.MethodGet || admin(r, os.Getenv("TRMAN_ADMINS")) == "" {
		return nil, service.New(403, "forbidden", "관리자 또는 요청 출처를 확인할 수 없습니다")
	}
	return r, nil
}

func CommandSet(c tm.Context, b tm.Backing) error {
	r, err := commandSource(c)
	if err != nil {
		return err
	}
	if r.URL.RawQuery != "" {
		return service.New(400, "invalid", "목록 조회에는 인자가 없습니다")
	}
	if err = b.Set(c, "service", "trman"); err != nil {
		return err
	}
	return b.Set(c, "commands", []any{statusCommand()})
}

func statusCommand() map[string]any {
	return map[string]any{
		"operationId": "ReadStatus",
		"path":        "/api/trman/commands/status",
		"parameters":  []string{"service"},
		"output": map[string]string{
			"service": "string", "version": "string", "state": "string",
			"stage": "string", "revision": "integer", "ready": "boolean",
		},
	}
}

func statusTarget(raw string) (string, error) {
	params, err := url.ParseQuery(raw)
	if err != nil || len(params) != 1 || len(params["service"]) != 1 || !validTarget(params.Get("service")) {
		return "", service.New(400, "invalid", "토문 이름 하나가 필요합니다")
	}
	return params.Get("service"), nil
}

func ReadStatus(c tm.Context, b tm.Backing) error {
	r, err := commandSource(c)
	if err != nil {
		return err
	}
	name, err := statusTarget(r.URL.RawQuery)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	summary, err := readSummary(ctx, name)
	if err != nil {
		return err
	}
	for k, v := range summary {
		if err = b.Set(c, k, v); err != nil {
			return err
		}
	}
	return nil
}

// 배포·승인 정보는 응답에 넣지 않는다. 지정한 토문의 최신 상태만 읽는다.
func readSummary(ctx context.Context, name string) (map[string]any, error) {
	if os.Getenv("PGDATABASE") == "" {
		return nil, unavailable()
	}
	c, err := pgx.Connect(ctx, "")
	if err != nil {
		return nil, unavailable()
	}
	defer c.Close(ctx)
	e := event{Name: name}
	err = c.QueryRow(ctx, `SELECT revision,generation,release,state,stage FROM trman.events WHERE name=$1 ORDER BY seq DESC LIMIT 1`, name).Scan(&e.Revision, &e.Generation, &e.Release, &e.State, &e.Stage)
	if errors.Is(err, pgx.ErrNoRows) {
		return summaryOf(e, status{state: "absent"}), nil
	}
	if err != nil {
		return nil, unavailable()
	}
	return summaryOf(e, live.observe(ctx, name, e)), nil
}

func summaryOf(e event, s status) map[string]any {
	return map[string]any{"service": e.Name, "version": e.Release.Version, "state": s.state, "stage": s.stage, "revision": e.Revision, "ready": s.ready}
}
