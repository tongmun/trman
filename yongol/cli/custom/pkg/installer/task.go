package installer

import (
	"context"
	"net/http"
	"regexp"
)

var taskHash = regexp.MustCompile("^[a-f0-9]{64}$")

// Task는 기존 서버를 복제하지 않고 별도 일회 이미지의 기본 진입점만 실행한다.
func Task(ctx context.Context, name, image, digest, cpu, memory, id string) error {
	c, e := localClient()
	if e != nil {
		return e
	}
	return c.task(ctx, name, image, digest, cpu, memory, id)
}
func (c *client) task(ctx context.Context, name, image, digest, cpu, memory, id string) error {
	if !allowedName(name) || !imageRef.MatchString(image) || !digestRef.MatchString(digest) || !cpuValue.MatchString(cpu) || !memoryValue.MatchString(memory) || !taskHash.MatchString(id) {
		return errConfig
	}
	if err := c.clearTask(ctx, name, false); err != nil {
		return err
	}
	limits := object{"cpu": cpu, "memory": memory}
	container := object{"name": "task", "image": image + "@" + digest, "resources": object{"requests": limits, "limits": limits},
		"securityContext": object{"readOnlyRootFilesystem": true, "allowPrivilegeEscalation": false, "capabilities": object{"drop": []any{"ALL"}}}}
	meta := object{"name": name + "-task", "namespace": name, "labels": object{app: name + "-task", owner: "trman"}, "annotations": object{"tongmun.com/request": id}}
	spec := object{"restartPolicy": "Never", "serviceAccountName": name, "automountServiceAccountToken": false, "enableServiceLinks": false, "containers": []any{container},
		"securityContext": object{"runAsNonRoot": true, "runAsUser": 65532, "runAsGroup": 65532, "seccompProfile": object{"type": "RuntimeDefault"}}}
	pod := object{"apiVersion": "v1", "kind": "Pod", "metadata": meta, "spec": spec}
	got, err := c.send(ctx, http.MethodPost, pods, name, pod, true)
	if err != nil {
		return err
	}
	if text(section(got, "metadata", "annotations"), "tongmun.com/request") != id || text(section(got, "metadata"), "uid") == "" {
		return errAPI
	}
	return nil
}

// 고정 이름 하나만 사용한다. 실행 중인 다른 임무는 교체하지 않는다.
func (c *client) clearTask(ctx context.Context, name string, stop bool) error {
	pod, err := c.send(ctx, http.MethodGet, pods, name, nil, true)
	if err != nil || pod == nil {
		return err
	}
	m := section(pod, "metadata")
	uid := text(m, "uid")
	if text(m, "namespace") != name || text(m, "name") != name+"-task" || text(section(m, "labels"), owner) != "trman" || text(section(m, "labels"), app) != name+"-task" || uid == "" || len(rows(m, "ownerReferences")) != 0 || !taskHash.MatchString(text(section(m, "annotations"), "tongmun.com/request")) {
		return ErrUnmanaged
	}
	phase := text(section(pod, "status"), "phase")
	if !stop && phase != "Succeeded" && phase != "Failed" {
		return errPending
	}
	if m["deletionTimestamp"] != nil {
		return errPending
	}
	_, err = c.send(ctx, http.MethodDelete, pods, name, object{"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": object{"uid": uid}}, true)
	return err
}
