package console

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	maxPackUploadBytes   = 512 << 20 // 512 MiB
	maxPackUnzipBytes    = 1 << 30   // 1 GiB safety cap
	maxPackIconFileBytes = 512 << 10 // 512 KiB icon image cap
)

type PackGameSpec struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name,omitempty"`
	IconText string `json:"iconText,omitempty"`
	IconFile string `json:"iconFile,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
}

type PackTaskSpec struct {
	File     string `json:"file"`
	Title    string `json:"title,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
	Mode     string `json:"mode,omitempty"` // "queue" (default) or "daemon"
	Enabled  *bool  `json:"enabled,omitempty"`
}

type PackManifest struct {
	SchemaVersion int            `json:"schemaVersion,omitempty"`
	Game          *PackGameSpec  `json:"game,omitempty"`
	Tasks         []PackTaskSpec `json:"tasks,omitempty"`
}

type ImportedWorkflowSummary struct {
	File        string `json:"file"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type PackImportResult struct {
	OK                bool                      `json:"ok"`
	GameID            string                    `json:"gameId,omitempty"`
	GameName          string                    `json:"gameName,omitempty"`
	CreatedGame       bool                      `json:"createdGame"`
	PluginsImported   []string                  `json:"pluginsImported"`
	WorkflowsImported []ImportedWorkflowSummary `json:"workflowsImported"`
	RestartedEngine   bool                      `json:"restartedEngine"`
	Warnings          []string                  `json:"warnings,omitempty"`
	Snapshot          ConsoleSnapshot           `json:"snapshot"`
}

func (h *Hub) addPackLog(level, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.addLogLocked(level, text)
}

func (h *Hub) handleImportPack(w http.ResponseWriter, r *http.Request) {
	if err := h.TryBeginMaintenance(); err != nil {
		writeConsoleJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	defer h.EndMaintenance()
	if h.getEngineURL() == "" {
		writeConsoleJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "本地 Yotta 引擎未在线，请先等待引擎连接就绪"})
		return
	}

	tmpDir, err := os.MkdirTemp("", "astralhub-pack-*")
	if err != nil {
		writeConsoleJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer os.RemoveAll(tmpDir)

	uploadPath, origName, targetGameID, err := readUploadedPackFile(w, r, tmpDir)
	if err != nil {
		writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	res, statusCode, err := h.importPackFile(r.Context(), uploadPath, origName, targetGameID)
	if err != nil {
		writeConsoleJSON(w, statusCode, map[string]string{"error": err.Error()})
		return
	}
	writeConsoleJSON(w, http.StatusOK, res)
}

func readUploadedPackFile(w http.ResponseWriter, r *http.Request, tmpDir string) (filePath, origName, targetGameID string, err error) {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, maxPackUploadBytes)
		mr, err := r.MultipartReader()
		if err != nil {
			return "", "", "", fmt.Errorf("解析上传表单失败：%w", err)
		}
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return "", "", "", fmt.Errorf("读取上传文件失败：%w", err)
			}
			name := part.FormName()
			if name == "targetGameId" {
				raw, _ := io.ReadAll(io.LimitReader(part, 256))
				targetGameID = strings.TrimSpace(string(raw))
				_ = part.Close()
				continue
			}
			if name == "file" && filePath == "" {
				origName = filepath.Base(strings.TrimSpace(part.FileName()))
				if origName == "" || origName == "." {
					origName = "upload.zip"
				}
				dst := filepath.Join(tmpDir, "upload_"+sanitizeTempFilename(origName))
				out, createErr := os.Create(dst)
				if createErr != nil {
					_ = part.Close()
					return "", "", "", createErr
				}
				if _, copyErr := io.Copy(out, part); copyErr != nil {
					_ = out.Close()
					_ = part.Close()
					return "", "", "", fmt.Errorf("保存上传文件失败：%w", copyErr)
				}
				_ = out.Close()
				filePath = dst
			}
			_ = part.Close()
		}
		if filePath == "" {
			return "", "", "", errors.New("未收到要导入的文件")
		}
		return filePath, origName, targetGameID, nil
	}

	var req struct {
		Filename     string `json:"filename"`
		DataBase64   string `json:"dataBase64"`
		TargetGameID string `json:"targetGameId"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPackUploadBytes)).Decode(&req); err != nil {
		return "", "", "", fmt.Errorf("无效的导入请求：%w", err)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.DataBase64))
	if err != nil {
		return "", "", "", fmt.Errorf("文件内容解码失败：%w", err)
	}
	origName = filepath.Base(strings.TrimSpace(req.Filename))
	if origName == "" || origName == "." {
		origName = "upload.zip"
	}
	dst := filepath.Join(tmpDir, "upload_"+sanitizeTempFilename(origName))
	if err := os.WriteFile(dst, raw, 0600); err != nil {
		return "", "", "", err
	}
	return dst, origName, strings.TrimSpace(req.TargetGameID), nil
}

func sanitizeTempFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "._")
	if out == "" {
		return "pack.bin"
	}
	return out
}

func (h *Hub) importPackFile(ctx context.Context, uploadPath, origName, targetGameID string) (PackImportResult, int, error) {
	result := PackImportResult{
		PluginsImported:   []string{},
		WorkflowsImported: []ImportedWorkflowSummary{},
	}
	lower := strings.ToLower(origName)

	switch {
	case strings.HasSuffix(lower, ".ynp"):
		if err := h.importSinglePluginPath(ctx, uploadPath); err != nil {
			return result, http.StatusBadRequest, fmt.Errorf("导入插件 %s 失败：%w", origName, err)
		}
		result.PluginsImported = append(result.PluginsImported, origName)
		if restarted, warn := h.maybeRestartEngine(ctx); restarted {
			result.RestartedEngine = true
		} else if warn != "" {
			result.Warnings = append(result.Warnings, warn)
		}
		h.addPackLog("info", fmt.Sprintf("已导入插件「%s」", origName))
		result.OK = true
		result.Snapshot = h.Snapshot()
		return result, http.StatusOK, nil

	case strings.HasSuffix(lower, ".yotta-workflow"):
		wf, err := h.importSingleWorkflowPath(ctx, uploadPath, origName)
		if err != nil {
			return result, http.StatusBadRequest, fmt.Errorf("导入工作流 %s 失败：%w", origName, err)
		}
		result.WorkflowsImported = append(result.WorkflowsImported, wf)
		gameID, gameName, created := h.attachImportedWorkflows(nil, "", targetGameID, origName, []ImportedWorkflowSummary{wf})
		result.GameID = gameID
		result.GameName = gameName
		result.CreatedGame = created
		h.addPackLog("info", fmt.Sprintf("已导入并挂载工作流「%s」到「%s」", wf.Name, gameName))
		result.OK = true
		result.Snapshot = h.Snapshot()
		return result, http.StatusOK, nil

	case strings.HasSuffix(lower, ".zip"):
		return h.importZipPack(ctx, uploadPath, origName, targetGameID)

	default:
		return result, http.StatusBadRequest, errors.New("仅支持导入 .zip 游戏整合包、.yotta-workflow 工作流或 .ynp 插件包")
	}
}

type extractedEntry struct {
	relPath  string // normalized slash path with optional single top folder stripped
	fullRel  string // original normalized slash path inside zip
	diskPath string
}

