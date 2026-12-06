package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"astralhub.local/astralhub/internal/console"
	"golang.org/x/sys/windows"
)

const (
	enginePort = 18767
	engineURL  = "http://127.0.0.1:18767"
)

type engineSettings struct {
	CLIPath    string `json:"cliPath"`
	DataRoot   string `json:"dataRoot"`
	DispatchID string `json:"dispatchId"`
}

type engineStatus struct {
	Settings        engineSettings `json:"settings"`
	State           string         `json:"state"`
	Message         string         `json:"message,omitempty"`
	Owned           bool           `json:"owned"`
	EditorRunning   bool           `json:"editorRunning"`
	EditorAvailable bool           `json:"editorAvailable"`
	ResolvedCLI     string         `json:"resolvedCli,omitempty"`
}

type ownedEngine struct {
	pid     int
	job     windows.Handle
	done    chan struct{}
	err     error
	started time.Time
}

type editorSession struct {
	pid  int
	done chan struct{}
	err  error
}

type engine struct {
	mu            sync.Mutex
	path          string
	hub           *console.Hub
	status        engineStatus
	child         *ownedEngine
	editor        *editorSession
	retry         chan struct{}
	attempted     bool
	restarting    bool
	provisioning  bool
	provisionDone bool
}

func newEngine(path string, hub *console.Hub) (*engine, error) {
	settings := engineSettings{
		CLIPath:    strings.TrimSpace(os.Getenv("ASTRALHUB_YOTTA_CLI")),
		DataRoot:   envDefault("ASTRALHUB_YOTTA_ROOT", strings.TrimSpace(os.Getenv("YOTTA_ROOT"))),
		DispatchID: envDefault("ASTRALHUB_DISPATCH_ID", ""),
	}
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &settings); err != nil {
			return nil, fmt.Errorf("读取 Yotta 连接设置：%w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	eng := &engine{
		path: path, hub: hub, retry: make(chan struct{}, 1),
		status: engineStatus{Settings: settings, State: "connecting"},
	}
	eng.refreshAvailabilityLocked()
	return eng, nil
}

func (e *engine) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/console/engine", func(w http.ResponseWriter, _ *http.Request) {
		e.mu.Lock()
		e.refreshAvailabilityLocked()
		status := e.status
		e.mu.Unlock()
		writeJSON(w, http.StatusOK, status)
	})
	mux.HandleFunc("POST /api/console/engine/retry", func(w http.ResponseWriter, _ *http.Request) {
		e.signalRetry()
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/console/engine/open-editor", func(w http.ResponseWriter, _ *http.Request) {
		msg, code, err := e.openEditor()
		if err != nil {
			writeJSON(w, code, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
	})
	mux.HandleFunc("POST /api/console/engine/settings", func(w http.ResponseWriter, r *http.Request) {
		var next engineSettings
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&next); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Yotta 连接设置格式无效"})
			return
		}
		next.CLIPath = strings.Trim(strings.TrimSpace(next.CLIPath), "\"")
		next.DataRoot = strings.Trim(strings.TrimSpace(next.DataRoot), "\"")
		next.DispatchID = strings.TrimSpace(next.DispatchID)
		if (next.CLIPath != "" && !filepath.IsAbs(next.CLIPath)) || (next.DataRoot != "" && !filepath.IsAbs(next.DataRoot)) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请使用 CLI 和数据目录的绝对路径"})
			return
		}
		if err := e.saveSettings(next); err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		e.signalRetry()
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	})
}

func resolveCLIPath(explicit string) (string, error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", err
		}
		if info, err := os.Stat(abs); err == nil && !info.IsDir() {
			return abs, nil
		}
		return "", fmt.Errorf("未找到指定的 Yotta.CLI.exe：%s", abs)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates := []string{
			filepath.Join(exeDir, "yotta", "Yotta.CLI.exe"),
			filepath.Join(exeDir, "resources", "yotta", "Yotta.CLI.exe"),
			filepath.Join(exeDir, "Yotta.CLI.exe"),
		}
		for _, cand := range candidates {
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				return cand, nil
			}
		}
	}
	if discovered, err := exec.LookPath("Yotta.CLI.exe"); err == nil {
		if abs, absErr := filepath.Abs(discovered); absErr == nil {
			return abs, nil
		}
		return discovered, nil
	}
	return "", errors.New("未找到内置或本地 Yotta.CLI.exe，请在引擎设置中填写其完整路径")
}

