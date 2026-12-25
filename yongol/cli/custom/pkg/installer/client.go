// Package installer는 승인한 단일 토문의 전용 네임스페이스에서만 동작한다.
package installer

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var (
	// ErrUnmanaged는 같은 이름에 다른 소유자의 자원이 있어 인수가 금지된 경우다.
	ErrUnmanaged = errors.New("TRMan 관리 밖의 자원")
	errConfig    = errors.New("TRMan 배포 설정 불일치")
	errAPI       = errors.New("Kubernetes 처리 실패")
	errConflict  = errors.New("Kubernetes 변경 충돌")
	errPending   = errors.New("기존 토문 종료 확인 대기")
)

type object = map[string]any
type client struct {
	base  string
	http  *http.Client
	token func() ([]byte, error)
}

const (
	accountPath = "/var/run/secrets/kubernetes.io/serviceaccount/"
	accounts    = "serviceaccounts"
	certs       = "certificates"
	deployments = "deployments"
	claims      = "persistentvolumeclaims"
	pods        = "pods"
)

func localClient() (*client, error) {
	pem, err := os.ReadFile(accountPath + "ca.crt")
	ca := x509.NewCertPool()
	if err != nil || !ca.AppendCertsFromPEM(pem) {
		return nil, errConfig
	}
	return &client{
		base:  "https://kubernetes.default.svc",
		token: func() ([]byte, error) { return os.ReadFile(accountPath + "token") },
		http: &http.Client{
			Transport:     &http.Transport{TLSClientConfig: &tls.Config{RootCAs: ca, MinVersion: tls.VersionTLS12}, DisableKeepAlives: true},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Timeout:       8 * time.Second,
		},
	}, nil
}

func section(obj object, keys ...string) object {
	for _, k := range keys {
		obj, _ = obj[k].(object)
	}
	return obj
}
func text(obj object, key string) string { s, _ := obj[key].(string); return s }
func rows(obj object, key string) []any  { r, _ := obj[key].([]any); return r }
func integer(obj object, key string) int64 {
	n, ok := obj[key].(json.Number)
	if !ok {
		return -1
	}
	i, e := n.Int64()
	if e != nil {
		return -1
	}
	return i
}

// 인증 자료와 원본 응답은 오류나 로그로 내보내지 않는다.
func (c *client) request(ctx context.Context, method, kind, name string, body any) (object, error) {
	return c.send(ctx, method, kind, name, body, false)
}

func (c *client) send(ctx context.Context, method, kind, name string, body any, task bool) (object, error) {
	group := "/api/v1"
	switch kind {
	case certs:
		group = "/apis/cert-manager.io/v1"
	case deployments:
		group = "/apis/apps/v1"
	case "services":
		if method != http.MethodGet || task {
			return nil, errConfig
		}
	case accounts, claims, pods:
	default:
		return nil, errConfig
	}
	path := group + "/namespaces/" + name + "/" + kind
	if method != http.MethodPost && kind != pods {
		path += "/" + name
	}
	if task && method != http.MethodPost {
		path += "/" + name + "-task"
	} else if kind == pods && !task {
		path += "?limit=1"
	}
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return nil, errConfig
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(data))
	if err != nil {
		return nil, errConfig
	}
	token, err := c.token()
	if err != nil || len(bytes.TrimSpace(token)) == 0 {
		return nil, errConfig
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	req.Header.Set("Accept", "application/json")
	if kind == pods && !task {
		req.Header.Set("Accept", "application/json;as=PartialObjectMetadataList;g=meta.k8s.io;v=v1")
	}
	if method == http.MethodPost || method == http.MethodDelete {
		req.Header.Set("Content-Type", "application/json")
	}
	if method == http.MethodPatch {
		req.Header.Set("Content-Type", "application/json-patch+json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errAPI
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 && method == http.MethodGet && (kind != pods || task) {
		return nil, nil
	}
	if resp.StatusCode == 409 {
		return nil, errConflict
	}
	if resp.StatusCode != 200 && resp.StatusCode != 201 && !(task && method == http.MethodDelete && resp.StatusCode == 202) {
		return nil, errAPI
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if err != nil || len(raw) > 2<<20 {
		return nil, errAPI
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var result object
	if dec.Decode(&result) != nil || result == nil || dec.Decode(new(any)) != io.EOF {
		return nil, errAPI
	}
	return result, nil
}

func (c *client) get(ctx context.Context, kind, name string) (object, error) {
	got, err := c.request(ctx, http.MethodGet, kind, name, nil)
	if err != nil || got == nil {
		return got, err
	}
	if !ours(got, name) {
		return nil, ErrUnmanaged
	}
	return got, nil
}

// 대상 네임스페이스는 해당 토문 전용이다. 종료 중인 파드도 남은 실행으로 취급한다.
func (c *client) empty(ctx context.Context, name string) (bool, error) {
	got, err := c.request(ctx, http.MethodGet, pods, name, nil)
	if err != nil {
		return false, err
	}
	items, ok := got["items"].([]any)
	if !ok {
		return false, errAPI
	}
	return len(items) == 0 && text(section(got, "metadata"), "continue") == "", nil
}