func (h *Hub) importZipPack(ctx context.Context, zipPath, origName, targetGameID string) (PackImportResult, int, error) {
	result := PackImportResult{
		PluginsImported:   []string{},
		WorkflowsImported: []ImportedWorkflowSummary{},
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return result, http.StatusBadRequest, fmt.Errorf("无法打开 ZIP 文件：%w", err)
	}
	defer zr.Close()

	extractRoot, err := os.MkdirTemp("", "astralhub-unzip-*")
	if err != nil {
		return result, http.StatusInternalServerError, err
	}
	defer os.RemoveAll(extractRoot)

	// Collect non-directory, non-__MACOSX entries first to detect optional single root folder.
	type rawZipEntry struct {
		file    *zip.File
		normRel string
	}
	var rawEntries []rawZipEntry
	topDirs := map[string]struct{}{}
	hasRootFiles := false
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		cleaned := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(f.Name, "\\", "/")), "/")
		if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "__MACOSX/") || strings.HasSuffix(cleaned, "/.DS_Store") || cleaned == ".DS_Store" {
			continue
		}
		rawEntries = append(rawEntries, rawZipEntry{file: f, normRel: cleaned})
		if idx := strings.IndexByte(cleaned, '/'); idx > 0 {
			topDirs[cleaned[:idx]] = struct{}{}
		} else {
			hasRootFiles = true
		}
	}
	if len(rawEntries) == 0 {
		return result, http.StatusBadRequest, errors.New("ZIP 压缩包内没有可导入的文件")
	}

	stripPrefix := ""
	if !hasRootFiles && len(topDirs) == 1 {
		for dir := range topDirs {
			stripPrefix = dir + "/"
		}
	}

	var (
		totalUnzipped int64
		manifest      *PackManifest
		pluginFiles   []extractedEntry
		workflowFiles []extractedEntry
		allFilesByRel = map[string]string{}
	)

	for i, re := range rawEntries {
		rel := strings.TrimPrefix(re.normRel, stripPrefix)
		lowerRel := strings.ToLower(rel)
		isManifest := path.Base(lowerRel) == "astralhub-pack.json"
		isPlugin := strings.HasSuffix(lowerRel, ".ynp")
		isWorkflow := strings.HasSuffix(lowerRel, ".yotta-workflow")
		isImage := strings.HasSuffix(lowerRel, ".png") || strings.HasSuffix(lowerRel, ".jpg") ||
			strings.HasSuffix(lowerRel, ".jpeg") || strings.HasSuffix(lowerRel, ".webp") || strings.HasSuffix(lowerRel, ".svg")

		if !isManifest && !isPlugin && !isWorkflow && !isImage {
			continue
		}

		rc, openErr := re.file.Open()
		if openErr != nil {
			return result, http.StatusBadRequest, fmt.Errorf("解压 %s 失败：%w", rel, openErr)
		}
		dstPath := filepath.Join(extractRoot, fmt.Sprintf("%04d_%s", i, sanitizeTempFilename(path.Base(rel))))
		out, createErr := os.Create(dstPath)
		if createErr != nil {
			_ = rc.Close()
			return result, http.StatusInternalServerError, createErr
		}
		limit := maxPackUnzipBytes - totalUnzipped
		if limit <= 0 {
			_ = out.Close()
			_ = rc.Close()
			return result, http.StatusBadRequest, errors.New("ZIP 解压总大小超过安全上限（1 GB）")
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, limit+1))
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return result, http.StatusBadRequest, fmt.Errorf("解压 %s 失败：%w", rel, copyErr)
		}
		if n > limit {
			return result, http.StatusBadRequest, errors.New("ZIP 解压总大小超过安全上限（1 GB）")
		}
		totalUnzipped += n

		allFilesByRel[strings.ToLower(rel)] = dstPath
		allFilesByRel[strings.ToLower(re.normRel)] = dstPath
		allFilesByRel[strings.ToLower(path.Base(rel))] = dstPath

		entry := extractedEntry{relPath: rel, fullRel: re.normRel, diskPath: dstPath}
		switch {
		case isManifest && manifest == nil:
			rawManifest, readErr := os.ReadFile(dstPath)
			if readErr != nil {
				return result, http.StatusBadRequest, fmt.Errorf("读取 astralhub-pack.json 失败：%w", readErr)
			}
			// Strip optional UTF-8 BOM
			rawManifest = bytes.TrimPrefix(rawManifest, []byte{0xEF, 0xBB, 0xBF})
			var parsed PackManifest
			if jsonErr := json.Unmarshal(rawManifest, &parsed); jsonErr != nil {
				return result, http.StatusBadRequest, fmt.Errorf("解析 astralhub-pack.json 失败：%w", jsonErr)
			}
			manifest = &parsed
		case isPlugin:
			pluginFiles = append(pluginFiles, entry)
		case isWorkflow:
			workflowFiles = append(workflowFiles, entry)
		}
	}

	if len(pluginFiles) == 0 && len(workflowFiles) == 0 {
		return result, http.StatusBadRequest, errors.New("ZIP 中未找到任何 .ynp 插件或 .yotta-workflow 工作流文件")
	}

	sort.Slice(pluginFiles, func(i, j int) bool { return pluginFiles[i].relPath < pluginFiles[j].relPath })
	sort.Slice(workflowFiles, func(i, j int) bool { return workflowFiles[i].relPath < workflowFiles[j].relPath })

	// Step 1: Import all .ynp plugins first
	for _, pf := range pluginFiles {
		if err := h.importSinglePluginPath(ctx, pf.diskPath); err != nil {
			return result, http.StatusBadRequest, fmt.Errorf("导入插件 %s 失败：%w", pf.relPath, err)
		}
		result.PluginsImported = append(result.PluginsImported, path.Base(pf.relPath))
	}

	// Step 2: Automatically restart managed Yotta engine so new plugin nodes & panels become active immediately
	if len(pluginFiles) > 0 {
		if restarted, warn := h.maybeRestartEngine(ctx); restarted {
			result.RestartedEngine = true
		} else if warn != "" {
			result.Warnings = append(result.Warnings, warn)
		}
	}

	// Step 3: Import all .yotta-workflow files
	for _, wf := range workflowFiles {
		imported, err := h.importSingleWorkflowPath(ctx, wf.diskPath, wf.relPath)
		if err != nil {
			return result, http.StatusBadRequest, fmt.Errorf("导入工作流 %s 失败：%w", wf.relPath, err)
		}
		result.WorkflowsImported = append(result.WorkflowsImported, imported)
	}

	// Step 4: Load optional icon image from manifest
	iconDataURL := ""
	if manifest != nil && manifest.Game != nil && strings.TrimSpace(manifest.Game.IconFile) != "" {
		iconKey := strings.ToLower(strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(manifest.Game.IconFile, "\\", "/")), "/"))
		if iconDisk, ok := allFilesByRel[iconKey]; ok {
			iconDataURL = encodeIconDataURL(iconDisk, manifest.Game.IconFile)
		} else if iconDisk, ok := allFilesByRel[strings.ToLower(path.Base(iconKey))]; ok {
			iconDataURL = encodeIconDataURL(iconDisk, manifest.Game.IconFile)
		}
	}

	// Step 5: Create/update game tag and mount imported workflows in manifest order
	if len(result.WorkflowsImported) > 0 || (manifest != nil && manifest.Game != nil && strings.TrimSpace(manifest.Game.Name) != "") {
		gameID, gameName, created := h.attachImportedWorkflows(manifest, iconDataURL, targetGameID, origName, result.WorkflowsImported)
		result.GameID = gameID
		result.GameName = gameName
		result.CreatedGame = created
	}

	h.addPackLog("info", fmt.Sprintf("整合包「%s」导入完成：%d 个插件、%d 条工作流",
		origName, len(result.PluginsImported), len(result.WorkflowsImported)))

	result.OK = true
	result.Snapshot = h.Snapshot()
	return result, http.StatusOK, nil
}

