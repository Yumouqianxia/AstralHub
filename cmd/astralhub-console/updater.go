package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"astralhub.local/astralhub/internal/console"
)

var (
	defaultUpdateRepo   = ""
	defaultUpdateMirror = ""
)

type updaterConfig struct {
	Repo              string `json:"repo"`
	MirrorURL         string `json:"mirrorUrl"`
	AutoCheck         bool   `json:"autoCheck"`
	IncludePrerelease bool   `json:"includePrerelease"`
}

type releaseSummary struct {
	TagName     string `json:"tagName"`
	Version     string `json:"version"`
	Name        string `json:"name"`
	Notes       string `json:"notes"`
	PublishedAt string `json:"publishedAt"`
	HTMLURL     string `json:"htmlUrl"`
	Prerelease  bool   `json:"prerelease"`
	AssetName   string `json:"assetName"`
	AssetSize   int64  `json:"assetSize"`
	DownloadURL string `json:"downloadUrl"`
	SHA256      string `json:"sha256,omitempty"`
}

type updaterStatus struct {
	CurrentVersion  string          `json:"currentVersion"`
	Config          updaterConfig   `json:"config"`
	State           string          `json:"state"` // idle, checking, up_to_date, available, downloading, verifying, ready, installing, error
	HasUpdate       bool            `json:"hasUpdate"`
	Message         string          `json:"message,omitempty"`
	CheckedAt       string          `json:"checkedAt,omitempty"`
	DownloadedBytes int64           `json:"downloadedBytes"`
	TotalBytes      int64           `json:"totalBytes"`
	Percent         int             `json:"percent"`
	DownloadedPath  string          `json:"downloadedPath,omitempty"`
	Release         *releaseSummary `json:"release,omitempty"`
}

type updater struct {
	mu             sync.Mutex
	path           string
	currentVersion string
	hub            *console.Hub
	engine         *engine
	apiBase        string // defaults to https://api.github.com; overridable in tests
	httpClient     *http.Client
	status         updaterStatus
	downloading    bool
}

func newUpdater(path, currentVersion string, hub *console.Hub, eng *engine) (*updater, error) {
	cfg := updaterConfig{
		Repo:              normalizeRepoSlug(envDefault("ASTRALHUB_UPDATE_REPO", defaultUpdateRepo)),
		MirrorURL:         strings.TrimSpace(envDefault("ASTRALHUB_UPDATE_MIRROR", defaultUpdateMirror)),
		AutoCheck:         true,
		IncludePrerelease: false,
	}
	if raw, err := os.ReadFile(path); err == nil {
		var saved updaterConfig
		if err := json.Unmarshal(raw, &saved); err == nil {
			saved.Repo = normalizeRepoSlug(saved.Repo)
			saved.MirrorURL = strings.TrimSpace(saved.MirrorURL)
			cfg = saved
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return &updater{
		path:           path,
		currentVersion: strings.TrimSpace(currentVersion),
		hub:            hub,
		engine:         eng,
		apiBase:        "https://api.github.com",
		httpClient:     &http.Client{Timeout: 20 * time.Second},
		status: updaterStatus{
			CurrentVersion: strings.TrimSpace(currentVersion),
			Config:         cfg,
			State:          "idle",
		},
	}, nil
}

func normalizeRepoSlug(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, "/")
	s = strings.TrimSuffix(s, ".git")
	for _, prefix := range []string{"https://github.com/", "http://github.com/", "github.com/"} {
		if strings.HasPrefix(strings.ToLower(s), prefix) {
			s = s[len(prefix):]
			break
		}
	}
	parts := strings.Split(strings.Trim(s, "/"), "/")
	if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
		return parts[0] + "/" + parts[1]
	}
	return ""
}

