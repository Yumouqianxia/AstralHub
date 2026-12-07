package console

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"astralhub.local/astralhub/internal/config"
)

//go:embed web/*
var webFS embed.FS

type LogEntry struct {
	ID    uint64 `json:"id"`
	Time  string `json:"time"`
	Level string `json:"level"`
	Text  string `json:"text"`
}

type DispatchCommand struct {
	Active        bool           `json:"active"`
	StopRequested bool           `json:"stopRequested,omitempty"`
	RunID         string         `json:"runId,omitempty"`
	TaskID        string         `json:"taskId,omitempty"`
	Kind          string         `json:"kind,omitempty"`
	Params        map[string]any `json:"params,omitempty"`
	Global        GlobalSettings `json:"global"`
}

type RuntimeStatus struct {
	EngineConnected    bool              `json:"engineConnected"`
	DispatchConnected  bool              `json:"dispatchConnected"`
	CompanionVersion   string            `json:"companionVersion,omitempty"`
	CompanionReady     bool              `json:"companionReady"`
	EngineHubConnected bool              `json:"engineHubConnected"`
	Running            bool              `json:"running"`
	StopRequested      bool              `json:"stopRequested"`
	ActiveGameID       string            `json:"activeGameId,omitempty"`
	ActiveRunID        string            `json:"activeRunId,omitempty"`
	ActiveTaskID       string            `json:"activeTaskId,omitempty"`
	ActiveStage        string            `json:"activeStage,omitempty"`
	ActiveDaemon       bool              `json:"activeDaemon"`
	ResumeDaemonID     string            `json:"resumeDaemonId,omitempty"`
	QueuedTaskIDs      []string          `json:"queuedTaskIds"`
	TaskStatuses       map[string]string `json:"taskStatuses"` // idle, queued, running, done, paused, error, stopped
	LastMessage        string            `json:"lastMessage,omitempty"`
}

type ConsoleSnapshot struct {
	Schemas []GameSchema   `json:"schemas"`
	State   PersistedState `json:"state"`
	Status  RuntimeStatus  `json:"status"`
	Logs    []LogEntry     `json:"logs"`
}

type Hub struct {
	mu             sync.Mutex
	statePath      string
	dataDir        string
	version        string
	instance       string
	companionReady bool
	companionVer   string
	engineURL      string
	engineRestart  func(context.Context) error
	notifier       *Notifier
	market         *MarketManager
	schemas        []GameSchema
	state          PersistedState
	notify         chan struct{}
	lastEngineSeen time.Time

	running         bool
	maintenanceBusy bool
	stopRequested   bool
	runSeq          uint64
	activeGameID    string
	activeRunID     string
	activeTaskID    string
	activeNative    bool
	activeDaemon    bool
	resumeDaemonID  string
	pendingTaskIDs  []string
	pendingLabel    string
	pendingDaemon   bool
	dispatchClaimed bool
	runTasks        map[string]TaskState
	activeStage     string
	queue           []string
	taskStatuses    map[string]string
	lastMessage     string

	logs   []LogEntry
	logSeq uint64
}

func NewHub(statePath, legacyState, version string) (*Hub, error) {
	h := &Hub{
		statePath:    statePath,
		version:      version,
		instance:     rand.Text(),
		schemas:      DefaultSchemas(),
		notify:       make(chan struct{}),
		taskStatuses: map[string]string{},
	}
	notifyPath := ""
	marketPath := ""
	if strings.TrimSpace(statePath) != "" {
		notifyPath = filepath.Join(filepath.Dir(statePath), "notifications.json")
		marketPath = filepath.Join(filepath.Dir(statePath), "market-state.json")
	}
	h.notifier = NewNotifier(notifyPath, func(level, text string) {
		if level == "debug" {
			h.AddDebugLog(text)
			return
		}
		h.AddLog(level, text)
	})
	h.market = NewMarketManager(h, marketPath)
	if err := h.loadState(legacyState); err != nil {
		return nil, err
	}
	h.addLogLocked("info", "星枢控台服务已就绪")
	return h, nil
}

// SetEngineURL sets the endpoint accepted by the local engine supervisor.
func (h *Hub) SetEngineURL(u string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.engineURL = strings.TrimRight(strings.TrimSpace(u), "/")
}

// SetEngineRestart registers a callback used to restart the managed Yotta engine after plugin imports.
func (h *Hub) SetEngineRestart(fn func(context.Context) error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.engineRestart = fn
}

