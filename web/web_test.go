package web

import "testing"

func TestVersion(t *testing.T) {
	v := Version()
	if v == "" {
		t.Fatalf("expected non-empty version from package.json, got empty")
	}
	t.Logf("Embedded package.json version: %s", v)
}
