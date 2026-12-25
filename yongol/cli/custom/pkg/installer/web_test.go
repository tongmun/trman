package installer

import (
	"encoding/json"
	"testing"
)

func TestWebService(t *testing.T) {
	m := meta("demo")
	m["resourceVersion"] = "8"
	spec := object{"type": "ClusterIP", "clusterIP": "10.0.0.1", "selector": section(meta("demo"), "labels"), "ports": []any{object{"protocol": "TCP", "port": json.Number("8080"), "targetPort": json.Number("8080")}}}
	s := object{"metadata": m, "spec": spec}
	if !serviceMatches(s, "demo", 8080) || serviceMatches(s, "demo", 443) || serviceMatches(s, "other", 8080) {
		t.Fatal("contract")
	}
	for k, v := range (object{"type": "NodePort", "clusterIP": "None", "selector": object{app: "demo"}, "externalIPs": []any{"127.0.0.1"}, "publishNotReadyAddresses": true}) {
		old := spec[k]
		spec[k] = v
		if serviceMatches(s, "demo", 8080) {
			t.Fatalf("mismatch %s", k)
		}
		spec[k] = old
	}
}
