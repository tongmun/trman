package registry

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func testDigest(c string) string { return "sha256:" + strings.Repeat(c, 64) }

func testVersion(version, digest, deps string) string {
	return fmt.Sprintf(`{"version":%q,"image":"registry.example/demo","digest":%q,"resources":["cpu=250m","memory=256Mi"],"dependencies":[%s],"permissions":["read"],"publish":["demo.done"],"subscribe":["demo.ask"],"web":{"port":8080,"openapi_sha256":%q,"policy_sha256":%q}}`, version, digest, deps, testDigest("b"), testDigest("c"))
}

func testItem(name string, versions ...string) string {
	return fmt.Sprintf(`{"name":%q,"title":"Demo","description":"Synthetic","versions":[%s]}`, name, strings.Join(versions, ","))
}

func testCatalog(items ...string) string { return `{"items":[` + strings.Join(items, ",") + `]}` }

func TestParseCatalogValid(t *testing.T) {
	got, err := parseCatalog([]byte(testCatalog(testItem("demo", testVersion("1.0.0", testDigest("a"), "")))))
	if err != nil {
		t.Fatal(err)
	}
	want := []Item{{Name: "demo", Title: "Demo", Description: "Synthetic", Versions: []Version{{
		Web: webContract{8080, testDigest("b"), testDigest("c")}, Version: "1.0.0", Image: "registry.example/demo", Digest: testDigest("a"),
		Resources: []string{"cpu=250m", "memory=256Mi"}, Dependencies: []string{},
		Permissions: []string{"read"}, Publish: []string{"demo.done"}, Subscribe: []string{"demo.ask"},
	}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	// 가정: 의존성은 Item.Name으로 적는다. 순환 시험이 형식 오류로 통과하지 않게 하는 대조군.
	acyclic := testCatalog(testItem("a", testVersion("1.0.0", testDigest("a"), `"b"`)), testItem("b", testVersion("1.0.0", testDigest("b"), "")))
	if _, err := parseCatalog([]byte(acyclic)); err != nil {
		t.Fatalf("acyclic: %v", err)
	}
}

func TestParseCatalogInvalid(t *testing.T) {
	v := testVersion("1.0.0", testDigest("a"), "")
	valid := testCatalog(testItem("demo", v))
	for name, raw := range map[string]string{
		"empty":             "",
		"truncated":         `{"items":[`,
		"wrong type":        `{"items":"demo"}`,
		"trailing data":     valid + `{}`,
		"unknown top":       strings.Replace(valid, `{"items"`, `{"extra":1,"items"`, 1),
		"unknown item":      strings.Replace(valid, `{"name"`, `{"extra":1,"name"`, 1),
		"unknown version":   strings.Replace(valid, `{"version"`, `{"extra":1,"version"`, 1),
		"duplicate name":    testCatalog(testItem("demo", v), testItem("demo", testVersion("2.0.0", testDigest("b"), ""))),
		"duplicate version": testCatalog(testItem("demo", v, testVersion("1.0.0", testDigest("b"), ""))),
		"digest short":      testCatalog(testItem("demo", testVersion("1.0.0", "sha256:abc", ""))),
		"digest uppercase":  testCatalog(testItem("demo", testVersion("1.0.0", testDigest("A"), ""))),
		"digest non-hex":    testCatalog(testItem("demo", testVersion("1.0.0", testDigest("g"), ""))),
		"digest no prefix":  testCatalog(testItem("demo", testVersion("1.0.0", strings.Repeat("a", 64), ""))),
		"dependency cycle":  testCatalog(testItem("a", testVersion("1.0.0", testDigest("a"), `"b"`)), testItem("b", testVersion("1.0.0", testDigest("b"), `"a"`))),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseCatalog([]byte(raw)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
