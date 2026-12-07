package console

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func makeTestZipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestMarketAuthDPAPIAndPersistence(t *testing.T) {
	tmp := t.TempDir()
	statePath := filepath.Join(tmp, "state.json")

	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ghp_super_secret_test_token_12345" {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"login":      "alice-dev",
				"name":       "Alice",
				"avatar_url": "https://avatars.githubusercontent.com/u/1",
				"html_url":   "https://github.com/alice-dev",
			})
		case "/repos/" + officialMarketRepo:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"permissions": map[string]bool{"push": false, "admin": false},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()

	h, err := NewHub(statePath, "", "1.0.8")
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	h.market.githubAPIBaseURL = ghSrv.URL

	acc, err := h.market.LoginWithGitHubToken(context.Background(), "ghp_super_secret_test_token_12345")
	if err != nil {
		t.Fatalf("LoginWithGitHubToken: %v", err)
	}
	if !acc.LoggedIn || acc.Login != "alice-dev" || acc.IsMaintainer {
		t.Fatalf("unexpected account info: %+v", acc)
	}

	// Verify persisted file does NOT store plaintext or plain base64 token on Windows.
	authRaw, err := os.ReadFile(filepath.Join(tmp, "market-auth.json"))
	if err != nil {
		t.Fatalf("read market-auth.json: %v", err)
	}
	if runtime.GOOS == "windows" {
		var saved persistedMarketAuth
		if err := json.Unmarshal(authRaw, &saved); err != nil {
			t.Fatalf("unmarshal market-auth.json: %v", err)
		}
		rawCipher, err := base64.StdEncoding.DecodeString(saved.TokenEncB64)
		if err != nil {
			t.Fatalf("decode cipher: %v", err)
		}
		if strings.Contains(string(authRaw), "ghp_super_secret_test_token_12345") || strings.Contains(string(rawCipher), "ghp_super_secret_test_token_12345") {
			t.Fatalf("market-auth.json must encrypt token via DPAPI on Windows, found plaintext")
		}
	}

	// Reload in a fresh Hub instance and verify decrypted token restores cleanly.
	h2, err := NewHub(statePath, "", "1.0.8")
	if err != nil {
		t.Fatalf("NewHub reload: %v", err)
	}
	if got := h2.market.GetAccount(); !got.LoggedIn || got.Login != "alice-dev" {
		t.Fatalf("expected restored login alice-dev, got %+v", got)
	}
	if h2.market.authToken != "ghp_super_secret_test_token_12345" {
		t.Fatalf("expected restored token match")
	}

	// Logout clears memory and deletes file.
	if err := h2.market.LogoutAccount(); err != nil {
		t.Fatalf("LogoutAccount: %v", err)
	}
	if h2.market.GetAccount().LoggedIn {
		t.Fatalf("expected logged out")
	}
	if _, err := os.Stat(filepath.Join(tmp, "market-auth.json")); !os.IsNotExist(err) {
		t.Fatalf("expected market-auth.json deleted after logout")
	}
}

func TestMarketInspectPublishPackage(t *testing.T) {
	h, _, _ := newTestMarketHub(t)

	// 1. Valid .ynp plugin package
	ynpZip := makeTestZipBytes(t, map[string]string{
		"yotta-node-package.json": `{"format":"yotta.node-package","packageId":"https://local.yotta.plugin/demo/packages/demo/v1","packageVersion":"2.1.0"}`,
		"yotta-plugin.json":       `{"name":"演示插件","description":"用于单测的插件说明"}`,
	})
	resPlg, err := h.market.InspectPublishPackage(context.Background(), "demo-plugin-2.1.0.ynp", bytes.NewReader(ynpZip))
	if err != nil {
		t.Fatalf("InspectPublishPackage(.ynp): %v", err)
	}
	if resPlg.Kind != "plugin" || resPlg.Version != "2.1.0" || resPlg.Name != "演示插件" || resPlg.PackageID != "https://local.yotta.plugin/demo/packages/demo/v1" {
		t.Fatalf("unexpected plugin inspect: %+v", resPlg)
	}
	if resPlg.SHA256 != sha256HexBytes(ynpZip) || resPlg.Size != int64(len(ynpZip)) {
		t.Fatalf("hash/size mismatch")
	}

	// 2. Valid .yotta-workflow package
	wfZip := makeTestZipBytes(t, map[string]string{
		"yotta-workflow-bundle.json": `{"format":"yotta.workflow-bundle","version":2,"dependencies":[{"packageId":"https://local.yotta.plugin/demo/packages/demo/v1"}]}`,
		"workflow.json":              `{"workflow":{"name":"测试自动刷本","description":"纯后台测试流程"}}`,
	})
	resWF, err := h.market.InspectPublishPackage(context.Background(), "test-route.yotta-workflow", bytes.NewReader(wfZip))
	if err != nil {
		t.Fatalf("InspectPublishPackage(.yotta-workflow): %v", err)
	}
	if resWF.Kind != "workflow" || resWF.Name != "测试自动刷本" || resWF.Summary != "纯后台测试流程" {
		t.Fatalf("unexpected workflow inspect: %+v", resWF)
	}

	// 3. Invalid non-ZIP file must be rejected.
	if _, err := h.market.InspectPublishPackage(context.Background(), "bad.yotta-workflow", strings.NewReader("not-a-zip")); err == nil {
		t.Fatalf("expected invalid zip to be rejected")
	}
}

