package installer

import (
	"context"
	"net/http"
	"slices"
	"time"
)

// Managed는 대상 전용 네임스페이스에서 관리하는 배포의 존재를 확인한다.
func Managed(ctx context.Context, name string) (bool, error) {
	c, e := localClient()
	if e != nil {
		return false, e
	}
	state, e := c.inspect(ctx, name)
	return state[deployments] != nil, e
}

func (c *client) inspect(ctx context.Context, name string) (map[string]object, error) {
	if !allowedName(name) {
		return nil, errConfig
	}
	state := map[string]object{}
	for _, kind := range []string{accounts, certs, deployments} {
		obj, e := c.get(ctx, kind, name)
		if e != nil {
			return nil, e
		}
		state[kind] = obj
	}
	if sa := state[accounts]; sa != nil && sa["automountServiceAccountToken"] != false {
		return nil, ErrUnmanaged
	}
	if cert := state[certs]; cert != nil && !validCertificate(cert, name) {
		return nil, ErrUnmanaged
	}
	if state[deployments] == nil {
		empty, err := c.empty(ctx, name)
		if err != nil {
			return nil, err
		}
		if !empty {
			return nil, ErrUnmanaged
		}
	}
	return state, nil
}

// Apply는 승인 스냅샷을 대조한다. 중단·퇴역은 카탈로그에서 빠진 판에도 허용한다.
func Apply(ctx context.Context, action, name, version, image, digest string, values []string) error {
	c, e := localClient()
	if e != nil {
		return e
	}
	return c.apply(ctx, action, name, version, image, digest, values)
}

func (c *client) apply(ctx context.Context, action, name, version, image, digest string, values []string) error {
	if !allowedName(name) {
		return errConfig
	}
	switch action {
	case "stop", "retire":
		return c.stop(ctx, name)
	case "install", "update", "resume":
	default:
		return errConfig
	}
	r, e := catalog(name, version, image, digest)
	if e != nil || version == "" || !slices.Equal(values, r.Resources) {
		return errConfig
	}
	state, e := c.inspect(ctx, name)
	if e != nil {
		return e
	}
	d := state[deployments]
	want := deployment(name, r)
	if d == nil && action != "install" {
		return errConfig
	}
	same := matches(d, want)
	if d != nil && !same && action != "update" {
		return errConfig
	}
	if d != nil && !includes(section(d, "spec"), object{"strategy": section(want, "spec", "strategy"), "selector": section(want, "spec", "selector")}) {
		return ErrUnmanaged
	}
	if e = c.storage(ctx, name, r); e != nil {
		return e
	}
	running := same && integer(section(d, "spec"), "replicas") == 1
	if !running {
		if d != nil && !stopped(d) {
			return errPending
		}
		empty, e := c.empty(ctx, name)
		if e != nil {
			return e
		}
		if !empty {
			return errPending
		}
	}
	for _, kind := range []string{accounts, certs} {
		if state[kind] != nil {
			continue
		}
		body := serviceAccount(name)
		if kind == certs {
			body = certificate(name)
		}
		created, e := c.request(ctx, http.MethodPost, kind, name, body)
		if e != nil {
			return e
		}
		if !ours(created, name) || !includes(created, body) || kind == certs && !validCertificate(created, name) {
			return ErrUnmanaged
		}
	}
	if running {
		return nil
	}
	var applied object
	if d == nil {
		applied, e = c.request(ctx, http.MethodPost, deployments, name, want)
	} else {
		spec := object{"replicas": 1}
		spec["template"] = section(want, "spec", "template")
		applied, e = c.patch(ctx, name, d, spec)
	}
	if e != nil {
		return e
	}
	if !ours(applied, name) || !matches(applied, want) {
		return ErrUnmanaged
	}
	return nil
}

