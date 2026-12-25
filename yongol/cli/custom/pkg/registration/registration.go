// Package registration은 RoleMan이 확정한 범위를 MsgMan의 제한된 함수로 반영한다.
package registration

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

// Apply는 관리자가 승인한 변경에만 호출한다. 같은 세대의 동일한 재시도는 멱등이다.
func Apply(ctx context.Context, action, name string, generation int64, publish, subscribe []string) error {
	return syncGrant(ctx, action, request{name, generation, append([]string{}, publish...), append([]string{}, subscribe...)}, authorize, query)
}

func syncGrant(ctx context.Context, action string, q request, confirm func(context.Context, request) (grant, error), exec func(context.Context, string, ...any) (bool, error)) error {
	args := []any{action, q.Name, q.Generation, q.Publish, q.Subscribe}
	stmt := "SELECT tongmun.trman_apply($1,$2,$3,$4,$5)"
	switch action {
	case "install", "update", "resume":
		g, err := confirm(ctx, q)
		if err != nil {
			return err
		}
		stmt = "SELECT tongmun.trman_apply($1,$2,$3,$4,$5,$6,$7)"
		args = append(args, g.Version, g.ValidUntil)
	case "stop", "retire":
		// 회수는 RoleMan 연결이나 유효한 허가가 없어도 수행한다.
	default:
		return errPolicy
	}
	ok, err := exec(ctx, stmt, args...)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("MsgMan 등록 미승인 또는 동기화 대기")
	}
	return nil
}

// Ready는 승인 세대에 일치하는 mTLS 연결과 주제 등록을 확인한다.
// 메시지 수신 확인이나 개별 업무 성공을 뜻하지 않는다.
func Ready(ctx context.Context, name string, generation int64) (bool, error) {
	return query(ctx, "SELECT tongmun.trman_status($1,$2)", name, generation)
}

func query(parent context.Context, sql string, args ...any) (bool, error) {
	if os.Getenv("PGDATABASE") == "" {
		return false, errors.New("MsgMan 등록 저장소 설정 필요")
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, "")
	if err != nil {
		return false, errors.New("MsgMan 등록 저장소 연결 실패")
	}
	defer func() {
		end, done := context.WithTimeout(context.Background(), time.Second)
		defer done()
		_ = conn.Close(end)
	}()
	var ok bool
	if err = conn.QueryRow(ctx, sql, args...).Scan(&ok); err != nil {
		return false, errors.New("MsgMan 등록 상태 확인 실패")
	}
	return ok, nil
}