func resolveGUIPath(explicitCLI string) (string, error) {
	if cliPath, err := resolveCLIPath(explicitCLI); err == nil {
		cand := filepath.Join(filepath.Dir(cliPath), "Yotta.exe")
		if info, statErr := os.Stat(cand); statErr == nil && !info.IsDir() {
			return cand, nil
		}
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		for _, cand := range []string{
			filepath.Join(exeDir, "yotta", "Yotta.exe"),
			filepath.Join(exeDir, "resources", "yotta", "Yotta.exe"),
		} {
			if info, statErr := os.Stat(cand); statErr == nil && !info.IsDir() {
				return cand, nil
			}
		}
	}
	return "", errors.New("未找到 Yotta.exe，无法打开图形化工作流编辑器")
}

func (e *engine) refreshAvailabilityLocked() {
	if cli, err := resolveCLIPath(e.status.Settings.CLIPath); err == nil {
		e.status.ResolvedCLI = cli
	} else {
		e.status.ResolvedCLI = ""
	}
	_, guiErr := resolveGUIPath(e.status.Settings.CLIPath)
	e.status.EditorAvailable = guiErr == nil
}

func (e *engine) openEditor() (string, int, error) {
	e.mu.Lock()
	if !e.hub.Idle() {
		e.mu.Unlock()
		return "", http.StatusConflict, errors.New("请先停止当前运行中的任务，再打开 Yotta 编辑器")
	}
	if e.editor != nil {
		select {
		case <-e.editor.done:
			e.editor = nil
		default:
			e.mu.Unlock()
			return "Yotta 编辑器已在运行中", http.StatusOK, nil
		}
	}
	guiPath, err := resolveGUIPath(e.status.Settings.CLIPath)
	if err != nil {
		e.mu.Unlock()
		return "", http.StatusNotFound, err
	}
	dataRoot := e.status.Settings.DataRoot
	childToStop := e.child
	e.child = nil
	e.hub.SetEngineURL("")
	e.mu.Unlock()

	// Release writer lease held by our managed serve-engine before launching Yotta.exe GUI.
	if childToStop != nil {
		terminateChild(childToStop)
	}

	if pid, pidErr := engineListenerPID(); pidErr == nil && pid != 0 {
		e.signalRetry()
		return "", http.StatusConflict, errors.New("端口 18767 上存在外部 Yotta 引擎实例，请先关闭后再打开编辑器")
	}

	cmd := exec.Command(guiPath)
	cmd.Dir = filepath.Dir(guiPath)
	if dataRoot != "" {
		env := make([]string, 0, len(os.Environ())+1)
		for _, kv := range os.Environ() {
			if strings.HasPrefix(strings.ToUpper(kv), "YOTTA_ROOT=") {
				continue
			}
			env = append(env, kv)
		}
		env = append(env, "YOTTA_ROOT="+dataRoot)
		cmd.Env = env
	}
	if err := cmd.Start(); err != nil {
		e.signalRetry()
		return "", http.StatusInternalServerError, fmt.Errorf("启动 Yotta 编辑器失败：%w", err)
	}

	session := &editorSession{pid: cmd.Process.Pid, done: make(chan struct{})}
	go func() {
		session.err = cmd.Wait()
		close(session.done)
		e.signalRetry()
	}()

	e.mu.Lock()
	e.editor = session
	e.attempted = false
	e.status.EditorRunning = true
	e.setStatus("editor", "Yotta 编辑器运行中；编排完成后关闭编辑器窗口，星枢将自动恢复引擎连接", false)
	e.mu.Unlock()
	return "已打开 Yotta 工作流编辑器，关闭编辑器后星枢将自动恢复引擎", http.StatusOK, nil
}

func (e *engine) saveSettings(next engineSettings) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if next == e.status.Settings {
		return nil
	}
	if !e.hub.Idle() {
		return errors.New("请先让当前队列结束，再更改 Yotta 连接设置")
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp := e.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, e.path); err != nil {
		return err
	}
	e.status.Settings = next
	e.provisionDone = false
	e.refreshAvailabilityLocked()
	if e.child != nil {
		e.status.Message = "新设置已保存，将在星枢退出后重新启动时生效"
	} else {
		e.hub.SetEngineURL("")
	}
	return nil
}

