package console

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestStoppingNativeStartWaitsForYottaAndIgnoresDispatchPoll(t *testing.T) {
	starting := make(chan struct{})
	allowStart := make(chan struct{})
	var cancelled atomic.Bool
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/runs/start":
			close(starting)
			<-allowStart
			_, _ = io.WriteString(w, `{"runId":"1"}`)
		case "/v1/runs/1/cancel":
			cancelled.Store(true)
			_, _ = io.WriteString(w, `{"ok":true}`)
		case "/v1/runs/1":
			if cancelled.Load() {
				_, _ = io.WriteString(w, `{"status":"cancelled"}`)
			} else {
				_, _ = io.WriteString(w, `{"status":"running"}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer engine.Close()
	defer closeIfOpen(allowStart)

	hub := makeTestHub(t, filepath.Join(t.TempDir(), "hub.json"))
	hub.SetEngineURL(engine.URL)
	state := hub.Snapshot().State
	state.Games[0].Tasks = []TaskState{{ID: "wf", WorkflowID: "workflow", Enabled: true}}
	state.Tasks = nil
	if _, err := hub.UpdateState(state); err != nil {
		t.Fatal(err)
	}
	if err := hub.StartAllEnabled(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-starting:
	case <-time.After(time.Second):
		t.Fatal("Yotta run never started")
	}
	hub.Stop()
	if cmd := hub.PollNext(context.Background(), 0); cmd.Active || cmd.StopRequested || hub.Idle() {
		t.Fatalf("dispatch poll affected a pending native cancellation: %+v, idle=%t", cmd, hub.Idle())
	}
	if err := hub.StartSingle("wf"); err == nil {
		t.Fatal("accepted new work before Yotta confirmed cancellation")
	}
	close(allowStart)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap := hub.Snapshot()
		if !snap.Status.Running && snap.Status.TaskStatuses["wf"] == "stopped" {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("Hub did not record confirmed cancellation")
}

func closeIfOpen(done chan struct{}) {
	select {
	case <-done:
	default:
		close(done)
	}
}
