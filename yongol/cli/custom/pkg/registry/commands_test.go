package registry

import (
	"reflect"
	"testing"
)

func TestReadStatusContract(t *testing.T) {
	spec := statusCommand()
	if spec["operationId"] != "ReadStatus" || spec["path"] != "/api/trman/commands/status" || !reflect.DeepEqual(spec["parameters"], []string{"service"}) {
		t.Fatal("command discovery")
	}
	want := map[string]string{"service": "string", "version": "string", "state": "string", "stage": "string", "revision": "integer", "ready": "boolean"}
	if !reflect.DeepEqual(spec["output"], want) {
		t.Fatal("output schema")
	}
	e := event{Name: "demo", Revision: 2, Actor: "private", Approval: "private", Reason: "private", Release: Version{Version: "v1", Image: "private"}}
	s := summaryOf(e, status{state: "pending", stage: "registration", reason: "private"})
	if !reflect.DeepEqual(s, map[string]any{"service": "demo", "version": "v1", "state": "pending", "stage": "registration", "revision": int64(2), "ready": false}) {
		t.Fatal("unexpected fields")
	}
}
func TestStatusTarget(t *testing.T) {
	for _, raw := range []string{"", "service=", "service=trman", "service=demo&service=demo", "service=demo&approval=1", "service=demo%2Ftest", "service=%zz"} {
		if _, err := statusTarget(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	if name, err := statusTarget("service=frontman"); err != nil || name != "frontman" {
		t.Fatal(err)
	}
}