func (e *engine) signalRetry() {
	select {
	case e.retry <- struct{}{}:
	default:
	}
}

func (e *engine) run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	defer e.stopChild()
	for {
		if ctx.Err() != nil {
			return
		}
		e.refresh()
		e.maybeProvisionBundledPlugins(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-e.retry:
			e.mu.Lock()
			e.attempted = false
			e.provisionDone = false
			e.mu.Unlock()
		}
	}
}

func (e *engine) setStatus(state, message string, owned bool) {
	prevState, prevMsg := e.status.State, e.status.Message
	e.status.State, e.status.Owned = state, owned
	if owned && state == "online" && strings.Contains(e.status.Message, "新设置已保存") {
		message = e.status.Message
	}
	e.status.Message = message
	base := ""
	if state == "online" {
		base = engineURL
	}
	e.hub.SetEngineURL(base)
	if state != prevState || (message != "" && message != prevMsg) {
		lvl := "debug"
		if state == "offline" && prevState == "online" {
			lvl = "warn"
		}
		detail := fmt.Sprintf("[引擎状态] %s -> %s (owned=%v)", prevState, state, owned)
		if message != "" {
			detail += " · " + message
		}
		e.hub.AddLog(lvl, detail)
	}
}

func (e *engine) maybeProvisionBundledPlugins(ctx context.Context) {
	e.mu.Lock()
	if e.status.State != "online" || e.provisionDone || e.provisioning || e.restarting || !e.hub.Idle() {
		e.mu.Unlock()
		return
	}
	dir := resolveBundledPluginsDir()
	if dir == "" {
		e.provisionDone = true
		e.mu.Unlock()
		return
	}
	e.provisioning = true
	owned := e.status.Owned
	e.mu.Unlock()

	go func() {
		defer func() {
			e.mu.Lock()
			e.provisioning = false
			e.provisionDone = true
			e.mu.Unlock()
		}()
		var restartFn func(context.Context) error
		if owned {
			restartFn = e.RestartAndWait
		}
		_, _ = ensureBundledPlugins(ctx, engineURL, dir, restartFn, e.hub.AddLog)
	}()
}

func (e *engine) refresh() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.restarting {
		return
	}
	e.refreshAvailabilityLocked()

	if e.editor != nil {
		select {
		case <-e.editor.done:
			e.editor = nil
			e.status.EditorRunning = false
			e.attempted = false
		default:
			e.status.EditorRunning = true
			e.setStatus("editor", "Yotta 编辑器运行中；编排完成后关闭编辑器窗口，星枢将自动恢复引擎连接", false)
			return
		}
	}

	if child := e.child; child != nil {
		select {
		case <-child.done:
			windows.CloseHandle(child.job)
			e.child = nil
			if isProcessNameRunning("Yotta.exe") {
				e.status.EditorRunning = true
				e.attempted = false
				e.setStatus("editor", "检测到 Yotta 编辑器正在运行；关闭编辑器后将自动恢复引擎连接", false)
				return
			}
			msg := "Yotta 已退出，请查看星枢数据目录的 yotta.log 后重试"
			if child.err != nil {
				msg += "（" + child.err.Error() + "）"
			}
			e.setStatus("offline", msg, false)
		default:
		}
	}

	pid, err := engineListenerPID()
	if err != nil {
		e.setStatus("offline", "无法核对 18767 的进程："+err.Error(), false)
		return
	}
	if pid != 0 {
		e.status.EditorRunning = false
		owned := e.child != nil && pid == e.child.pid
		if !engineReady() {
			e.setStatus("offline", "18767 已被占用，未检测到 Yotta serve-engine", owned)
			return
		}
		if !owned && e.status.Settings.DataRoot != "" {
			e.setStatus("offline", "18767 上已有 Yotta，无法核对其数据目录。请在原应用退出该实例后重试", false)
			return
		}
		e.setStatus("online", "", owned)
		return
	}

	// If external Yotta.exe GUI is running, pause serve-engine startup cleanly until GUI exits.
	if e.child == nil && isProcessNameRunning("Yotta.exe") {
		e.status.EditorRunning = true
		e.attempted = false
		e.setStatus("editor", "检测到 Yotta 编辑器正在运行；关闭编辑器后将自动恢复引擎连接", false)
		return
	}
	e.status.EditorRunning = false

	if e.child != nil {
		if time.Since(e.child.started) < 35*time.Second {
			e.setStatus("connecting", "", true)
			return
		}
		e.setStatus("offline", "Yotta 启动超时，请查看 yotta.log 后重试", true)
		if e.attempted {
			return
		}
		terminateChild(e.child)
		e.child = nil
	}
	if e.attempted {
		if e.status.State == "online" || e.status.State == "connecting" || e.status.State == "editor" {
			e.setStatus("offline", "Yotta 连接已断开，请重试", false)
		}
		return
	}
	e.attempted = true
	child, err := e.start()
	if err != nil {
		e.setStatus("offline", err.Error(), false)
		return
	}
	e.child = child
	e.setStatus("connecting", "", true)
}

