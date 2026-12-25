package registry

import (
	"context"
	"github.com/jackc/pgx/v5"
	"os"
	"trman/pkg/registration"
)

// 조회 뒤 관리자가 새 판을 승인하면 이전 판에 대한 결정을 버린다.
func locked(ctx context.Context, name string, fn func(*pgx.Conn, event) error) error {
	if os.Getenv("PGDATABASE") == "" || !validTarget(name) {
		return unavailable()
	}
	c, err := pgx.Connect(ctx, "")
	if err != nil {
		return unavailable()
	}
	defer c.Close(ctx)
	if _, err = c.Exec(ctx, "SELECT pg_advisory_lock(hashtext('trman.approvals'))"); err != nil {
		return unavailable()
	}
	e := event{Name: name}
	err = c.QueryRow(ctx, `SELECT revision,generation,action,actor,approval,release,state,stage,reason FROM trman.events WHERE name=$1 ORDER BY seq DESC LIMIT 1`, name).Scan(&e.Revision, &e.Generation, &e.Action, &e.Actor, &e.Approval, &e.Release, &e.State, &e.Stage, &e.Reason)
	if err != nil {
		return err
	}
	return fn(c, e)
}

// 거부 판정과 회수 이력을 한 트랜잭션으로 반영한다. 실제 종료를 확인할 때까지 pending이다.
func enforceStop(ctx context.Context, prev event, deny *registration.Denial) error {
	return locked(ctx, prev.Name, func(c *pgx.Conn, e event) error {
		if e.Revision != prev.Revision || e.Generation != prev.Generation || e.State != prev.State {
			return conflict()
		}
		if deny != nil {
			var err error
			e, err = revoke(ctx, c, e, deny)
			if err != nil {
				return err
			}
		}
		if e.Action != "stop" || e.State != "pending" || e.Actor != "roleman" {
			return conflict()
		}
		v := e.Release
		if err := live.deploy(ctx, "stop", e.Name, v.Version, v.Image, v.Digest, v.Resources); err != nil {
			return err
		}
		e.Stage, e.State, e.Reason = "applied", "stopped", "RoleMan 권한 거부"
		return e.save(ctx, c)
	})
}
func revoke(ctx context.Context, c *pgx.Conn, e event, d *registration.Denial) (event, error) {
	if e.State != "running" {
		return e, conflict()
	}
	e.Actor, e.Action, e.State, e.Stage, e.Reason = "roleman", "stop", "pending", "stop", "RoleMan 권한 회수 후 실행 종료 확인 중"
	e.Revision++
	e.Generation++
	e.Approval = fingerprint(e.Approval, e.Generation, d.Version, d.At)
	err := pgx.BeginFunc(ctx, c, func(tx pgx.Tx) error {
		var ok bool
		err := tx.QueryRow(ctx, `SELECT tongmun.trman_apply('stop',$1,$2,'{}'::text[],'{}'::text[],$3,$4)`, e.Name, e.Generation, d.Version, d.At).Scan(&ok)
		if err != nil || !ok {
			return conflict()
		}
		return e.save(ctx, tx)
	})
	return e, err
}