func encodeIconDataURL(diskPath, origName string) string {
	info, err := os.Stat(diskPath)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxPackIconFileBytes {
		return ""
	}
	raw, err := os.ReadFile(diskPath)
	if err != nil {
		return ""
	}
	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(origName)))
	if mimeType == "" {
		mimeType = http.DetectContentType(raw)
	}
	if !strings.HasPrefix(mimeType, "image/") {
		return ""
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw)
}

func (h *Hub) getEngineURL() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.engineURL
}

func (h *Hub) maybeRestartEngine(ctx context.Context) (bool, string) {
	h.mu.Lock()
	restartFn := h.engineRestart
	h.mu.Unlock()
	if restartFn == nil {
		return false, "已导入插件，请重启后台 Yotta 引擎使新插件生效"
	}
	if err := restartFn(ctx); err != nil {
		return false, "已导入插件，但自动重启引擎失败（" + err.Error() + "），请手动重启星枢使新插件生效"
	}
	return true, ""
}

func (h *Hub) importSinglePluginPath(ctx context.Context, diskPath string) error {
	base := h.getEngineURL()
	if base == "" {
		return errors.New("Yotta 引擎未连接")
	}
	payload, _ := json.Marshal(map[string]string{"path": diskPath})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/plugins/import", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errBody struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&errBody)
		if errBody.Error != "" {
			return errors.New(errBody.Error)
		}
		return fmt.Errorf("引擎返回 HTTP %d", resp.StatusCode)
	}
	return nil
}

