package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestCNBSyncReleaseAndAnonymousManifests(t *testing.T) {
	var mu sync.Mutex
	uploaded := map[string][]byte{}
	confirmed := map[string]bool{}
	releases := map[string]cnbRelease{}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/cos/"):
			name := strings.TrimPrefix(r.URL.Path, "/cos/")
			if r.Header.Get("Authorization") != "" {
				t.Errorf("COS presigned PUT must not carry Authorization header")
			}
			data, _ := io.ReadAll(r.Body)
			mu.Lock()
			uploaded[name] = data
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			return

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/Yumouqianxia/AstralHub/-/releases/tags/"):
			tag := strings.TrimPrefix(r.URL.Path, "/Yumouqianxia/AstralHub/-/releases/tags/")
			mu.Lock()
			rel, ok := releases[tag]
			mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(rel)
			return

		case r.Method == http.MethodPost && r.URL.Path == "/Yumouqianxia/AstralHub/-/releases":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			tag, _ := req["tag_name"].(string)
			rel := cnbRelease{
				ID:          "rel-" + tag,
				TagName:     tag,
				Name:        req["name"].(string),
				Body:        req["body"].(string),
				Prerelease:  req["prerelease"].(bool),
				PublishedAt: "2026-12-06T12:00:00Z",
			}
			mu.Lock()
			releases[tag] = rel
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(rel)
			return

		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/asset-upload-url"):
			var req struct {
				AssetName string `json:"asset_name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"upload_url": srv.URL + "/cos/" + req.AssetName,
				"verify_url": srv.URL + "/verify/" + req.AssetName,
			})
			return

		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/verify/"):
			name := strings.TrimPrefix(r.URL.Path, "/verify/")
			mu.Lock()
			confirmed[name] = true
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			return

		case r.Method == http.MethodGet && r.URL.Path == "/Yumouqianxia/AstralHub/-/releases":
			mu.Lock()
			var list []cnbRelease
			for _, rel := range releases {
				list = append(list, rel)
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(list)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	dir := t.TempDir()
	exePath := filepath.Join(dir, "AstralHub_1.0.6_x64-setup.exe")
	sumsPath := filepath.Join(dir, "SHA256SUMS.txt")
	sigPath := filepath.Join(dir, "SHA256SUMS.txt.sig")
	_ = os.WriteFile(exePath, []byte("fake-setup-exe"), 0o600)
	_ = os.WriteFile(sumsPath, []byte("abc  AstralHub_1.0.6_x64-setup.exe\n"), 0o600)
	_ = os.WriteFile(sigPath, []byte("fake-sig\n"), 0o600)

	client := &cnbClient{
		apiBase:    srv.URL,
		webBase:    "https://cnb.cool",
		token:      "test-token",
		httpClient: srv.Client(),
	}
	err := client.syncRelease(
		context.Background(),
		"Yumouqianxia/AstralHub",
		"v1.0.6",
		"星枢 · AstralHub v1.0.6",
		"release notes",
		"main",
		false,
		[]string{exePath, sumsPath, sigPath},
		true,
	)
	if err != nil {
		t.Fatalf("syncRelease failed: %v", err)
	}

	for _, name := range []string{"AstralHub_1.0.6_x64-setup.exe", "SHA256SUMS.txt", "SHA256SUMS.txt.sig", "latest.json", "releases.json"} {
		if !confirmed[name] {
			t.Errorf("asset %s was not confirmed", name)
		}
	}
	var latest manifestRelease
	if err := json.Unmarshal(uploaded["latest.json"], &latest); err != nil {
		t.Fatalf("unmarshal latest.json: %v", err)
	}
	if latest.TagName != "v1.0.6" || len(latest.Assets) != 3 {
		t.Fatalf("unexpected latest.json: %+v", latest)
	}
	wantURL := "https://cnb.cool/Yumouqianxia/AstralHub/-/releases/download/v1.0.6/AstralHub_1.0.6_x64-setup.exe"
	if latest.Assets[0].BrowserDownloadURL != wantURL {
		t.Fatalf("download url = %q, want %q", latest.Assets[0].BrowserDownloadURL, wantURL)
	}
}
