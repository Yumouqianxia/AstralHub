package console

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDaemonPreemptAndAutoResumeAfterQueueCompletes(t *testing.T) {
	var mu sync.Mutex
	runSeq := 0
	runs := map[string]string{}     // runId -> status
	runWF := map[string]string{}    // runId -> workflowId
	var startOrder []string

	engineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/runs/start":
			var req struct {
				WorkflowID string `json:"workflowId"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			runSeq++
			id := fmt.Sprintf("r-%d", runSeq)
			runWF[id] = req.WorkflowID
			startOrder = append(startOrder, req.WorkflowID)
			if req.WorkflowID == "wf-daemon" {
				runs[id] = "running"
			} else {
				// One-shot workflows succeed quickly on first poll
				runs[id] = "succeeded"
			}
			writeConsoleJSON(w, http.StatusOK, map[string]any{"runId": id})

		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/cancel"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/runs/"), "/cancel")
			runs[id] = "cancelled"
			writeConsoleJSON(w, http.StatusOK, map[string]any{"ok": true})

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/runs/"):
			id := strings.TrimPrefix(r.URL.Path, "/v1/runs/")
			writeConsoleJSON(w, http.StatusOK, map[string]any{
				"status":       runs[id],
				"journalCount": 3,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer engineSrv.Close()

	dir := t.TempDir()
	hub, err := NewHub(filepath.Join(dir, "hub.json"), "", "1.0.1")
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	hub.SetEngineURL(engineSrv.URL)

	// Place daemon task RIGHT IN THE MIDDLE of the task list with Enabled=true
	_, err = hub.UpdateState(PersistedState{
		ActiveGame: "wuwa",
		Games: []GameSpace{{
			ID:   "wuwa",
			Name: "鸣潮",
			Tasks: []TaskState{
				{ID: "t-daily", Source: "workflow", Mode: "queue", WorkflowID: "wf-daily", Title: "每日一条龙", Enabled: true},
				{ID: "t-daemon", Source: "workflow", Mode: "daemon", WorkflowID: "wf-daemon", Title: "常驻后台助手", Enabled: true},
				{ID: "t-weekly", Source: "workflow", Mode: "queue", WorkflowID: "wf-weekly", Title: "周常乐园", Enabled: true},
			},
		}},
	})
	if err != nil {
		t.Fatalf("UpdateState: %v", err)
	}

	// 1) Turn daemon ON -> should start wf-daemon
	if err := hub.SetDaemonEnabled("t-daemon", true); err != nil {
		t.Fatalf("SetDaemonEnabled(true): %v", err)
	}
	waitUntil(t, 3*time.Second, func() bool {
		st := hub.Snapshot().Status
		return st.Running && st.ActiveDaemon && st.ActiveTaskID == "t-daemon"
	}, "daemon should be running")

	// 2) StartAllEnabled -> must preempt daemon, run wf-daily then wf-weekly (skipping daemon in queue!), then auto-resume wf-daemon!
	if err := hub.StartAllEnabled(); err != nil {
		t.Fatalf("StartAllEnabled while daemon running: %v", err)
	}

	waitUntil(t, 6*time.Second, func() bool {
		mu.Lock()
		n := len(startOrder)
		mu.Unlock()
		st := hub.Snapshot().Status
		return n >= 4 && st.Running && st.ActiveDaemon && st.ActiveTaskID == "t-daemon"
	}, "expected daemon -> daily -> weekly -> auto-resumed daemon")

	mu.Lock()
	gotOrder := append([]string(nil), startOrder...)
	mu.Unlock()
	wantOrder := []string{"wf-daemon", "wf-daily", "wf-weekly", "wf-daemon"}
	if strings.Join(gotOrder, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("execution order mismatch: got %v, want %v", gotOrder, wantOrder)
	}

	// 3) Explicit Stop() must stop daemon cleanly and NOT auto-resume
	hub.Stop()
	waitUntil(t, 3*time.Second, func() bool {
		st := hub.Snapshot().Status
		return !st.Running && !st.ActiveDaemon && st.ResumeDaemonID == ""
	}, "Stop should cleanly end daemon without resuming")
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("timeout waiting: %s", msg)
}
