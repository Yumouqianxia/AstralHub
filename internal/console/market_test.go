package console

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func makeTestSignedCatalog(t *testing.T, priv ed25519.PrivateKey, keyID string, payload MarketCatalogPayload) []byte {
	t.Helper()
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	sig := ed25519.Sign(priv, append([]byte(marketCatalogSignPrefix), rawPayload...))
	env := SignedMarketCatalog{
		Format:        marketCatalogFormat,
		SchemaVersion: 1,
		KeyID:         keyID,
		Signature:     base64.StdEncoding.EncodeToString(sig),
		Payload:       rawPayload,
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return raw
}

func sha256HexBytes(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func newTestMarketHub(t *testing.T) (*Hub, ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	tmp := t.TempDir()
	h, err := NewHub(filepath.Join(tmp, "state.json"), "", "1.0.8")
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	h.market.officialPubKeys = map[string]string{
		"test-key-1": base64.StdEncoding.EncodeToString(pub),
	}
	h.market.allowTestHTTP = true
	return h, pub, priv
}

func TestMarketVerifyOfficialSignatureAndAntiRollback(t *testing.T) {
	h, _, priv := newTestMarketHub(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	h.market.nowFn = func() time.Time { return now }

	sampleData := []byte("dummy-workflow-payload")
	basePayload := MarketCatalogPayload{
		SchemaVersion: 1,
		SourceID:      officialMarketSourceID,
		SourceName:    officialMarketSourceName,
		Sequence:      2,
		IssuedAt:      now.Add(-time.Hour).Format(time.RFC3339),
		ExpiresAt:     now.Add(24 * time.Hour).Format(time.RFC3339),
		Entries: []MarketEntry{
			{
				ID:       "wuwa-daily",
				Kind:     "workflow",
				GameKey:  "wuwa",
				GameName: "鸣潮",
				Name:     "每日一条龙",
				Summary:  "日常",
				Author:   "official",
				Version:  "1.0.0",
				Artifact: &MarketArtifact{
					Tag:    "wf-v1",
					File:   "daily.yotta-workflow",
					Size:   int64(len(sampleData)),
					SHA256: sha256HexBytes(sampleData),
				},
			},
		},
		Revoked: []string{},
	}

	// 1. Valid catalog seq=2 passes.
	validRaw := makeTestSignedCatalog(t, priv, "test-key-1", basePayload)
	got, _, err := h.market.verifyOfficialCatalogBytes(validRaw)
	if err != nil {
		t.Fatalf("expected valid catalog, got error: %v", err)
	}
	if got.Sequence != 2 {
		t.Fatalf("expected sequence 2, got %d", got.Sequence)
	}

	// 2. Tampered payload must fail Ed25519 verification.
	tampered := strings.Replace(string(validRaw), `"每日一条龙"`, `"恶意工作流"`, 1)
	if _, _, err := h.market.verifyOfficialCatalogBytes([]byte(tampered)); err == nil {
		t.Fatalf("expected tampered catalog to fail verification")
	}

	// 3. Unknown keyId must fail.
	badKeyRaw := makeTestSignedCatalog(t, priv, "unknown-key", basePayload)
	if _, _, err := h.market.verifyOfficialCatalogBytes(badKeyRaw); err == nil {
		t.Fatalf("expected unknown keyId to fail")
	}

	// 4. Rollback sequence (seq=1 < stored seq=2) must fail.
	rollback := basePayload
	rollback.Sequence = 1
	rollbackRaw := makeTestSignedCatalog(t, priv, "test-key-1", rollback)
	if _, _, err := h.market.verifyOfficialCatalogBytes(rollbackRaw); err == nil {
		t.Fatalf("expected rollback sequence=1 to be rejected after sequence=2")
	}

	// 5. Same sequence (seq=2) with mutated signed payload must fail.
	sameSeqDiff := basePayload
	sameSeqDiff.Entries = append([]MarketEntry(nil), basePayload.Entries...)
	sameSeqDiff.Entries[0].Summary = "已篡改摘要"
	sameSeqDiffRaw := makeTestSignedCatalog(t, priv, "test-key-1", sameSeqDiff)
	if _, _, err := h.market.verifyOfficialCatalogBytes(sameSeqDiffRaw); err == nil {
		t.Fatalf("expected same sequence with different payload hash to be rejected")
	}

	// 6. Expired catalog must fail.
	expired := basePayload
	expired.Sequence = 3
	expired.ExpiresAt = now.Add(-time.Minute).Format(time.RFC3339)
	expiredRaw := makeTestSignedCatalog(t, priv, "test-key-1", expired)
	if _, _, err := h.market.verifyOfficialCatalogBytes(expiredRaw); err == nil {
		t.Fatalf("expected expired catalog to be rejected")
	}
}

func TestMarketCNBFallbackToGitHub(t *testing.T) {
	h, _, priv := newTestMarketHub(t)
	now := time.Now().UTC()

	sampleData := []byte("wf-bytes")
	payload := MarketCatalogPayload{
		SchemaVersion: 1,
		SourceID:      officialMarketSourceID,
		SourceName:    officialMarketSourceName,
		Sequence:      1,
		IssuedAt:      now.Format(time.RFC3339),
		ExpiresAt:     now.Add(24 * time.Hour).Format(time.RFC3339),
		Entries: []MarketEntry{
			{
				ID: "wuwa-daily", Kind: "workflow", GameKey: "wuwa", GameName: "鸣潮",
				Name: "每日一条龙", Summary: "测试", Author: "official", Version: "1.0.0",
				Artifact: &MarketArtifact{Tag: "t1", File: "daily.yotta-workflow", Size: int64(len(sampleData)), SHA256: sha256HexBytes(sampleData)},
			},
		},
		Revoked: []string{},
	}
	signedBytes := makeTestSignedCatalog(t, priv, "test-key-1", payload)

	// CNB returns 503; GitHub returns 200.
	cnbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "mirror unavailable", http.StatusServiceUnavailable)
	}))
	defer cnbSrv.Close()

	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/market-index/catalog.signed.json" {
			_, _ = w.Write(signedBytes)
			return
		}
		http.NotFound(w, r)
	}))
	defer ghSrv.Close()

	h.market.officialCNBBaseURL = cnbSrv.URL
	h.market.officialGitHubBaseURL = ghSrv.URL

	cat := h.market.GetCatalog(context.Background(), true)
	if len(cat.Sources) != 1 || !cat.Sources[0].Verified {
		t.Fatalf("expected fallback to GitHub to succeed, got sources=%+v", cat.Sources)
	}
	if !strings.Contains(cat.Sources[0].MirrorUsed, "国际线路") {
		t.Fatalf("expected MirrorUsed to be 国际线路, got %q", cat.Sources[0].MirrorUsed)
	}
	if len(cat.Entries) != 1 || cat.Entries[0].ID != "wuwa-daily" {
		t.Fatalf("expected 1 entry, got %+v", cat.Entries)
	}

	// Verify switching preference to "github" uses international mirror first.
	if mirror, err := h.market.SetOfficialMirror("github"); err != nil || mirror != "github" {
		t.Fatalf("SetOfficialMirror(github) failed: mirror=%q err=%v", mirror, err)
	}
	if h.market.OfficialMirror() != "github" {
		t.Fatalf("expected OfficialMirror() == github")
	}
}

