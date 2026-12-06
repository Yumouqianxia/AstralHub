package main

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"astralhub.local/astralhub/internal/console"
)

// Compile-time official release configuration (never editable by end-user runtime config).
var (
	officialUpdateRepo        = "Yumouqianxia/AstralHub"
	officialCNBReleaseBaseURL = "https://cnb.cool/Yumouqianxia/AstralHub/-/releases/download"
	officialReleasePubKeys    = "tyT2zxHD4xev4M9Qj1cMXPICVXWaJD0watCpkB33rp0="
)

const (
	channelGitHub = "github"
	channelCNB    = "cnb"
)

type updateChannelInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Available   bool   `json:"available"`
}

type updaterConfig struct {
	Channel           string `json:"channel"`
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
	Verified    bool   `json:"verified"`
	MockPreview bool   `json:"mockPreview,omitempty"`
}

type updaterStatus struct {
	CurrentVersion    string              `json:"currentVersion"`
	OfficialRepo      string              `json:"officialRepo"`
	SignatureEnforced bool                `json:"signatureEnforced"`
	Channels          []updateChannelInfo `json:"channels"`
	Config            updaterConfig       `json:"config"`
	State             string              `json:"state"` // idle, checking, up_to_date, available, downloading, verifying, ready, installing, error
	HasUpdate         bool                `json:"hasUpdate"`
	Message           string              `json:"message,omitempty"`
	CheckedAt         string              `json:"checkedAt,omitempty"`
	DownloadedBytes   int64               `json:"downloadedBytes"`
	TotalBytes        int64               `json:"totalBytes"`
	Percent           int                 `json:"percent"`
	DownloadedPath    string              `json:"downloadedPath,omitempty"`
	Release           *releaseSummary     `json:"release,omitempty"`
}

type updater struct {
	mu             sync.Mutex
	path           string
	currentVersion string
	repo           string
	cnbBaseURL     string
	trustedPubKeys []ed25519.PublicKey
	hub            *console.Hub
	engine         *engine
	apiBase        string // defaults to https://api.github.com; overridable in tests
	allowTestURLs  bool   // only set true in Go unit tests
	httpClient     *http.Client
	status         updaterStatus
	downloading    bool
	onInstallExit  func()
}

func parseTrustedPublicKeys(raw string) ([]ed25519.PublicKey, error) {
	var out []ed25519.PublicKey
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(part)
		if err != nil || len(b) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("invalid embedded Ed25519 public key: %q", part)
		}
		out = append(out, ed25519.PublicKey(b))
	}
	if len(out) == 0 {
		return nil, errors.New("no embedded Ed25519 release public keys configured")
	}
	return out, nil
}

func newUpdater(path, currentVersion string, hub *console.Hub, eng *engine) (*updater, error) {
	repo := normalizeRepoSlug(officialUpdateRepo)
	if repo == "" {
		repo = "Yumouqianxia/AstralHub"
	}
	pubKeys, err := parseTrustedPublicKeys(officialReleasePubKeys)
	if err != nil {
		return nil, err
	}
	cnbBase := strings.TrimRight(strings.TrimSpace(officialCNBReleaseBaseURL), "/")

	u := &updater{
		path:           path,
		currentVersion: strings.TrimSpace(currentVersion),
		repo:           repo,
		cnbBaseURL:     cnbBase,
		trustedPubKeys: pubKeys,
		hub:            hub,
		engine:         eng,
		apiBase:        "https://api.github.com",
	}
	u.httpClient = u.newSafeHTTPClient(20 * time.Second)

	defaultChannel := channelGitHub
	if cnbBase != "" {
		defaultChannel = channelCNB
	}
	cfg := updaterConfig{
		Channel:           defaultChannel,
		AutoCheck:         true,
		IncludePrerelease: false,
	}
	if raw, err := os.ReadFile(path); err == nil {
		var saved updaterConfig
		if err := json.Unmarshal(raw, &saved); err == nil {
			cfg.AutoCheck = saved.AutoCheck
			cfg.IncludePrerelease = saved.IncludePrerelease
			if u.isChannelAvailable(saved.Channel) {
				cfg.Channel = saved.Channel
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	u.status = updaterStatus{
		CurrentVersion:    strings.TrimSpace(currentVersion),
		OfficialRepo:      repo,
		SignatureEnforced: true,
		Channels:          u.channels(),
		Config:            cfg,
		State:             "idle",
	}
	return u, nil
}

func (u *updater) channels() []updateChannelInfo {
	cnbAvailable := u.cnbBaseURL != ""
	cnbLabel := "腾讯 CNB 国内高速源（即将接入）"
	cnbDesc := "官方国内镜像渠道，开通后自动启用，同样强制校验 Ed25519 签名"
	if cnbAvailable {
		cnbLabel = "腾讯 CNB 国内高速源（推荐）"
		cnbDesc = "国内加速下载渠道，强制校验官方 Ed25519 签名与 SHA-256"
	}
	list := []updateChannelInfo{}
	if cnbAvailable {
		list = append(list, updateChannelInfo{
			ID:          channelCNB,
			Label:       cnbLabel,
			Description: cnbDesc,
			Available:   true,
		})
	}
	list = append(list, updateChannelInfo{
		ID:          channelGitHub,
		Label:       "GitHub 官方源",
		Description: "直连 github.com/" + u.repo + "（强制 Ed25519 签名 + SHA-256 校验）",
		Available:   true,
	})
	if !cnbAvailable {
		list = append(list, updateChannelInfo{
			ID:          channelCNB,
			Label:       cnbLabel,
			Description: cnbDesc,
			Available:   false,
		})
	}
	return list
}

func (u *updater) isChannelAvailable(id string) bool {
	for _, ch := range u.channels() {
		if ch.ID == id && ch.Available {
			return true
		}
	}
	return false
}

func (u *updater) channelLabel(id string) string {
	for _, ch := range u.channels() {
		if ch.ID == id {
			return ch.Label
		}
	}
	return "GitHub 官方源"
}

func (u *updater) newSafeHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("下载重定向次数过多，已中止")
			}
			if !u.isAllowedDownloadURL(req.URL.String()) {
				return fmt.Errorf("拦截到未授权的重定向目标域名：%s", req.URL.Host)
			}
			return nil
		},
	}
}

