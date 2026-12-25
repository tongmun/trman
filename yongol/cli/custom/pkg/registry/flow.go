package registry

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	tm "github.com/tangine/tangine/go/pkg/tangine"
	"trman/internal/tangdown/cli/services/policy"
	"trman/pkg/installer"
	"trman/pkg/registration"
)

type adapters struct {
	releaseKey string
	web        func(context.Context, event) status
	confirm    func(context.Context, string, int64, []string, []string) (int64, error)
	managed    func(context.Context, string) (bool, error)
	deploy     func(context.Context, string, string, string, string, string, []string) error
	pod        func(context.Context, string, string, string, string, ...[]string) (bool, error)
	register   func(context.Context, string, string, int64, []string, []string) error
	connected  func(context.Context, string, int64) (bool, error)
}

var live = adapters{officialKey, observeWeb, registration.Confirm, installer.Managed, installer.Apply, installer.Ready, registration.Apply, registration.Ready}

type status struct {
	state, stage, reason string
	ready                bool
}

func (s status) output(rev int64) map[string]any {
	return map[string]any{"state": s.state, "stage": s.stage, "reason": s.reason, "ready": s.ready, "revision": rev}
}

// GET은 관측만 한다. 승인된 실행 의도와 현재 연결 여부는 독립적이다.
func (a adapters) observe(ctx context.Context, name string, e event) status {
	s := a.runtime(ctx, name, e)
	if !s.ready {
		return s
	}
	return a.web(ctx, e)
}
func (a adapters) runtime(ctx context.Context, name string, e event) status {
	managed, err := a.managed(ctx, name)
	if errors.Is(err, installer.ErrUnmanaged) || e.Revision == 0 && managed {
		return status{"unmanaged", "ownership", "관리 대상이 아닌 자원입니다", false}
	}
	if err != nil {
		return status{"unknown", "ownership", "실행 상태를 확인하지 못했습니다", false}
	}
	if e.Revision == 0 {
		return status{state: "absent"}
	}
	if e.State != "running" {
		return status{e.State, e.Stage, e.Reason, false}
	}
	ok, err := a.pod(ctx, name, e.Release.Version, e.Release.Image, e.Release.Digest, e.Release.Resources)
	if err != nil {
		return status{"pending", "deployment", "파드 상태 조회 실패", false}
	}
	if !managed || !ok {
		return status{"pending", "deployment", "파드와 인증서 준비 확인 대기", false}
	}
	ok, err = a.connected(ctx, name, e.Generation)
	if err != nil {
		return status{"pending", "registration", "등록 상태 조회 실패", false}
	}
	if !ok {
		return status{"pending", "registration", "등록과 연결 확인 대기", false}
	}
	return status{"active", "ready", "", true}
}

// 허용 목록에서 사라진 판도 기존 승인 기록으로 정지와 퇴역은 가능해야 한다.
func review(items []Item, entries map[string]event) []Item {
	out := slices.Clone(items)
	for name, e := range entries {
		idx := slices.IndexFunc(out, func(i Item) bool { return i.Name == name })
		if idx < 0 {
			out = append(out, Item{name, name, "기존 승인 기록", []Version{e.Release}})
			continue
		}
		i := &out[idx]
		i.Versions = slices.Clone(i.Versions)
		j := slices.IndexFunc(i.Versions, func(v Version) bool { return v.Version == e.Release.Version })
		if j < 0 {
			i.Versions = append(i.Versions, e.Release)
		} else {
			i.Versions[j] = e.Release
		}
	}
	return out
}

type reviewedVersion struct {
	Version
	Approval string `json:"approval"`
}

