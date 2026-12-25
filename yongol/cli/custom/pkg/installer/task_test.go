package installer

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSingleTask(t *testing.T) {
	var pod object
	var created int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && pod == nil {
			w.WriteHeader(404)
			return
		}
		if r.Method == "POST" {
			created++
			if r.URL.Path != "/api/v1/namespaces/demo/pods" || json.NewDecoder(r.Body).Decode(&pod) != nil {
				t.Error("path")
			}
			section(pod, "metadata")["uid"] = "test-uid"
			spec := section(pod, "spec")
			c := rows(spec, "containers")[0].(object)
			if spec["volumes"] != nil || spec["restartPolicy"] != "Never" || spec["automountServiceAccountToken"] != false || c["command"] != nil || c["env"] != nil || c["args"] != nil {
				t.Error("task isolation")
			}
		}
		if r.Method == "DELETE" {
			var opts object
			if r.URL.Path != "/api/v1/namespaces/demo/pods/demo-task" || json.NewDecoder(r.Body).Decode(&opts) != nil || section(opts, "preconditions")["uid"] != "test-uid" {
				t.Error("uid")
			}
			pod = nil
			json.NewEncoder(w).Encode(object{})
			return
		}
		json.NewEncoder(w).Encode(pod)
	}))
	defer server.Close()
	c := client{server.URL, server.Client(), func() ([]byte, error) { return []byte("synthetic"), nil }}
	run := func() error {
		return c.task(t.Context(), "demo", "registry.example/task", "sha256:"+strings.Repeat("b", 64), "100m", "128Mi", strings.Repeat("c", 64))
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if run() != errPending || created != 1 {
		t.Fatal("duplicate")
	}
	if c.clearTask(t.Context(), "demo", true) != nil || pod != nil {
		t.Fatal("stop")
	}
}