func (u *updater) isAllowedDownloadURL(rawURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" {
		return false
	}
	if u.allowTestURLs {
		return parsed.Scheme == "http" || parsed.Scheme == "https"
	}
	if parsed.Scheme != "https" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	switch host {
	case "github.com",
		"api.github.com",
		"objects.githubusercontent.com",
		"release-assets.githubusercontent.com",
		"github-releases.githubusercontent.com":
		return true
	}
	if u.cnbBaseURL != "" {
		if cnbParsed, err := url.Parse(u.cnbBaseURL); err == nil && strings.EqualFold(cnbParsed.Hostname(), host) {
			return true
		}
		if host == "cnb.cool" || strings.HasSuffix(host, ".cnb.cool") ||
			host == "cnb.build" || strings.HasSuffix(host, ".cnb.build") ||
			strings.HasSuffix(host, ".myqcloud.com") || strings.HasSuffix(host, ".tencentcos.cn") {
			return true
		}
	}
	return false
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
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&next); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "更新配置格式无效"})
			return
		}
		next.Channel = strings.TrimSpace(next.Channel)
		if next.Channel == "" {
			next.Channel = channelGitHub
		}
		if !u.isChannelAvailable(next.Channel) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "所选下载渠道暂不可用或不在官方白名单内"})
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
	mockActive := strings.TrimSpace(os.Getenv("ASTRALHUB_UPDATER_MOCK_JSON")) != ""
	shouldCheck := mockActive || u.status.Config.AutoCheck
	u.mu.Unlock()
	if !shouldCheck {
		return
	}
	delay := 6 * time.Second
	if mockActive {
		delay = 1 * time.Second
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(delay):
	}
	checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, _ = u.check(checkCtx)
}

