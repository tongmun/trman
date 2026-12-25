package registration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strconv"
)

func Confirm(ctx context.Context, name string, generation int64, pub, sub []string) (int64, error) {
	g, err := authorize(ctx, request{name, generation, append([]string{}, pub...), append([]string{}, sub...)})
	return g.Version, err
}

// Task의 조건은 실제 승인판 및 MsgMan 발행자를 대조한 후에만 참으로 보낸다.
func Task(ctx context.Context, name, mission, scope, id string, generation int64) (int64, error) {
	c, err := clientTLS()
	if err != nil {
		return 0, err
	}
	defer c.CloseIdleConnections()
	q := map[string]any{"actor": "tomun/" + name, "resource": "task/" + name + "/" + mission + "/" + scope, "action": "create", "session": "generation/" + strconv.FormatInt(generation, 10), "request_id": id, "paths": []string{}, "conditions_ok": true}
	data, err := post(ctx, c, "https://roleman.roleman.svc:8443/v1/authorize", q)
	if err != nil {
		return 0, err
	}
	return taskResult(data, id)
}
func taskResult(data []byte, id string) (int64, error) {
	var out struct {
		ID       string   `json:"request_id"`
		Decision string   `json:"decision"`
		Version  int64    `json:"version"`
		Trace    []string `json:"trace"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&out) != nil || dec.Decode(new(any)) != io.EOF || out.ID != id || out.Version < 1 || out.Decision != "allow" || len(out.Trace) == 0 {
		return 0, errPolicy
	}
	return out.Version, nil
}
