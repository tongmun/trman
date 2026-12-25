package registration

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestGrant(t *testing.T) {
	now := time.Now().UTC()
	q := request{"demo", 2, []string{"demo.done"}, []string{}}
	good := grant{q, "allow", 1, now.Add(time.Minute)}
	for name, change := range map[string]func(*grant){
		"success":        func(g *grant) {},
		"wrong name":     func(g *grant) { g.Name = "other" },
		"old generation": func(g *grant) { g.Generation-- },
		"no policy":      func(g *grant) { g.Version = 0 },
		"expired":        func(g *grant) { g.ValidUntil = now },
		"too long":       func(g *grant) { g.ValidUntil = now.Add(66 * time.Second) },
		"expanded":       func(g *grant) { g.Publish = []string{"demo.done", "other"} },
		"partial":        func(g *grant) { g.Publish = []string{} },
		"absent":         func(g *grant) { g.Subscribe = nil },
		"insufficient":   func(g *grant) { g.Decision = "insufficient"; g.Publish = []string{} },
		"deny":           func(g *grant) { g.Decision = "deny"; g.Publish = []string{}; g.ValidUntil = now },
	} {
		g := good
		change(&g)
		data, _ := json.Marshal(g)
		_, err := checkGrant(q, data, now)
		_, deny := err.(*Denial)
		if (err == nil) != (name == "success") || deny != (name == "deny") {
			t.Fatal(name, err)
		}
	}
}

func TestApprovalOrder(t *testing.T) {
	q := request{"demo", 2, []string{}, []string{}}
	for _, op := range []string{"stop", "retire", "install", "update", "resume"} {
		revoke := op == "stop" || op == "retire"
		for _, offline := range []bool{true, false} {
			confirmed, called := false, false
			err := syncGrant(context.Background(), op, q, func(context.Context, request) (grant, error) {
				confirmed = true
				if offline {
					return grant{}, errPolicy
				}
				return grant{q, "allow", 3, time.Now().Add(time.Minute)}, nil
			}, func(_ context.Context, _ string, args ...any) (bool, error) {
				called = true
				if (revoke && len(args) != 5) || (!revoke && (len(args) != 7 || args[5] != int64(3))) {
					t.Fatal(args)
				}
				return revoke, nil // MsgMan이 구판을 거절하면 성공으로 보지 않는다.
			})
			if confirmed == revoke || called != (revoke || !offline) || (err == nil) != revoke {
				t.Fatal(op, offline)
			}
		}
	}
}