func (h *Hub) importSingleWorkflowPath(ctx context.Context, diskPath, relName string) (ImportedWorkflowSummary, error) {
	var out ImportedWorkflowSummary
	out.File = relName
	base := h.getEngineURL()
	if base == "" {
		return out, errors.New("Yotta 引擎未连接")
	}
	payload, _ := json.Marshal(map[string]string{"path": diskPath})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/workflows/import", bytes.NewReader(payload))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errBody struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &errBody)
		if errBody.Error != "" {
			return out, errors.New(errBody.Error)
		}
		return out, fmt.Errorf("引擎返回 HTTP %d", resp.StatusCode)
	}
	var wfResp struct {
		Workflow struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"workflow"`
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(raw, &wfResp); err != nil {
		return out, err
	}
	out.ID = strings.TrimSpace(wfResp.Workflow.ID)
	out.Name = strings.TrimSpace(wfResp.Workflow.Name)
	out.Description = strings.TrimSpace(wfResp.Workflow.Description)
	if out.ID == "" {
		out.ID = strings.TrimSpace(wfResp.ID)
	}
	if out.Name == "" {
		out.Name = strings.TrimSpace(wfResp.Name)
	}
	if out.Description == "" {
		out.Description = strings.TrimSpace(wfResp.Description)
	}
	if out.Name == "" {
		out.Name = strings.TrimSuffix(path.Base(relName), filepath.Ext(relName))
	}
	if out.ID == "" {
		return out, errors.New("Yotta 引擎未返回工作流 ID")
	}
	return out, nil
}

func deriveGameNameFromFilename(origName string) string {
	base := strings.TrimSpace(strings.TrimSuffix(filepath.Base(origName), filepath.Ext(origName)))
	if base == "" {
		return "导入空间"
	}
	return base
}

func firstRuneText(s string) string {
	for _, r := range strings.TrimSpace(s) {
		return string(r)
	}
	return "游"
}

func makeGameID(seed string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(seed) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	id := strings.Trim(b.String(), "-_")
	if id == "" {
		return "game-" + strconv.FormatInt(time.Now().UnixMilli(), 36)
	}
	return id
}

func (h *Hub) attachImportedWorkflows(manifest *PackManifest, iconDataURL, targetGameID, origName string, imported []ImportedWorkflowSummary) (gameID, gameName string, created bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	gameIdx := -1
	var spec *PackGameSpec
	if manifest != nil && manifest.Game != nil {
		spec = manifest.Game
	}

	if spec != nil && (strings.TrimSpace(spec.ID) != "" || strings.TrimSpace(spec.Name) != "") {
		wantID := strings.TrimSpace(spec.ID)
		wantName := strings.TrimSpace(spec.Name)
		for i, g := range h.state.Games {
			if (wantID != "" && g.ID == wantID) || (wantName != "" && g.Name == wantName) {
				gameIdx = i
				break
			}
		}
		if gameIdx < 0 {
			name := wantName
			if name == "" {
				name = deriveGameNameFromFilename(origName)
			}
			id := wantID
			if id == "" {
				id = makeGameID(name)
			}
			iconText := strings.TrimSpace(spec.IconText)
			if iconText == "" {
				iconText = firstRuneText(name)
			}
			h.state.Games = append(h.state.Games, GameSpace{
				ID:        id,
				Name:      name,
				IconText:  iconText,
				IconImage: iconDataURL,
				Subtitle:  strings.TrimSpace(spec.Subtitle),
				Tasks:     []TaskState{},
			})
			gameIdx = len(h.state.Games) - 1
			created = true
		} else {
			if strings.TrimSpace(spec.Name) != "" {
				h.state.Games[gameIdx].Name = strings.TrimSpace(spec.Name)
			}
			if strings.TrimSpace(spec.IconText) != "" {
				h.state.Games[gameIdx].IconText = strings.TrimSpace(spec.IconText)
			}
			if iconDataURL != "" {
				h.state.Games[gameIdx].IconImage = iconDataURL
			}
			if strings.TrimSpace(spec.Subtitle) != "" {
				h.state.Games[gameIdx].Subtitle = strings.TrimSpace(spec.Subtitle)
			}
		}
	} else {
		// No explicit game spec in manifest: use targetGameId or activeGame, or auto-create when empty
		want := strings.TrimSpace(targetGameID)
		if want == "" {
			want = h.state.ActiveGame
		}
		for i, g := range h.state.Games {
			if g.ID == want {
				gameIdx = i
				break
			}
		}
		if gameIdx < 0 && len(h.state.Games) > 0 {
			gameIdx = 0
		}
		if gameIdx < 0 {
			name := deriveGameNameFromFilename(origName)
			h.state.Games = append(h.state.Games, GameSpace{
				ID:       makeGameID(name),
				Name:     name,
				IconText: firstRuneText(name),
				Subtitle: "由导入包自动创建",
				Tasks:    []TaskState{},
			})
			gameIdx = len(h.state.Games) - 1
			created = true
		}
	}

	g := &h.state.Games[gameIdx]
	h.state.ActiveGame = g.ID

	// Build ordered mount list using manifest.tasks if present, then remaining imported workflows
	type mountEntry struct {
		wf       ImportedWorkflowSummary
		title    string
		subtitle string
		mode     string
		enabled  bool
	}
	var ordered []mountEntry
	used := map[int]bool{}

	if manifest != nil && len(manifest.Tasks) > 0 {
		for _, ts := range manifest.Tasks {
			want := strings.ToLower(strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(ts.File, "\\", "/")), "/"))
			wantBase := strings.ToLower(path.Base(want))
			matchIdx := -1
			for idx, wf := range imported {
				if used[idx] {
					continue
				}
				wfRel := strings.ToLower(strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(wf.File, "\\", "/")), "/"))
				if wfRel == want || strings.ToLower(path.Base(wfRel)) == wantBase {
					matchIdx = idx
					break
				}
			}
			if matchIdx < 0 {
				continue
			}
			used[matchIdx] = true
			wf := imported[matchIdx]
			title := strings.TrimSpace(ts.Title)
			if title == "" {
				title = wf.Name
			}
			mode := normalizeTaskMode(ts.Mode, wf.ID, title)
			en := mode != "daemon"
			if ts.Enabled != nil {
				en = *ts.Enabled
			}
			sub := strings.TrimSpace(ts.Subtitle)
			if sub == "" {
				sub = wf.Description
			}
			ordered = append(ordered, mountEntry{wf: wf, title: title, subtitle: sub, mode: mode, enabled: en})
		}
	}

	for idx, wf := range imported {
		if used[idx] {
			continue
		}
		mode := normalizeTaskMode("", wf.ID, wf.Name)
		ordered = append(ordered, mountEntry{
			wf:       wf,
			title:    wf.Name,
			subtitle: wf.Description,
			mode:     mode,
			enabled:  mode != "daemon",
		})
	}

	for _, item := range ordered {
		existingIdx := -1
		for i, t := range g.Tasks {
			if t.Source == "workflow" && t.WorkflowID == item.wf.ID {
				existingIdx = i
				break
			}
		}
		if existingIdx >= 0 {
			if item.title != "" {
				g.Tasks[existingIdx].Title = item.title
			}
			if item.subtitle != "" {
				g.Tasks[existingIdx].Subtitle = item.subtitle
			}
			if item.mode != "" {
				g.Tasks[existingIdx].Mode = item.mode
			}
			continue
		}
		shortID := item.wf.ID
		if len(shortID) > 8 {
			shortID = shortID[:8]
		}
		g.Tasks = append(g.Tasks, TaskState{
			ID:         fmt.Sprintf("wf-%s-%d", shortID, len(g.Tasks)+1),
			Source:     "workflow",
			Mode:       item.mode,
			WorkflowID: item.wf.ID,
			Title:      item.title,
			Subtitle:   item.subtitle,
			Enabled:    item.enabled,
			Params:     map[string]any{},
		})
	}

	h.state.Tasks = append([]TaskState(nil), g.Tasks...)
	_ = h.saveLocked(h.state)
	return g.ID, g.Name, created
}