func TestMarketPublishCommunityPRAndMaintainerDirect(t *testing.T) {
	h, _, _ := newTestMarketHub(t)

	var mu sync.Mutex
	var uploadedAssetName string
	var uploadedAssetBytes []byte
	var committedPath string
	var committedEntry MarketEntry
	var openedPRHead string
	var openedPRTitle string
	forkCreated := false
	isMaintainer := false

	var ghSrv *httptest.Server
	ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user":
			login := "community-user"
			if isMaintainer {
				login = "Yumouqianxia"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"login": login, "name": login})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/"+officialMarketRepo:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"permissions": map[string]bool{"push": isMaintainer, "admin": isMaintainer},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/community-user/AstralHub-Market":
			if !forkCreated {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"full_name": "community-user/AstralHub-Market"})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/"+officialMarketRepo+"/forks":
			forkCreated = true
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"full_name": "community-user/AstralHub-Market"})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/merge-upstream"):
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "synced"})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/git/ref/heads/main"):
			_ = json.NewEncoder(w).Encode(map[string]any{"object": map[string]string{"sha": "deadbeef1234567890"}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/git/refs"):
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"ref": "refs/heads/submit"})
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/releases/tags/"):
			http.NotFound(w, r)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/releases"):
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         101,
				"html_url":   "https://github.com/example/releases/tag/v1",
				"upload_url": ghSrv.URL + "/upload/releases/101/assets{?name,label}",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/upload/releases/101/assets":
			uploadedAssetName = r.URL.Query().Get("name")
			uploadedAssetBytes, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                   202,
				"name":                 uploadedAssetName,
				"browser_download_url": "https://github.com/example/releases/download/v1/" + uploadedAssetName,
			})
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/contents/entries/"):
			http.NotFound(w, r)
		case r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/contents/entries/"):
			committedPath = r.URL.Path
			var body struct {
				Content string `json:"content"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			rawEntry, _ := base64.StdEncoding.DecodeString(body.Content)
			_ = json.Unmarshal(rawEntry, &committedEntry)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"commit": map[string]string{"html_url": "https://github.com/example/commit/abc123"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/"+officialMarketRepo+"/pulls":
			var body struct {
				Title string `json:"title"`
				Head  string `json:"head"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			openedPRHead = body.Head
			openedPRTitle = body.Title
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"html_url": "https://github.com/Yumouqianxia/AstralHub-Market/pull/42",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()

	h.market.githubAPIBaseURL = ghSrv.URL

	waitPub := func(id string) *MarketPublishJob {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			j, ok := h.market.GetPublishJob(id)
			if ok && (j.State == "done" || j.State == "error") {
				return j
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for publish job %s", id)
		return nil
	}

	wfBytes := makeTestZipBytes(t, map[string]string{
		"yotta-workflow-bundle.json": `{"format":"yotta.workflow-bundle","version":2,"dependencies":[]}`,
		"workflow.json":              `{"workflow":{"name":"社区路线","description":"自动跑图"}}`,
	})

	// 1. Community contributor logs in, is blocked from direct mode (403), succeeds via PR mode!
	if _, err := h.market.LoginWithGitHubToken(context.Background(), "tok-comm"); err != nil {
		t.Fatalf("login community: %v", err)
	}
	insp1, err := h.market.InspectPublishPackage(context.Background(), "route.yotta-workflow", bytes.NewReader(wfBytes))
	if err != nil {
		t.Fatalf("inspect1: %v", err)
	}
	// Community contributor form validation error must NOT burn staged upload; retry with same uploadId succeeds!
	_, stBadVer, err := h.market.StartPublish(context.Background(), MarketPublishRequest{
		UploadID: insp1.UploadID, ID: "wuwa-comm-route", GameKey: "wuwa", GameName: "鸣潮",
		Name: "社区路线", Summary: "自动跑图", Version: "1..0", PublishMode: "pr",
	})
	if err == nil || stBadVer != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting version with '..', got status=%d err=%v", stBadVer, err)
	}
	// Non-maintainer direct mode returns 403 and also preserves uploadId!
	_, stForbidden, err := h.market.StartPublish(context.Background(), MarketPublishRequest{
		UploadID: insp1.UploadID, ID: "wuwa-comm-route", GameKey: "wuwa", GameName: "鸣潮",
		Name: "社区路线", Summary: "自动跑图", Version: "1.0.0", PublishMode: "direct",
	})
	if err == nil || stForbidden != http.StatusForbidden {
		t.Fatalf("expected 403 for non-maintainer direct publish, got status=%d err=%v", stForbidden, err)
	}

	jobPR, stAcc, err := h.market.StartPublish(context.Background(), MarketPublishRequest{
		UploadID: insp1.UploadID, ID: "wuwa-comm-route", GameKey: "wuwa", GameName: "鸣潮",
		Name: "社区路线", Summary: "自动跑图", Version: "1.0.0", PublishMode: "pr",
	})
	if err != nil || stAcc != http.StatusAccepted {
		t.Fatalf("StartPublish pr: status=%d err=%v", stAcc, err)
	}
	donePR := waitPub(jobPR.ID)
	if donePR.State != "done" || donePR.PRURL != "https://github.com/Yumouqianxia/AstralHub-Market/pull/42" {
		t.Fatalf("unexpected PR publish result: %+v", donePR)
	}
	if !bytes.Equal(uploadedAssetBytes, wfBytes) || uploadedAssetName != "wuwa-comm-route-v1.0.0.yotta-workflow" {
		t.Fatalf("uploaded asset mismatch: name=%q len=%d", uploadedAssetName, len(uploadedAssetBytes))
	}
	if !strings.HasPrefix(openedPRHead, "community-user:submit/wuwa-comm-route-v1.0.0-") || !strings.Contains(openedPRTitle, "社区路线") {
		t.Fatalf("unexpected PR head/title: %q / %q", openedPRHead, openedPRTitle)
	}
	if committedEntry.Artifact == nil || committedEntry.Artifact.SHA256 != sha256HexBytes(wfBytes) {
		t.Fatalf("committed entry hash mismatch: %+v", committedEntry)
	}

	// 2. Official maintainer logs in and publishes directly to main!
	mu.Lock()
	isMaintainer = true
	mu.Unlock()
	if _, err := h.market.LoginWithGitHubToken(context.Background(), "tok-admin"); err != nil {
		t.Fatalf("login admin: %v", err)
	}
	insp3, err := h.market.InspectPublishPackage(context.Background(), "route.yotta-workflow", bytes.NewReader(wfBytes))
	if err != nil {
		t.Fatalf("inspect3: %v", err)
	}
	jobDirect, stAcc2, err := h.market.StartPublish(context.Background(), MarketPublishRequest{
		UploadID: insp3.UploadID, ID: "wuwa-official-route", GameKey: "wuwa", GameName: "鸣潮",
		Name: "官方路线", Summary: "官方发布", Version: "1.2.0", PublishMode: "direct",
	})
	if err != nil || stAcc2 != http.StatusAccepted {
		t.Fatalf("StartPublish direct: status=%d err=%v", stAcc2, err)
	}
	doneDirect := waitPub(jobDirect.ID)
	if doneDirect.State != "done" || doneDirect.CommitURL == "" || doneDirect.ReleaseURL == "" {
		t.Fatalf("unexpected direct publish result: %+v", doneDirect)
	}
	if !strings.HasSuffix(committedPath, "/repos/"+officialMarketRepo+"/contents/entries/wuwa/wuwa-official-route.json") {
		t.Fatalf("expected commit to official repo entries path, got %q", committedPath)
	}
}
