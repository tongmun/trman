package registry

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 각 단계는 외부 호출 전에 별도 커밋한다. 연결이 끝나면 변경 직렬화 잠금도 반납한다.
type event struct {
	Name, Action, Actor, Approval string
	Revision, Generation          int64
	Release                       Version
	State, Stage, Reason          string
}

func (e event) save(ctx context.Context, c interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}) error {
	_, err := c.Exec(ctx, `INSERT INTO trman.events
 (name,revision,generation,action,actor,approval,release,state,stage,reason)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, e.Name, e.Revision, e.Generation, e.Action, e.Actor, e.Approval, e.Release, e.State, e.Stage, e.Reason)
	return err
}

func run(ctx context.Context, actor string, cmd *command) (map[string]any, error) {
	if os.Getenv("PGDATABASE") == "" {
		return nil, unavailable()
	}
	c, err := pgx.Connect(ctx, "")
	if err != nil {
		return nil, unavailable()
	}
	defer func() {
		end, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = c.Close(end)
	}()
	if cmd != nil {
		var ok bool
		if c.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('trman.approvals'))`).Scan(&ok) != nil {
			return nil, unavailable()
		}
		if !ok {
			return nil, conflict()
		}
	}
	items, err := loadCatalog()
	if err != nil {
		return nil, unavailable()
	}
	rows, err := c.Query(ctx, `SELECT DISTINCT ON (name) name,revision,generation,action,actor,approval,release,state,stage,reason FROM trman.events ORDER BY name,seq DESC`)
	if err != nil {
		return nil, unavailable()
	}
	defer rows.Close()
	entries := map[string]event{}
	for rows.Next() {
		var e event
		if rows.Scan(&e.Name, &e.Revision, &e.Generation, &e.Action, &e.Actor, &e.Approval, &e.Release, &e.State, &e.Stage, &e.Reason) != nil {
			return nil, unavailable()
		}
		entries[e.Name] = e
	}
	if rows.Err() != nil {
		return nil, unavailable()
	}
	return process(ctx, actor, items, entries, cmd, live, func(e event) error {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if e.save(saveCtx, c) != nil {
			return errors.New("승인 단계 기록 실패")
		}
		return nil
	})
}