func (h *Hub) loadState(legacyState string) error {
	defaults := DefaultPersistedState()
	raw, err := os.ReadFile(h.statePath)
	if errors.Is(err, os.ErrNotExist) {
		h.state = defaults
		if legacyState != "" {
			if gc, err := config.LoadFile(filepath.Join(filepath.Dir(legacyState), "wuwa-global-config.json")); err == nil {
				h.state.Global.GlobalConfig = gc
			}
			old, err := os.ReadFile(legacyState)
			if err == nil {
				if err := h.decodeState(old, defaults); err != nil {
					return fmt.Errorf("迁移旧控台状态 %s：%w", legacyState, err)
				}
				h.addLogLocked("info", "已迁移旧控台的游戏空间、任务顺序、勾选和参数")
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return h.saveLocked(h.state)
	}
	if err != nil {
		return err
	}
	if err := h.decodeState(raw, defaults); err != nil {
		return fmt.Errorf("读取控台状态 %s：%w", h.statePath, err)
	}
	return nil
}

func (h *Hub) decodeState(raw []byte, defaults PersistedState) error {
	loaded := PersistedState{Global: defaults.Global}
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded.Games != nil {
		loaded.Tasks = nil
	}
	h.state = h.reconcileState(loaded, defaults)
	return nil
}

func (h *Hub) pluginTaskDefaults() map[string]TaskState {
	m := map[string]TaskState{}
	for _, dt := range DefaultWuWaTasks() {
		if dt.Source == "plugin" {
			m[dt.ID] = dt
		}
	}
	return m
}

func normalizeTaskMode(mode, workflowID, title string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "daemon":
		return "daemon"
	case "queue":
		return "queue"
	}
	if workflowID == "1413468a-76c8-40e6-98ee-ed62b0dfc072" ||
		strings.Contains(title, "常驻后台") ||
		strings.Contains(title, "后台助手") ||
		strings.Contains(title, "常驻触发") {
		return "daemon"
	}
	return ""
}

func (h *Hub) normalizeTask(t TaskState, pluginDefs map[string]TaskState) (TaskState, bool) {
	t.ID = strings.TrimSpace(t.ID)
	if t.ID == "" {
		return TaskState{}, false
	}
	src := strings.TrimSpace(t.Source)
	if src == "" {
		if strings.TrimSpace(t.WorkflowID) != "" {
			src = "workflow"
		} else {
			src = "plugin"
		}
	}
	t.Source = src
	if src == "workflow" {
		t.WorkflowID = strings.TrimSpace(t.WorkflowID)
		if t.WorkflowID == "" {
			return TaskState{}, false
		}
		if strings.TrimSpace(t.Title) == "" {
			t.Title = t.WorkflowID
		}
		t.Mode = normalizeTaskMode(t.Mode, t.WorkflowID, t.Title)
		if t.Params == nil {
			t.Params = map[string]any{}
		}
		return t, true
	}

	// Plugin task: reconcile against known schema defaults
	schemaKey := strings.TrimSpace(t.PluginTask)
	if schemaKey == "" {
		schemaKey = t.ID
	}
	dt, ok := pluginDefs[schemaKey]
	if !ok {
		return TaskState{}, false
	}
	params := map[string]any{}
	for k, v := range dt.Params {
		params[k] = v
	}
	for k, v := range t.Params {
		if _, known := dt.Params[k]; known {
			params[k] = v
		}
	}
	title := strings.TrimSpace(t.Title)
	if title == "" {
		title = dt.Title
	}
	sub := strings.TrimSpace(t.Subtitle)
	if sub == "" {
		sub = dt.Subtitle
	}
	mode := ""
	switch strings.ToLower(strings.TrimSpace(t.Mode)) {
	case "daemon":
		mode = "daemon"
	case "queue":
		mode = "queue"
	}
	return TaskState{
		ID:         t.ID,
		Source:     "plugin",
		Mode:       mode,
		PluginTask: schemaKey,
		Title:      title,
		Subtitle:   sub,
		Enabled:    t.Enabled,
		Params:     params,
	}, true
}

func (h *Hub) reconcileState(in, def PersistedState) PersistedState {
	pluginDefs := h.pluginTaskDefaults()

	// Legacy migration (v1.5 -> v1.6): old file had Tasks without Games
	if in.Games == nil && len(in.Tasks) > 0 {
		var tasks []TaskState
		seen := map[string]bool{}
		for _, t := range in.Tasks {
			nt, ok := h.normalizeTask(t, pluginDefs)
			if !ok || seen[nt.ID] {
				continue
			}
			seen[nt.ID] = true
			tasks = append(tasks, nt)
		}
		in.Games = []GameSpace{{
			ID:       "wuwa",
			Name:     "鸣潮",
			IconText: "鸣",
			Subtitle: "Wuthering Waves · 纯后台套件",
			Tasks:    tasks,
		}}
		if in.ActiveGame == "" {
			in.ActiveGame = "wuwa"
		}
	} else {
		// Modern multi-game state: respect user's exact game list (including empty list or deleted wuwa!)
		games := make([]GameSpace, 0, len(in.Games))
		seenGames := map[string]bool{}
		for _, g := range in.Games {
			g.ID = strings.TrimSpace(g.ID)
			if g.ID == "" || seenGames[g.ID] {
				continue
			}
			seenGames[g.ID] = true
			g.Name = strings.TrimSpace(g.Name)
			if g.Name == "" {
				g.Name = g.ID
			}
			if strings.TrimSpace(g.IconText) == "" && strings.TrimSpace(g.IconImage) == "" {
				runes := []rune(g.Name)
				if len(runes) > 0 {
					g.IconText = string(runes[0])
				} else {
					g.IconText = "?"
				}
			}
			// Guard IconImage size (max 256KB data URL)
			if len(g.IconImage) > 256*1024 {
				g.IconImage = ""
			}
			normTasks := make([]TaskState, 0, len(g.Tasks))
			seenT := map[string]bool{}
			for _, t := range g.Tasks {
				nt, ok := h.normalizeTask(t, pluginDefs)
				if !ok || seenT[nt.ID] {
					continue
				}
				seenT[nt.ID] = true
				normTasks = append(normTasks, nt)
			}
			g.Tasks = normTasks
			games = append(games, g)
		}
		in.Games = games

		// Backward-compatibility: if caller mutated only in.Tasks (like legacy unit tests)
		// while leaving Games untouched with matching activeGame, sync in.Tasks into active game.
		if len(in.Tasks) > 0 {
			for i := range in.Games {
				if in.Games[i].ID == in.ActiveGame {
					sameOrder := len(in.Tasks) == len(in.Games[i].Tasks)
					if sameOrder {
						for j := range in.Tasks {
							if in.Tasks[j].ID != in.Games[i].Tasks[j].ID || in.Tasks[j].Enabled != in.Games[i].Tasks[j].Enabled {
								sameOrder = false
								break
							}
						}
					}
					if !sameOrder && len(in.Games) == 1 {
						normTasks := make([]TaskState, 0, len(in.Tasks))
						seenT := map[string]bool{}
						for _, t := range in.Tasks {
							nt, ok := h.normalizeTask(t, pluginDefs)
							if !ok || seenT[nt.ID] {
								continue
							}
							seenT[nt.ID] = true
							normTasks = append(normTasks, nt)
						}
						in.Games[i].Tasks = normTasks
					}
					break
				}
			}
		}
	}

	// Ensure ActiveGame points to an existing game if any exist
	foundActive := false
	for _, g := range in.Games {
		if g.ID == in.ActiveGame {
			foundActive = true
			in.Tasks = g.Tasks
			break
		}
	}
	if !foundActive {
		if len(in.Games) > 0 {
			in.ActiveGame = in.Games[0].ID
			in.Tasks = in.Games[0].Tasks
		} else {
			in.ActiveGame = ""
			in.Tasks = []TaskState{}
		}
	}

	in.Global.GlobalConfig.Normalize()
	in.Global.TeamOverride = strings.TrimSpace(in.Global.TeamOverride)
	return in
}

func (h *Hub) saveLocked(state PersistedState) error {
	if err := os.MkdirAll(filepath.Dir(h.statePath), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp := h.statePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, h.statePath)
}

func (h *Hub) wakeLocked() {
	close(h.notify)
	h.notify = make(chan struct{})
}

// AddLog appends a log entry visible in the console log stream.
func (h *Hub) AddLog(level, msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.addLogLocked(level, msg)
}

func (h *Hub) addLogLocked(level, msg string) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	level = strings.ToLower(strings.TrimSpace(level))
	if level == "" {
		level = "info"
	}
	h.logSeq++
	if level != "debug" {
		h.lastMessage = msg
	}
	h.logs = append(h.logs, LogEntry{
		ID:    h.logSeq,
		Time:  time.Now().Format("15:04:05"),
		Level: level,
		Text:  msg,
	})
	if len(h.logs) > maxHubLogsInMemory {
		h.logs = h.logs[len(h.logs)-maxHubLogsInMemory:]
	}
	log.Printf("[%s] %s", level, msg)
}

func (h *Hub) activeGameLocked() (*GameSpace, bool) {
	for i := range h.state.Games {
		if h.state.Games[i].ID == h.state.ActiveGame {
			return &h.state.Games[i], true
		}
	}
	return nil, false
}

func (h *Hub) findConfiguredTaskLocked(taskID string) (TaskState, bool) {
	if game, ok := h.activeGameLocked(); ok {
		for _, task := range game.Tasks {
			if task.ID == taskID {
				return task, true
			}
		}
	}
	return TaskState{}, false
}

func (h *Hub) findTaskStateLocked(taskID string) (TaskState, bool) {
	if h.running {
		task, ok := h.runTasks[taskID]
		return task, ok
	}
	return h.findConfiguredTaskLocked(taskID)
}

func (h *Hub) taskSchemaLocked(pluginTaskID string) (TaskSchema, bool) {
	for _, g := range h.schemas {
		for _, t := range g.Tasks {
			if t.ID == pluginTaskID {
				return t, true
			}
		}
	}
	return TaskSchema{}, false
}

func (h *Hub) taskTitleLocked(taskID string) string {
	if ts, ok := h.findTaskStateLocked(taskID); ok {
		if strings.TrimSpace(ts.Title) != "" {
			return ts.Title
		}
		if sc, ok := h.taskSchemaLocked(ts.PluginTask); ok {
			return sc.Title
		}
	}
	if sc, ok := h.taskSchemaLocked(taskID); ok {
		return sc.Title
	}
	return taskID
}

func (h *Hub) gameNameLocked(gameID string) string {
	for _, g := range h.state.Games {
		if g.ID == gameID {
			if strings.TrimSpace(g.Name) != "" {
				return g.Name
			}
			break
		}
	}
	if strings.TrimSpace(gameID) != "" {
		return gameID
	}
	return "星枢"
}