func process(ctx context.Context, actor string, items []Item, entries map[string]event, cmd *command, a adapters, save func(event) error) (map[string]any, error) {
	hash := fingerprint(items)
	seen := map[string]status{}
	runtime := map[string]status{}
	reviewed := review(items, entries)
	installed := map[string]string{}
	for _, i := range reviewed {
		e := entries[i.Name]
		s := a.runtime(ctx, i.Name, e)
		runtime[i.Name] = s
		if s.ready {
			s = a.web(ctx, e)
		}
		seen[i.Name] = s
		if runtime[i.Name].ready && e.State == "running" && e.Generation > 0 && e.Approval != "" {
			installed[i.Name] = e.Release.Version
		}
	}
	list := make([]any, 0, len(reviewed))
	checked := false
	var replacement *Version
	for _, i := range reviewed {
		e := entries[i.Name]
		s := seen[i.Name]
		row := s.output(e.Revision)
		row["generation"] = e.Generation
		versions := make([]reviewedVersion, 0, len(i.Versions))
		for _, v := range i.Versions {
			mark := fingerprint(hash, actor, i.Name, v, e.Revision)
			if e.Revision > 0 && v.Version != e.Release.Version {
				mark = officialApproval(a.releaseKey, e, v, installed, mark)
				if mark == "" {
					continue
				}
			}
			if cmd != nil && cmd.Name == i.Name && cmd.Version == v.Version && cmd.Approval == mark {
				checked = true
			}
			versions = append(versions, reviewedVersion{v, mark})
		}
		row["name"], row["title"], row["description"] = i.Name, i.Title, i.Description
		row["versions"], row["version"] = versions, e.Release.Version
		// 같은 판의 기존 승인과 재발행 검토는 별개의 지문을 사용한다.
		if r, ok := a.reissue(items, e, installed, hash, actor); ok {
			row["reissue"] = r
			if cmd != nil && cmd.Action == "update" && cmd.Name == i.Name && cmd.Version == r.Version.Version && cmd.Approval == r.Approval {
				replacement = &r.Version
				checked = true
			}
		}
		list = append(list, row)
	}
	if cmd == nil {
		return map[string]any{"items": list}, nil
	}
	old := entries[cmd.Name]
	idx := slices.IndexFunc(reviewed, func(i Item) bool { return i.Name == cmd.Name })
	if idx < 0 {
		return nil, conflict()
	}
	v, found := reviewed[idx].find(cmd.Version)
	if !found {
		return nil, conflict()
	}
	if replacement != nil {
		v = *replacement
	}
	removing := cmd.Action == "stop" || cmd.Action == "retire"
	allowed := removing && reflect.DeepEqual(old.Release, v)
	if !removing {
		allowed = permitted(items, cmd.Name, v, cmd.Action, old)
	}
	state := seen[cmd.Name].state
	if state == "pending" && old.State == "running" && strings.HasPrefix(seen[cmd.Name].stage, "web_") {
		state = "unbound"
	}
	// 정지시키는 업데이트에도 역방향 의존성 검사를 적용한다.
	deps := independent(cmd.Name, v, entries, runtime, removing)
	if cmd.Action == "update" {
		deps = deps && independent(cmd.Name, v, entries, runtime, true)
	}
	if old.Action == "retire" && cmd.Action != "retire" {
		allowed = false
	}
	facts := map[string]any{
		"transition": state + "/" + cmd.Action,
		"admin":      actor != "", "confirmed": cmd.Confirmed,
		"reviewed": checked,
		"current":  cmd.Revision == old.Revision, "allowed": allowed,
		"dependencies": deps,
		"ownership":    state != "unknown" && state != "unmanaged",
	}
	tc := tm.NewContext()
	tc.Set("change", facts)
	verdict, _ := policy.CheckingSeungin(tc, nil)
	if !(verdict > 0) {
		return nil, conflict()
	}
	next := event{Name: cmd.Name, Revision: old.Revision + 1, Action: cmd.Action, Actor: actor, Approval: cmd.Approval, Release: v, State: "pending"}
	next.Generation = next.Revision * 2
	if next.Action == "retire" && old.Action == "retire" {
		next.Generation = old.Generation
	}
	if err := a.execute(ctx, old, &next, save); err != nil {
		return nil, unavailable()
	}
	return a.observe(ctx, cmd.Name, next).output(next.Revision), nil
}

func permitted(items []Item, name string, v Version, action string, old event) bool {
	n := slices.IndexFunc(items, func(i Item) bool { return i.Name == name })
	if n < 0 {
		return false
	}
	candidate, ok := items[n].find(v.Version)
	if !ok || !reflect.DeepEqual(candidate, v) {
		return false
	}
	switch action {
	case "install":
		return old.Revision == 0
	case "resume":
		return reflect.DeepEqual(old.Release, v)
	case "update":
		return isUpdate(old.Release, v)
	}
	return false
}

func independent(name string, v Version, entries map[string]event, seen map[string]status, removing bool) bool {
	if removing {
		for _, e := range entries {
			if (e.State == "running" || e.State == "pending") && slices.Contains(e.Release.Dependencies, name) {
				return false
			}
		}
		return true
	}
	for _, dep := range v.Dependencies {
		if !seen[dep].ready {
			return false
		}
	}
	return true
}

func (a adapters) execute(ctx context.Context, old event, e *event, save func(event) error) error {
	type step struct {
		stage, reason string
		apply         func() error
	}
	var steps []step
	register := func(action string, generation int64, v Version) func() error {
		return func() error { return a.register(ctx, action, e.Name, generation, v.Publish, v.Subscribe) }
	}
	deploy := func(action string, v Version) func() error {
		return func() error { return a.deploy(ctx, action, e.Name, v.Version, v.Image, v.Digest, v.Resources) }
	}
	switch e.Action {
	case "retire", "stop":
		steps = []step{{"revoke", "메시지 권한 회수 실패", register(e.Action, e.Generation, e.Release)}, {"stop", "실행 정지 실패", deploy(e.Action, e.Release)}}
	case "update":
		steps = []step{{"revoke", "기존 권한 회수 실패", register("stop", e.Generation-1, old.Release)}, {"stop", "이전 판 정지 실패", deploy("stop", old.Release)}}
	}
	if e.Action != "stop" && e.Action != "retire" {
		deployOp, registerOp := e.Action, e.Action
		// 중간 실패 뒤 명시적으로 정지한 건도 같은 승인판을 검토하고 재개할 수 있다.
		// 기존 배포가 없으면 새로 만들고, 있으면 멈춘 배포만 같은 사양으로 맞춘다.
		if e.Action == "resume" {
			exists, err := a.managed(ctx, e.Name)
			if err != nil {
				return err
			}
			deployOp, registerOp = "install", "install"
			if exists {
				deployOp = "update"
			}
		}
		steps = append(steps, step{"policy", "RoleMan 사전 확인 실패", func() error {
			_, err := a.confirm(ctx, e.Name, e.Generation, e.Release.Publish, e.Release.Subscribe)
			return err
		}}, step{"deployment", "승인한 배포 반영 실패", deploy(deployOp, e.Release)}, step{"registration", "RoleMan 권한 확정 또는 MsgMan 등록 실패", register(registerOp, e.Generation, e.Release)})
	}
	for _, s := range steps {
		e.Stage = s.stage
		if err := save(*e); err != nil {
			return err
		}
		if err := s.apply(); err != nil {
			e.State, e.Reason = "failed", s.reason
			return save(*e)
		}
	}
	e.Stage, e.State = "applied", "running"
	if e.Action == "stop" {
		e.State = "stopped"
	}
	if e.Action == "retire" {
		e.State = "retired"
	}
	return save(*e)
}
