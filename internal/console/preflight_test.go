package console

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyWorkflowTargetWindowReady(t *testing.T) {
	windows := []preflightDesktopWindow{
		{Title: "WindowsTerminal", ClassName: "CASCADIA_HOSTING_WINDOW_CLASS", Executable: `C:\Windows\WindowsTerminal.exe`, ProcessName: "WindowsTerminal.exe", PID: 100},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/workflows/wf-1/parameters":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"targets": []map[string]string{{"id": "target", "kind": "desktop-window"}},
				"values":  map[string]any{"@target/target": "window-target"},
			})
		case "/v1/targets":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"applications": []map[string]any{
					{"slot": "client-win64-shipping", "executable": `D:\Wuthering Waves\Client-Win64-Shipping.exe`},
				},
				"targets": []map[string]any{
					{
						"slot":       "window-target",
						"label":      "wuwa",
						"targetKind": "desktop-window",
						"profile": map[string]any{
							"applicationSlot":  "client-win64-shipping",
							"windowClass":      "UnrealWindow",
							"windowTitle":      "鸣潮  ",
							"windowTitleMatch": "exact",
						},
					},
				},
			})
		case "/v1/windows":
			_ = json.NewEncoder(w).Encode(map[string]any{"windows": windows})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	hub, err := NewHub(filepath.Join(t.TempDir(), "state.json"), "", "1.0.4")
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}

	// 1. Game not running -> fails fast with clear Chinese message
	err = hub.verifyWorkflowTargetWindowReady(srv.Client(), srv.URL, "wf-1")
	if err == nil || !strings.Contains(err.Error(), "未检测到运行中的游戏窗口") {
		t.Fatalf("expected fast fail when game is closed, got: %v", err)
	}

	// 2. Game running -> passes cleanly
	windows = append(windows, preflightDesktopWindow{
		Title:       "鸣潮  ",
		ClassName:   "UnrealWindow",
		Executable:  `D:\Wuthering Waves\Client-Win64-Shipping.exe`,
		ProcessName: "Client-Win64-Shipping.exe",
		PID:         9999,
	})
	if err := hub.verifyWorkflowTargetWindowReady(srv.Client(), srv.URL, "wf-1"); err != nil {
		t.Fatalf("expected pass when game is running, got: %v", err)
	}
}
