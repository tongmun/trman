package registry

import (
	"context"
	"errors"
	"slices"
	"testing"
	"trman/pkg/registration"
)

func TestRenew(t *testing.T) {
	for _, tc := range []struct {
		state, action string
		denied        bool
		calls         []string
	}{
		{"running", "install", true, []string{"install", "stop"}},
		{"running", "resume", false, []string{"install"}},
		{"running", "update", false, []string{"update"}},
		{"failed", "install", false, nil},
		{"pending", "install", false, nil},
		{"stopped", "stop", false, nil},
		{"retired", "retire", false, nil},
	} {
		e := event{Name: "demo", Generation: 2, State: tc.state, Action: tc.action, Release: Version{Publish: []string{"demo.done"}}}
		var calls []string
		a := adapters{register: func(_ context.Context, op, name string, generation int64, pub, sub []string) error {
			if name != e.Name || generation != 2+int64(len(calls)) || !slices.Equal(pub, e.Release.Publish) || len(sub) != 0 {
				t.Fatal("scope changed")
			}
			calls = append(calls, op)
			if op == "stop" {
				return nil
			}
			if tc.denied {
				return &registration.Denial{Version: 3}
			}
			return errors.New("offline")
		}}
		_ = renew(context.Background(), e, a, func(_ context.Context, x event, d *registration.Denial) error {
			if d.Version != 3 || x.Generation != e.Generation {
				t.Fatal("wrong decision")
			}
			calls = append(calls, "stop")
			return nil
		})
		if !slices.Equal(calls, tc.calls) {
			t.Fatal(tc, calls)
		}
	}
}
