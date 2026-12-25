package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/tongmun/tongmun/go/pkg/tongmun"
	"trman/pkg/installer"
	"trman/pkg/registration"
)

type mission struct {
	Name    string `json:"name"`
	Mission string `json:"mission"`
	Version string `json:"version"`
	Image   string `json:"image"`
	Digest  string `json:"digest"`
	CPU     string `json:"cpu"`
	Memory  string `json:"memory"`
}

func (m mission) hash() string {
	return fingerprint("Pod", "Never", m.Name, m.Version, m.Mission, m.Image, m.Digest, m.CPU, m.Memory)
}
func validMissions(ms []mission, items []Item) bool {
	seen := map[[3]string]bool{}
	for _, m := range ms {
		key := [3]string{m.Name, m.Version, m.Mission}
		if seen[key] || !validName.MatchString(m.Mission) || !validImage.MatchString(m.Image) || !validDigest.MatchString(m.Digest) || !resource.MatchString("cpu="+m.CPU) || !resource.MatchString("memory="+m.Memory) {
			return false
		}
		seen[key] = true
		i := slices.IndexFunc(items, func(i Item) bool { return i.Name == m.Name })
		if i < 0 {
			return false
		}
		v, ok := items[i].find(m.Version)
		if !ok || v.Digest == m.Digest || !slices.Contains(v.Publish, "task.requested") {
			return false
		}
	}
	return true
}

type taskRequest struct {
	Generation int64  `json:"generation"`
	Mission    string `json:"mission"`
}

var requestID = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$")

func taskMessage(m tongmun.Message) (taskRequest, bool) {
	var q taskRequest
	if m.Topic != "task.requested" || m.Kind != "command" || m.ReplyTo != nil || m.Recipient == nil || *m.Recipient != "trman" || !validTarget(m.Publisher) || !requestID.MatchString(m.ID) {
		return q, false
	}
	dec := json.NewDecoder(bytes.NewReader(m.Payload))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF || q.Generation < 1 || !validName.MatchString(q.Mission) {
		return q, false
	}
	return q, true
}
func missionFor(e event, q taskRequest, data []byte) (mission, bool) {
	if e.State != "running" || q.Generation != e.Generation || !slices.Contains(e.Release.Publish, "task.requested") {
		return mission{}, false
	}
	items, err := parseCatalog(data)
	var catalog struct{ Missions []mission }
	if err != nil || json.Unmarshal(data, &catalog) != nil || !permitted(items, e.Name, e.Release, "resume", e) {
		return mission{}, false
	}
	for _, m := range catalog.Missions {
		if m.Name == e.Name && m.Mission == q.Mission && m.Version == e.Release.Version {
			return m, true
		}
	}
	return mission{}, false
}

func dispatchTask(ctx context.Context, msg tongmun.Message) error {
	q, ok := taskMessage(msg)
	if !ok {
		return nil
	}
	err := locked(ctx, msg.Publisher, func(c *pgx.Conn, e event) error {
		raw, err := catalogBytes()
		if err != nil {
			return err
		}
		spec, ok := missionFor(e, q, raw)
		if !ok {
			return nil
		}
		id := msg.ID
		tag, err := c.Exec(ctx, `INSERT INTO trman.tasks(request_id,name,generation,mission,scope_hash,state) VALUES($1,$2,$3,$4,$5,'received') ON CONFLICT DO NOTHING`, id, e.Name, e.Generation, q.Mission, spec.hash())
		if err != nil || tag.RowsAffected() != 1 {
			return err
		}
		record := func(state string, version int64) error {
			tag, err := c.Exec(ctx, "UPDATE trman.tasks SET state=$2,policy_version=NULLIF($3::bigint,0) WHERE request_id=$1", id, state, version)
			if err != nil || tag.RowsAffected() != 1 {
				return unavailable()
			}
			return nil
		}
		return executeTask(ctx, e, id, spec, record, live, registration.Task, installer.Task)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}
func executeTask(ctx context.Context, e event, id string, s mission, record func(string, int64) error, a adapters, decide func(context.Context, string, string, string, string, int64) (int64, error), create func(context.Context, string, string, string, string, string, string) error) error {
	ok, err := a.connected(ctx, e.Name, e.Generation)
	if err != nil || !ok {
		return record("denied", 0)
	}
	// 현재 세대의 전체 주제도 같은 정책 서버에서 재확인한다.
	floor, err := a.confirm(ctx, e.Name, e.Generation, e.Release.Publish, e.Release.Subscribe)
	if err != nil || floor < 1 {
		return record("denied", 0)
	}
	version, err := decide(ctx, e.Name, s.Mission, s.hash(), id, e.Generation)
	if err != nil || version < floor {
		return record("denied", 0)
	}
	if err = record("authorized", version); err != nil {
		return err
	}
	run, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	err = create(run, e.Name, s.Image, s.Digest, s.CPU, s.Memory, fingerprint(id))
	if err != nil {
		return record("unknown", version)
	}
	return record("created", version)
}
