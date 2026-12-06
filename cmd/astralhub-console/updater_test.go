package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"astralhub.local/astralhub/internal/console"
)

func TestCompareSemverAndWhitelist(t *testing.T) {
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

	dir := t.TempDir()
	hub, _ := console.NewHub(filepath.Join(dir, "hub.json"), "", "1.0.4")
	u, err := newUpdater(filepath.Join(dir, "updater.json"), "1.0.4", hub, nil)
	if err != nil {
		t.Fatalf("newUpdater: %v", err)
	}

	// Whitelisted HTTPS domains pass; HTTP or third-party domains fail
	if !u.isAllowedDownloadURL("https://github.com/Yumouqianxia/AstralHub/releases/download/v1.0.5/AstralHub_1.0.5_x64-setup.exe") {
		t.Fatal("expected official github.com HTTPS URL to be allowed")
	}
	if !u.isAllowedDownloadURL("https://release-assets.githubusercontent.com/github-production-release-asset/foo") {
		t.Fatal("expected GitHub release CDN HTTPS URL to be allowed")
	}
	if u.isAllowedDownloadURL("http://github.com/Yumouqianxia/AstralHub/releases/download/v1.0.5/setup.exe") {
		t.Fatal("expected plain HTTP URL to be rejected")
	}
	if u.isAllowedDownloadURL("https://evil-mirror.example.com/AstralHub_1.0.5_x64-setup.exe") {
		t.Fatal("expected untrusted third-party mirror domain to be rejected")
	}
	if !u.isAllowedDownloadURL("https://cnb.cool/Yumouqianxia/AstralHub/-/releases/download/v1.0.6/AstralHub_1.0.6_x64-setup.exe") {
		t.Fatal("expected official cnb.cool HTTPS URL to be allowed")
	}
	if err := u.saveConfig(updaterConfig{Channel: "evil-mirror", AutoCheck: true}); err == nil {
		t.Fatal("expected unknown channel to be rejected")
	}
	if err := u.saveConfig(updaterConfig{Channel: channelCNB, AutoCheck: true}); err != nil {
		t.Fatalf("expected configured official CNB channel to be accepted: %v", err)
	}
	u.cnbBaseURL = ""
	if err := u.saveConfig(updaterConfig{Channel: channelCNB, AutoCheck: true}); err == nil {
		t.Fatal("expected unconfigured CNB channel to be rejected")
	}
}

