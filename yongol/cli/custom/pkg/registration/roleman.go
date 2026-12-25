package registration

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"slices"
	"time"
)

const policyURL = "https://roleman.roleman.svc:8443/v1/workload-policy"

var errPolicy = errors.New("RoleMan 권한을 확정할 수 없습니다")

type Denial struct {
	Version int64
	At      time.Time
}

func (*Denial) Error() string { return "RoleMan이 권한을 거절했습니다" }

type request struct {
	Name       string   `json:"name"`
	Generation int64    `json:"generation"`
	Publish    []string `json:"publish"`
	Subscribe  []string `json:"subscribe"`
}
type grant struct {
	request
	Decision   string    `json:"decision"`
	Version    int64     `json:"version"`
	ValidUntil time.Time `json:"valid_until"`
}

// 갱신한 인증서와 CA는 다음 요청부터 읽는다. 웹 세션이나 외부 프록시를 사용하지 않는다.
func clientTLS() (*http.Client, error) {
	ca, err := os.ReadFile(os.Getenv("TRMAN_ROLEMAN_CA_FILE"))
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(ca) {
		return nil, errPolicy
	}
	pair, err := tls.LoadX509KeyPair(os.Getenv("TRMAN_ROLEMAN_CERT_FILE"), os.Getenv("TRMAN_ROLEMAN_KEY_FILE"))
	if err != nil {
		return nil, errPolicy
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13}}
	client := &http.Client{Transport: transport, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return client, nil
}

func authorize(ctx context.Context, q request) (grant, error) {
	client, err := clientTLS()
	if err != nil {
		return grant{}, err
	}
	defer client.CloseIdleConnections()
	return fetchGrant(ctx, client, q)
}

func fetchGrant(ctx context.Context, client *http.Client, q request) (grant, error) {
	data, err := post(ctx, client, policyURL, q)
	if err != nil {
		return grant{}, err
	}
	return checkGrant(q, data, time.Now())
}

func post(ctx context.Context, client *http.Client, url string, q any) ([]byte, error) {
	body, err := json.Marshal(q)
	if err != nil {
		return nil, errPolicy
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, errPolicy
	}
	r.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(r)
	if err != nil {
		return nil, errPolicy
	}
	defer resp.Body.Close()
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != 200 || media != "application/json" {
		return nil, errPolicy
	}
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, errPolicy
	}
	return data, nil
}

func checkGrant(q request, data []byte, now time.Time) (grant, error) {
	var g grant
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&g) != nil || dec.Decode(new(any)) != io.EOF || g.Name != q.Name || g.Generation != q.Generation ||
		g.Version <= 0 || g.Publish == nil || g.Subscribe == nil || g.ValidUntil.IsZero() {
		return grant{}, errPolicy
	}
	if g.Decision == "deny" && len(g.Publish) == 0 && len(g.Subscribe) == 0 {
		return grant{}, &Denial{Version: g.Version, At: g.ValidUntil}
	}
	if g.Decision != "allow" || !g.ValidUntil.After(now) || g.ValidUntil.After(now.Add(65*time.Second)) ||
		!slices.Equal(g.Publish, q.Publish) || !slices.Equal(g.Subscribe, q.Subscribe) {
		return grant{}, errPolicy
	}
	return g, nil
}
