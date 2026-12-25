package registration

import (
	"context"
	"testing"
)

func TestNoDefaultDatabase(t *testing.T) {
	t.Setenv("PGDATABASE", "")
	if Apply(context.Background(), "install", "demo", 1, nil, nil) == nil {
		t.Fatal("설정 없이 등록")
	}
	if ok, err := Ready(context.Background(), "demo", 1); err == nil || ok {
		t.Fatal("설정 없이 접속 확인")
	}
}
