package console

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestImportZipPackCreatesGameTagRestartsEngineAndMountsInOrder(t *testing.T) {
	dir := t.TempDir()
	hub, err := NewHub(filepath.Join(dir, "hub-state.json"), "", "0.1.3")
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}

	var steps []string
	engineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/plugins/import":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if _, err := os.Stat(body["path"]); err != nil {
				http.Error(w, "missing plugin file", http.StatusBadRequest)
				return
			}
			steps = append(steps, "plugin:"+filepath.Base(body["path"]))
			writeConsoleJSON(w, http.StatusOK, map[string]any{"plugins": []any{}})
		case "/v1/workflows/import":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			raw, err := os.ReadFile(body["path"])
			if err != nil {
				http.Error(w, "missing workflow file", http.StatusBadRequest)
				return
			}
			var wf struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			_ = json.Unmarshal(raw, &wf)
			steps = append(steps, "workflow:"+wf.ID)
			writeConsoleJSON(w, http.StatusOK, map[string]any{
				"workflow": map[string]any{"id": wf.ID, "name": wf.Name, "description": "desc-" + wf.ID},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer engineSrv.Close()

	hub.SetEngineURL(engineSrv.URL)
	restarts := 0
	hub.SetEngineRestart(func(context.Context) error {
		restarts++
		steps = append(steps, "restart")
		return nil
	})

	manifest := `{
	  "schemaVersion": 1,
	  "game": {
	    "id": "wuwa",
	    "name": "鸣潮",
	    "iconText": "鸣",
	    "iconFile": "icon.png",
	    "subtitle": "纯后台套件"
	  },
	  "tasks": [
	    { "file": "workflows/second.yotta-workflow", "title": "第一条任务", "enabled": true },
	    { "file": "workflows/first.yotta-workflow", "title": "第二条任务", "enabled": false }
	  ]
	}`
	tinyPNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	zipBytes := buildTestZip(t, map[string][]byte{
		"bundle-root/astralhub-pack.json":            []byte(manifest),
		"bundle-root/icon.png":                       tinyPNG,
		"bundle-root/plugins/demo.ynp":               []byte("fake-ynp-bytes"),
		"bundle-root/workflows/first.yotta-workflow": []byte(`{"id":"wf-11111111","name":"First"}`),
		"bundle-root/workflows/second.yotta-workflow": []byte(`{"id":"wf-22222222","name":"Second"}`),
	})

	mux := http.NewServeMux()
	hub.RegisterRoutes(mux)

	upload := func() PackImportResult {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, err := mw.CreateFormFile("file", "wuwa-pack.zip")
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		_, _ = fw.Write(zipBytes)
		_ = mw.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/console/import-pack", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
		var res PackImportResult
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		return res
	}

	res := upload()
	if !res.OK || !res.CreatedGame || !res.RestartedEngine {
		t.Fatalf("unexpected import result: %+v", res)
	}
	if res.GameID != "wuwa" || res.GameName != "鸣潮" {
		t.Fatalf("expected game wuwa/鸣潮, got %s/%s", res.GameID, res.GameName)
	}
	if restarts != 1 {
		t.Fatalf("expected 1 engine restart, got %d", restarts)
	}
	// Verify order: plugin import -> engine restart -> workflow imports
	if len(steps) != 4 || !strings.HasPrefix(steps[0], "plugin:") || steps[1] != "restart" {
		t.Fatalf("unexpected execution order: %v", steps)
	}
	if len(res.Snapshot.State.Games) != 1 {
		t.Fatalf("expected 1 game space, got %d", len(res.Snapshot.State.Games))
	}
	g := res.Snapshot.State.Games[0]
	if !strings.HasPrefix(g.IconImage, "data:image/png;base64,") {
		t.Fatalf("expected png data URL icon, got %q", g.IconImage)
	}
	if len(g.Tasks) != 2 || g.Tasks[0].WorkflowID != "wf-22222222" || g.Tasks[0].Title != "第一条任务" || !g.Tasks[0].Enabled || g.Tasks[1].Enabled {
		t.Fatalf("unexpected mounted tasks: %+v", g.Tasks)
	}

	// Re-importing the same pack must NOT duplicate the game space or tasks
	res2 := upload()
	if res2.CreatedGame || len(res2.Snapshot.State.Games) != 1 || len(res2.Snapshot.State.Games[0].Tasks) != 2 {
		t.Fatalf("re-import should be idempotent, got %+v", res2.Snapshot.State.Games)
	}
}

func TestImportPlainZipWithoutManifestCreatesGameFromFilename(t *testing.T) {
	dir := t.TempDir()
	hub, err := NewHub(filepath.Join(dir, "hub-state.json"), "", "0.1.3")
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	engineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeConsoleJSON(w, http.StatusOK, map[string]any{
			"workflow": map[string]any{"id": "wf-auto-01", "name": "自动日常"},
		})
	}))
	defer engineSrv.Close()
	hub.SetEngineURL(engineSrv.URL)

	zipBytes := buildTestZip(t, map[string][]byte{
		"daily.yotta-workflow": []byte(`{"id":"wf-auto-01"}`),
	})

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "绝区零套件.zip")
	_, _ = fw.Write(zipBytes)
	_ = mw.Close()

	mux := http.NewServeMux()
	hub.RegisterRoutes(mux)
	req := httptest.NewRequest(http.MethodPost, "/api/console/import-pack", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var res PackImportResult
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.CreatedGame || res.GameName != "绝区零套件" || len(res.Snapshot.State.Games) != 1 || res.Snapshot.State.Games[0].IconText != "绝" {
		t.Fatalf("unexpected plain zip import result: %+v", res)
	}
}