func TestMarketSSRFGuards(t *testing.T) {
	badURLs := []string{
		"http://example.com/catalog.json",
		"https://127.0.0.1/catalog.json",
		"https://localhost/catalog.json",
		"https://192.168.1.10/catalog.json",
		"https://10.0.0.1/catalog.json",
		"https://100.64.0.1/catalog.json",
		"https://[::1]/catalog.json",
		"https://user:pass@example.com/catalog.json",
		"https://example.com:8443/catalog.json",
	}
	for _, u := range badURLs {
		if _, err := validatePublicHTTPSURL(u, false); err == nil {
			t.Errorf("expected SSRF guard to reject %q", u)
		}
	}
	if _, err := validatePublicHTTPSURL("https://example.com/catalog.json", false); err != nil {
		t.Errorf("expected clean HTTPS URL to pass, got: %v", err)
	}
	if isPublicIP(net.ParseIP("172.16.0.5")) || isPublicIP(net.ParseIP("169.254.169.254")) {
		t.Errorf("expected private/link-local IPs to be non-public")
	}
	for _, ipv6Bad := range []string{"fec0::1", "2002:c0a8:101::1", "2001::1", "2001:db8::1", "64:ff9b::1.2.3.4", "100::1"} {
		if isPublicIP(net.ParseIP(ipv6Bad)) {
			t.Errorf("expected special-use IPv6 %q to be rejected", ipv6Bad)
		}
	}
	if !isPublicIP(net.ParseIP("1.1.1.1")) {
		t.Errorf("expected 1.1.1.1 to be public")
	}

	// Verify third-party client refuses HTTP redirects.
	h, _, _ := newTestMarketHub(t)
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/target", http.StatusFound)
	}))
	defer redirSrv.Close()
	if _, err := h.market.fetchBytesLimited(context.Background(), redirSrv.URL+"/start", 1024, 5*time.Second, false); err == nil {
		t.Fatalf("expected third-party fetch to reject redirect")
	}
}