func (u *updater) saveConfig(next updaterConfig) error {
	if !u.isChannelAvailable(next.Channel) {
		return errors.New("所选下载渠道暂不可用或不在官方白名单内")
	}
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
	changed := u.status.Config.Channel != next.Channel || u.status.Config.IncludePrerelease != next.IncludePrerelease
	u.status.Config = next
	if changed && !u.downloading {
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
	u.status.State = "checking"
	u.status.Message = "正在从 " + u.channelLabel(cfg.Channel) + " 检查新版本…"
	u.mu.Unlock()

	rel, mockActive, err := u.fetchLatestRelease(ctx, cfg)
	if err != nil {
		return u.failCheck(err, nil)
	}

	summary := buildReleaseSummary(rel)
	if summary.DownloadURL == "" {
		return u.failCheck(fmt.Errorf("最新版本 %s 未包含 Windows 安装包（*-setup.exe）", summary.TagName), &summary)
	}

	hasUpdate := compareSemver(summary.Version, u.currentVersion) > 0
	if !hasUpdate {
		u.mu.Lock()
		u.status.Release = &summary
		u.status.HasUpdate = false
		u.status.CheckedAt = time.Now().Format("15:04:05")
		u.status.State = "up_to_date"
		u.status.Message = fmt.Sprintf("当前已是最新版本（v%s）", strings.TrimPrefix(u.currentVersion, "v"))
		st := u.status
		u.mu.Unlock()
		return st, nil
	}

	if mockActive {
		summary.MockPreview = true
		u.mu.Lock()
		u.status.Release = &summary
		u.status.HasUpdate = true
		u.status.CheckedAt = time.Now().Format("15:04:05")
		u.status.State = "available"
		u.status.Message = fmt.Sprintf("发现新版本 %s（本地预览模式，当前 v%s）", summary.TagName, strings.TrimPrefix(u.currentVersion, "v"))
		st := u.status
		u.mu.Unlock()
		return st, nil
	}

	if !u.isAllowedDownloadURL(summary.DownloadURL) {
		return u.failCheck(errors.New("安装包下载地址不在官方域名白名单内，已拒绝更新"), nil)
	}

	hash, err := u.verifyReleaseManifest(ctx, rel, summary.AssetName)
	if err != nil {
		return u.failCheck(err, nil)
	}
	summary.SHA256 = hash
	summary.Verified = true

	u.mu.Lock()
	u.status.Release = &summary
	u.status.HasUpdate = true
	u.status.CheckedAt = time.Now().Format("15:04:05")
	u.status.State = "available"
	u.status.Message = fmt.Sprintf("发现新版本 %s（已通过官方 Ed25519 签名验证，当前 v%s）", summary.TagName, strings.TrimPrefix(u.currentVersion, "v"))
	st := u.status
	u.mu.Unlock()
	return st, nil
}

func (u *updater) failCheck(err error, rel *releaseSummary) (updaterStatus, error) {
	u.mu.Lock()
	u.status.State = "error"
	u.status.HasUpdate = false
	u.status.Release = rel
	u.status.Message = err.Error()
	st := u.status
	u.mu.Unlock()
	return st, err
}

func (u *updater) fetchLatestRelease(ctx context.Context, cfg updaterConfig) (ghRelease, bool, error) {
	if mockPath := strings.TrimSpace(os.Getenv("ASTRALHUB_UPDATER_MOCK_JSON")); mockPath != "" {
		raw, err := os.ReadFile(mockPath)
		if err != nil {
			return ghRelease{}, true, fmt.Errorf("读取本地模拟更新 JSON 失败：%w", err)
		}
		var mockRel ghRelease
		if err := json.Unmarshal(raw, &mockRel); err != nil {
			return ghRelease{}, true, fmt.Errorf("解析本地模拟更新 JSON 失败：%w", err)
		}
		return mockRel, true, nil
	}

	var endpoint string
	acceptHeader := "application/vnd.github+json"
	switch cfg.Channel {
	case channelCNB:
		if u.cnbBaseURL == "" {
			return ghRelease{}, false, errors.New("腾讯 CNB 渠道尚未配置")
		}
		acceptHeader = "application/json"
		if strings.HasSuffix(u.cnbBaseURL, "/releases/download") {
			endpoint = u.cnbBaseURL + "/latest-meta/latest.json"
			if cfg.IncludePrerelease {
				endpoint = u.cnbBaseURL + "/latest-meta/releases.json"
			}
		} else {
			endpoint = u.cnbBaseURL + "/releases/latest"
			if cfg.IncludePrerelease {
				endpoint = u.cnbBaseURL + "/releases?per_page=10"
			}
		}
	default:
		base := strings.TrimRight(u.apiBase, "/")
		endpoint = base + "/repos/" + u.repo + "/releases/latest"
		if cfg.IncludePrerelease {
			endpoint = base + "/repos/" + u.repo + "/releases?per_page=10"
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ghRelease{}, false, err
	}
	req.Header.Set("Accept", acceptHeader)
	req.Header.Set("User-Agent", "AstralHub/"+u.currentVersion)

	resp, err := u.httpClient.Do(req)
	if err != nil {
		return ghRelease{}, false, fmt.Errorf("连接 %s 失败：%w", u.channelLabel(cfg.Channel), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ghRelease{}, false, fmt.Errorf("未在官方渠道找到已发布的 Release（HTTP 404）")
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return ghRelease{}, false, errors.New("更新接口触发频率限制，请稍后再试")
	}
	if resp.StatusCode != http.StatusOK {
		return ghRelease{}, false, fmt.Errorf("更新接口返回异常状态：HTTP %d", resp.StatusCode)
	}

	if cfg.IncludePrerelease {
		var list []ghRelease
		if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&list); err != nil {
			return ghRelease{}, false, fmt.Errorf("解析 Release 列表失败：%w", err)
		}
		for _, item := range list {
			if item.Draft {
				continue
			}
			// Skip internal non-app releases such as runtime-deps-v1
			if buildReleaseSummary(item).DownloadURL == "" {
				continue
			}
			return item, false, nil
		}
		return ghRelease{}, false, errors.New("暂无正式或预发布 Release")
	}

	var single ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&single); err != nil {
		return ghRelease{}, false, fmt.Errorf("解析 Release 数据失败：%w", err)
	}
	return single, false, nil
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

func (u *updater) verifyReleaseManifest(ctx context.Context, rel ghRelease, assetName string) (string, error) {
	var sumsURL, sigURL string
	for _, a := range rel.Assets {
		upper := strings.ToUpper(strings.TrimSpace(a.Name))
		switch upper {
		case "SHA256SUMS.TXT", "SHA256SUMS":
			if sumsURL == "" {
				sumsURL = a.BrowserDownloadURL
			}
		case "SHA256SUMS.TXT.SIG", "SHA256SUMS.SIG":
			if sigURL == "" {
				sigURL = a.BrowserDownloadURL
			}
		}
	}
	if sumsURL == "" {
		return "", errors.New("该版本缺少官方校验文件 SHA256SUMS.txt，为防劫持已拒绝更新")
	}
	if sigURL == "" {
		return "", errors.New("该版本缺少官方签名文件 SHA256SUMS.txt.sig，为防劫持已拒绝更新")
	}

	// Fetch SHA256SUMS.txt and SHA256SUMS.txt.sig concurrently to minimize check latency.
	var (
		sumsBytes, sigRaw []byte
		sumsErr, sigErr   error
		wg                sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		sumsBytes, sumsErr = u.fetchSmallVerifiedAsset(ctx, sumsURL, 64<<10)
	}()
	go func() {
		defer wg.Done()
		sigRaw, sigErr = u.fetchSmallVerifiedAsset(ctx, sigURL, 4<<10)
	}()
	wg.Wait()
	if sumsErr != nil {
		return "", fmt.Errorf("拉取 SHA256SUMS.txt 失败：%w", sumsErr)
	}
	if sigErr != nil {
		return "", fmt.Errorf("拉取 SHA256SUMS.txt.sig 失败：%w", sigErr)
	}

	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sigRaw)))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return "", errors.New("官方签名文件 SHA256SUMS.txt.sig 格式无效，已拒绝更新")
	}

	sigValid := false
	for _, pub := range u.trustedPubKeys {
		if ed25519.Verify(pub, sumsBytes, sigBytes) {
			sigValid = true
			break
		}
	}
	if !sigValid {
		return "", errors.New("未通过官方 Ed25519 签名校验（文件可能已被篡改或劫持），已拒绝更新")
	}

	hash := parseSHA256ForAsset(sumsBytes, assetName)
	if len(hash) != 64 {
		return "", fmt.Errorf("已签名的 SHA256SUMS.txt 中未找到 %s 的哈希值，已拒绝更新", assetName)
	}
	return hash, nil
}

