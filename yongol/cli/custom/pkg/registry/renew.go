package registry

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	tm "github.com/tangine/tangine/go/pkg/tangine"
	"trman/pkg/registration"
)

// Serve 업무가 한 번 열고 닫는다.
var renewals struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func Open(c tm.Context, _ tm.Backing) error {
	ctx, cancel := context.WithCancel(tm.GoContext(c))
	renewals.cancel = cancel
	renewals.done = make(chan struct{})
	go func() {
		defer close(renewals.done)
		tasks := make(chan struct{})
		go func() { defer close(tasks); listenTasks(ctx) }()
		defer func() { <-tasks }()
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for ctx.Err() == nil {
			round, finish := context.WithTimeout(ctx, 18*time.Second)
			renewRunning(round)
			finish()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return nil
}
func Close(tm.Context, tm.Backing) error {
	if renewals.cancel != nil {
		renewals.cancel()
		<-renewals.done
	}
	return nil
}

// 최신 이력이 실행 중인 승인판만 사용한다. 카탈로그가 바뀌어도 새 주제는 추가하지 않는다.
func running(ctx context.Context) []event {
	if os.Getenv("PGDATABASE") == "" {
		return nil
	}
	c, err := pgx.Connect(ctx, "")
	if err != nil {
		return nil
	}
	defer c.Close(ctx)
	rows, err := c.Query(ctx, `SELECT name,revision,generation,action,release,state,actor,approval FROM (
 SELECT DISTINCT ON(name) name,revision,generation,action,release,state,actor,approval FROM trman.events
 ORDER BY name,seq DESC) latest WHERE state='running' OR (actor='roleman' AND action='stop' AND state='pending') ORDER BY name`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var events []event
	for rows.Next() {
		var e event
		if rows.Scan(&e.Name, &e.Revision, &e.Generation, &e.Action, &e.Release, &e.State, &e.Actor, &e.Approval) != nil {
			return nil
		}
		events = append(events, e)
	}
	if rows.Err() != nil {
		return nil
	}
	return events
}

func renewRunning(ctx context.Context) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	defer wg.Wait()
	for _, e := range running(ctx) {
		select {
		case <-ctx.Done():
			return
		case slots <- struct{}{}:
		}
		wg.Add(1)
		go func(e event) {
			defer wg.Done()
			defer func() { <-slots }()
			// 일시 장애는 연장 없이 만료시킨다. 다음 주기에 다시 확인한다.
			err := renew(ctx, e, live, enforceStop)
			if e.State == "running" {
				reconcileWeb(ctx, e, err == nil)
			}
		}(e)
	}
}

func renew(ctx context.Context, e event, a adapters, stop func(context.Context, event, *registration.Denial) error) error {
	if e.Actor == "roleman" && e.State == "pending" && e.Action == "stop" {
		return stop(ctx, e, nil)
	}
	if e.State != "running" || e.Generation <= 0 {
		return nil
	}
	action := e.Action
	switch action {
	case "install", "update":
	case "resume":
		action = "install"
	default:
		return nil
	}
	err := a.register(ctx, action, e.Name, e.Generation, e.Release.Publish, e.Release.Subscribe)
	var deny *registration.Denial
	if errors.As(err, &deny) {
		return stop(ctx, e, deny)
	}
	return err
}
