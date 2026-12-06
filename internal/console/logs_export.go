package console

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	maxHubLogsInMemory = 2000
	maxSnapshotLogs    = 600
	maxYottaLogTail    = 128 << 10 // 128 KiB
)

// SetDataDir records AstralHub's data directory so diagnostic log export can include yotta.log.
func (h *Hub) SetDataDir(dir string) {
	h.mu.Lock()
	h.dataDir = strings.TrimSpace(dir)
	notifier := h.notifier
	h.mu.Unlock()
	if notifier != nil && strings.TrimSpace(dir) != "" {
		notifier.SetPath(filepath.Join(strings.TrimSpace(dir), "notifications.json"))
	}
}

// AddDebugLog appends a verbose diagnostic log entry (captured for detailed view & log export).
func (h *Hub) AddDebugLog(msg string) {
	h.AddLog("debug", msg)
}

func readFileTail(path string, maxBytes int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := info.Size()
	start := int64(0)
	truncated := false
	if size > maxBytes {
		start = size - maxBytes
		truncated = true
	}
	if start > 0 {
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return "", err
		}
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return "", err
	}
	text := string(raw)
	if truncated {
		if idx := strings.IndexByte(text, '\n'); idx >= 0 && idx+1 < len(text) {
			text = text[idx+1:]
		}
		text = fmt.Sprintf("... (earlier %d bytes omitted) ...\n%s", start, text)
	}
	return text, nil
}

// BuildDiagnosticReport assembles a full shareable diagnostic log bundle (metadata, plugins, tasks, full logs, yotta.log tail).
func (h *Hub) BuildDiagnosticReport() string {
	h.mu.Lock()
	ver := h.version
	dataDir := h.dataDir
	engineURL := h.engineURL
	companionReady := h.companionReady
	companionVer := h.companionVer
	running := h.running
	activeGameID := h.activeGameID
	activeTaskID := h.activeTaskID
	activeStage := h.activeStage
	activeRunID := h.activeRunID
	stateActiveGame := h.state.ActiveGame
	gamesCopy := append([]GameSpace(nil), h.state.Games...)
	logsCopy := append([]LogEntry(nil), h.logs...)
	h.mu.Unlock()

	var b strings.Builder
	now := time.Now()
	fmt.Fprintf(&b, "================================================================\n")
	fmt.Fprintf(&b, "星枢 · AstralHub 诊断日志报告\n")
	fmt.Fprintf(&b, "导出时间: %s\n", now.Format("2006-01-02 15:04:05 -0700"))
	fmt.Fprintf(&b, "应用版本: %s\n", ver)
	fmt.Fprintf(&b, "运行环境: %s/%s (Go %s, CPUs=%d)\n", runtime.GOOS, runtime.GOARCH, runtime.Version(), runtime.NumCPU())
	fmt.Fprintf(&b, "引擎连接: engineURL=%q companionReady=%v companionVer=%q\n", engineURL, companionReady, companionVer)
	fmt.Fprintf(&b, "运行状态: running=%v game=%q task=%q stage=%q runId=%q\n", running, activeGameID, activeTaskID, activeStage, activeRunID)
	fmt.Fprintf(&b, "================================================================\n\n")

	fmt.Fprintf(&b, "## 1. 游戏空间与任务配置 (activeGame=%q)\n", stateActiveGame)
	for _, g := range gamesCopy {
		fmt.Fprintf(&b, "- 游戏 [%s] %s (defaultTargetSlot=%q, tasks=%d)\n", g.ID, g.Name, g.DefaultTargetSlot, len(g.Tasks))
		for _, t := range g.Tasks {
			paramsJSON, _ := json.Marshal(t.Params)
			fmt.Fprintf(&b, "    * [%s] %s | src=%s mode=%q enabled=%v wf=%q params=%s\n",
				t.ID, t.Title, t.Source, t.Mode, t.Enabled, t.WorkflowID, string(paramsJSON))
		}
	}
	fmt.Fprintf(&b, "\n")

	if engineURL != "" {
		client := &http.Client{Timeout: 2500 * time.Millisecond}
		fmt.Fprintf(&b, "## 2. 本地 Yotta 插件与目标窗口\n")
		if resp, err := client.Get(engineURL + "/v1/plugins"); err == nil {
			var pBody struct {
				Plugins []struct {
					ID              string `json:"id"`
					Name            string `json:"name"`
					Version         string `json:"version"`
					Enabled         bool   `json:"enabled"`
					Loaded          bool   `json:"loaded"`
					RestartRequired bool   `json:"restartRequired"`
				} `json:"plugins"`
			}
			if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&pBody) == nil {
				for _, p := range pBody.Plugins {
					fmt.Fprintf(&b, "- 插件: %s v%s (id=%s enabled=%v loaded=%v restartReq=%v)\n",
						p.Name, p.Version, p.ID, p.Enabled, p.Loaded, p.RestartRequired)
				}
			}
			resp.Body.Close()
		} else {
			fmt.Fprintf(&b, "- 读取插件列表失败: %v\n", err)
		}
		if resp, err := client.Get(engineURL + "/v1/targets"); err == nil {
			var tBody struct {
				Targets []struct {
					Slot       string `json:"slot"`
					Label      string `json:"label"`
					TargetKind string `json:"targetKind"`
				} `json:"targets"`
			}
			if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tBody) == nil {
				for _, t := range tBody.Targets {
					fmt.Fprintf(&b, "- 目标槽位: slot=%q label=%q kind=%q\n", t.Slot, t.Label, t.TargetKind)
				}
			}
			resp.Body.Close()
		}
		fmt.Fprintf(&b, "\n")
	}

	fmt.Fprintf(&b, "## 3. 控台与任务日志 (共 %d 条，含详细调试日志)\n", len(logsCopy))
	for _, entry := range logsCopy {
		fmt.Fprintf(&b, "[%s] [%-5s] #%d %s\n", entry.Time, strings.ToUpper(entry.Level), entry.ID, entry.Text)
	}
	fmt.Fprintf(&b, "\n")

	if dataDir != "" {
		yottaLogPath := filepath.Join(dataDir, "yotta.log")
		fmt.Fprintf(&b, "## 4. Yotta 引擎进程日志尾部 (%s)\n", filepath.Base(yottaLogPath))
		if tail, err := readFileTail(yottaLogPath, maxYottaLogTail); err == nil {
			if strings.TrimSpace(tail) == "" {
				fmt.Fprintf(&b, "(空)\n")
			} else {
				b.WriteString(tail)
				if !strings.HasSuffix(tail, "\n") {
					b.WriteByte('\n')
				}
			}
		} else {
			fmt.Fprintf(&b, "(未找到或无法读取 yotta.log: %v)\n", err)
		}
	}

	return b.String()
}

func (h *Hub) handleExportLogs(w http.ResponseWriter, _ *http.Request) {
	report := h.BuildDiagnosticReport()
	filename := fmt.Sprintf("astralhub-diag-%s.log", time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, report)
}
