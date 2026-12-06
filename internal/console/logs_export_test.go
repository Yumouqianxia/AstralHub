package console

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDebugLogsAndDiagnosticExport(t *testing.T) {
	dir := t.TempDir()
	yottaLog := filepath.Join(dir, "yotta.log")
	if err := os.WriteFile(yottaLog, []byte("2026-12-06 yotta boot ok\n2026-12-06 sample engine trace\n"), 0600); err != nil {
		t.Fatalf("write yotta.log: %v", err)
	}

	hub, err := NewHub(filepath.Join(dir, "hub-state.json"), "", "1.0.4")
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	hub.SetDataDir(dir)
	hub.AddLog("info", "常规任务开始")
	hub.AddDebugLog("[Yotta#1] node-abc action=click outcome=succeeded")

	snap := hub.Snapshot()
	if snap.Status.LastMessage != "常规任务开始" {
		t.Fatalf("debug log should not overwrite lastMessage, got %q", snap.Status.LastMessage)
	}

	mux := http.NewServeMux()
	hub.RegisterRoutes(mux)
	req := httptest.NewRequest(http.MethodGet, "/api/console/logs/export", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("export status=%d, want 200", rec.Code)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "astralhub-diag-") {
		t.Fatalf("unexpected Content-Disposition: %q", cd)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"星枢 · AstralHub 诊断日志报告",
		"应用版本: 1.0.4",
		"常规任务开始",
		"[DEBUG]",
		"[Yotta#1] node-abc action=click outcome=succeeded",
		"sample engine trace",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("export report missing %q", want)
		}
	}
}
