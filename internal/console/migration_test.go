package console

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestHubMigratesOnceAndKeepsQueueOrder(t *testing.T) {
	dir := t.TempDir()
	oldPath, newPath := filepath.Join(dir, "old.json"), filepath.Join(dir, "hub.json")
	defaults := DefaultPersistedState()
	first := DefaultWuWaTasks()[1]
	first.Enabled = false
	first.Params["mode"] = "all"
	second := TaskState{ID: "legacy-workflow", WorkflowID: "yotta-original", Enabled: true}
	defaults.ActiveGame = "wuwa"
	defaults.Games = []GameSpace{{ID: "wuwa", Name: "鸣潮", Tasks: []TaskState{first, second}}}
	// Some old files contained a stale duplicate task list alongside the games.
	raw, err := json.Marshal(defaults)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	firstHub, err := NewHub(newPath, oldPath, "0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := firstHub.Snapshot()
	tasks := snapshot.State.Games[0].Tasks
	if len(tasks) != 2 || tasks[0].ID != first.ID || tasks[0].Enabled ||
		tasks[1].WorkflowID != "yotta-original" || !tasks[1].Enabled {
		t.Fatalf("unexpected migrated order and settings: %+v", tasks)
	}
	for key, value := range first.Params {
		expected, _ := json.Marshal(value)
		got, _ := json.Marshal(tasks[0].Params[key])
		if string(expected) != string(got) {
			t.Fatalf("parameter %s = %s, want %s", key, got, expected)
		}
	}
	if after, err := os.ReadFile(oldPath); err != nil || string(after) != string(raw) {
		t.Fatal("migration changed the legacy file")
	}
	if err := os.WriteFile(oldPath, []byte("old configuration is now invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewHub(newPath, oldPath, "0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if persisted := reopened.Snapshot().State; !reflect.DeepEqual(persisted, snapshot.State) {
		t.Fatalf("state differs after reopening: %+v", persisted)
	}
}

func TestFreshHubHasNoGameOrSeededTasks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.json")
	for range 2 {
		hub, err := NewHub(path, "", "0.1.1")
		if err != nil {
			t.Fatal(err)
		}
		state := hub.Snapshot().State
		if state.Games == nil || len(state.Games) != 0 || len(state.Tasks) != 0 || state.ActiveGame != "" {
			t.Fatalf("unexpected queue: %+v", state)
		}
	}
}

func TestHubKeepsAnOldClearedQueueEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.json")
	if err := os.WriteFile(path, []byte(`{"activeGame":""}`), 0600); err != nil {
		t.Fatal(err)
	}
	hub, err := NewHub(path, "", "0.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if state := hub.Snapshot().State; len(state.Games) != 0 || state.ActiveGame != "" {
		t.Fatalf("cleared queue returned: %+v", state)
	}
}