// TryBeginMaintenance reserves the hub for extension installation or pack import so
// tasks and competing deployments cannot overlap engine mutations.
func (h *Hub) TryBeginMaintenance() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.running {
		return errors.New("请先停止当前运行中的任务，再执行扩展部署或导入")
	}
	if h.maintenanceBusy {
		return errors.New("已有扩展部署或导入任务正在进行中，请等待完成")
	}
	h.maintenanceBusy = true
	return nil
}

func (h *Hub) EndMaintenance() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.maintenanceBusy = false
}

func clonePersistedState(st PersistedState) PersistedState {
	out := st
	if st.Games != nil {
		out.Games = make([]GameSpace, len(st.Games))
		for i, g := range st.Games {
			cg := g
			if g.Tasks != nil {
				cg.Tasks = make([]TaskState, len(g.Tasks))
				for j, t := range g.Tasks {
					ct := t
					if t.Params != nil {
						ct.Params = make(map[string]any, len(t.Params))
						for k, v := range t.Params {
							ct.Params[k] = v
						}
					}
					cg.Tasks[j] = ct
				}
			}
			out.Games[i] = cg
		}
	}
	if st.Tasks != nil {
		out.Tasks = make([]TaskState, len(st.Tasks))
		for i, t := range st.Tasks {
			ct := t
			if t.Params != nil {
				ct.Params = make(map[string]any, len(t.Params))
				for k, v := range t.Params {
					ct.Params[k] = v
				}
			}
			out.Tasks[i] = ct
		}
	}
	return out
}

func (h *Hub) Snapshot() ConsoleSnapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	hubOK := h.engineURL != ""
	dispatchOK := !h.lastEngineSeen.IsZero() && time.Since(h.lastEngineSeen) < 35*time.Second
	statuses := map[string]string{}
	for k, v := range h.taskStatuses {
		statuses[k] = v
	}
	queued := append([]string(nil), h.queue...)
	srcLogs := h.logs
	if len(srcLogs) > maxSnapshotLogs {
		srcLogs = srcLogs[len(srcLogs)-maxSnapshotLogs:]
	}
	logs := append([]LogEntry(nil), srcLogs...)
	return ConsoleSnapshot{
		Schemas: h.schemas,
		State:   clonePersistedState(h.state),
		Status: RuntimeStatus{
			EngineConnected:    hubOK,
			DispatchConnected:  dispatchOK && h.companionReady,
			CompanionReady:     h.companionReady,
			CompanionVersion:   h.companionVer,
			EngineHubConnected: hubOK,
			Running:            h.running,
			StopRequested:      h.stopRequested,
			ActiveGameID:       h.activeGameID,
			ActiveRunID:        h.activeRunID,
			ActiveTaskID:       h.activeTaskID,
			ActiveStage:        h.activeStage,
			ActiveDaemon:       h.activeDaemon,
			ResumeDaemonID:     h.resumeDaemonID,
			QueuedTaskIDs:      queued,
			TaskStatuses:       statuses,
			LastMessage:        h.lastMessage,
		},
		Logs: logs,
	}
}

func (h *Hub) UpdateState(next PersistedState) (ConsoleSnapshot, error) {
	h.mu.Lock()
	updated := h.reconcileState(next, DefaultPersistedState())
	updated.Global.GlobalConfig = h.state.Global.GlobalConfig
	err := h.saveLocked(updated)
	if err == nil {
		h.state = updated
	}
	h.mu.Unlock()
	return h.Snapshot(), err
}

func (h *Hub) Idle() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.running
}

func (h *Hub) launchTaskLocked() {
	ts := h.runTasks[h.activeTaskID]
	h.activeNative = ts.Source == "workflow"
	h.dispatchClaimed = false
	if h.activeNative {
		go h.runNativeWorkflow(h.activeRunID, ts, h.engineURL)
	} else {
		h.activeStage = "等待鸣潮调度"
	}
}

func (h *Hub) runNativeWorkflow(runID string, ts TaskState, engineURL string) {
	report := func(status, msg string) { h.report(runID, status, status, msg, true) }
	if engineURL == "" {
		report("error", "Yotta 引擎未连接，请在连接设置中重试")
		return
	}
	client := &http.Client{Timeout: 4 * time.Second}
	// Auto-bind game's default target slot if this workflow still has an unbound target role.
	if defaultSlot := h.activeGameDefaultTarget(); defaultSlot != "" && ts.WorkflowID != "" {
		h.ensureWorkflowTargetBound(client, engineURL, ts.WorkflowID, defaultSlot)
	}
	// Fail fast (<50ms) when bound desktop game window is not running instead of spinning 20s.
	if preErr := h.verifyWorkflowTargetWindowReady(client, engineURL, ts.WorkflowID); preErr != nil {
		report("error", preErr.Error())
		return
	}
	payload, _ := json.Marshal(map[string]string{"workflowId": ts.WorkflowID})
	resp, err := client.Post(engineURL+"/v1/runs/start", "application/json", bytes.NewReader(payload))
	if err != nil {
		report("error", "无法连接 Yotta 引擎："+err.Error())
		return
	}
	var start struct {
		RunID string `json:"runId"`
		Error string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&start)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || start.RunID == "" {
		if start.Error == "" {
			if resp.StatusCode == http.StatusOK {
				start.Error = "Yotta 未创建运行，请检查工作流参数和目标绑定"
			} else {
				start.Error = fmt.Sprintf("启动工作流失败 (HTTP %d)", resp.StatusCode)
			}
		}
		report("error", start.Error)
		return
	}

	h.mu.Lock()
	if h.activeRunID == runID {
		h.activeStage = "running"
		h.addLogLocked("info", fmt.Sprintf("[%s] 已启动 Yotta 原生工作流（%s）", ts.Title, start.RunID))
		h.addLogLocked("debug", fmt.Sprintf("[%s] workflowId=%s runId=%s", ts.Title, ts.WorkflowID, start.RunID))
	}
	h.mu.Unlock()

	path := engineURL + "/v1/runs/" + url.PathEscape(start.RunID)
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	lastResponse := time.Now()
	var stopSince time.Time
	cancelAccepted := false
	var lastJournalSeq uint64
	for range ticker.C {
		stopping := h.IsStopRequested(runID)
		if stopping {
			if stopSince.IsZero() {
				stopSince = time.Now()
			}
			if !cancelAccepted {
				if cancel, err := client.Post(path+"/cancel", "application/json", nil); err == nil {
					cancelAccepted = cancel.StatusCode >= 200 && cancel.StatusCode < 300
					cancel.Body.Close()
				}
			}
		}

		var state struct {
			Status        string `json:"status"`
			JournalCount  int    `json:"journalCount"`
			ErrorCode     string `json:"errorCode"`
			ErrorNodeID   string `json:"errorNodeId"`
			ErrorCategory string `json:"errorCategory"`
			ErrorParams   string `json:"errorParams"`
			Events        []struct {
				Sequence    uint64            `json:"sequence"`
				Kind        string            `json:"kind"`
				NodeID      string            `json:"nodeId"`
				Action      string            `json:"action"`
				Outcome     string            `json:"outcome"`
				ErrorCode   string            `json:"errorCode"`
				StatusCode  string            `json:"statusCode"`
				SummaryCode string            `json:"summaryCode"`
				Facts       map[string]string `json:"facts"`
				Counters    map[string]int64  `json:"counters"`
			} `json:"events"`
		}
		if response, err := client.Get(fmt.Sprintf("%s?since=%d", path, lastJournalSeq)); err == nil {
			decoded := json.NewDecoder(response.Body).Decode(&state)
			response.Body.Close()
			if response.StatusCode == http.StatusNotFound {
				report("error", "当前 Yotta 实例没有这次运行的记录")
				return
			}
			if response.StatusCode == http.StatusOK && decoded == nil && state.Status != "" {
				lastResponse = time.Now()
				if len(state.Events) > 0 {
					h.mu.Lock()
					for _, ev := range state.Events {
						if ev.Sequence > lastJournalSeq {
							lastJournalSeq = ev.Sequence
						}
						var parts []string
						if ev.Action != "" {
							parts = append(parts, "action="+ev.Action)
						}
						if ev.Outcome != "" {
							parts = append(parts, "outcome="+ev.Outcome)
						}
						if ev.SummaryCode != "" {
							parts = append(parts, "summary="+ev.SummaryCode)
						}
						if ev.StatusCode != "" {
							parts = append(parts, "status="+ev.StatusCode)
						}
						if ev.ErrorCode != "" {
							parts = append(parts, "err="+ev.ErrorCode)
						}
						if len(ev.Facts) > 0 {
							if fRaw, ferr := json.Marshal(ev.Facts); ferr == nil {
								parts = append(parts, "facts="+string(fRaw))
							}
						}
						if len(ev.Counters) > 0 {
							if cRaw, cerr := json.Marshal(ev.Counters); cerr == nil {
								parts = append(parts, "counters="+string(cRaw))
							}
						}
						evLevel := "debug"
						if ev.ErrorCode != "" || ev.Outcome == "failed" {
							evLevel = "warn"
						}
						h.addLogLocked(evLevel, fmt.Sprintf("[Yotta#%d] %s (%s) %s", ev.Sequence, ev.NodeID, ev.Kind, strings.Join(parts, " ")))
					}
					h.mu.Unlock()
				}
				switch state.Status {
				case "succeeded":
					report("done", fmt.Sprintf("原生工作流执行完成（%d 条执行事件）", state.JournalCount))
					return
				case "failed":
					var thrownMsg string
					if state.ErrorParams != "" && state.ErrorParams != "{}" && state.ErrorParams != "null" {
						var ep map[string]any
						if json.Unmarshal([]byte(state.ErrorParams), &ep) == nil {
							if m, ok := ep["message"].(string); ok && strings.TrimSpace(m) != "" {
								thrownMsg = strings.TrimSpace(m)
							}
						}
					}
					if thrownMsg == "" && state.ErrorCode == "control.thrown" && state.ErrorNodeID == "unfinished_garden_save" {
						thrownMsg = "检测到当前乐园存在未打完的存档进度，已自动中止运行。请先在游戏内手动完成或放弃当前存档后再重新启动。"
					}
					if thrownMsg != "" {
						report("error", thrownMsg)
						return
					}
					detail := state.ErrorCode
					if state.ErrorNodeID != "" {
						detail += fmt.Sprintf(" [node=%s]", state.ErrorNodeID)
					}
					if state.ErrorParams != "" && state.ErrorParams != "{}" && state.ErrorParams != "null" {
						detail += " " + state.ErrorParams
					}
					report("error", strings.TrimSuffix("原生工作流执行失败："+detail, "："))
					return
				case "cancelled", "interrupted":
					report("stopped", "Yotta 已确认原生工作流中断")
					return
				}
				if state.JournalCount > 0 && !stopping {
					h.mu.Lock()
					if h.activeRunID == runID {
						h.activeStage = fmt.Sprintf("执行事件 %d", state.JournalCount)
					}
					h.mu.Unlock()
				}
			}
		}
		if !stopSince.IsZero() && time.Since(stopSince) > 12*time.Second {
			report("error", "Yotta 未确认取消，请检查引擎运行记录")
			return
		}
		if time.Since(lastResponse) > 12*time.Second {
			report("error", "无法读取 Yotta 运行状态")
			return
		}
	}
}

