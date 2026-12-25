package registry

import (
	"context"
	"github.com/jackc/pgx/v5"
	tm "github.com/tangine/tangine/go/pkg/tangine"
	"os"
	"reflect"
	"trman/internal/tangdown/cli/services/policy"
	"trman/pkg/installer"
)

// 재발행 검토 중에는 기존 승인판의 경로만 유지한다. 새 지문은 절대 실행판으로 쓰지 않는다.
// 웹·권한·자원 계약까지 바뀌면 기존 경로를 연장하지 않는다.
func approvedWebRelease(items []Item, e event) bool {
	for _, i := range items {
		if i.Name != e.Name {
			continue
		}
		v, ok := i.find(e.Release.Version)
		if !ok {
			return false
		}
		v.Digest = e.Release.Digest
		return reflect.DeepEqual(v, e.Release)
	}
	return false
}
func webStage(ctx context.Context, e event, renewed bool, a adapters, service func(context.Context, string, int) (bool, error)) string {
	if !renewed {
		return "web_unknown"
	}
	if e.State != "running" || e.Generation <= 0 || e.Actor == "" || e.Approval == "" || !validTarget(e.Name) || !validVersion(e.Release) {
		return "web_contract"
	}
	items, err := loadCatalog()
	if err != nil {
		return "web_unknown"
	}
	if !approvedWebRelease(items, e) {
		return "web_contract"
	}
	if !a.runtime(ctx, e.Name, e).ready {
		return "web_unknown"
	}
	ok, err := service(ctx, e.Name, e.Release.Web.Port)
	if err != nil {
		return "web_unknown"
	}
	if !ok {
		return "web_service"
	}
	return "ready"
}

// 동일 세대의 정상적인 갱신은 기존 확인을 유지한다. 중단·만료 후에는 반드시 새 관측을 받는다.
func saveBinding(ctx context.Context, c *pgx.Conn, e event, stage string) error {
	_, err := c.Exec(ctx, `INSERT INTO trman.web_bindings AS b(name,generation,stage,expires_at)
 VALUES($1,$2,$3,statement_timestamp()+interval '55 seconds')
 ON CONFLICT(name) DO UPDATE SET generation=excluded.generation,stage=excluded.stage,
 expires_at=excluded.expires_at,token=CASE WHEN b.generation=excluded.generation AND b.stage='ready'
 AND excluded.stage='ready' AND b.expires_at>statement_timestamp() THEN b.token ELSE excluded.token END`, e.Name, e.Generation, stage)
	return err
}
func reconcileWeb(ctx context.Context, e event, renewed bool) {
	// 일시적인 갱신 실패는 기존 임대를 연장하지 않는다. 재승인 전에는 새 등록도 만들지 않는다.
	if !renewed {
		return
	}
	stage := webStage(ctx, e, renewed, live, installer.WebReady)
	_ = locked(ctx, e.Name, func(c *pgx.Conn, current event) error {
		if current.Generation != e.Generation || current.State != "running" || current.Revision != e.Revision {
			return conflict()
		}
		return saveBinding(ctx, c, e, stage)
	})
}

var webReasons = map[string]string{
	"web_contract": "웹 계약과 승인한 배포판이 맞는지 확인하세요.",
	"web_service":  "전용 내부 서비스의 소유자와 포트를 확인하세요.",
	"web_gate":     "게이트맨의 방어 경로 확인을 기다립니다.",
	"web_role":     "롤맨의 인가 정책 확인을 기다립니다.",
	"web_route":    "통문의 웹 경로 등록 확인을 기다립니다.",
	"web_front":    "프론트맨의 목록 반영 확인을 기다립니다.",
	"web_unknown":  "웹 상태를 확인할 수 없습니다. 다음 점검 후 새로고침하세요.",
}

func webPending(stage string) status {
	if webReasons[stage] == "" {
		stage = "web_unknown"
	}
	return status{"pending", stage, webReasons[stage], false}
}
func observeWeb(ctx context.Context, e event) status {
	if !e.Release.Web.valid() {
		return webPending("web_contract")
	}
	if os.Getenv("PGDATABASE") == "" {
		return webPending("web_unknown")
	}
	c, err := pgx.Connect(ctx, "")
	if err != nil {
		return webPending("web_unknown")
	}
	defer c.Close(ctx)
	return bindingStatus(ctx, c, e)
}
func bindingStatus(ctx context.Context, c *pgx.Conn, e event) status {
	var stage string
	var observed []string
	err := c.QueryRow(ctx, `SELECT b.stage,ARRAY(
 SELECT r.observer FROM trman.web_desired d JOIN trman.web_receipts r ON (r.name,r.token)=(d.name,d.token)
 WHERE d.name=b.name AND r.confirmed AND r.observed_at BETWEEN statement_timestamp()-interval '55 seconds' AND statement_timestamp())
 FROM trman.web_bindings b WHERE b.name=$1 AND b.generation=$2 AND b.expires_at>statement_timestamp()`, e.Name, e.Generation).Scan(&stage, &observed)
	if err != nil {
		return webPending("web_unknown")
	}
	if stage != "ready" {
		return webPending(stage)
	}
	return webVerdict(observed)
}
func webVerdict(observed []string) status {
	facts := map[string]any{"gateman": false, "roleman": false, "tongmun": false, "frontman": false}
	for _, s := range observed {
		facts[s] = true
	}
	tc := tm.NewContext()
	tc.Set("web", facts)
	verdict, _ := policy.CheckingWebReady(tc, nil)
	if verdict > 0 {
		return status{"active", "ready", "", true}
	}
	for _, x := range []struct{ peer, stage string }{{"gateman", "web_gate"}, {"roleman", "web_role"}, {"tongmun", "web_route"}, {"frontman", "web_front"}} {
		if facts[x.peer] != true {
			return webPending(x.stage)
		}
	}
	return webPending("web_unknown")
}