func (c *client) storage(ctx context.Context, name string, r release) error {
	values, _ := resources(r.Resources)
	size := storageSize(values["storage"])
	if size == 0 {
		return nil
	}
	pvc, e := c.get(ctx, claims, name)
	if e != nil {
		return e
	}
	value := text(section(pvc, "spec", "resources", "requests"), "storage")
	if text(section(pvc, "status"), "phase") != "Bound" || !memoryValue.MatchString(value) || storageSize(value) != size {
		return errConfig
	}
	return nil
}

func (c *client) patch(ctx context.Context, name string, d, spec object) (object, error) {
	version := text(section(d, "metadata"), "resourceVersion")
	ops := []object{{"op": "test", "path": "/metadata/resourceVersion", "value": version}}
	if template := section(spec, "template"); template != nil {
		ops = append(ops, object{"op": "replace", "path": "/spec/template", "value": template})
	}
	ops = append(ops, object{"op": "replace", "path": "/spec/replicas", "value": spec["replicas"]})
	return c.request(ctx, http.MethodPatch, deployments, name, ops)
}

func observed(d object) bool {
	g := integer(section(d, "metadata"), "generation")
	return g > 0 && integer(section(d, "status"), "observedGeneration") == g
}
func stopped(d object) bool {
	return observed(d) && integer(section(d, "spec"), "replicas") == 0 && integer(section(d, "status"), "replicas") <= 0
}
func (c *client) stop(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	d, e := c.get(ctx, deployments, name)
	if e != nil {
		return e
	}
	if d != nil && integer(section(d, "spec"), "replicas") != 0 {
		d, e = c.patch(ctx, name, d, object{"replicas": 0})
		if e != nil {
			return e
		}
		if !ours(d, name) {
			return ErrUnmanaged
		}
	}
	if err := c.clearTask(ctx, name, true); err != nil {
		return err
	}
	for {
		if d == nil || stopped(d) {
			empty, e := c.empty(ctx, name)
			if e != nil {
				return e
			}
			if empty {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errPending
		case <-time.After(500 * time.Millisecond):
		}
		d, e = c.get(ctx, deployments, name)
		if e != nil {
			return e
		}
	}
}

// Ready는 Kubernetes 상태와 인증서 발급을 확인한다. MsgMan 승인은 호출자가 뒤이어 처리한다.
func Ready(ctx context.Context, name, version, image, digest string, approved ...[]string) (bool, error) {
	c, e := localClient()
	if e != nil {
		return false, e
	}
	return c.ready(ctx, name, version, image, digest, approved...)
}
func (c *client) ready(ctx context.Context, name, version, image, digest string, approved ...[]string) (bool, error) {
	state, e := c.inspect(ctx, name)
	if e != nil {
		return false, e
	}
	d := state[deployments]
	if d == nil || state[accounts] == nil || !certReady(state[certs]) || !observed(d) {
		return false, nil
	}
	if version != text(section(d, "spec", "template", "metadata", "annotations"), versionKey) {
		return false, nil
	}
	// 재발행 후보가 카탈로그를 대체해도 실측 대상은 승인 장부의 원래 이미지다.
	// 배포·변경 경로에서는 언제나 catalog를 다시 확인한다.
	var r release
	switch len(approved) {
	case 0:
		r, e = catalog(name, version, image, digest)
		if e != nil {
			return false, e
		}
	case 1:
		if !allowedName(name) || version == "" || !imageRef.MatchString(image) || !digestRef.MatchString(digest) {
			return false, errConfig
		}
		if _, err := resources(approved[0]); err != nil {
			return false, err
		}
		r = release{Version: version, Image: image, Digest: digest, Resources: approved[0]}
	default:
		return false, errConfig
	}
	if !matches(d, deployment(name, r)) || integer(section(d, "spec"), "replicas") != 1 {
		return false, nil
	}
	for _, field := range []string{"replicas", "readyReplicas", "updatedReplicas", "availableReplicas"} {
		if integer(section(d, "status"), field) != 1 {
			return false, nil
		}
	}
	if e = c.storage(ctx, name, r); e != nil {
		return false, e
	}
	return true, nil
}
