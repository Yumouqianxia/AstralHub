package console

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHubQueueDragOrderSingleStartAndLongPoll(t *testing.T) {
	dir := t.TempDir()
	hub := makeTestHub(t, filepath.Join(dir, "console.json"))

	// Reorder tasks: move trigger to first, enable nightmare + merge only
	snap := hub.Snapshot()
	if len(snap.State.Tasks) < 7 {
		t.Fatalf("expected 7 default wuwa tasks, got %d", len(snap.State.Tasks))
	}
	reordered := make([]TaskState, 0, len(snap.State.Tasks))
	for _, ts := range snap.State.Tasks {
		ts.Enabled = (ts.ID == "nightmare" || ts.ID == "merge")
		if ts.ID == "merge" {
			reordered = append([]TaskState{ts}, reordered...)
		} else {
			reordered = append(reordered, ts)
		}
	}
	snap.State.Tasks = reordered
	hub.UpdateState(snap.State)

	// Start long-poll in background, then trigger StartAllEnabled
	cmdCh := make(chan DispatchCommand, 1)
	go func() {
		cmdCh <- hub.PollNext(context.Background(), 3*time.Second)
	}()
	time.Sleep(40 * time.Millisecond)
	if err := hub.StartAllEnabled(); err != nil {
		t.Fatalf("StartAllEnabled: %v", err)
	}
	cmd := <-cmdCh
	if !cmd.Active || cmd.TaskID != "merge" {
		t.Fatalf("expected reordered first task 'merge', got %+v", cmd)
	}

	// Report merge done -> should advance to nightmare
	hub.Report(cmd.RunID, "done", "done", "merged 5 echoes")
	cmd2 := hub.PollNext(context.Background(), 100*time.Millisecond)
	if !cmd2.Active || cmd2.TaskID != "nightmare" {
		t.Fatalf("expected second task 'nightmare', got %+v", cmd2)
	}

	// Single-start trigger should NOT change checkboxes
	hub.Stop()
	_ = hub.PollNext(context.Background(), 50*time.Millisecond)
	if err := hub.StartSingle("trigger"); err != nil {
		t.Fatalf("StartSingle: %v", err)
	}
	cmd3 := hub.PollNext(context.Background(), 100*time.Millisecond)
	if !cmd3.Active || cmd3.TaskID != "trigger" {
		t.Fatalf("expected single-start 'trigger', got %+v", cmd3)
	}
	after := hub.Snapshot()
	for _, ts := range after.State.Tasks {
		if ts.ID == "trigger" && ts.Enabled {
			t.Fatalf("StartSingle should not mutate task enabled checkbox")
		}
	}
}

func TestHubHTTPRoutesServeUIAndJSON(t *testing.T) {
	dir := t.TempDir()
	hub := makeTestHub(t, filepath.Join(dir, "console.json"))
	mux := http.NewServeMux()
	hub.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "星枢 · AstralHub") {
		t.Fatalf("unexpected UI response: code=%d", rec.Code)
	}

	if !strings.Contains(rec.Body.String(), `<span class="rail-ver">v0.1.0</span>`) {
		t.Fatal("console footer does not show AstralHub release version")
	}

	recIcon := httptest.NewRecorder()
	mux.ServeHTTP(recIcon, httptest.NewRequest("GET", "/favicon.png", nil))
	if recIcon.Code != 200 || len(recIcon.Body.Bytes()) < 1000 {
		t.Fatalf("unexpected favicon response: code=%d len=%d", recIcon.Code, recIcon.Body.Len())
	}

	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest("GET", "/api/console/snapshot", nil))
	if rec2.Code != 200 {
		t.Fatalf("snapshot code=%d", rec2.Code)
	}
	var snap ConsoleSnapshot
	if err := json.Unmarshal(rec2.Body.Bytes(), &snap); err != nil || len(snap.Schemas) != 1 {
		t.Fatalf("bad snapshot json: %v", err)
	}
}

func TestCustomGameSpacesAndMixedPluginPlusWorkflowQueue(t *testing.T) {
	// Mock Yotta.CLI serve-engine HTTP server
	var startedWorkflowID string
	engineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/health":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.URL.Path == "/v1/runs/start":
			var req struct {
				WorkflowID string `json:"workflowId"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			startedWorkflowID = req.WorkflowID
			_, _ = w.Write([]byte(`{"runId":"yotta-run-12345678","status":"running"}`))
		case r.URL.Path == "/v1/runs/yotta-run-12345678":
			_, _ = w.Write([]byte(`{"runId":"yotta-run-12345678","status":"succeeded","journalCount":12}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer engineSrv.Close()

	dir := t.TempDir()
	hub := makeTestHub(t, filepath.Join(dir, "console.json"))
	hub.SetEngineURL(engineSrv.URL)

	// 1. User replaces default WuWa game with their own custom game ("异环") containing a mounted Yotta workflow + plugin task
	st := hub.Snapshot().State
	st.Games = []GameSpace{
		{
			ID:       "nte",
			Name:     "异环",
			IconText: "异",
			Subtitle: "自定义游戏空间",
			Tasks: []TaskState{
				{ID: "merge", Source: "plugin", PluginTask: "merge", Title: "声骸融合", Enabled: true},
				{ID: "wf-garden", Source: "workflow", WorkflowID: "80d255de-51f5-46bd-99ae-aab3ca3c6655", Title: "周常乐园", Enabled: true},
			},
		},
	}
	st.ActiveGame = "nte"
	st.Tasks = nil
	updated, err := hub.UpdateState(st)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.State.Games) != 1 || updated.State.Games[0].ID != "nte" {
		t.Fatalf("expected custom game list without wuwa resurrection, got %+v", updated.State.Games)
	}

	// 2. StartAllEnabled -> first task is plugin ("merge"), second task is native Yotta workflow ("wf-garden")
	if err := hub.StartAllEnabled(); err != nil {
		t.Fatalf("StartAllEnabled: %v", err)
	}
	cmd := hub.PollNext(context.Background(), 200*time.Millisecond)
	if !cmd.Active || cmd.TaskID != "merge" {
		t.Fatalf("expected plugin task 'merge' first, got %+v", cmd)
	}

	// 3. Complete plugin task -> Hub should automatically launch native Yotta workflow via serve-engine!
	hub.Report(cmd.RunID, "done", "done", "ok")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap := hub.Snapshot()
		if !snap.Status.Running && snap.Status.TaskStatuses["wf-garden"] == "done" {
			if startedWorkflowID != "80d255de-51f5-46bd-99ae-aab3ca3c6655" {
				t.Fatalf("unexpected workflowId started: %q", startedWorkflowID)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("native workflow did not finish in time; status=%+v", hub.Snapshot().Status)
}

func makeTestHub(t *testing.T, path string) *Hub {
	t.Helper()
	hub, err := NewHub(path, "", "0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	snap := hub.Snapshot()
	if len(snap.State.Games) == 0 {
		tasks := DefaultWuWaTasks()
		snap.State.ActiveGame = "wuwa"
		snap.State.Games = []GameSpace{{ID: "wuwa", Name: "鸣潮", Tasks: tasks}}
		if _, err := hub.UpdateState(snap.State); err != nil {
			t.Fatal(err)
		}
	}
	return hub
}
