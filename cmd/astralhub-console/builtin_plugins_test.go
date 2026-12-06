package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func createTestYNP(t *testing.T, dir, filename, pkgID, pkgVer, displayName string) string {
	t.Helper()
	full := filepath.Join(dir, filename)
	f, err := os.Create(full)
	if err != nil {
		t.Fatalf("create %s: %v", full, err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	w1, err := zw.Create("yotta-node-package.json")
	if err != nil {
		t.Fatalf("zip entry 1: %v", err)
	}
	_ = json.NewEncoder(w1).Encode(map[string]any{
		"format":         "yotta.node-package",
		"packageId":      pkgID,
		"packageVersion": pkgVer,
	})
	if displayName != "" {
		w2, err := zw.Create("yotta-plugin.json")
		if err != nil {
			t.Fatalf("zip entry 2: %v", err)
		}
		_ = json.NewEncoder(w2).Encode(map[string]any{
			"name": displayName,
		})
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return full
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.0", "1.1.0", -1},
		{"1.1.0", "1.0.9", 1},
		{"v1.2.0", "1.2.0", 0},
		{"1.1.0-alpha.1", "1.1.0", -1},
		{"2.0.0", "1.99.99", 1},
	}
	for _, tc := range cases {
		if got := compareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("compareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestEnsureBundledPluginsScenarios(t *testing.T) {
	const ppocrID = "https://local.yotta.plugin/ppocr/packages/ppocr/v1"
	dir := t.TempDir()
	ynpPath := createTestYNP(t, dir, "ppocr-1.1.0-windows-amd64.ynp", ppocrID, "1.1.0", "PP-OCRv6 轻量识字")

	var (
		mu             sync.Mutex
		installed      []yottaPluginView
		importedPaths  []string
		restartCounter int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/plugins":
			_ = json.NewEncoder(w).Encode(map[string]any{"plugins": installed})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/plugins/import":
			var req struct {
				Path string `json:"path"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			importedPaths = append(importedPaths, req.Path)
			installed = []yottaPluginView{{
				ID:              ppocrID,
				Name:            "PP-OCRv6 轻量识字",
				Version:         "1.1.0",
				Enabled:         true,
				Loaded:          false,
				RestartRequired: true,
			}}
			_ = json.NewEncoder(w).Encode(map[string]any{"plugins": installed})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	restartFn := func(context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		restartCounter++
		for i := range installed {
			installed[i].Loaded = true
			installed[i].RestartRequired = false
		}
		return nil
	}

	// 1. Blank Yotta -> imports bundled 1.1.0 and restarts once
	sum, err := ensureBundledPlugins(context.Background(), srv.URL, dir, restartFn, nil)
	if err != nil {
		t.Fatalf("blank install: %v", err)
	}
	if len(sum.Imported) != 1 || !sum.Restarted || restartCounter != 1 || len(importedPaths) != 1 || importedPaths[0] != ynpPath {
		t.Fatalf("unexpected blank install result: sum=%+v restarts=%d imported=%v", sum, restartCounter, importedPaths)
	}

	// 2. Already up-to-date and loaded -> complete no-op
	sum2, err := ensureBundledPlugins(context.Background(), srv.URL, dir, restartFn, nil)
	if err != nil {
		t.Fatalf("noop: %v", err)
	}
	if len(sum2.Imported) != 0 || sum2.Restarted || restartCounter != 1 || len(importedPaths) != 1 {
		t.Fatalf("expected no-op, got sum=%+v restarts=%d imported=%v", sum2, restartCounter, importedPaths)
	}

	// 3. Older installed version (1.0.0) -> upgrades to 1.1.0 and restarts
	mu.Lock()
	installed = []yottaPluginView{{ID: ppocrID, Name: "PP-OCRv6 轻量识字", Version: "1.0.0", Enabled: true, Loaded: true}}
	mu.Unlock()
	sum3, err := ensureBundledPlugins(context.Background(), srv.URL, dir, restartFn, nil)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if len(sum3.Imported) != 1 || !sum3.Restarted || restartCounter != 2 {
		t.Fatalf("expected upgrade + restart, got sum=%+v restarts=%d", sum3, restartCounter)
	}

	// 4. Newer user-installed version (1.2.0) -> never downgrades
	mu.Lock()
	installed = []yottaPluginView{{ID: ppocrID, Name: "PP-OCRv6 轻量识字", Version: "1.2.0", Enabled: true, Loaded: true}}
	mu.Unlock()
	sum4, err := ensureBundledPlugins(context.Background(), srv.URL, dir, restartFn, nil)
	if err != nil {
		t.Fatalf("newer check: %v", err)
	}
	if len(sum4.Imported) != 0 || sum4.Restarted || restartCounter != 2 {
		t.Fatalf("must not downgrade newer version, got sum=%+v restarts=%d", sum4, restartCounter)
	}
}
