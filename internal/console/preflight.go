package console

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

type preflightDesktopWindow struct {
	Title       string `json:"title"`
	ClassName   string `json:"className"`
	Executable  string `json:"executable"`
	ProcessName string `json:"processName"`
	PID         uint32 `json:"pid"`
}

type preflightTargetProfile struct {
	ApplicationSlot  string `json:"applicationSlot"`
	WindowClass      string `json:"windowClass"`
	WindowTitle      string `json:"windowTitle"`
	WindowTitleMatch string `json:"windowTitleMatch"`
}

func matchesDesktopTarget(win preflightDesktopWindow, targetExe string, prof preflightTargetProfile) bool {
	if targetExe != "" {
		wantBase := strings.ToLower(filepath.Base(targetExe))
		winBase := strings.ToLower(filepath.Base(win.Executable))
		procBase := strings.ToLower(strings.TrimSpace(win.ProcessName))
		if !strings.EqualFold(win.Executable, targetExe) && winBase != wantBase && procBase != wantBase {
			return false
		}
	}
	if cls := strings.TrimSpace(prof.WindowClass); cls != "" {
		if !strings.EqualFold(strings.TrimSpace(win.ClassName), cls) {
			return false
		}
	}
	if title := prof.WindowTitle; strings.TrimSpace(title) != "" {
		mode := strings.ToLower(strings.TrimSpace(prof.WindowTitleMatch))
		if mode == "regex" {
			re, err := regexp.Compile(title)
			if err == nil && !re.MatchString(win.Title) {
				return false
			}
		} else {
			if win.Title != title && strings.TrimSpace(win.Title) != strings.TrimSpace(title) {
				return false
			}
		}
	}
	return true
}

// verifyWorkflowTargetWindowReady checks whether desktop-window targets bound to workflowID
// currently have a running window. It fails fast (<50ms) when the game is not launched instead
// of letting workflows spin until their internal 20s timeout expires.
func (h *Hub) verifyWorkflowTargetWindowReady(client *http.Client, engineURL, workflowID string) error {
	if engineURL == "" || workflowID == "" {
		return nil
	}

	// 1. Read workflow target bindings
	pResp, err := client.Get(engineURL + "/v1/workflows/" + url.PathEscape(workflowID) + "/parameters")
	if err != nil {
		return nil
	}
	var wfCfg struct {
		Targets []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"targets"`
		Values map[string]any `json:"values"`
	}
	decErr := json.NewDecoder(io.LimitReader(pResp.Body, 1<<20)).Decode(&wfCfg)
	pResp.Body.Close()
	if decErr != nil || len(wfCfg.Targets) == 0 {
		return nil
	}

	boundSlots := make([]string, 0, len(wfCfg.Targets))
	seenSlot := map[string]bool{}
	for _, role := range wfCfg.Targets {
		if role.Kind != "" && role.Kind != "desktop-window" && role.Kind != "automation" {
			continue
		}
		v, ok := wfCfg.Values["@target/"+role.ID]
		if !ok || v == nil {
			continue
		}
		slot := strings.TrimSpace(fmt.Sprintf("%v", v))
		if slot != "" && !seenSlot[slot] {
			seenSlot[slot] = true
			boundSlots = append(boundSlots, slot)
		}
	}
	if len(boundSlots) == 0 {
		return nil
	}

	// 2. Read target definitions & application executables
	tResp, err := client.Get(engineURL + "/v1/targets")
	if err != nil {
		return nil
	}
	var tCfg struct {
		Applications []struct {
			Slot       string `json:"slot"`
			Executable string `json:"executable"`
		} `json:"applications"`
		Targets []struct {
			Slot       string                 `json:"slot"`
			Label      string                 `json:"label"`
			TargetKind string                 `json:"targetKind"`
			Profile    preflightTargetProfile `json:"profile"`
		} `json:"targets"`
	}
	tErr := json.NewDecoder(io.LimitReader(tResp.Body, 1<<20)).Decode(&tCfg)
	tResp.Body.Close()
	if tErr != nil || len(tCfg.Targets) == 0 {
		return nil
	}

	appExeBySlot := map[string]string{}
	for _, a := range tCfg.Applications {
		appExeBySlot[a.Slot] = strings.TrimSpace(a.Executable)
	}
	targetBySlot := map[string]struct {
		Label   string
		Kind    string
		Profile preflightTargetProfile
	}{}
	for _, t := range tCfg.Targets {
		targetBySlot[t.Slot] = struct {
			Label   string
			Kind    string
			Profile preflightTargetProfile
		}{Label: t.Label, Kind: t.TargetKind, Profile: t.Profile}
	}

	// Collect desktop-window targets that have at least one matcher
	type checkItem struct {
		slot    string
		label   string
		exe     string
		profile preflightTargetProfile
	}
	var checks []checkItem
	for _, slot := range boundSlots {
		t, ok := targetBySlot[slot]
		if !ok || t.Kind != "desktop-window" {
			continue
		}
		exe := appExeBySlot[t.Profile.ApplicationSlot]
		if exe == "" && strings.TrimSpace(t.Profile.WindowClass) == "" && strings.TrimSpace(t.Profile.WindowTitle) == "" {
			continue
		}
		label := strings.TrimSpace(t.Label)
		if label == "" {
			label = slot
		}
		checks = append(checks, checkItem{slot: slot, label: label, exe: exe, profile: t.Profile})
	}
	if len(checks) == 0 {
		return nil
	}

	// 3. List currently visible desktop windows
	wResp, err := client.Get(engineURL + "/v1/windows")
	if err != nil {
		return nil
	}
	var wCfg struct {
		Windows []preflightDesktopWindow `json:"windows"`
	}
	wErr := json.NewDecoder(io.LimitReader(wResp.Body, 2<<20)).Decode(&wCfg)
	wResp.Body.Close()
	if wErr != nil || len(wCfg.Windows) == 0 {
		// Never false-fail if desktop window enumeration is unavailable.
		return nil
	}

	for _, chk := range checks {
		matched := false
		for _, win := range wCfg.Windows {
			if matchesDesktopTarget(win, chk.exe, chk.profile) {
				matched = true
				h.AddDebugLog(fmt.Sprintf("[窗口预检] 已命中目标窗口「%s」-> pid=%d title=%q exe=%s",
					chk.label, win.PID, win.Title, filepath.Base(win.Executable)))
				break
			}
		}
		if !matched {
			hint := strings.TrimSpace(chk.profile.WindowTitle)
			if chk.exe != "" {
				base := filepath.Base(chk.exe)
				if hint != "" {
					hint += " / " + base
				} else {
					hint = base
				}
			}
			h.AddDebugLog(fmt.Sprintf("[窗口预检] 未命中目标窗口 slot=%q label=%q exe=%q class=%q title=%q（当前共扫描 %d 个可见窗口）",
				chk.slot, chk.label, chk.exe, chk.profile.WindowClass, chk.profile.WindowTitle, len(wCfg.Windows)))
			return fmt.Errorf("未检测到运行中的游戏窗口（目标「%s」· %s），请先启动游戏后再运行", chk.label, hint)
		}
	}
	return nil
}