func (e *engine) start() (*ownedEngine, error) {
	cfg := e.status.Settings
	path, err := resolveCLIPath(cfg.CLIPath)
	if err != nil {
		return nil, err
	}
	args := []string{"--timeout", "8760h"}
	if cfg.DataRoot != "" {
		args = append(args, "--data-root", cfg.DataRoot)
	}
	args = append(args, "serve-engine")
	if cfg.DispatchID != "" {
		args = append(args, cfg.DispatchID)
	}
	logFile, err := os.OpenFile(filepath.Join(filepath.Dir(e.path), "yotta.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(path, args...)
	cmd.Dir = filepath.Dir(path)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	job, err := startOwned(cmd)
	_ = logFile.Close()
	if err != nil {
		return nil, err
	}
	child := &ownedEngine{pid: cmd.Process.Pid, job: job, done: make(chan struct{}), started: time.Now()}
	go func() {
		child.err = cmd.Wait()
		close(child.done)
	}()
	return child, nil
}

func (e *engine) stopChild() {
	e.mu.Lock()
	child := e.child
	e.child = nil
	e.mu.Unlock()
	if child != nil {
		terminateChild(child)
	}
}

// RestartAndWait restarts the managed Yotta serve-engine so newly imported plugins activate immediately.
func (e *engine) RestartAndWait(ctx context.Context) error {
	e.mu.Lock()
	if !e.hub.Idle() {
		e.mu.Unlock()
		return errors.New("当前存在运行中的任务，暂无法重启引擎")
	}
	if e.restarting {
		e.mu.Unlock()
		return errors.New("引擎正在重载中，请稍候")
	}
	e.restarting = true
	child := e.child
	e.child = nil
	e.hub.SetEngineURL("")
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.restarting = false
		e.mu.Unlock()
	}()

	if child != nil {
		terminateChild(child)
	}

	if pid, err := engineListenerPID(); err == nil && pid != 0 {
		// An externally managed Yotta serve-engine is listening; we cannot restart it.
		e.mu.Lock()
		e.setStatus("online", "", false)
		e.mu.Unlock()
		return errors.New("当前连接的是外部 Yotta 引擎实例，请手动重启该实例以激活新插件")
	}

	e.mu.Lock()
	e.attempted = true
	nextChild, err := e.start()
	if err != nil {
		e.setStatus("offline", err.Error(), false)
		e.mu.Unlock()
		return err
	}
	e.child = nextChild
	e.setStatus("connecting", "正在重载 Yotta 引擎以激活新插件…", true)
	e.mu.Unlock()

	deadline := time.Now().Add(35 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-nextChild.done:
			return errors.New("重载 Yotta 引擎时进程异常退出")
		default:
		}
		if engineReady() {
			e.mu.Lock()
			e.setStatus("online", "", true)
			e.mu.Unlock()
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("等待 Yotta 引擎重载就绪超时")
}

func terminateChild(child *ownedEngine) {
	defer windows.CloseHandle(child.job)
	select {
	case <-child.done:
		return
	default:
	}
	if pid, err := engineListenerPID(); err == nil && pid == child.pid && engineReady() {
		client := &http.Client{Timeout: 900 * time.Millisecond}
		if resp, err := client.Post(engineURL+"/v1/shutdown", "application/json", nil); err == nil {
			resp.Body.Close()
		}
		select {
		case <-child.done:
		case <-time.After(6 * time.Second):
		}
	}
}

func engineReady() bool {
	client := &http.Client{Timeout: 400 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Get(engineURL + "/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var health struct {
		OK   bool   `json:"ok"`
		Mode string `json:"mode"`
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4096)).Decode(&health) == nil &&
		health.OK && health.Mode == "serve-engine"
}