func TestMarketPlanCycleConflictAndThirdPartyConfirm(t *testing.T) {
	h, _, priv := newTestMarketHub(t)
	now := time.Now().UTC()
	dummy := []byte("pkg")
	art := &MarketArtifact{Tag: "v1", File: "a.ynp", Size: int64(len(dummy)), SHA256: sha256HexBytes(dummy)}

	// Cycle test: A requires B, B requires A
	cyclePayload := MarketCatalogPayload{
		SchemaVersion: 1, SourceID: officialMarketSourceID, SourceName: officialMarketSourceName,
		Sequence: 1, IssuedAt: now.Format(time.RFC3339), ExpiresAt: now.Add(time.Hour).Format(time.RFC3339),
		Entries: []MarketEntry{
			{ID: "pkg-a", Kind: "plugin", PackageID: "p/a", GameKey: "wuwa", GameName: "鸣潮", Name: "A", Version: "1.0.0", Author: "o", Artifact: art, Requires: []MarketDepRef{{ID: "pkg-b", Version: "1.0.0"}}},
			{ID: "pkg-b", Kind: "plugin", PackageID: "p/b", GameKey: "wuwa", GameName: "鸣潮", Name: "B", Version: "1.0.0", Author: "o", Artifact: art, Requires: []MarketDepRef{{ID: "pkg-a", Version: "1.0.0"}}},
		},
	}
	signedCycle := makeTestSignedCatalog(t, priv, "test-key-1", cyclePayload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(signedCycle)
	}))
	defer srv.Close()
	h.market.officialCNBBaseURL = srv.URL
	h.market.officialGitHubBaseURL = srv.URL

	if _, err := h.market.ResolvePlan(context.Background(), officialMarketSourceID, "pkg-a", ""); err == nil || !strings.Contains(err.Error(), "循环依赖") {
		t.Fatalf("expected cycle error at catalog validation, got: %v", err)
	}
	// Cyclic bundle must also be rejected during GetCatalog (cannot crash/stack-overflow).
	catBad := h.market.GetCatalog(context.Background(), true)
	if len(catBad.Entries) != 0 || catBad.Sources[0].Error == "" {
		t.Fatalf("expected cyclic catalog to be rejected during GetCatalog, got %+v", catBad.Sources)
	}

	// Third-party executable plugin must require BOTH valid server-issued planId AND confirmThirdPartyExec=true.
	thirdArtSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/feed.json" {
			feed := MarketCatalogPayload{
				SchemaVersion: 1, SourceID: "community", SourceName: "社区测试源",
				Entries: []MarketEntry{
					{
						ID: "comm-plg", Kind: "plugin", PackageID: "comm/p1", GameKey: "wuwa", GameName: "鸣潮",
						Name: "社区插件", Version: "1.0.0", Author: "dev",
						Artifact: &MarketArtifact{URL: "http://" + r.Host + "/p.ynp", Size: int64(len(dummy)), SHA256: sha256HexBytes(dummy)},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(feed)
			return
		}
		_, _ = w.Write(dummy)
	}))
	defer thirdArtSrv.Close()

	src, err := h.market.AddCustomSource(context.Background(), "社区测试源", thirdArtSrv.URL+"/feed.json")
	if err != nil {
		t.Fatalf("AddCustomSource: %v", err)
	}
	h.SetEngineURL("http://127.0.0.1:1")
	_, status, err := h.market.StartInstall(context.Background(), src.ID, "comm-plg", "", "", false)
	if err == nil || status != http.StatusPreconditionRequired {
		t.Fatalf("expected HTTP 428 requiring confirmation for third-party plugin, got status=%d err=%v", status, err)
	}
	// Even with confirmThirdPartyExec=true, missing planId must be rejected!
	_, status2, err2 := h.market.StartInstall(context.Background(), src.ID, "comm-plg", "", "", true)
	if err2 == nil || status2 != http.StatusPreconditionRequired {
		t.Fatalf("expected HTTP 428 requiring server-issued planId for third-party plugin, got status=%d err=%v", status2, err2)
	}
	// Fake/stale planId must also be rejected!
	_, status3, err3 := h.market.StartInstall(context.Background(), src.ID, "comm-plg", "", "plan-stale-fake", true)
	if err3 == nil || status3 != http.StatusPreconditionRequired {
		t.Fatalf("expected HTTP 428 rejecting stale planId, got status=%d err=%v", status3, err3)
	}
}

