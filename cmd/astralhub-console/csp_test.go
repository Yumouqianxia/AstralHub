package main

import (
	"os"
	"strings"
	"testing"
)

func TestConsoleCSPDisallowsInlineScripts(t *testing.T) {
	raw, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	src := string(raw)
	if !strings.Contains(src, "script-src 'self';") {
		t.Fatal("expected strict script-src 'self' CSP policy in main.go")
	}
	if strings.Contains(src, "script-src 'self' 'unsafe-inline'") {
		t.Fatal("CSP must not allow 'unsafe-inline' in script-src after Vue 3 migration")
	}
}