func (h *Hub) StartTasks(taskIDs []string, label string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.startTasksLocked(taskIDs, label)
}

func (h *Hub) startTasksLocked(taskIDs []string, label string) error {
	return h.startTasksWithModeLocked(taskIDs, label, false)
}

func (h *Hub) startTasksWithModeLocked(taskIDs []string, label string, asDaemon bool) error {
	runTasks := make(map[string]TaskState, len(taskIDs))
	valid := make([]string, 0, len(taskIDs))
	for _, id := range taskIDs {
		if task, ok := h.findConfiguredTaskLocked(id); ok {
			if _, duplicate := runTasks[id]; !duplicate {
				runTasks[id] = task
				valid = append(valid, id)
			}
		}
	}
	if len(valid) == 0 {
		return fmt.Errorf("未选择任何可执行任务")
	}

	if h.maintenanceBusy {
		return fmt.Errorf("当前正在部署扩展或导入资源包，请等待完成后再启动任务")
	}

	if h.running {
		// ok-ww style preemption: a one-shot queue/task (or switching to another daemon) automatically
		// yields the currently active resident daemon and resumes it once the queue finishes.
		if h.activeDaemon {
			if asDaemon && len(valid) == 1 && h.activeTaskID == valid[0] && !h.stopRequested {
				return nil
			}
			if !asDaemon {
				h.resumeDaemonID = h.activeTaskID
			} else {
				h.resumeDaemonID = ""
			}
			h.pendingTaskIDs = append([]string(nil), valid...)
			h.pendingLabel = label
			h.pendingDaemon = asDaemon
			h.stopRequested = true
			if !h.activeNative && !h.dispatchClaimed {
				// Nothing claimed it yet; immediately switch over.
				h.taskStatuses[h.activeTaskID] = "paused"
				pendingIDs := h.pendingTaskIDs
				pendingLbl := h.pendingLabel
				pendingDmn := h.pendingDaemon
				resumeID := h.resumeDaemonID
				h.finishLocked()
				h.resumeDaemonID = resumeID
				return h.beginTasksNowLocked(pendingIDs, pendingLbl, pendingDmn)
			}
			h.activeStage = "正在让出给队列任务"
			nextTitle := runTasks[valid[0]].Title
			if nextTitle == "" {
				nextTitle = valid[0]
			}
			h.addLogLocked("info", fmt.Sprintf("已暂让常驻任务「%s」，等待确认后执行「%s」", h.taskTitleLocked(h.activeTaskID), nextTitle))
			h.wakeLocked()
			return nil
		}
		return fmt.Errorf("当前队列正在运行")
	}

	return h.beginTasksNowLocked(valid, label, asDaemon)
}

func (h *Hub) beginTasksNowLocked(valid []string, label string, asDaemon bool) error {
	runTasks := make(map[string]TaskState, len(valid))
	filtered := make([]string, 0, len(valid))
	for _, id := range valid {
		if task, ok := h.findConfiguredTaskLocked(id); ok {
			if _, duplicate := runTasks[id]; !duplicate {
				runTasks[id] = task
				filtered = append(filtered, id)
			}
		}
	}
	if len(filtered) == 0 {
		return fmt.Errorf("未选择任何可执行任务")
	}
	h.activeGameID = h.state.ActiveGame
	h.runTasks = runTasks
	h.taskStatuses = map[string]string{}
	for _, id := range filtered[1:] {
		h.taskStatuses[id] = "queued"
	}
	h.runSeq++
	h.running = true
	h.stopRequested = false
	h.activeDaemon = asDaemon
	h.activeTaskID = filtered[0]
	h.activeRunID = fmt.Sprintf("run-%s-%d", h.instance, h.runSeq)
	h.activeStage = "starting"
	h.queue = filtered[1:]
	h.taskStatuses[filtered[0]] = "running"
	if asDaemon {
		h.addLogLocked("info", fmt.Sprintf("常驻后台：已启动「%s」（闲时持续运行，执行队列时自动让出并在完成后恢复）", h.taskTitleLocked(filtered[0])))
	} else {
		h.addLogLocked("info", fmt.Sprintf("%s：开始执行「%s」（队列共 %d 项）", label, h.taskTitleLocked(filtered[0]), len(filtered)))
	}
	firstTask := runTasks[filtered[0]]
	if pRaw, perr := json.Marshal(firstTask.Params); perr == nil {
		h.addLogLocked("debug", fmt.Sprintf("[启动参数] runId=%s taskId=%s source=%s workflowId=%q params=%s",
			h.activeRunID, firstTask.ID, firstTask.Source, firstTask.WorkflowID, string(pRaw)))
	}
	h.launchTaskLocked()
	h.wakeLocked()
	return nil
}