func TestUpdaterEnforcesEd25519AndSHA256(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	_, attackerPriv, _ := ed25519.GenerateKey(rand.Reader)

	payload := []byte("signed-official-nsis-installer-payload")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])
	sumsBody := []byte(hexSum + "  AstralHub_1.0.5_x64-setup.exe\n")
	validSig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sumsBody)) + "\n")
	forgedSig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(attackerPriv, sumsBody)) + "\n")

	mode := "valid"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/Yumouqianxia/AstralHub/releases/latest":
			assets := []map[string]any{
				{
					"name":                 "AstralHub_1.0.5_x64-setup.exe",
					"size":                 len(payload),
					"browser_download_url": srv.URL + "/dl/AstralHub_1.0.5_x64-setup.exe",
				},
				{
					"name":                 "SHA256SUMS.txt",
					"size":                 len(sumsBody),
					"browser_download_url": srv.URL + "/dl/SHA256SUMS.txt",
				},
			}
			if mode != "missing_sig" {
				assets = append(assets, map[string]any{
					"name":                 "SHA256SUMS.txt.sig",
					"size":                 len(validSig),
					"browser_download_url": srv.URL + "/dl/SHA256SUMS.txt.sig",
				})
			}
			tag := "v1.0.5"
			if mode == "up_to_date_legacy" {
				tag = "v1.0.4"
				assets = assets[:1] // simulate legacy release with no sig
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     tag,
				"name":         "AstralHub " + tag,
				"body":         "## 更新日志\n- 强化签名校验",
				"published_at": "2026-12-06T00:00:00Z",
				"html_url":     "https://github.com/Yumouqianxia/AstralHub/releases/tag/" + tag,
				"assets":       assets,
			})
		case "/dl/SHA256SUMS.txt":
			_, _ = w.Write(sumsBody)
		case "/dl/SHA256SUMS.txt.sig":
			if mode == "forged_sig" {
				_, _ = w.Write(forgedSig)
			} else {
				_, _ = w.Write(validSig)
			}
		case "/dl/AstralHub_1.0.5_x64-setup.exe":
			if mode == "tampered_exe" {
				_, _ = w.Write([]byte("hijacked-malware-binary"))
			} else {
				_, _ = w.Write(payload)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	newTestUpdater := func() *updater {
		dir := t.TempDir()
		hub, err := console.NewHub(filepath.Join(dir, "hub.json"), "", "1.0.4")
		if err != nil {
			t.Fatalf("NewHub: %v", err)
		}
		u, err := newUpdater(filepath.Join(dir, "updater.json"), "1.0.4", hub, nil)
		if err != nil {
			t.Fatalf("newUpdater: %v", err)
		}
		u.apiBase = srv.URL
		u.status.Config.Channel = channelGitHub
		u.allowTestURLs = true
		u.trustedPubKeys = []ed25519.PublicKey{pub}
		return u
	}

	// 1. Legacy release that is NOT newer cleanly reports up_to_date
	mode = "up_to_date_legacy"
	uLegacy := newTestUpdater()
	st, err := uLegacy.check(context.Background())
	if err != nil || st.State != "up_to_date" || st.HasUpdate {
		t.Fatalf("expected up_to_date for same version, got st=%+v err=%v", st, err)
	}

	// 1b. IncludePrerelease skips internal non-installer releases like runtime-deps-v1
	uPre := newTestUpdater()
	preSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/Yumouqianxia/AstralHub/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"tag_name":   "runtime-deps-v1",
					"prerelease": true,
					"assets": []map[string]any{
						{"name": "yotta-runtime-windows-amd64.zip", "browser_download_url": "https://github.com/Yumouqianxia/AstralHub/releases/download/runtime-deps-v1/yotta-runtime-windows-amd64.zip"},
					},
				},
				{
					"tag_name":   "v1.0.4",
					"prerelease": false,
					"assets": []map[string]any{
						{"name": "AstralHub_1.0.4_x64-setup.exe", "browser_download_url": "https://github.com/Yumouqianxia/AstralHub/releases/download/v1.0.4/AstralHub_1.0.4_x64-setup.exe"},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer preSrv.Close()
	uPre.apiBase = preSrv.URL
	if err := uPre.saveConfig(updaterConfig{Channel: channelGitHub, AutoCheck: true, IncludePrerelease: true}); err != nil {
		t.Fatalf("saveConfig prerelease: %v", err)
	}
	stPre, err := uPre.check(context.Background())
	if err != nil || stPre.State != "up_to_date" || stPre.Release == nil || stPre.Release.TagName != "v1.0.4" {
		t.Fatalf("expected prerelease check to skip runtime-deps-v1 and pick v1.0.4, got st=%+v err=%v", stPre, err)
	}

	// 2. Missing signature file MUST fail closed
	mode = "missing_sig"
	uNoSig := newTestUpdater()
	if _, err := uNoSig.check(context.Background()); err == nil || !strings.Contains(err.Error(), "SHA256SUMS.txt.sig") {
		t.Fatalf("expected missing signature error, got %v", err)
	}

	// 3. Forged signature (signed by attacker key) MUST fail closed
	mode = "forged_sig"
	uForged := newTestUpdater()
	if _, err := uForged.check(context.Background()); err == nil || !strings.Contains(err.Error(), "Ed25519") {
		t.Fatalf("expected forged signature rejection, got %v", err)
	}

	// 4. Tampered exe after valid signature MUST fail SHA-256 verification and abort
	mode = "tampered_exe"
	uTampered := newTestUpdater()
	if _, err := uTampered.check(context.Background()); err != nil {
		t.Fatalf("check should succeed before tampered exe download: %v", err)
	}
	if _, err := uTampered.startDownload(); err != nil {
		t.Fatalf("startDownload: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		uTampered.mu.Lock()
		cur := uTampered.status
		uTampered.mu.Unlock()
		if cur.State == "error" {
			if !strings.Contains(cur.Message, "SHA-256") {
				t.Fatalf("expected SHA-256 mismatch error, got %q", cur.Message)
			}
			break
		}
		if cur.State == "ready" {
			t.Fatal("tampered exe must NEVER reach ready state")
		}
		time.Sleep(30 * time.Millisecond)
	}

	// 5. Valid signed release downloads and verifies cleanly
	mode = "valid"
	uValid := newTestUpdater()
	st, err = uValid.check(context.Background())
	if err != nil {
		t.Fatalf("valid check failed: %v", err)
	}
	if !st.HasUpdate || st.State != "available" || st.Release == nil || !st.Release.Verified || st.Release.SHA256 != hexSum {
		t.Fatalf("unexpected verified check status: %+v", st)
	}
	if _, err := uValid.startDownload(); err != nil {
		t.Fatalf("startDownload: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		uValid.mu.Lock()
		cur := uValid.status
		uValid.mu.Unlock()
		if cur.State == "ready" {
			got, err := os.ReadFile(cur.DownloadedPath)
			if err != nil || string(got) != string(payload) {
				t.Fatalf("downloaded payload mismatch: err=%v len=%d", err, len(got))
			}
			_ = os.Remove(cur.DownloadedPath)
			return
		}
		if cur.State == "error" {
			t.Fatalf("valid download failed: %s", cur.Message)
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("timed out waiting for valid updater download")
}

func TestUpdaterCNBChannelAnonymousManifestAndVerification(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	payload := []byte("cnb-signed-installer-payload-v1.0.7")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])
	sumsTxt := hexSum + "  AstralHub_1.0.7_x64-setup.exe\n"
	validSig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(sumsTxt))) + "\n"

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/-/releases/download/latest-meta/latest.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "v1.0.7",
				"name":         "星枢 · AstralHub v1.0.7",
				"body":         "CNB fast mirror test",
				"prerelease":   false,
				"published_at": "2026-12-06T12:00:00Z",
				"html_url":     "https://cnb.cool/Yumouqianxia/AstralHub/-/releases/tag/v1.0.7",
				"assets": []map[string]any{
					{"name": "AstralHub_1.0.7_x64-setup.exe", "size": len(payload), "browser_download_url": srv.URL + "/-/releases/download/v1.0.7/AstralHub_1.0.7_x64-setup.exe"},
					{"name": "SHA256SUMS.txt", "size": len(sumsTxt), "browser_download_url": srv.URL + "/-/releases/download/v1.0.7/SHA256SUMS.txt"},
					{"name": "SHA256SUMS.txt.sig", "size": len(validSig), "browser_download_url": srv.URL + "/-/releases/download/v1.0.7/SHA256SUMS.txt.sig"},
				},
			})
		case "/-/releases/download/v1.0.7/SHA256SUMS.txt":
			_, _ = w.Write([]byte(sumsTxt))
		case "/-/releases/download/v1.0.7/SHA256SUMS.txt.sig":
			_, _ = w.Write([]byte(validSig))
		case "/-/releases/download/v1.0.7/AstralHub_1.0.7_x64-setup.exe":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u, err := newUpdater(filepath.Join(t.TempDir(), "updater.json"), "1.0.6", nil, nil)
	if err != nil {
		t.Fatalf("newUpdater: %v", err)
	}
	u.cnbBaseURL = srv.URL + "/-/releases/download"
	u.trustedPubKeys = []ed25519.PublicKey{pub}
	u.allowTestURLs = true
	if err := u.saveConfig(updaterConfig{Channel: channelCNB, AutoCheck: true}); err != nil {
		t.Fatalf("saveConfig(cnb): %v", err)
	}

	st, err := u.check(context.Background())
	if err != nil {
		t.Fatalf("CNB check failed: %v", err)
	}
	if !st.HasUpdate || st.State != "available" || st.Release == nil || !st.Release.Verified || st.Release.TagName != "v1.0.7" {
		t.Fatalf("unexpected CNB release status: %+v", st)
	}
}
