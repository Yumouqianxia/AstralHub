package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"astralhub.local/astralhub/internal/console"
)

func TestCompareSemverAndNormalizeRepo(t *testing.T) {
	if compareSemver("v0.2.0", "0.1.9") <= 0 {
		t.Fatal("expected 0.2.0 > 0.1.9")
	}
	if compareSemver("0.1.10", "0.1.2") <= 0 {
		t.Fatal("expected 0.1.10 > 0.1.2")
	}
	if compareSemver("0.2.0", "0.2.0-beta.1") <= 0 {
		t.Fatal("expected stable > prerelease")
	}
	if compareSemver("v0.1.3", "0.1.3") != 0 {
		t.Fatal("expected v0.1.3 == 0.1.3")
	}
	if got := normalizeRepoSlug("https://github.com/Alice/AstralHub.git/"); got != "Alice/AstralHub" {
		t.Fatalf("unexpected repo slug: %q", got)
	}
}

func TestUpdaterChecksDownloadsAndVerifiesSHA256(t *testing.T) {
	payload := []byte("fake-nsis-installer-payload-for-test")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/alice/astralhub/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "v0.2.0",
				"name":         "AstralHub v0.2.0",
				"body":         "内置新版 Yotta 引擎",
				"published_at": "2026-12-06T00:00:00Z",
				"html_url":     "https://github.com/alice/astralhub/releases/tag/v0.2.0",
				"assets": []map[string]any{
					{
						"name":                 "AstralHub_0.2.0_x64-setup.exe",
						"size":                 len(payload),
						"browser_download_url": srv.URL + "/dl/AstralHub_0.2.0_x64-setup.exe",
					},
					{
						"name":                 "SHA256SUMS.txt",
						"size":                 120,
						"browser_download_url": srv.URL + "/dl/SHA256SUMS.txt",
					},
				},
			})
		case "/dl/SHA256SUMS.txt":
			_, _ = w.Write([]byte(hexSum + "  AstralHub_0.2.0_x64-setup.exe\n"))
		case "/dl/AstralHub_0.2.0_x64-setup.exe":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	hub, err := console.NewHub(filepath.Join(dir, "hub.json"), "", "0.1.3")
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	u, err := newUpdater(filepath.Join(dir, "updater.json"), "0.1.3", hub, nil)
	if err != nil {
		t.Fatalf("newUpdater: %v", err)
	}
	u.apiBase = srv.URL
	if err := u.saveConfig(updaterConfig{Repo: "alice/astralhub", AutoCheck: true}); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}

	st, err := u.check(context.Background())
	if err != nil {
		t.Fatalf("check failed: %v", err)
	}
	if !st.HasUpdate || st.State != "available" || st.Release == nil || st.Release.SHA256 != hexSum {
		t.Fatalf("unexpected check status: %+v", st)
	}

	if _, err := u.startDownload(); err != nil {
		t.Fatalf("startDownload: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		u.mu.Lock()
		cur := u.status
		u.mu.Unlock()
		if cur.State == "ready" {
			got, err := os.ReadFile(cur.DownloadedPath)
			if err != nil || string(got) != string(payload) {
				t.Fatalf("downloaded payload mismatch: err=%v len=%d", err, len(got))
			}
			_ = os.Remove(cur.DownloadedPath)
			return
		}
		if cur.State == "error" {
			t.Fatalf("download failed: %s", cur.Message)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timed out waiting for updater download")
}