func (h *Hub) StartAllEnabled() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	var tasks []TaskState
	if g, ok := h.activeGameLocked(); ok {
		tasks = g.Tasks
	} else {
		tasks = h.state.Tasks
	}
	ids := make([]string, 0, len(tasks))
	for _, t := range tasks {
		if t.Enabled && !t.IsDaemon() {
			ids = append(ids, t.ID)
		}
	}
	return h.startTasksWithModeLocked(ids, "一键顺序启动", false)
}

func (h *Hub) StartSingle(taskID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	task, ok := h.findConfiguredTaskLocked(taskID)
	if !ok {
		return fmt.Errorf("未找到指定任务")
	}
	if task.IsDaemon() {
		return h.setDaemonLocked(taskID, true)
	}
	return h.startTasksWithModeLocked([]string{taskID}, "单项启动", false)
}

// SetDaemonEnabled turns a resident background task on or off with ok-ww style preempt/auto-resume semantics.
func (h *Hub) SetDaemonEnabled(taskID string, enabled bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.setDaemonLocked(taskID, enabled)
}

func (h *Hub) setDaemonLocked(taskID string, enabled bool) error {
	task, ok := h.findConfiguredTaskLocked(taskID)
	if !ok {
		return fmt.Errorf("未找到常驻任务")
	}
	if !enabled {
		if h.resumeDaemonID == taskID {
			h.resumeDaemonID = ""
			h.addLogLocked("info", fmt.Sprintf("已取消队列完成后恢复常驻任务「%s」", task.Title))
		}
		if h.running && h.activeDaemon && h.activeTaskID == taskID {
			h.stopLocked()
		}
		return nil
	}
	// Turning daemon ON
	if h.running && !h.activeDaemon {
		// One-shot queue is currently running: arm auto-resume when queue completes.
		h.resumeDaemonID = taskID
		h.addLogLocked("info", fmt.Sprintf("已预约常驻任务「%s」，当前顺序队列完成后将自动启动", task.Title))
		h.wakeLocked()
		return nil
	}
	return h.startTasksWithModeLocked([]string{taskID}, "常驻后台", true)
}

func (h *Hub) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopLocked()
}

func (h *Hub) stopLocked() {
	h.pendingTaskIDs = nil
	h.pendingLabel = ""
	h.pendingDaemon = false
	h.resumeDaemonID = ""
	if !h.running || h.stopRequested {
		return
	}
	h.stopRequested = true
	for _, qid := range h.queue {
		h.taskStatuses[qid] = "stopped"
	}
	h.queue = nil
	if !h.activeNative && !h.dispatchClaimed {
		h.taskStatuses[h.activeTaskID] = "stopped"
		h.finishLocked()
		h.addLogLocked("info", "已停止等待中的鸣潮任务")
	} else {
		h.activeStage = "正在停止"
		h.addLogLocked("warn", "已收到停止指令，等待当前执行方确认")
	}
	h.wakeLocked()
}

func (h *Hub) finishLocked() {
	h.running = false
	h.stopRequested = false
	h.activeDaemon = false
	h.activeRunID = ""
	h.activeTaskID = ""
	h.activeStage = ""
	h.activeGameID = ""
	h.runTasks = nil
	h.queue = nil
}

func (h *Hub) ClearLogs() {
	h.mu.Lock()
	h.logs = nil
	h.mu.Unlock()
}

// PollNext is called by Yotta's resident console-dispatch workflow via long-poll HTTP GET.
func (h *Hub) PollNext(ctx context.Context, wait time.Duration) DispatchCommand {
	if wait < 0 {
		wait = 0
	}
	if wait > 15*time.Second {
		wait = 15 * time.Second
	}
	deadline := time.Now().Add(wait)

	for {
		h.mu.Lock()
		h.lastEngineSeen = time.Now()
		if h.running && !h.activeNative && h.stopRequested {
			h.taskStatuses[h.activeTaskID] = "stopped"
			h.finishLocked()
			h.addLogLocked("info", "鸣潮调度已返回，任务已停止")
			h.mu.Unlock()
			return DispatchCommand{Active: false, StopRequested: true}
		}

		if h.running && h.activeTaskID != "" {
			ts, ok := h.findTaskStateLocked(h.activeTaskID)
			if ok && ts.Source != "workflow" {
				if !h.dispatchClaimed {
					h.activeStage = "已派发"
					h.dispatchClaimed = true
				}
				schemaKey := ts.PluginTask
				if schemaKey == "" {
					schemaKey = ts.ID
				}
				sc, _ := h.taskSchemaLocked(schemaKey)
				paramsCopy := map[string]any{}
				for k, v := range ts.Params {
					paramsCopy[k] = v
				}
				cmd := DispatchCommand{
					Active:        true,
					StopRequested: h.stopRequested,
					RunID:         h.activeRunID,
					TaskID:        h.activeTaskID,
					Kind:          sc.Kind,
					Params:        paramsCopy,
					Global:        h.state.Global,
				}
				h.mu.Unlock()
				return cmd
			}
		}
		ch := h.notify
		h.mu.Unlock()

		rem := time.Until(deadline)
		if rem <= 0 {
			return DispatchCommand{Active: false}
		}
		timer := time.NewTimer(rem)
		select {
		case <-ch:
			timer.Stop()
		case <-ctx.Done():
			timer.Stop()
			return DispatchCommand{Active: false}
		case <-timer.C:
			return DispatchCommand{Active: false}
		}
	}
}

func (h *Hub) IsStopRequested(runID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.running || h.stopRequested {
		return true
	}
	if runID != "" && h.activeRunID != runID {
		return true
	}
	return false
}

// Report receives a progress update from the resident WuWa dispatch workflow.
func (h *Hub) Report(runID, status, stage, msg string) {
	h.report(runID, status, stage, msg, false)
}