func (u *updater) fetchSmallVerifiedAsset(ctx context.Context, assetURL string, maxBytes int64) ([]byte, error) {
	if !u.isAllowedDownloadURL(assetURL) {
		return nil, errors.New("校验文件地址不在官方域名白名单内")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AstralHub/"+u.currentVersion)
	resp, err := u.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

func parseSHA256ForAsset(sumsBytes []byte, assetName string) string {
	sc := bufio.NewScanner(strings.NewReader(string(sumsBytes)))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && len(fields[0]) == 64 {
			if _, err := hex.DecodeString(fields[0]); err != nil {
				continue
			}
			fname := strings.TrimPrefix(fields[1], "*")
			if strings.EqualFold(filepath.Base(fname), assetName) {
				return strings.ToLower(fields[0])
			}
		}
	}
	return ""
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
	if rel.MockPreview {
		return u.status, errors.New("当前为本地模拟预览版本，无法下载安装")
	}
	if !rel.Verified || len(rel.SHA256) != 64 {
		return u.status, errors.New("该版本未通过官方签名与 SHA-256 校验，禁止下载")
	}
	if !u.isAllowedDownloadURL(rel.DownloadURL) {
		return u.status, errors.New("安装包下载地址不在官方域名白名单内，禁止下载")
	}

	u.downloading = true
	u.status.State = "downloading"
	u.status.DownloadedBytes = 0
	u.status.TotalBytes = rel.AssetSize
	u.status.Percent = 0
	u.status.DownloadedPath = ""
	u.status.Message = "正在下载安装包 " + rel.AssetName + "…"

	go u.downloadWorker(rel)
	return u.status, nil
}

func (u *updater) downloadWorker(rel releaseSummary) {
	defer func() {
		u.mu.Lock()
		u.downloading = false
		u.mu.Unlock()
	}()

	if !rel.Verified || len(rel.SHA256) != 64 {
		u.setDownloadError("缺少已验证的官方 SHA-256 哈希值，已取消下载")
		return
	}

	updateDir := filepath.Join(os.TempDir(), "AstralHub-Updates")
	if err := os.MkdirAll(updateDir, 0700); err != nil {
		u.setDownloadError("创建更新临时目录失败：" + err.Error())
		return
	}
	finalPath := filepath.Join(updateDir, filepath.Base(rel.AssetName))
	partPath := finalPath + ".part"

	dlClient := u.newSafeHTTPClient(0) // no total timeout for large installer downloads
	if err := u.downloadSingle(dlClient, rel.DownloadURL, partPath, rel.AssetSize); err != nil {
		_ = os.Remove(partPath)
		u.setDownloadError("下载更新包失败：" + err.Error())
		return
	}

	u.mu.Lock()
	u.status.State = "verifying"
	u.status.Message = "正在强制校验安装包 SHA-256（已通过 Ed25519 签名验证）…"
	u.mu.Unlock()

	got, err := fileSHA256(partPath)
	if err != nil {
		_ = os.Remove(partPath)
		u.setDownloadError("校验文件失败：" + err.Error())
		return
	}
	if !strings.EqualFold(got, rel.SHA256) {
		_ = os.Remove(partPath)
		u.setDownloadError("安装包 SHA-256 校验不匹配（文件可能已损坏或被劫持），已删除并取消安装")
		return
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
	u.status.Message = fmt.Sprintf("安装包 %s 已通过 Ed25519 + SHA-256 校验，点击「立即安装更新」即可升级", rel.AssetName)
	u.mu.Unlock()
}

func (u *updater) downloadSingle(client *http.Client, targetURL, partPath string, knownSize int64) error {
	if !u.isAllowedDownloadURL(targetURL) {
		return errors.New("下载地址不在官方域名白名单内")
	}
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
	var expectedSHA string
	var verified bool
	if u.status.Release != nil {
		expectedSHA = u.status.Release.SHA256
		verified = u.status.Release.Verified
	}
	u.mu.Unlock()

	if installerPath == "" {
		return "", http.StatusBadRequest, errors.New("尚未下载更新安装包")
	}
	if !verified || len(expectedSHA) != 64 {
		return "", http.StatusForbidden, errors.New("安装包未通过官方签名校验，禁止执行")
	}
	if info, err := os.Stat(installerPath); err != nil || info.IsDir() {
		return "", http.StatusNotFound, errors.New("更新安装包不存在，请重新下载")
	}

	// Re-verify SHA-256 right before execution to defeat local %TEMP% TOCTOU replacement
	got, err := fileSHA256(installerPath)
	if err != nil {
		return "", http.StatusInternalServerError, fmt.Errorf("安装前复检校验失败：%w", err)
	}
	if !strings.EqualFold(got, expectedSHA) {
		_ = os.Remove(installerPath)
		return "", http.StatusForbidden, errors.New("安装前 SHA-256 复检不匹配（临时文件可能已被篡改），已删除并中止安装")
	}

	// Stop managed Yotta engine so NSIS can overwrite yotta/ cleanly with zero file locks
	if u.engine != nil {
		u.engine.stopChild()
	}

	if u.onInstallExit != nil {
		if err := startInstallerAfterExit(installerPath); err != nil {
			return "", http.StatusInternalServerError, fmt.Errorf("启动安装程序失败：%w", err)
		}
	} else {
		cmd := exec.Command(installerPath)
		cmd.Dir = filepath.Dir(installerPath)
		if err := cmd.Start(); err != nil {
			return "", http.StatusInternalServerError, fmt.Errorf("启动安装程序失败：%w", err)
		}
	}

	u.mu.Lock()
	u.status.State = "installing"
	if u.onInstallExit != nil {
		u.status.Message = "正在自动退出星枢并启动更新安装程序…"
	} else {
		u.status.Message = "已启动更新安装程序，请按提示完成升级"
	}
	exitFn := u.onInstallExit
	u.mu.Unlock()

	if exitFn != nil {
		go func() {
			time.Sleep(250 * time.Millisecond)
			exitFn()
		}()
		return "正在自动退出星枢并启动更新安装程序…", http.StatusOK, nil
	}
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