func TestMarketBatchInstallSingleRestartAndInPlaceWorkflowUpgrade(t *testing.T) {
	h, _, priv := newTestMarketHub(t)
	now := time.Now().UTC()

	p1Bytes := []byte("plugin-ppocr-v1.1.0")
	p2Bytes := []byte("plugin-wuwa-v1.6.26")
	wfV1Bytes := []byte("workflow-daily-v1.0.0")
	wfV2Bytes := []byte("workflow-daily-v1.1.0")

	// Mock Yotta Engine server tracking plugins, workflows, and parameters.
	var mu sync.Mutex
	installedPlugins := map[string]yottaPluginInfo{}
	var pendingPlugins []yottaPluginInfo
	var pluginImportCount atomic.Int32
	var restartCount atomic.Int32
	wfSeq := 0
	wfParams := map[string]yottaWorkflowParamsPayload{}
	var patchedValues map[string]any
	var patchedRevision int

	engineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/plugins":
			list := make([]yottaPluginInfo, 0, len(installedPlugins))
			for _, p := range installedPlugins {
				list = append(list, p)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"plugins": list})
			return

		case r.Method == http.MethodPost && r.URL.Path == "/v1/plugins/import":
			pluginImportCount.Add(1)
			var req struct {
				Path string `json:"path"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if strings.Contains(req.Path, "ppocr") {
				pendingPlugins = append(pendingPlugins, yottaPluginInfo{ID: "pkg/ppocr", Name: "PP-OCR", Version: "1.1.0", Enabled: true, Loaded: true})
			} else {
				pendingPlugins = append(pendingPlugins, yottaPluginInfo{ID: "pkg/wuwa", Name: "WuWa", Version: "1.6.26", Enabled: true, Loaded: true})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			return

		case r.Method == http.MethodPost && r.URL.Path == "/v1/workflows/import":
			wfSeq++
			id := "wf-imported-" + string(rune('0'+wfSeq))
			wfParams[id] = yottaWorkflowParamsPayload{
				Revision: 7,
				Values:   map[string]json.RawMessage{},
				Variables: []struct {
					Name      string `json:"name"`
					Parameter struct {
						ID string `json:"id"`
					} `json:"parameter"`
				}{
					{Name: "farm_mode", Parameter: struct {
						ID string `json:"id"`
					}{ID: "farm_mode"}},
					{Name: "tacet_index", Parameter: struct {
						ID string `json:"id"`
					}{ID: "tacet_index"}},
				},
				Targets: []struct {
					ID   string `json:"id"`
					Kind string `json:"kind"`
				}{
					{ID: "main", Kind: "desktop-window"},
					{ID: "aux", Kind: "desktop-window"},
				},
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"workflow": map[string]any{"id": id, "name": "每日一条龙"},
			})
			return

		case strings.HasPrefix(r.URL.Path, "/v1/workflows/") && strings.HasSuffix(r.URL.Path, "/parameters"):
			wfID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/workflows/"), "/parameters")
			if r.Method == http.MethodGet {
				p := wfParams[wfID]
				_ = json.NewEncoder(w).Encode(p)
				return
			}
			if r.Method == http.MethodPatch {
				var patchReq struct {
					Revision int                        `json:"revision"`
					Values   map[string]json.RawMessage `json:"values"`
				}
				_ = json.NewDecoder(r.Body).Decode(&patchReq)
				cur := wfParams[wfID]
				if patchReq.Revision != cur.Revision {
					http.Error(w, "revision conflict", http.StatusConflict)
					return
				}
				patchedRevision = patchReq.Revision
				patchedValues = map[string]any{}
				if cur.Values == nil {
					cur.Values = map[string]json.RawMessage{}
				}
				for k, v := range patchReq.Values {
					cur.Values[k] = v
					var decoded any
					_ = json.Unmarshal(v, &decoded)
					patchedValues[k] = decoded
				}
				cur.Revision++
				wfParams[wfID] = cur
				_ = json.NewEncoder(w).Encode(cur)
				return
			}
		}
		http.NotFound(w, r)
	}))
	defer engineSrv.Close()

	h.SetEngineURL(engineSrv.URL)
	h.SetEngineRestart(func(ctx context.Context) error {
		restartCount.Add(1)
		mu.Lock()
		for _, p := range pendingPlugins {
			installedPlugins[p.ID] = p
		}
		pendingPlugins = nil
		mu.Unlock()
		return nil
	})

	// Mock official mirror serving catalog + files.
	var catalogMu sync.Mutex
	var currentSignedCatalog []byte
	var corruptArtifact atomic.Bool

	mirrorSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/market-index/catalog.signed.json":
			catalogMu.Lock()
			b := currentSignedCatalog
			catalogMu.Unlock()
			_, _ = w.Write(b)
		case "/ppocr/ppocr.ynp":
			if corruptArtifact.Load() {
				_, _ = w.Write([]byte("CORRUPTED-BYTES!!!!"))
				return
			}
			_, _ = w.Write(p1Bytes)
		case "/wuwa/wuwa.ynp":
			_, _ = w.Write(p2Bytes)
		case "/wf/daily-v1.yotta-workflow":
			_, _ = w.Write(wfV1Bytes)
		case "/wf/daily-v2.yotta-workflow":
			_, _ = w.Write(wfV2Bytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mirrorSrv.Close()

	h.market.officialCNBBaseURL = mirrorSrv.URL
	h.market.officialGitHubBaseURL = mirrorSrv.URL

	makeCatalogV1 := func(seq int64, wfVer, wfFile string, wfData []byte) []byte {
		p := MarketCatalogPayload{
			SchemaVersion: 1, SourceID: officialMarketSourceID, SourceName: officialMarketSourceName,
			Sequence: seq, IssuedAt: now.Format(time.RFC3339), ExpiresAt: now.Add(24 * time.Hour).Format(time.RFC3339),
			Entries: []MarketEntry{
				{
					ID: "ppocr", Kind: "plugin", PackageID: "pkg/ppocr", GameKey: "common", GameName: "通用",
					Name: "PP-OCR", Version: "1.1.0", Author: "o",
					Artifact: &MarketArtifact{Tag: "ppocr", File: "ppocr.ynp", Size: int64(len(p1Bytes)), SHA256: sha256HexBytes(p1Bytes)},
				},
				{
					ID: "wuwa-combat", Kind: "plugin", PackageID: "pkg/wuwa", GameKey: "wuwa", GameName: "鸣潮",
					Name: "鸣潮战斗", Version: "1.6.26", Author: "o",
					Artifact: &MarketArtifact{Tag: "wuwa", File: "wuwa.ynp", Size: int64(len(p2Bytes)), SHA256: sha256HexBytes(p2Bytes)},
				},
				{
					ID: "wuwa-daily", Kind: "workflow", GameKey: "wuwa", GameName: "鸣潮",
					Name: "每日一条龙", Version: wfVer, Author: "o",
					Requires: []MarketDepRef{{ID: "wuwa-combat", Version: "1.6.26"}},
					Artifact: &MarketArtifact{Tag: "wf", File: wfFile, Size: int64(len(wfData)), SHA256: sha256HexBytes(wfData)},
				},
				{
					ID: "wuwa-bundle", Kind: "bundle", GameKey: "wuwa", GameName: "鸣潮",
					Name: "鸣潮全家桶", Version: wfVer, Author: "o",
					Includes: []MarketDepRef{
						{ID: "ppocr", Version: "1.1.0"},
						{ID: "wuwa-combat", Version: "1.6.26"},
						{ID: "wuwa-daily", Version: wfVer},
					},
				},
			},
			Revoked: []string{},
		}
		return makeTestSignedCatalog(t, priv, "test-key-1", p)
	}

	waitJob := func(jobID string) *MarketJob {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			j, ok := h.market.GetJob(jobID)
			if ok && (j.State == "done" || j.State == "error") {
				return j
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for job %s", jobID)
		return nil
	}

	// Step A: SHA-256 mismatch aborts BEFORE importing anything to Yotta.
	catalogMu.Lock()
	currentSignedCatalog = makeCatalogV1(1, "1.0.0", "daily-v1.yotta-workflow", wfV1Bytes)
	catalogMu.Unlock()
	corruptArtifact.Store(true)

	jobBad, status, err := h.market.StartInstall(context.Background(), officialMarketSourceID, "wuwa-bundle", "wuwa", "", false)
	if err != nil || status != http.StatusAccepted {
		t.Fatalf("StartInstall bad: status=%d err=%v", status, err)
	}
	resBad := waitJob(jobBad.ID)
	if resBad.State != "error" || !strings.Contains(resBad.Error, "SHA-256") {
		t.Fatalf("expected SHA-256 error, got state=%s err=%s", resBad.State, resBad.Error)
	}
	if pluginImportCount.Load() != 0 || restartCount.Load() != 0 {
		t.Fatalf("expected zero engine mutations on SHA-256 failure, got imports=%d restarts=%d", pluginImportCount.Load(), restartCount.Load())
	}

	// Step B: Clean bundle install (2 plugins + 1 workflow) -> EXACTLY 1 engine restart!
	corruptArtifact.Store(false)
	jobOK, status, err := h.market.StartInstall(context.Background(), officialMarketSourceID, "wuwa-bundle", "wuwa", "", false)
	if err != nil || status != http.StatusAccepted {
		t.Fatalf("StartInstall ok: status=%d err=%v", status, err)
	}
	resOK := waitJob(jobOK.ID)
	if resOK.State != "done" {
		t.Fatalf("expected done, got state=%s err=%s", resOK.State, resOK.Error)
	}
	if pluginImportCount.Load() != 2 {
		t.Fatalf("expected 2 plugin imports, got %d", pluginImportCount.Load())
	}
	if restartCount.Load() != 1 {
		t.Fatalf("expected EXACTLY 1 engine restart for 2 plugins, got %d", restartCount.Load())
	}

	// Verify task mounted in wuwa game space and inject user-configured parameters on wf-imported-1.
	snap1 := h.Snapshot()
	var wuwaTasks []TaskState
	for _, g := range snap1.State.Games {
		if g.ID == "wuwa" {
			wuwaTasks = g.Tasks
		}
	}
	var dailyTask TaskState
	wfTaskCount := 0
	for _, tk := range wuwaTasks {
		if tk.Source == "workflow" && tk.WorkflowID == "wf-imported-1" {
			dailyTask = tk
			wfTaskCount++
		}
	}
	if wfTaskCount != 1 {
		t.Fatalf("expected 1 mounted workflow task, got %d (tasks=%+v)", wfTaskCount, wuwaTasks)
	}

	// Configure default target slot on wuwa game space AND an existing custom @target/main binding on wf-imported-1.
	h.setActiveGameDefaultTarget("default-slot")

	mu.Lock()
	oldP := wfParams["wf-imported-1"]
	oldP.Values = map[string]json.RawMessage{
		"farm_mode":      json.RawMessage(`"tacet"`),
		"tacet_index":    json.RawMessage(`5`),
		"@target/main":   json.RawMessage(`"custom-migrated-slot"`),
		"deprecated_key": json.RawMessage(`"should-not-migrate"`),
	}
	wfParams["wf-imported-1"] = oldP
	mu.Unlock()

	// Step C: Publish catalog seq=2 updating ONLY wuwa-daily to v1.1.0 ->
	// 0 restarts, IN-PLACE TaskState update (same task ID, no duplicates), AND user params + custom @target/main migrated
	// while unbound @target/aux gets default-slot without overwriting @target/main!
	catalogMu.Lock()
	currentSignedCatalog = makeCatalogV1(2, "1.1.0", "daily-v2.yotta-workflow", wfV2Bytes)
	catalogMu.Unlock()
	_ = h.market.GetCatalog(context.Background(), true)

	jobUpg, status, err := h.market.StartInstall(context.Background(), officialMarketSourceID, "wuwa-daily", "wuwa", "", false)
	if err != nil || status != http.StatusAccepted {
		t.Fatalf("StartInstall upgrade: status=%d err=%v", status, err)
	}
	resUpg := waitJob(jobUpg.ID)
	if resUpg.State != "done" {
		t.Fatalf("expected upgrade done, got state=%s err=%s", resUpg.State, resUpg.Error)
	}
	if restartCount.Load() != 1 {
		t.Fatalf("expected NO extra engine restart on workflow-only upgrade, got restarts=%d", restartCount.Load())
	}

	snap2 := h.Snapshot()
	var afterTasks []TaskState
	for _, g := range snap2.State.Games {
		if g.ID == "wuwa" {
			afterTasks = g.Tasks
		}
	}
	if len(afterTasks) != len(wuwaTasks) {
		t.Fatalf("expected in-place upgrade with zero duplicate tasks (before=%d after=%d)", len(wuwaTasks), len(afterTasks))
	}
	foundUpdated := false
	for _, tk := range afterTasks {
		if tk.ID == dailyTask.ID {
			if tk.WorkflowID != "wf-imported-2" {
				t.Fatalf("expected task %s WorkflowID updated to wf-imported-2, got %s", tk.ID, tk.WorkflowID)
			}
			foundUpdated = true
		}
	}
	if !foundUpdated {
		t.Fatalf("original task ID %s disappeared after upgrade", dailyTask.ID)
	}

	mu.Lock()
	finalWF := wfParams["wf-imported-2"]
	gotRev := patchedRevision
	mu.Unlock()
	// First PATCH migrated params at revision=7 -> revision=8; second PATCH filled only unbound @target/aux at revision=8!
	if gotRev != 8 {
		t.Fatalf("expected revision=8 on final default-binding PATCH after migration, got %d", gotRev)
	}
	if string(finalWF.Values["farm_mode"]) != `"tacet"` || string(finalWF.Values["tacet_index"]) != `5` {
		t.Fatalf("expected migrated farm_mode/tacet_index, got %+v", finalWF.Values)
	}
	if string(finalWF.Values["@target/main"]) != `"custom-migrated-slot"` {
		t.Fatalf("expected migrated @target/main to be preserved without overwrite, got %s", string(finalWF.Values["@target/main"]))
	}
	if string(finalWF.Values["@target/aux"]) != `"default-slot"` {
		t.Fatalf("expected unbound @target/aux to receive default-slot, got %s", string(finalWF.Values["@target/aux"]))
	}
	if _, leaked := finalWF.Values["deprecated_key"]; leaked {
		t.Fatalf("deprecated_key should not be migrated into new workflow schema")
	}
}

func TestMarketLiveCatalogSmoke(t *testing.T) {
	if os.Getenv("ASTRALHUB_LIVE_MARKET_TEST") != "1" {
		t.Skip("set ASTRALHUB_LIVE_MARKET_TEST=1 to run live CNB/GitHub catalog verification")
	}
	tmp := t.TempDir()
	h, err := NewHub(filepath.Join(tmp, "state.json"), "", "1.0.8")
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	// 1. Default CNB-first live fetch + real compile-time Ed25519 verification
	cat := h.market.GetCatalog(ctx, true)
	if len(cat.Sources) != 1 || !cat.Sources[0].Verified {
		t.Fatalf("live CNB catalog failed: %+v", cat.Sources)
	}
	t.Logf("LIVE CNB OK: mirror=%s seq=%d entries=%d", cat.Sources[0].MirrorUsed, cat.Sources[0].Sequence, len(cat.Entries))
	if len(cat.Entries) < 8 {
		t.Fatalf("expected >=8 live entries, got %d", len(cat.Entries))
	}

	// 2. Plan resolution for wuwa-complete-bundle
	plan, err := h.market.ResolvePlan(ctx, officialMarketSourceID, "wuwa-complete-bundle", "")
	if err != nil {
		t.Fatalf("ResolvePlan(wuwa-complete-bundle): %v", err)
	}
	t.Logf("LIVE PLAN OK: entry=%s items=%d totalBytes=%d needsRestart=%v riskConfirm=%v",
		plan.EntryName, len(plan.Items), plan.TotalDownloadBytes, plan.NeedsRestart, plan.RequiresRiskConfirm)
	if len(plan.Items) != 7 {
		t.Fatalf("expected 7 resolved items in wuwa-complete-bundle, got %d", len(plan.Items))
	}

	// 3. Force GitHub fallback live verification
	h.market.officialCNBBaseURL = "https://invalid.cnb.test.invalid"
	catGH := h.market.GetCatalog(ctx, true)
	if len(catGH.Sources) != 1 || !catGH.Sources[0].Verified || !strings.Contains(catGH.Sources[0].MirrorUsed, "国际线路") {
		t.Fatalf("live GitHub fallback failed: %+v", catGH.Sources)
	}
	t.Logf("LIVE GITHUB FALLBACK OK: mirror=%s seq=%d entries=%d", catGH.Sources[0].MirrorUsed, catGH.Sources[0].Sequence, len(catGH.Entries))
}