func (u *updater) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/console/updater/status", func(w http.ResponseWriter, _ *http.Request) {
		u.mu.Lock()
		st := u.status
		u.mu.Unlock()
		writeJSON(w, http.StatusOK, st)
	})
	mux.HandleFunc("POST /api/console/updater/config", func(w http.ResponseWriter, r *http.Request) {
		var next updaterConfig
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&next); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "更新配置格式无效"})
			return
		}
		rawRepo := strings.TrimSpace(next.Repo)
		next.Repo = normalizeRepoSlug(rawRepo)
		if rawRepo != "" && next.Repo == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "GitHub 仓库格式应为 owner/repo（或完整 GitHub 仓库链接）"})
			return
		}
		next.MirrorURL = strings.TrimSpace(next.MirrorURL)
		if next.MirrorURL != "" && !strings.HasPrefix(next.MirrorURL, "https://") && !strings.HasPrefix(next.MirrorURL, "http://") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "加速镜像地址需以 https:// 或 http:// 开头"})
			return
		}
		if err := u.saveConfig(next); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		u.mu.Lock()
		st := u.status
		u.mu.Unlock()
		writeJSON(w, http.StatusOK, st)
	})
	mux.HandleFunc("POST /api/console/updater/check", func(w http.ResponseWriter, r *http.Request) {
		st, err := u.check(r.Context())
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "status": st})
			return
		}
		writeJSON(w, http.StatusOK, st)
	})
	mux.HandleFunc("POST /api/console/updater/download", func(w http.ResponseWriter, _ *http.Request) {
		st, err := u.startDownload()
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "status": st})
			return
		}
		writeJSON(w, http.StatusAccepted, st)
	})
	mux.HandleFunc("POST /api/console/updater/install", func(w http.ResponseWriter, _ *http.Request) {
		msg, code, err := u.launchInstaller()
		if err != nil {
			writeJSON(w, code, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
	})
}

func (u *updater) runAutoCheck(ctx context.Context) {
	u.mu.Lock()
	shouldCheck := u.status.Config.AutoCheck && u.status.Config.Repo != ""
	u.mu.Unlock()
	if !shouldCheck {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(6 * time.Second):
	}
	checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, _ = u.check(checkCtx)
}

func (u *updater) saveConfig(next updaterConfig) error {
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp := u.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, u.path); err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	repoChanged := u.status.Config.Repo != next.Repo || u.status.Config.IncludePrerelease != next.IncludePrerelease
	u.status.Config = next
	if repoChanged && !u.downloading {
		u.status.State = "idle"
		u.status.HasUpdate = false
		u.status.Release = nil
		u.status.DownloadedPath = ""
		u.status.DownloadedBytes = 0
		u.status.TotalBytes = 0
		u.status.Percent = 0
		u.status.Message = ""
	}
	return nil
}

type ghRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
	PublishedAt string `json:"published_at"`
	HTMLURL     string `json:"html_url"`
	Assets      []struct {
		Name               string `json:"name"`
		Size               int64  `json:"size"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func (u *updater) check(ctx context.Context) (updaterStatus, error) {
	u.mu.Lock()
	if u.downloading {
		st := u.status
		u.mu.Unlock()
		return st, errors.New("正在下载更新包，请稍候")
	}
	cfg := u.status.Config
	if cfg.Repo == "" {
		u.status.State = "idle"
		u.status.Message = "尚未配置 GitHub 仓库地址（例如 owner/AstralHub）"
		st := u.status
		u.mu.Unlock()
		return st, errors.New(u.status.Message)
	}
	u.status.State = "checking"
	u.status.Message = "正在从 GitHub Releases 检查新版本…"
	u.mu.Unlock()

	rel, err := u.fetchLatestRelease(ctx, cfg)
	if err != nil {
		u.mu.Lock()
		u.status.State = "error"
		u.status.Message = err.Error()
		st := u.status
		u.mu.Unlock()
		return st, err
	}

	summary := buildReleaseSummary(rel)
	if summary.DownloadURL == "" {
		err := fmt.Errorf("最新版本 %s 未包含 Windows 安装包（*-setup.exe）", summary.TagName)
		u.mu.Lock()
		u.status.State = "error"
		u.status.Message = err.Error()
		u.status.Release = &summary
		st := u.status
		u.mu.Unlock()
		return st, err
	}

	// Best-effort lookup of SHA256SUMS asset in the same release
	for _, a := range rel.Assets {
		upper := strings.ToUpper(a.Name)
		if upper == "SHA256SUMS" || upper == "SHA256SUMS.TXT" || strings.HasSuffix(upper, ".SHA256") {
			if hash := u.fetchAssetSHA256(ctx, a.BrowserDownloadURL, summary.AssetName, cfg.MirrorURL); hash != "" {
				summary.SHA256 = hash
				break
			}
		}
	}

	hasUpdate := compareSemver(summary.Version, u.currentVersion) > 0
	u.mu.Lock()
	u.status.Release = &summary
	u.status.HasUpdate = hasUpdate
	u.status.CheckedAt = time.Now().Format("15:04:05")
	if hasUpdate {
		u.status.State = "available"
		u.status.Message = fmt.Sprintf("发现新版本 %s（当前 v%s）", summary.TagName, strings.TrimPrefix(u.currentVersion, "v"))
	} else {
		u.status.State = "up_to_date"
		u.status.Message = fmt.Sprintf("当前已是最新版本（v%s）", strings.TrimPrefix(u.currentVersion, "v"))
	}
	st := u.status
	u.mu.Unlock()
	return st, nil
}

func (u *updater) fetchLatestRelease(ctx context.Context, cfg updaterConfig) (ghRelease, error) {
	base := strings.TrimRight(u.apiBase, "/")
	endpoint := base + "/repos/" + cfg.Repo + "/releases/latest"
	if cfg.IncludePrerelease {
		endpoint = base + "/repos/" + cfg.Repo + "/releases?per_page=10"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ghRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "AstralHub/"+u.currentVersion)

	resp, err := u.httpClient.Do(req)
	if err != nil {
		return ghRelease{}, fmt.Errorf("连接 GitHub Releases 失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ghRelease{}, fmt.Errorf("未在 %s 找到已发布的 Release（HTTP 404）", cfg.Repo)
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return ghRelease{}, errors.New("GitHub API 触发频率限制，请稍后再试")
	}
	if resp.StatusCode != http.StatusOK {
		return ghRelease{}, fmt.Errorf("GitHub API 返回异常状态：HTTP %d", resp.StatusCode)
	}

	if cfg.IncludePrerelease {
		var list []ghRelease
		if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&list); err != nil {
			return ghRelease{}, fmt.Errorf("解析 GitHub Release 列表失败：%w", err)
		}
		for _, item := range list {
			if !item.Draft {
				return item, nil
			}
		}
		return ghRelease{}, errors.New("该仓库暂无正式或预发布 Release")
	}

	var single ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&single); err != nil {
		return ghRelease{}, fmt.Errorf("解析 GitHub Release 数据失败：%w", err)
	}
	return single, nil
}

func buildReleaseSummary(rel ghRelease) releaseSummary {
	ver := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	ver = strings.TrimPrefix(ver, "V")
	name := strings.TrimSpace(rel.Name)
	if name == "" {
		name = rel.TagName
	}
	out := releaseSummary{
		TagName:     strings.TrimSpace(rel.TagName),
		Version:     ver,
		Name:        name,
		Notes:       strings.TrimSpace(rel.Body),
		PublishedAt: rel.PublishedAt,
		HTMLURL:     rel.HTMLURL,
		Prerelease:  rel.Prerelease,
	}
	// Prefer x64-setup.exe, then any -setup.exe, then any .exe
	bestScore := 0
	for _, a := range rel.Assets {
		lower := strings.ToLower(a.Name)
		score := 0
		switch {
		case strings.HasSuffix(lower, "x64-setup.exe"):
			score = 3
		case strings.HasSuffix(lower, "-setup.exe") || strings.HasSuffix(lower, "_setup.exe"):
			score = 2
		case strings.HasSuffix(lower, ".exe"):
			score = 1
		}
		if score > bestScore {
			bestScore = score
			out.AssetName = a.Name
			out.AssetSize = a.Size
			out.DownloadURL = a.BrowserDownloadURL
		}
	}
	return out
}

func (u *updater) fetchAssetSHA256(ctx context.Context, sumsURL, assetName, mirror string) string {
	candidates := downloadCandidates(sumsURL, mirror)
	for _, target := range candidates {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "AstralHub/"+u.currentVersion)
		resp, err := u.httpClient.Do(req)
		if err != nil {
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		sc := bufio.NewScanner(strings.NewReader(string(body)))
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) >= 2 && len(fields[0]) == 64 {
				fname := strings.TrimPrefix(fields[1], "*")
				if strings.EqualFold(filepath.Base(fname), assetName) {
					return strings.ToLower(fields[0])
				}
			}
		}
	}
	return ""
}

func downloadCandidates(rawURL, mirror string) []string {
	mirror = strings.TrimSpace(mirror)
	if mirror == "" {
		return []string{rawURL}
	}
	if !strings.HasSuffix(mirror, "/") {
		mirror += "/"
	}
	return []string{mirror + rawURL, rawURL}
}

func (u *updater) startDownload() (updaterStatus, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.downloading {
		return u.status, errors.New("更新包正在下载中")
	}
	if u.status.Release == nil || u.status.Release.DownloadURL == "" {
		return u.status, errors.New("请先检查更新")
	}
	rel := *u.status.Release
	mirror := u.status.Config.MirrorURL
	u.downloading = true
	u.status.State = "downloading"
	u.status.DownloadedBytes = 0
	u.status.TotalBytes = rel.AssetSize
	u.status.Percent = 0
	u.status.DownloadedPath = ""
	u.status.Message = "正在下载安装包 " + rel.AssetName + "…"

	go u.downloadWorker(rel, mirror)
	return u.status, nil
}

func (u *updater) downloadWorker(rel releaseSummary, mirror string) {
	defer func() {
		u.mu.Lock()
		u.downloading = false
		u.mu.Unlock()
	}()

	updateDir := filepath.Join(os.TempDir(), "AstralHub-Updates")
	if err := os.MkdirAll(updateDir, 0700); err != nil {
		u.setDownloadError("创建更新临时目录失败：" + err.Error())
		return
	}
	finalPath := filepath.Join(updateDir, filepath.Base(rel.AssetName))
	partPath := finalPath + ".part"

	candidates := downloadCandidates(rel.DownloadURL, mirror)
	var lastErr error
	dlClient := &http.Client{Timeout: 0} // no total timeout for large installer downloads

	for idx, target := range candidates {
		if idx > 0 {
			u.mu.Lock()
			u.status.Message = "加速镜像不可用，自动切回 GitHub 直连下载…"
			u.status.DownloadedBytes = 0
			u.status.Percent = 0
			u.mu.Unlock()
		}
		err := u.downloadSingle(dlClient, target, partPath, rel.AssetSize)
		if err == nil {
			lastErr = nil
			break
		}
		lastErr = err
		_ = os.Remove(partPath)
	}
	if lastErr != nil {
		u.setDownloadError("下载更新包失败：" + lastErr.Error())
		return
	}

	if rel.SHA256 != "" {
		u.mu.Lock()
		u.status.State = "verifying"
		u.status.Message = "正在校验安装包 SHA-256 完整性…"
		u.mu.Unlock()

		got, err := fileSHA256(partPath)
		if err != nil {
			_ = os.Remove(partPath)
			u.setDownloadError("校验文件失败：" + err.Error())
			return
		}
		if !strings.EqualFold(got, rel.SHA256) {
			_ = os.Remove(partPath)
			u.setDownloadError("安装包 SHA-256 校验不匹配，已取消安装")
			return
		}
	}

	_ = os.Remove(finalPath)
	if err := os.Rename(partPath, finalPath); err != nil {
		u.setDownloadError("保存更新包失败：" + err.Error())
		return
	}

	u.mu.Lock()
	u.status.State = "ready"
	u.status.DownloadedPath = finalPath
	u.status.Percent = 100
	u.status.Message = fmt.Sprintf("安装包 %s 下载完成，点击「立即安装更新」即可升级", rel.AssetName)
	u.mu.Unlock()
}

func (u *updater) downloadSingle(client *http.Client, targetURL, partPath string, knownSize int64) error {
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "AstralHub/"+u.currentVersion)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	total := resp.ContentLength
	if total <= 0 {
		total = knownSize
	}
	out, err := os.Create(partPath)
	if err != nil {
		return err
	}
	defer out.Close()

	buf := make([]byte, 64*1024)
	var written int64
	lastTick := time.Now()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				return wErr
			}
			written += int64(n)
			if time.Since(lastTick) >= 120*time.Millisecond {
				lastTick = time.Now()
				u.mu.Lock()
				u.status.DownloadedBytes = written
				u.status.TotalBytes = total
				if total > 0 {
					p := int(written * 100 / total)
					if p > 99 {
						p = 99
					}
					u.status.Percent = p
				}
				u.mu.Unlock()
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	u.mu.Lock()
	u.status.DownloadedBytes = written
	if total > 0 {
		u.status.TotalBytes = total
	} else {
		u.status.TotalBytes = written
	}
	u.mu.Unlock()
	return nil
}

func (u *updater) setDownloadError(msg string) {
	u.mu.Lock()
	u.status.State = "error"
	u.status.Message = msg
	u.mu.Unlock()
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (u *updater) launchInstaller() (string, int, error) {
	u.mu.Lock()
	if u.downloading {
		u.mu.Unlock()
		return "", http.StatusConflict, errors.New("更新包尚未下载完成")
	}
	if !u.hub.Idle() {
		u.mu.Unlock()
		return "", http.StatusConflict, errors.New("请先停止当前运行中的任务，再安装更新")
	}
	installerPath := u.status.DownloadedPath
	u.mu.Unlock()

	if installerPath == "" {
		return "", http.StatusBadRequest, errors.New("尚未下载更新安装包")
	}
	if info, err := os.Stat(installerPath); err != nil || info.IsDir() {
		return "", http.StatusNotFound, errors.New("更新安装包不存在，请重新下载")
	}

	// Stop managed Yotta engine so NSIS can overwrite yotta/ cleanly with zero file locks
	if u.engine != nil {
		u.engine.stopChild()
	}

	cmd := exec.Command(installerPath)
	cmd.Dir = filepath.Dir(installerPath)
	if err := cmd.Start(); err != nil {
		return "", http.StatusInternalServerError, fmt.Errorf("启动安装程序失败：%w", err)
	}

	u.mu.Lock()
	u.status.State = "installing"
	u.status.Message = "已启动更新安装程序，请按提示完成升级"
	u.mu.Unlock()
	return "已启动更新安装程序，安装完成即可使用新版本", http.StatusOK, nil
}

// compareSemver compares two semver strings (with optional leading 'v').
// Returns 1 if a > b, -1 if a < b, 0 if equal.
func compareSemver(a, b string) int {
	pa, preA := parseSemver(a)
	pb, preB := parseSemver(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	if preA == preB {
		return 0
	}
	if preA == "" {
		return 1
	}
	if preB == "" {
		return -1
	}
	if preA > preB {
		return 1
	}
	return -1
}

func parseSemver(s string) ([3]int, string) {
	var nums [3]int
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	pre := ""
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		n, _ := strconv.Atoi(parts[i])
		nums[i] = n
	}
	return nums, pre
}