func (h *Hub) report(runID, status, stage, msg string, native bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.running || runID == "" || runID != h.activeRunID || native != h.activeNative {
		return
	}
	if !native {
		h.lastEngineSeen = time.Now()
		if h.stopRequested && status != "continue" && status != "error" {
			status, stage = "stopped", "stopped"
		}
	}
	if stage != "" {
		h.activeStage = stage
	}
	title := h.taskTitleLocked(h.activeTaskID)
	switch status {
	case "continue":
		if msg != "" {
			h.addLogLocked("info", fmt.Sprintf("[%s] %s", title, msg))
		} else if stage != "" {
			h.addLogLocked("debug", fmt.Sprintf("[%s] stage=%s (continue)", title, stage))
		}
	case "done", "paused", "error", "stopped":
		level := "info"
		if status == "error" {
			level = "error"
		} else if status == "paused" || status == "stopped" {
			level = "warn"
		}
		if h.activeTaskID != "" {
			h.taskStatuses[h.activeTaskID] = status
		}
		if msg != "" {
			h.addLogLocked(level, fmt.Sprintf("[%s] %s (%s)", title, msg, status))
		} else {
			h.addLogLocked(level, fmt.Sprintf("[%s] 已结束 (%s)", title, status))
		}
		if h.stopRequested || status == "stopped" || len(h.queue) == 0 {
			// 1) If a resident daemon just finished yielding for pending one-shot tasks (or another daemon), launch them now!
			if len(h.pendingTaskIDs) > 0 {
				pendingIDs := h.pendingTaskIDs
				pendingLbl := h.pendingLabel
				pendingDmn := h.pendingDaemon
				resumeID := h.resumeDaemonID
				h.pendingTaskIDs = nil
				h.pendingLabel = ""
				h.pendingDaemon = false
				h.finishLocked()
				h.resumeDaemonID = resumeID
				if err := h.beginTasksNowLocked(pendingIDs, pendingLbl, pendingDmn); err != nil {
					h.addLogLocked("error", "切入队列任务失败："+err.Error())
				}
				h.wakeLocked()
				return
			}

			wasDaemon := h.activeDaemon
			gameName := h.gameNameLocked(h.activeGameID)
			completed := !h.stopRequested && len(h.queue) == 0 && status == "done"
			resumeID := h.resumeDaemonID
			shouldResume := !wasDaemon && !h.stopRequested && status != "stopped" && resumeID != ""
			h.finishLocked()
			if completed && !wasDaemon {
				h.addLogLocked("info", "队列全部任务执行完成")
			}
			if h.notifier != nil {
				switch {
				case status == "error":
					detail := strings.TrimSpace(msg)
					if detail == "" {
						detail = "执行异常中断"
					}
					h.notifier.Dispatch(NotificationEvent{
						Kind:    "error",
						Level:   "error",
						Title:   "星枢 · 任务执行异常",
						Message: fmt.Sprintf("[%s] 「%s」%s", gameName, title, detail),
						Game:    gameName,
						Task:    title,
					})
				case completed && !wasDaemon:
					cfg := h.notifier.Config()
					if cfg.Triggers.OnQueueDone {
						h.notifier.Dispatch(NotificationEvent{
							Kind:    "queue_done",
							Level:   "info",
							Title:   "星枢 · 队列全部完成",
							Message: fmt.Sprintf("[%s] 队列任务已全部执行完成（最后一项：%s）", gameName, title),
							Game:    gameName,
							Task:    title,
						})
					} else if cfg.Triggers.OnTaskDone {
						detail := strings.TrimSpace(msg)
						if detail != "" {
							detail = "：" + detail
						}
						h.notifier.Dispatch(NotificationEvent{
							Kind:    "task_done",
							Level:   "info",
							Title:   "星枢 · 任务执行完成",
							Message: fmt.Sprintf("[%s] 「%s」已完成%s", gameName, title, detail),
							Game:    gameName,
							Task:    title,
						})
					}
				case status == "paused" || status == "stopped":
					detail := strings.TrimSpace(msg)
					if detail == "" {
						if status == "paused" {
							detail = "已暂停"
						} else {
							detail = "已停止"
						}
					}
					h.notifier.Dispatch(NotificationEvent{
						Kind:    "stopped",
						Level:   "warn",
						Title:   "星枢 · 任务已停止",
						Message: fmt.Sprintf("[%s] 「%s」%s", gameName, title, detail),
						Game:    gameName,
						Task:    title,
					})
				}
			}
			// 2) Auto-resume resident daemon after one-shot queue completes (ok-ww style)
			if shouldResume {
				h.resumeDaemonID = ""
				if _, ok := h.findTaskStateLocked(resumeID); ok {
					h.addLogLocked("info", fmt.Sprintf("队列已结束，自动恢复常驻后台任务「%s」", h.taskTitleLocked(resumeID)))
					if err := h.beginTasksNowLocked([]string{resumeID}, "常驻后台", true); err != nil {
						h.addLogLocked("error", "恢复常驻任务失败："+err.Error())
					}
				}
			}
		} else {
			if h.notifier != nil {
				gameName := h.gameNameLocked(h.activeGameID)
				switch status {
				case "error":
					detail := strings.TrimSpace(msg)
					if detail == "" {
						detail = "执行异常"
					}
					h.notifier.Dispatch(NotificationEvent{
						Kind:    "error",
						Level:   "error",
						Title:   "星枢 · 任务执行异常",
						Message: fmt.Sprintf("[%s] 「%s」%s（队列将继续下一项）", gameName, title, detail),
						Game:    gameName,
						Task:    title,
					})
				case "done":
					detail := strings.TrimSpace(msg)
					if detail != "" {
						detail = "：" + detail
					}
					h.notifier.Dispatch(NotificationEvent{
						Kind:    "task_done",
						Level:   "info",
						Title:   "星枢 · 任务执行完成",
						Message: fmt.Sprintf("[%s] 「%s」已完成%s", gameName, title, detail),
						Game:    gameName,
						Task:    title,
					})
				}
			}
			nextID := h.queue[0]
			h.queue = h.queue[1:]
			h.runSeq++
			h.activeTaskID = nextID
			h.activeRunID = fmt.Sprintf("run-%s-%d", h.instance, h.runSeq)
			h.activeStage = "starting"
			h.taskStatuses[nextID] = "running"
			h.addLogLocked("info", fmt.Sprintf("自动衔接下一项：「%s」（剩余 %d 项）", h.taskTitleLocked(nextID), len(h.queue)))
			h.launchTaskLocked()
		}
		h.wakeLocked()
	}
}

func (h *Hub) proxyEngineJSON(w http.ResponseWriter, method, path string, body io.Reader, timeout time.Duration) {
	h.mu.Lock()
	base := h.engineURL
	h.mu.Unlock()
	if base == "" {
		writeConsoleJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Yotta 引擎控制服务未配置"})
		return
	}
	req, err := http.NewRequest(method, base+path, body)
	if err != nil {
		writeConsoleJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		h.AddDebugLog(fmt.Sprintf("[Proxy] %s %s 失败: %v", method, path, err))
		writeConsoleJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "未连接到 Yotta 引擎控制服务 (18767)，请通过星枢启动后台引擎"})
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 400 {
		snippet := strings.TrimSpace(string(raw))
		if len(snippet) > 240 {
			snippet = snippet[:240] + "…"
		}
		h.AddDebugLog(fmt.Sprintf("[Proxy] %s %s -> HTTP %d: %s", method, path, resp.StatusCode, snippet))
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(raw)
}

func (h *Hub) RegisterRoutes(mux *http.ServeMux) {
	sub, _ := fs.Sub(webFS, "web")
	fileSrv := http.FileServer(http.FS(sub))
	page, pageErr := webFS.ReadFile("web/index.html")
	if pageErr == nil {
		page = bytes.Replace(page, []byte("<!-- app-version -->"), []byte("v"+html.EscapeString(h.version)), 1)
	}

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			if pageErr != nil {
				http.Error(w, "console ui unavailable", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(page)
			return
		}
		fileSrv.ServeHTTP(w, r)
	})

	mux.HandleFunc("GET /api/console/snapshot", func(w http.ResponseWriter, _ *http.Request) {
		writeConsoleJSON(w, http.StatusOK, h.Snapshot())
	})
	mux.HandleFunc("POST /api/console/state", func(w http.ResponseWriter, r *http.Request) {
		var next PersistedState
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&next); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid state: " + err.Error()})
			return
		}
		snap, err := h.UpdateState(next)
		if err != nil {
			writeConsoleJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存控台设置失败：" + err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, snap)
	})
	mux.HandleFunc("POST /api/console/start-all", func(w http.ResponseWriter, _ *http.Request) {
		if err := h.StartAllEnabled(); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, h.Snapshot())
	})
	mux.HandleFunc("POST /api/console/start-single", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			TaskID string `json:"taskId"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil || strings.TrimSpace(req.TaskID) == "" {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "taskId required"})
			return
		}
		if err := h.StartSingle(strings.TrimSpace(req.TaskID)); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, h.Snapshot())
	})
	mux.HandleFunc("POST /api/console/daemon/toggle", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			TaskID  string `json:"taskId"`
			Enabled bool   `json:"enabled"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil || strings.TrimSpace(req.TaskID) == "" {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "taskId required"})
			return
		}
		if err := h.SetDaemonEnabled(strings.TrimSpace(req.TaskID), req.Enabled); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, h.Snapshot())
	})
	mux.HandleFunc("POST /api/console/stop", func(w http.ResponseWriter, _ *http.Request) {
		h.Stop()
		writeConsoleJSON(w, http.StatusOK, h.Snapshot())
	})
	mux.HandleFunc("POST /api/console/clear-logs", func(w http.ResponseWriter, _ *http.Request) {
		h.ClearLogs()
		writeConsoleJSON(w, http.StatusOK, h.Snapshot())
	})
	mux.HandleFunc("GET /api/console/logs/export", h.handleExportLogs)

	mux.HandleFunc("GET /api/console/notifications", func(w http.ResponseWriter, _ *http.Request) {
		writeConsoleJSON(w, http.StatusOK, map[string]any{
			"config":               h.notifier.Config(),
			"enabledExternalCount": h.notifier.EnabledExternalCount(),
		})
	})
	mux.HandleFunc("POST /api/console/notifications", func(w http.ResponseWriter, r *http.Request) {
		var next NotificationConfig
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&next); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "通知配置格式无效：" + err.Error()})
			return
		}
		saved, err := h.notifier.UpdateConfig(next)
		if err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, map[string]any{
			"config":               saved,
			"enabledExternalCount": h.notifier.EnabledExternalCount(),
		})
	})
	mux.HandleFunc("POST /api/console/notifications/test", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Channel string              `json:"channel,omitempty"`
			Config  *NotificationConfig `json:"config,omitempty"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "测试请求格式无效：" + err.Error()})
			return
		}
		cfg := h.notifier.Config()
		if req.Config != nil {
			cfg = *req.Config
		}
		ev := NotificationEvent{
			Kind:      "test",
			Level:     "info",
			Title:     "星枢 · AstralHub 测试通知",
			Message:   fmt.Sprintf("这是一条来自星枢控台的执行通知测试消息（%s），说明该通道配置正确。", time.Now().Format("15:04:05")),
			Game:      "测试空间",
			Task:      "通知连通性测试",
			Timestamp: time.Now(),
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		results := h.notifier.SendNow(ctx, cfg, ev, req.Channel)
		writeConsoleJSON(w, http.StatusOK, map[string]any{
			"results": results,
		})
	})

	// Yotta local resource discovery & import proxies (talks to Yotta.CLI serve-engine on 127.0.0.1:18767)
	mux.HandleFunc("GET /api/console/yotta/catalog", func(w http.ResponseWriter, _ *http.Request) {
		h.mu.Lock()
		base := h.engineURL
		h.mu.Unlock()
		client := &http.Client{Timeout: 3 * time.Second}
		res := map[string]any{
			"connected": false,
			"workflows": []any{},
			"plugins":   []any{},
		}
		if base != "" {
			if r1, err := client.Get(base + "/v1/workflows"); err == nil {
				defer r1.Body.Close()
				if r1.StatusCode == http.StatusOK {
					var wfResp struct {
						Workflows []any `json:"workflows"`
					}
					if json.NewDecoder(r1.Body).Decode(&wfResp) == nil {
						res["connected"] = true
						if wfResp.Workflows != nil {
							res["workflows"] = wfResp.Workflows
						}
					}
				}
			}
			if r2, err := client.Get(base + "/v1/plugins"); err == nil {
				defer r2.Body.Close()
				if r2.StatusCode == http.StatusOK {
					var plgResp struct {
						Plugins []any `json:"plugins"`
					}
					if json.NewDecoder(r2.Body).Decode(&plgResp) == nil && plgResp.Plugins != nil {
						res["plugins"] = plgResp.Plugins
					}
				}
			}
		}
		writeConsoleJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("GET /api/console/yotta/workflows/{workflowId}/parameters", func(w http.ResponseWriter, r *http.Request) {
		path := "/v1/workflows/" + url.PathEscape(r.PathValue("workflowId")) + "/parameters"
		h.proxyEngineJSON(w, http.MethodGet, path, nil, 5*time.Second)
	})
	mux.HandleFunc("PATCH /api/console/yotta/workflows/{workflowId}/parameters", func(w http.ResponseWriter, r *http.Request) {
		path := "/v1/workflows/" + url.PathEscape(r.PathValue("workflowId")) + "/parameters"
		h.proxyEngineJSON(w, http.MethodPatch, path, http.MaxBytesReader(w, r.Body, 1<<20), 5*time.Second)
	})
	mux.HandleFunc("GET /api/console/yotta/plugin-panels", func(w http.ResponseWriter, _ *http.Request) {
		h.proxyEngineJSON(w, http.MethodGet, "/v1/plugin-panels", nil, 5*time.Second)
	})
	mux.HandleFunc("GET /api/console/yotta/plugin-panels/{panelId}", func(w http.ResponseWriter, r *http.Request) {
		path := "/v1/plugin-panels/" + url.PathEscape(r.PathValue("panelId"))
		h.proxyEngineJSON(w, http.MethodGet, path, nil, 12*time.Second)
	})
	mux.HandleFunc("POST /api/console/yotta/plugin-panels/{panelId}/events", func(w http.ResponseWriter, r *http.Request) {
		path := "/v1/plugin-panels/" + url.PathEscape(r.PathValue("panelId")) + "/events"
		h.proxyEngineJSON(w, http.MethodPost, path, http.MaxBytesReader(w, r.Body, 32<<10), 5*time.Second)
	})
	mux.HandleFunc("POST /api/console/yotta/import-workflow", func(w http.ResponseWriter, r *http.Request) {
		h.proxyEngineJSON(w, http.MethodPost, "/v1/workflows/import", http.MaxBytesReader(w, r.Body, 128<<20), 60*time.Second)
	})
	mux.HandleFunc("POST /api/console/yotta/import-plugin", func(w http.ResponseWriter, r *http.Request) {
		h.proxyEngineJSON(w, http.MethodPost, "/v1/plugins/import", http.MaxBytesReader(w, r.Body, 256<<20), 60*time.Second)
	})
	mux.HandleFunc("GET /api/console/yotta/targets", func(w http.ResponseWriter, _ *http.Request) {
		h.proxyEngineJSON(w, http.MethodGet, "/v1/targets", nil, 5*time.Second)
	})
	mux.HandleFunc("GET /api/console/yotta/windows", func(w http.ResponseWriter, _ *http.Request) {
		h.proxyEngineJSON(w, http.MethodGet, "/v1/windows", nil, 5*time.Second)
	})
	mux.HandleFunc("POST /api/console/yotta/workflows/bind-target", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "绑定请求过大"})
			return
		}
		var req struct {
			TargetSlot string `json:"targetSlot"`
		}
		if json.Unmarshal(body, &req) == nil && strings.TrimSpace(req.TargetSlot) != "" {
			h.setActiveGameDefaultTarget(strings.TrimSpace(req.TargetSlot))
		}
		h.proxyEngineJSON(w, http.MethodPost, "/v1/workflows/bind-target", bytes.NewReader(body), 15*time.Second)
	})
	mux.HandleFunc("POST /api/console/yotta/targets/desktop-window", h.handleSaveDesktopTarget)
	mux.HandleFunc("DELETE /api/console/yotta/targets/{slot}", h.handleDeleteTarget)
	mux.HandleFunc("POST /api/console/import-pack", h.handleImportPack)
	h.registerMarketRoutes(mux)

	// LPAC-safe GET endpoints consumed by node.exe via Yotta network/http-session (1000ms host timeout)
	mux.HandleFunc("GET /v1/queue/poll", func(w http.ResponseWriter, r *http.Request) {
		waitDur := time.Duration(0)
		if s := strings.TrimSpace(r.URL.Query().Get("waitMs")); s != "" {
			if v, err := strconv.Atoi(s); err == nil && v >= 0 {
				if v > 700 {
					v = 700
				}
				waitDur = time.Duration(v) * time.Millisecond
			}
		} else if s := strings.TrimSpace(r.URL.Query().Get("wait")); s != "" {
			if v, err := strconv.Atoi(s); err == nil && v > 0 {
				waitDur = 700 * time.Millisecond
			}
		}
		cmd := h.PollNext(r.Context(), waitDur)
		writeConsoleJSON(w, http.StatusOK, cmd)
	})
	mux.HandleFunc("GET /v1/queue/stop-check", func(w http.ResponseWriter, r *http.Request) {
		runID := strings.TrimSpace(r.URL.Query().Get("runId"))
		writeConsoleJSON(w, http.StatusOK, map[string]bool{"stop": h.IsStopRequested(runID)})
	})
	mux.HandleFunc("GET /v1/queue/report", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		h.Report(
			strings.TrimSpace(q.Get("runId")),
			strings.TrimSpace(q.Get("status")),
			strings.TrimSpace(q.Get("stage")),
			strings.TrimSpace(q.Get("msg")),
		)
		writeConsoleJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func writeConsoleJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *Hub) handleSaveDesktopTarget(w http.ResponseWriter, r *http.Request) {
	if !h.Idle() {
		writeConsoleJSON(w, http.StatusConflict, map[string]string{"error": "请先停止当前运行中的任务，再修改目标窗口配置"})
		return
	}
	base := h.getEngineURL()
	if base == "" {
		writeConsoleJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "本地 Yotta 引擎未在线"})
		return
	}
	var raw map[string]any
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&raw); err != nil {
		writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "目标窗口参数无效"})
		return
	}
	var bindIDs []string
	if list, ok := raw["bindWorkflowIds"].([]any); ok {
		for _, item := range list {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				bindIDs = append(bindIDs, strings.TrimSpace(s))
			}
		}
	}
	delete(raw, "bindWorkflowIds")

	bodyBytes, _ := json.Marshal(raw)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(base+"/v1/targets/desktop-window", "application/json", bytes.NewReader(bodyBytes))
	if err != nil {
		writeConsoleJSON(w, http.StatusBadGateway, map[string]string{"error": "连接 Yotta 引擎失败：" + err.Error()})
		return
	}
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(respBytes)
		return
	}
	var saved struct {
		OK           bool   `json:"ok"`
		Slot         string `json:"slot"`
		Applications any    `json:"applications"`
		Targets      any    `json:"targets"`
	}
	_ = json.Unmarshal(respBytes, &saved)

	restarted, warn := h.maybeRestartEngine(r.Context())
	boundCount := 0
	var bindFailures []string
	if len(bindIDs) > 0 && saved.Slot != "" {
		h.setActiveGameDefaultTarget(saved.Slot)
		if liveBase := h.getEngineURL(); liveBase != "" {
			bindPayload, _ := json.Marshal(map[string]any{
				"workflowIds": bindIDs,
				"targetSlot":  saved.Slot,
			})
			if bResp, bErr := client.Post(liveBase+"/v1/workflows/bind-target", "application/json", bytes.NewReader(bindPayload)); bErr == nil {
				var bRes struct {
					BoundCount int      `json:"boundCount"`
					Failures   []string `json:"failures"`
				}
				_ = json.NewDecoder(io.LimitReader(bResp.Body, 1<<20)).Decode(&bRes)
				bResp.Body.Close()
				boundCount = bRes.BoundCount
				bindFailures = bRes.Failures
			}
		}
	}
	h.addPackLog("info", fmt.Sprintf("已保存目标窗口「%s」（已绑定 %d 条工作流）", saved.Slot, boundCount))
	writeConsoleJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"slot":            saved.Slot,
		"restartedEngine": restarted,
		"warning":         warn,
		"boundCount":      boundCount,
		"bindFailures":    bindFailures,
		"applications":    saved.Applications,
		"targets":         saved.Targets,
	})
}

func (h *Hub) handleDeleteTarget(w http.ResponseWriter, r *http.Request) {
	if !h.Idle() {
		writeConsoleJSON(w, http.StatusConflict, map[string]string{"error": "请先停止当前运行中的任务，再删除目标窗口"})
		return
	}
	base := h.getEngineURL()
	if base == "" {
		writeConsoleJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "本地 Yotta 引擎未在线"})
		return
	}
	slot := url.PathEscape(strings.TrimSpace(r.PathValue("slot")))
	req, err := http.NewRequestWithContext(r.Context(), http.MethodDelete, base+"/v1/targets/"+slot, nil)
	if err != nil {
		writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		writeConsoleJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(respBytes)
		return
	}
	restarted, warn := h.maybeRestartEngine(r.Context())
	var delRes map[string]any
	_ = json.Unmarshal(respBytes, &delRes)
	if delRes == nil {
		delRes = map[string]any{"ok": true}
	}
	delRes["restartedEngine"] = restarted
	if warn != "" {
		delRes["warning"] = warn
	}
	writeConsoleJSON(w, http.StatusOK, delRes)
}

func (h *Hub) activeGameDefaultTarget() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if g, ok := h.activeGameLocked(); ok {
		return strings.TrimSpace(g.DefaultTargetSlot)
	}
	return ""
}

func (h *Hub) setActiveGameDefaultTarget(slot string) {
	slot = strings.TrimSpace(slot)
	if slot == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.state.Games {
		if h.state.Games[i].ID == h.state.ActiveGame {
			if h.state.Games[i].DefaultTargetSlot != slot {
				h.state.Games[i].DefaultTargetSlot = slot
				_ = h.saveLocked(h.state)
			}
			return
		}
	}
}

func (h *Hub) ensureWorkflowTargetBound(client *http.Client, engineURL, workflowID, targetSlot string) {
	pResp, err := client.Get(engineURL + "/v1/workflows/" + url.PathEscape(workflowID) + "/parameters")
	if err != nil {
		return
	}
	var cfg struct {
		Revision int `json:"revision"`
		Targets  []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"targets"`
		Values map[string]any `json:"values"`
	}
	decErr := json.NewDecoder(io.LimitReader(pResp.Body, 1<<20)).Decode(&cfg)
	pResp.Body.Close()
	if decErr != nil || len(cfg.Targets) == 0 {
		return
	}
	patchVals := map[string]any{}
	for _, role := range cfg.Targets {
		if role.Kind != "" && role.Kind != "desktop-window" && role.Kind != "automation" {
			continue
		}
		key := "@target/" + role.ID
		v, ok := cfg.Values[key]
		if !ok || v == nil || strings.TrimSpace(fmt.Sprintf("%v", v)) == "" {
			patchVals[key] = targetSlot
		}
	}
	if len(patchVals) == 0 {
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"revision": cfg.Revision,
		"values":   patchVals,
	})
	req, err := http.NewRequest(http.MethodPatch, engineURL+"/v1/workflows/"+url.PathEscape(workflowID)+"/parameters", bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if bResp, bErr := client.Do(req); bErr == nil {
		h.AddDebugLog(fmt.Sprintf("[目标绑定] 自动为工作流 %s 补全 %d 个未绑定目标槽位 -> %q (HTTP %d)", workflowID, len(patchVals), targetSlot, bResp.StatusCode))
		bResp.Body.Close()
	} else {
		h.AddDebugLog(fmt.Sprintf("[目标绑定] 自动绑定工作流 %s 到 %q 失败: %v", workflowID, targetSlot, bErr))
	}
}
