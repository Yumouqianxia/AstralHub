package console

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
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
	"regexp"
	"strings"
	"time"
)

// Compile-time injectable GitHub OAuth App Client ID for Device Flow (public, no secret).
// Can also be provided via ASTRALHUB_MARKET_GH_CLIENT_ID environment variable.
var officialMarketGHClientID = ""

const (
	defaultGitHubAPIBaseURL = "https://api.github.com"
	defaultGitHubWebBaseURL = "https://github.com"
	publishStagingTTL       = 20 * time.Minute
	maxInspectZipJSONBytes  = 4 << 20
)

var (
	reMarketGameKey = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	reMarketVersion = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,31}$`)
)

// ==================== Account & Auth Models ====================

type MarketAccountInfo struct {
	LoggedIn          bool   `json:"loggedIn"`
	Login             string `json:"login,omitempty"`
	Name              string `json:"name,omitempty"`
	AvatarURL         string `json:"avatarUrl,omitempty"`
	ProfileURL        string `json:"profileUrl,omitempty"`
	IsMaintainer      bool   `json:"isMaintainer"`
	DeviceFlowEnabled bool   `json:"deviceFlowEnabled"`
	GHCLIAvailable    bool   `json:"ghCliAvailable"`
	UpdatedAt         string `json:"updatedAt,omitempty"`
}

type persistedMarketAuth struct {
	SchemaVersion int    `json:"schemaVersion"`
	Login         string `json:"login"`
	Name          string `json:"name,omitempty"`
	AvatarURL     string `json:"avatarUrl,omitempty"`
	ProfileURL    string `json:"profileUrl,omitempty"`
	IsMaintainer  bool   `json:"isMaintainer"`
	TokenEncB64   string `json:"tokenEncB64"`
	UpdatedAt     string `json:"updatedAt"`
}

type marketDeviceSession struct {
	Gen             uint64
	DeviceCode      string
	UserCode        string
	VerificationURI string
	IntervalSec     int
	NextPollAfter   time.Time
	ExpiresAt       time.Time
}

// ==================== Package Inspection & Publish Models ====================

type MarketPackageInspectResult struct {
	UploadID         string         `json:"uploadId"`
	Kind             string         `json:"kind"` // plugin | workflow
	FileName         string         `json:"fileName"`
	Size             int64          `json:"size"`
	SHA256           string         `json:"sha256"`
	SuggestedID      string         `json:"suggestedId"`
	Name             string         `json:"name,omitempty"`
	Summary          string         `json:"summary,omitempty"`
	Version          string         `json:"version,omitempty"`
	PackageID        string         `json:"packageId,omitempty"`
	DetectedRequires []MarketDepRef `json:"detectedRequires,omitempty"`
	ExpiresAt        string         `json:"expiresAt"`
}

type stagedPublishUpload struct {
	ID         string
	Kind       string
	OrigName   string
	DiskPath   string
	Size       int64
	SHA256     string
	PackageID  string
	ExpiresAt  time.Time
}

type MarketPublishRequest struct {
	UploadID       string         `json:"uploadId"`
	ID             string         `json:"id"`
	GameKey        string         `json:"gameKey"`
	GameName       string         `json:"gameName"`
	GameIconText   string         `json:"gameIconText,omitempty"`
	Name           string         `json:"name"`
	Summary        string         `json:"summary"`
	Version        string         `json:"version"`
	Changelog      string         `json:"changelog,omitempty"`
	Tags           []string       `json:"tags,omitempty"`
	Mode           string         `json:"mode,omitempty"` // workflow: queue | daemon
	DefaultEnabled *bool          `json:"defaultEnabled,omitempty"`
	Requires       []MarketDepRef `json:"requires,omitempty"`
	PublishMode    string         `json:"publishMode,omitempty"` // "pr" (default) | "direct" (maintainer only)
}

type MarketPublishJob struct {
	ID          string `json:"id"`
	EntryID     string `json:"entryId"`
	EntryName   string `json:"entryName"`
	Version     string `json:"version"`
	PublishMode string `json:"publishMode"` // pr | direct
	State       string `json:"state"`       // queued | preparing | uploading | committing | opening_pr | done | error
	Percent     int    `json:"percent"`
	Message     string `json:"message"`
	Error       string `json:"error,omitempty"`
	PRURL       string `json:"prUrl,omitempty"`
	ReleaseURL  string `json:"releaseUrl,omitempty"`
	CommitURL   string `json:"commitUrl,omitempty"`
	StartedAt   string `json:"startedAt"`
	FinishedAt  string `json:"finishedAt,omitempty"`
}

// ==================== Auth Persistence & Helpers ====================

func (m *MarketManager) authPath() string {
	if strings.TrimSpace(m.statePath) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(m.statePath), "market-auth.json")
}

func (m *MarketManager) ghClientID() string {
	if s := strings.TrimSpace(os.Getenv("ASTRALHUB_MARKET_GH_CLIENT_ID")); s != "" {
		return s
	}
	return strings.TrimSpace(officialMarketGHClientID)
}

func (m *MarketManager) ghAPIBase() string {
	if strings.TrimSpace(m.githubAPIBaseURL) != "" {
		return strings.TrimRight(m.githubAPIBaseURL, "/")
	}
	return defaultGitHubAPIBaseURL
}

func (m *MarketManager) ghWebBase() string {
	if strings.TrimSpace(m.githubWebBaseURL) != "" {
		return strings.TrimRight(m.githubWebBaseURL, "/")
	}
	return defaultGitHubWebBaseURL
}

func (m *MarketManager) loadAuth() {
	p := m.authPath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var saved persistedMarketAuth
	if err := json.Unmarshal(raw, &saved); err != nil || strings.TrimSpace(saved.TokenEncB64) == "" {
		return
	}
	cipherBytes, err := base64.StdEncoding.DecodeString(saved.TokenEncB64)
	if err != nil {
		return
	}
	plain, err := unprotectSecretBytes(cipherBytes)
	if err != nil || len(bytes.TrimSpace(plain)) == 0 {
		return
	}
	m.authToken = strings.TrimSpace(string(plain))
	m.account = MarketAccountInfo{
		LoggedIn:     true,
		Login:        saved.Login,
		Name:         saved.Name,
		AvatarURL:    saved.AvatarURL,
		ProfileURL:   saved.ProfileURL,
		IsMaintainer: saved.IsMaintainer,
		UpdatedAt:    saved.UpdatedAt,
	}
}

func (m *MarketManager) saveAuthLocked() error {
	p := m.authPath()
	if p == "" {
		return nil
	}
	if !m.account.LoggedIn || m.authToken == "" {
		err := os.Remove(p)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	enc, err := protectSecretBytes([]byte(m.authToken))
	if err != nil {
		// On non-Windows OSes without DPAPI, stay session-only in memory without writing plaintext.
		return nil
	}
	rec := persistedMarketAuth{
		SchemaVersion: 1,
		Login:         m.account.Login,
		Name:          m.account.Name,
		AvatarURL:     m.account.AvatarURL,
		ProfileURL:    m.account.ProfileURL,
		IsMaintainer:  m.account.IsMaintainer,
		TokenEncB64:   base64.StdEncoding.EncodeToString(enc),
		UpdatedAt:     m.account.UpdatedAt,
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func hasLocalGHCLI() bool {
	_, err := exec.LookPath("gh")
	return err == nil
}

func (m *MarketManager) GetAccount() MarketAccountInfo {
	m.mu.Lock()
	acc := m.account
	m.mu.Unlock()
	acc.DeviceFlowEnabled = m.ghClientID() != ""
	acc.GHCLIAvailable = hasLocalGHCLI()
	return acc
}

func (m *MarketManager) LogoutAccount() error {
	m.mu.Lock()
	m.authGen++
	m.authToken = ""
	m.account = MarketAccountInfo{}
	m.avatarCacheURL = ""
	m.avatarCacheCT = ""
	m.avatarCacheData = nil
	m.deviceSession = nil
	err := m.saveAuthLocked()
	m.mu.Unlock()
	if err == nil && m.hub != nil {
		m.hub.AddLog("info", "[扩展市场] 已退出 GitHub 发布账号")
	}
	return err
}

func (m *MarketManager) FetchAccountAvatar(ctx context.Context) ([]byte, string, error) {
	m.mu.Lock()
	rawURL := strings.TrimSpace(m.account.AvatarURL)
	if rawURL != "" && m.avatarCacheURL == rawURL && len(m.avatarCacheData) > 0 {
		data := append([]byte(nil), m.avatarCacheData...)
		ct := m.avatarCacheCT
		m.mu.Unlock()
		return data, ct, nil
	}
	m.mu.Unlock()

	if rawURL == "" {
		return nil, "", errors.New("no avatar url")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || !strings.EqualFold(parsed.Hostname(), "avatars.githubusercontent.com") {
		return nil, "", errors.New("unsupported avatar host")
	}
	q := parsed.Query()
	if q.Get("s") == "" {
		q.Set("s", "96")
		parsed.RawQuery = q.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "AstralHub-Market/"+m.hub.version)
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			TLSHandshakeTimeout: 8 * time.Second,
		},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if !strings.EqualFold(r.URL.Scheme, "https") || !strings.HasSuffix(strings.ToLower(r.URL.Hostname()), ".githubusercontent.com") {
				return errors.New("disallowed avatar redirect host")
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	const maxAvatarBytes = 256 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAvatarBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxAvatarBytes {
		return nil, "", errors.New("invalid avatar size")
	}
	ct := http.DetectContentType(data)
	switch ct {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
	default:
		return nil, "", fmt.Errorf("unsupported avatar mime %s", ct)
	}

	m.mu.Lock()
	if m.account.AvatarURL == rawURL {
		m.avatarCacheURL = rawURL
		m.avatarCacheCT = ct
		m.avatarCacheData = append([]byte(nil), data...)
	}
	m.mu.Unlock()
	return data, ct, nil
}

func (m *MarketManager) ghHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSHandshakeTimeout:   12 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("已拒绝认证请求的 HTTP 重定向")
		},
	}
}

func (m *MarketManager) ghRequestJSON(ctx context.Context, method, fullURL, token string, reqBody any, out any) (int, []byte, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", "AstralHub-Market/"+m.hub.version)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}
	resp, err := m.ghHTTPClient(30 * time.Second).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if out != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, raw, err
		}
	}
	return resp.StatusCode, raw, nil
}

func extractGitHubErr(status int, raw []byte) string {
	var e struct {
		Message string `json:"message"`
		Errors  []struct {
			Message string `json:"message"`
			Field   string `json:"field"`
			Code    string `json:"code"`
		} `json:"errors"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Message != "" {
		if len(e.Errors) > 0 && e.Errors[0].Message != "" {
			return fmt.Sprintf("HTTP %d: %s (%s)", status, e.Message, e.Errors[0].Message)
		}
		return fmt.Sprintf("HTTP %d: %s", status, e.Message)
	}
	return fmt.Sprintf("HTTP %d", status)
}

func (m *MarketManager) LoginWithGitHubToken(ctx context.Context, token string) (MarketAccountInfo, error) {
	return m.loginWithGitHubTokenGen(ctx, token, 0)
}

func (m *MarketManager) loginWithGitHubTokenGen(ctx context.Context, token string, expectedGen uint64) (MarketAccountInfo, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return MarketAccountInfo{}, errors.New("请输入有效的 GitHub Token")
	}

	var user struct {
		Login     string `json:"login"`
		Name      string `json:"name"`
		AvatarURL string `json:"avatar_url"`
		HTMLURL   string `json:"html_url"`
	}
	status, raw, err := m.ghRequestJSON(ctx, http.MethodGet, m.ghAPIBase()+"/user", token, nil, &user)
	if err != nil {
		return MarketAccountInfo{}, fmt.Errorf("连接 GitHub 失败：%w", err)
	}
	if status != http.StatusOK || strings.TrimSpace(user.Login) == "" {
		return MarketAccountInfo{}, fmt.Errorf("GitHub 登录校验失败：%s", extractGitHubErr(status, raw))
	}

	// Probe whether this account has direct push permission on Yumouqianxia/AstralHub-Market.
	isMaintainer := false
	var repoInfo struct {
		Permissions struct {
			Push  bool `json:"push"`
			Admin bool `json:"admin"`
		} `json:"permissions"`
	}
	if rStatus, _, rErr := m.ghRequestJSON(ctx, http.MethodGet, m.ghAPIBase()+"/repos/"+officialMarketRepo, token, nil, &repoInfo); rErr == nil && rStatus == http.StatusOK {
		isMaintainer = repoInfo.Permissions.Push || repoInfo.Permissions.Admin
	}

	acc := MarketAccountInfo{
		LoggedIn:     true,
		Login:        strings.TrimSpace(user.Login),
		Name:         strings.TrimSpace(user.Name),
		AvatarURL:    strings.TrimSpace(user.AvatarURL),
		ProfileURL:   strings.TrimSpace(user.HTMLURL),
		IsMaintainer: isMaintainer,
		UpdatedAt:    m.now().UTC().Format(time.RFC3339),
	}

	m.mu.Lock()
	if expectedGen != 0 && m.authGen != expectedGen {
		m.mu.Unlock()
		return MarketAccountInfo{}, errors.New("登录状态已变更，旧授权已忽略")
	}
	prevToken, prevAcc := m.authToken, m.account
	m.authGen++
	m.authToken = token
	m.account = acc
	m.deviceSession = nil
	if err := m.saveAuthLocked(); err != nil {
		m.authToken = prevToken
		m.account = prevAcc
		m.mu.Unlock()
		return MarketAccountInfo{}, err
	}
	m.mu.Unlock()

	if m.hub != nil {
		role := "社区贡献者"
		if acc.IsMaintainer {
			role = "官方维护者"
		}
		m.hub.AddLog("info", fmt.Sprintf("[扩展市场] 已登录 GitHub 账号 @%s（%s）", acc.Login, role))
	}
	return m.GetAccount(), nil
}

func (m *MarketManager) LoginFromLocalGHCLI(ctx context.Context) (MarketAccountInfo, error) {
	ghPath, err := exec.LookPath("gh")
	if err != nil {
		return MarketAccountInfo{}, errors.New("未检测到本机 GitHub CLI (gh)，请使用 Token 或浏览器登录")
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, ghPath, "auth", "token", "--hostname", "github.com").Output()
	if err != nil {
		return MarketAccountInfo{}, errors.New("未能从本机 gh 读取已登录凭证，请先执行 gh auth login 或使用 Token 登录")
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" {
		return MarketAccountInfo{}, errors.New("本机 gh 未返回有效凭证")
	}
	return m.LoginWithGitHubToken(ctx, tok)
}

func (m *MarketManager) StartGitHubDeviceFlow(ctx context.Context) (map[string]any, error) {
	clientID := m.ghClientID()
	if clientID == "" {
		return nil, errors.New("当前版本未配置 GitHub OAuth Client ID，请使用 Token 或本机 gh 一键导入登录")
	}
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("scope", "public_repo read:user")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.ghWebBase()+"/login/device/code", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := m.ghHTTPClient(15 * time.Second).Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 GitHub 设备授权码失败：%w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 授权请求失败：%s", extractGitHubErr(resp.StatusCode, raw))
	}
	var dc struct {
		DeviceCode      string `json:"device_code"`
		UserCode        string `json:"user_code"`
		VerificationURI string `json:"verification_uri"`
		ExpiresIn       int    `json:"expires_in"`
		Interval        int    `json:"interval"`
	}
	if err := json.Unmarshal(raw, &dc); err != nil || dc.DeviceCode == "" || dc.UserCode == "" {
		return nil, errors.New("解析 GitHub 设备授权码失败")
	}
	if dc.Interval <= 0 {
		dc.Interval = 5
	}
	if dc.ExpiresIn <= 0 {
		dc.ExpiresIn = 900
	}
	m.mu.Lock()
	m.authGen++
	sess := &marketDeviceSession{
		Gen:             m.authGen,
		DeviceCode:      dc.DeviceCode,
		UserCode:        dc.UserCode,
		VerificationURI: dc.VerificationURI,
		IntervalSec:     dc.Interval,
		ExpiresAt:       m.now().Add(time.Duration(dc.ExpiresIn) * time.Second),
	}
	m.deviceSession = sess
	m.mu.Unlock()
	return map[string]any{
		"userCode":        sess.UserCode,
		"verificationUri": sess.VerificationURI,
		"intervalSec":     sess.IntervalSec,
		"expiresAt":       sess.ExpiresAt.UTC().Format(time.RFC3339),
	}, nil
}

func (m *MarketManager) PollGitHubDeviceFlow(ctx context.Context) (string, *MarketAccountInfo, error) {
	clientID := m.ghClientID()
	m.mu.Lock()
	sess := m.deviceSession
	var snap marketDeviceSession
	if sess != nil {
		snap = *sess
	}
	m.mu.Unlock()
	if clientID == "" || sess == nil {
		return "none", nil, errors.New("没有进行中的浏览器登录会话")
	}
	if m.now().After(snap.ExpiresAt) {
		m.mu.Lock()
		if m.deviceSession != nil && m.deviceSession.Gen == snap.Gen {
			m.deviceSession = nil
		}
		m.mu.Unlock()
		return "expired", nil, errors.New("授权码已过期，请重新发起登录")
	}
	if !snap.NextPollAfter.IsZero() && m.now().Before(snap.NextPollAfter) {
		return "pending", nil, nil
	}
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("device_code", snap.DeviceCode)
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.ghWebBase()+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "error", nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := m.ghHTTPClient(15 * time.Second).Do(req)
	if err != nil {
		return "pending", nil, nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var res struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	_ = json.Unmarshal(raw, &res)
	switch res.Error {
	case "authorization_pending":
		return "pending", nil, nil
	case "slow_down":
		m.mu.Lock()
		if m.deviceSession != nil && m.deviceSession.Gen == snap.Gen {
			m.deviceSession.IntervalSec += 5
			m.deviceSession.NextPollAfter = m.now().Add(time.Duration(m.deviceSession.IntervalSec) * time.Second)
		}
		m.mu.Unlock()
		return "pending", nil, nil
	case "expired_token", "access_denied":
		m.mu.Lock()
		if m.deviceSession != nil && m.deviceSession.Gen == snap.Gen {
			m.deviceSession = nil
		}
		m.mu.Unlock()
		return res.Error, nil, errors.New("授权已取消或过期")
	}
	if strings.TrimSpace(res.AccessToken) == "" {
		return "pending", nil, nil
	}
	acc, err := m.loginWithGitHubTokenGen(ctx, res.AccessToken, snap.Gen)
	if err != nil {
		return "error", nil, err
	}
	return "authorized", &acc, nil
}

// ==================== Package Inspection ====================

func (m *MarketManager) cleanupExpiredUploadsLocked(now time.Time) {
	for id, u := range m.stagedUploads {
		if now.After(u.ExpiresAt) {
			_ = os.Remove(u.DiskPath)
			delete(m.stagedUploads, id)
		}
	}
}

func slugifyMarketID(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-")
	}
	if !reMarketEntryID.MatchString(s) {
		return ""
	}
	return s
}

func readZipFileLimited(f *zip.File, maxBytes int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("压缩包内文件 %s 过大", f.Name)
	}
	return data, nil
}

func (m *MarketManager) InspectPublishPackage(ctx context.Context, origName string, src io.Reader) (MarketPackageInspectResult, error) {
	origName = filepath.Base(strings.TrimSpace(origName))
	lower := strings.ToLower(origName)
	var kind string
	switch {
	case strings.HasSuffix(lower, ".ynp"):
		kind = "plugin"
	case strings.HasSuffix(lower, ".yotta-workflow"):
		kind = "workflow"
	default:
		return MarketPackageInspectResult{}, errors.New("仅支持上传 .yotta-workflow 工作流或 .ynp 插件包")
	}

	tmpDir := filepath.Join(os.TempDir(), "astralhub-publish-staging")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return MarketPackageInspectResult{}, err
	}
	uploadID := "upl-" + strings.ToLower(rand.Text()[:12])
	diskPath := filepath.Join(tmpDir, uploadID+"_"+sanitizeTempFilename(origName))

	out, err := os.OpenFile(diskPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return MarketPackageInspectResult{}, err
	}
	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(out, hasher), io.LimitReader(src, marketMaxArtifactBytes+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(diskPath)
		if copyErr != nil {
			return MarketPackageInspectResult{}, fmt.Errorf("保存上传文件失败：%w", copyErr)
		}
		return MarketPackageInspectResult{}, closeErr
	}
	if n <= 0 || n > marketMaxArtifactBytes {
		_ = os.Remove(diskPath)
		return MarketPackageInspectResult{}, errors.New("文件为空或超过 512 MB 上限")
	}
	shaHex := hex.EncodeToString(hasher.Sum(nil))

	zr, err := zip.OpenReader(diskPath)
	if err != nil {
		_ = os.Remove(diskPath)
		return MarketPackageInspectResult{}, errors.New("文件格式无效：不是合法的 Yotta 压缩包")
	}
	cleanupZip := func() {
		_ = zr.Close()
		_ = os.Remove(diskPath)
	}

	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}

	res := MarketPackageInspectResult{
		UploadID: uploadID,
		Kind:     kind,
		FileName: origName,
		Size:     n,
		SHA256:   shaHex,
	}

	var detectedPkgIDs []string
	if kind == "plugin" {
		npFile, ok := files["yotta-node-package.json"]
		if !ok {
			cleanupZip()
			return MarketPackageInspectResult{}, errors.New("无效的 .ynp 插件包：缺少 yotta-node-package.json")
		}
		rawNP, err := readZipFileLimited(npFile, maxInspectZipJSONBytes)
		if err != nil {
			cleanupZip()
			return MarketPackageInspectResult{}, err
		}
		var np struct {
			Format         string `json:"format"`
			PackageID      string `json:"packageId"`
			PackageVersion string `json:"packageVersion"`
			Version        string `json:"version"`
		}
		if err := json.Unmarshal(rawNP, &np); err != nil || strings.TrimSpace(np.PackageID) == "" {
			cleanupZip()
			return MarketPackageInspectResult{}, errors.New("无效的 .ynp 插件包：无法解析 packageId")
		}
		res.PackageID = strings.TrimSpace(np.PackageID)
		res.Version = strings.TrimSpace(np.PackageVersion)
		if res.Version == "" {
			res.Version = strings.TrimSpace(np.Version)
		}
		if plFile, ok := files["yotta-plugin.json"]; ok {
			if rawPL, err := readZipFileLimited(plFile, maxInspectZipJSONBytes); err == nil {
				var pl struct {
					Name        string `json:"name"`
					Description string `json:"description"`
				}
				if json.Unmarshal(rawPL, &pl) == nil {
					res.Name = strings.TrimSpace(pl.Name)
					res.Summary = strings.TrimSpace(pl.Description)
				}
			}
		}
		base := strings.TrimSuffix(origName, filepath.Ext(origName))
		res.SuggestedID = slugifyMarketID(base)
	} else {
		bf, ok := files["yotta-workflow-bundle.json"]
		if !ok {
			cleanupZip()
			return MarketPackageInspectResult{}, errors.New("无效的 .yotta-workflow 包：缺少 yotta-workflow-bundle.json")
		}
		rawB, err := readZipFileLimited(bf, maxInspectZipJSONBytes)
		if err != nil {
			cleanupZip()
			return MarketPackageInspectResult{}, err
		}
		var bundle struct {
			Format       string `json:"format"`
			Dependencies []struct {
				PackageID string `json:"packageId"`
			} `json:"dependencies"`
		}
		if err := json.Unmarshal(rawB, &bundle); err != nil || bundle.Format != "yotta.workflow-bundle" {
			cleanupZip()
			return MarketPackageInspectResult{}, errors.New("无效的 .yotta-workflow 格式")
		}
		seenPkg := map[string]bool{}
		for _, d := range bundle.Dependencies {
			pid := strings.TrimSpace(d.PackageID)
			if pid != "" && !seenPkg[pid] {
				seenPkg[pid] = true
				detectedPkgIDs = append(detectedPkgIDs, pid)
			}
		}
		if wfFile, ok := files["workflow.json"]; ok {
			if rawWF, err := readZipFileLimited(wfFile, maxInspectZipJSONBytes); err == nil {
				var wf struct {
					Name        string `json:"name"`
					Description string `json:"description"`
					Workflow    struct {
						Name        string `json:"name"`
						Description string `json:"description"`
					} `json:"workflow"`
				}
				if json.Unmarshal(rawWF, &wf) == nil {
					res.Name = strings.TrimSpace(wf.Workflow.Name)
					if res.Name == "" {
						res.Name = strings.TrimSpace(wf.Name)
					}
					res.Summary = strings.TrimSpace(wf.Workflow.Description)
					if res.Summary == "" {
						res.Summary = strings.TrimSpace(wf.Description)
					}
				}
			}
		}
		if res.Name == "" {
			res.Name = strings.TrimSuffix(origName, filepath.Ext(origName))
		}
		res.Version = "1.0.0"
		res.SuggestedID = slugifyMarketID(strings.TrimSuffix(origName, filepath.Ext(origName)))
	}
	_ = zr.Close()

	// Map detected plugin packageIds to current official market entries if cached/available.
	if len(detectedPkgIDs) > 0 {
		if cached, err := m.getSourceCatalog(ctx, officialMarketSourceID, false); err == nil {
			pkgToEntry := map[string]MarketEntry{}
			for _, e := range cached.payload.Entries {
				if e.Kind == "plugin" && strings.TrimSpace(e.PackageID) != "" {
					pkgToEntry[strings.TrimSpace(e.PackageID)] = e
				}
			}
			for _, pid := range detectedPkgIDs {
				if e, ok := pkgToEntry[pid]; ok {
					res.DetectedRequires = append(res.DetectedRequires, MarketDepRef{ID: e.ID, Version: e.Version})
				}
			}
		}
	}

	exp := m.now().Add(publishStagingTTL)
	res.ExpiresAt = exp.UTC().Format(time.RFC3339)

	m.mu.Lock()
	m.cleanupExpiredUploadsLocked(m.now())
	m.stagedUploads[uploadID] = stagedPublishUpload{
		ID:        uploadID,
		Kind:      kind,
		OrigName:  origName,
		DiskPath:  diskPath,
		Size:      n,
		SHA256:    shaHex,
		PackageID: res.PackageID,
		ExpiresAt: exp,
	}
	m.mu.Unlock()
	return res, nil
}

// ==================== Async One-Click Publish Pipeline ====================

func (m *MarketManager) StartPublish(ctx context.Context, req MarketPublishRequest) (*MarketPublishJob, int, error) {
	// Validate form fields BEFORE claiming/removing the staged upload so typos don't burn the upload.
	req.ID = strings.ToLower(strings.TrimSpace(req.ID))
	req.GameKey = strings.ToLower(strings.TrimSpace(req.GameKey))
	req.GameName = strings.TrimSpace(req.GameName)
	req.Name = strings.TrimSpace(req.Name)
	req.Summary = strings.TrimSpace(req.Summary)
	req.Version = strings.TrimPrefix(strings.TrimSpace(req.Version), "v")
	req.Changelog = strings.TrimSpace(req.Changelog)
	req.PublishMode = strings.ToLower(strings.TrimSpace(req.PublishMode))
	if req.PublishMode == "" {
		req.PublishMode = "pr"
	}
	if req.PublishMode != "pr" && req.PublishMode != "direct" {
		return nil, http.StatusBadRequest, errors.New("不支持的发布模式")
	}
	if !reMarketEntryID.MatchString(req.ID) {
		return nil, http.StatusBadRequest, errors.New("扩展 ID 格式无效：仅允许小写字母、数字和连字符（2~63 位，且不能以连字符开头）")
	}
	if !reMarketGameKey.MatchString(req.GameKey) {
		return nil, http.StatusBadRequest, errors.New("游戏标识格式无效：仅允许小写字母、数字和连字符")
	}
	if req.GameName == "" || req.Name == "" || req.Summary == "" {
		return nil, http.StatusBadRequest, errors.New("游戏名称、扩展名称与简介不能为空")
	}
	if !reMarketVersion.MatchString(req.Version) || strings.Contains(req.Version, "..") {
		return nil, http.StatusBadRequest, errors.New("版本号格式无效（例如 1.0.0，不能包含 ..）")
	}

	m.mu.Lock()
	token := m.authToken
	acc := m.account
	m.cleanupExpiredUploadsLocked(m.now())
	uploadID := strings.TrimSpace(req.UploadID)
	upload, hasUpload := m.stagedUploads[uploadID]
	if !acc.LoggedIn || token == "" {
		m.mu.Unlock()
		return nil, http.StatusUnauthorized, errors.New("请先登录 GitHub 账号后再发布扩展")
	}
	if req.PublishMode == "direct" && !acc.IsMaintainer {
		m.mu.Unlock()
		return nil, http.StatusForbidden, errors.New("仅官方仓库维护者可使用直发模式，社区贡献者请提交审核 PR")
	}
	if !hasUpload {
		m.mu.Unlock()
		return nil, http.StatusBadRequest, errors.New("上传文件已过期或不存在，请重新选择扩展包")
	}
	delete(m.stagedUploads, uploadID)
	m.mu.Unlock()

	cleanupOnErr := func() { _ = os.Remove(upload.DiskPath) }

	// Reconcile declared dependency versions against the latest official catalog so stale UI cache cannot break CI.
	if len(req.Requires) > 0 {
		if latestCat, catErr := m.getSourceCatalog(ctx, officialMarketSourceID, true); catErr == nil {
			byID := make(map[string]MarketEntry, len(latestCat.payload.Entries))
			for _, e := range latestCat.payload.Entries {
				byID[e.ID] = e
			}
			for i := range req.Requires {
				depID := strings.TrimSpace(req.Requires[i].ID)
				if dep, ok := byID[depID]; ok {
					req.Requires[i].ID = dep.ID
					req.Requires[i].Version = dep.Version
				}
			}
		}
	}

	ext := ".yotta-workflow"
	if upload.Kind == "plugin" {
		ext = ".ynp"
	}
	tag := fmt.Sprintf("%s-v%s", req.ID, req.Version)
	fileName := fmt.Sprintf("%s-v%s%s", req.ID, req.Version, ext)

	var cleanTags []string
	for _, t := range req.Tags {
		if s := strings.TrimSpace(t); s != "" {
			cleanTags = append(cleanTags, s)
		}
	}
	entry := MarketEntry{
		ID:             req.ID,
		Kind:           upload.Kind,
		GameKey:        req.GameKey,
		GameName:       req.GameName,
		GameIconText:   strings.TrimSpace(req.GameIconText),
		Name:           req.Name,
		Summary:        req.Summary,
		Author:         acc.Login,
		Version:        req.Version,
		Changelog:      req.Changelog,
		Tags:           cleanTags,
		PackageID:      upload.PackageID,
		Mode:           strings.TrimSpace(req.Mode),
		DefaultEnabled: req.DefaultEnabled,
		Requires:       req.Requires,
		Artifact: &MarketArtifact{
			Tag:    tag,
			File:   fileName,
			Size:   upload.Size,
			SHA256: upload.SHA256,
		},
	}
	if err := validateMarketArtifact(entry.ID, entry.Kind, entry.Artifact, true, m.allowTestHTTP); err != nil {
		cleanupOnErr()
		return nil, http.StatusBadRequest, err
	}

	jobID := "pub-" + strings.ToLower(rand.Text()[:10])
	job := &MarketPublishJob{
		ID:          jobID,
		EntryID:     entry.ID,
		EntryName:   entry.Name,
		Version:     entry.Version,
		PublishMode: req.PublishMode,
		State:       "queued",
		Percent:     5,
		Message:     fmt.Sprintf("已准备发布「%s」v%s…", entry.Name, entry.Version),
		StartedAt:   m.now().UTC().Format(time.RFC3339),
	}

	m.mu.Lock()
	m.publishJobs[jobID] = job
	cp := *job
	m.mu.Unlock()

	go m.executePublishJob(jobID, token, acc, entry, upload, req.PublishMode)
	return &cp, http.StatusAccepted, nil
}

func (m *MarketManager) GetPublishJob(jobID string) (*MarketPublishJob, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.publishJobs[strings.TrimSpace(jobID)]
	if !ok {
		return nil, false
	}
	cp := *j
	return &cp, true
}

func (m *MarketManager) updatePublishJob(jobID string, fn func(j *MarketPublishJob)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.publishJobs[jobID]; ok {
		fn(j)
	}
}

func (m *MarketManager) executePublishJob(jobID, token string, acc MarketAccountInfo, entry MarketEntry, upload stagedPublishUpload, publishMode string) {
	defer os.Remove(upload.DiskPath)

	fail := func(err error) {
		m.hub.AddLog("error", fmt.Sprintf("[扩展市场] 发布「%s」v%s 失败：%v", entry.Name, entry.Version, err))
		m.updatePublishJob(jobID, func(j *MarketPublishJob) {
			j.State = "error"
			j.Error = err.Error()
			j.Message = "发布失败：" + err.Error()
			j.FinishedAt = m.now().UTC().Format(time.RFC3339)
		})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	entryPath := fmt.Sprintf("entries/%s/%s.json", entry.GameKey, entry.ID)
	entryJSON, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		fail(err)
		return
	}
	entryJSON = append(entryJSON, '\n')

	if publishMode == "direct" {
		// Maintainer direct publish to officialMarketRepo.
		m.updatePublishJob(jobID, func(j *MarketPublishJob) {
			j.State = "uploading"
			j.Percent = 30
			j.Message = "正在上传扩展包到官方 Release…"
		})
		relTitle := fmt.Sprintf("%s v%s", entry.Name, entry.Version)
		relNotes := fmt.Sprintf("%s\n\n- SHA-256: `%s`\n- Size: `%d` bytes", entry.Summary, entry.Artifact.SHA256, entry.Artifact.Size)
		relURL, _, err := m.ensureReleaseAndUploadAsset(ctx, token, officialMarketRepo, entry.Artifact.Tag, relTitle, relNotes, entry.Artifact.File, upload.DiskPath, false)
		if err != nil {
			fail(fmt.Errorf("上传官方 Release 失败：%w", err))
			return
		}

		m.updatePublishJob(jobID, func(j *MarketPublishJob) {
			j.State = "committing"
			j.Percent = 75
			j.ReleaseURL = relURL
			j.Message = "正在写入官方市场目录条目…"
		})
		commitMsg := fmt.Sprintf("feat(market): publish %s v%s", entry.ID, entry.Version)
		commitURL, err := m.putRepoFile(ctx, token, officialMarketRepo, "main", entryPath, commitMsg, entryJSON)
		if err != nil {
			fail(fmt.Errorf("提交目录条目失败：%w", err))
			return
		}

		msg := fmt.Sprintf("「%s」v%s 已发布到官方仓库，自动签发流水线将在片刻后更新目录", entry.Name, entry.Version)
		m.hub.AddLog("info", "[扩展市场] "+msg)
		m.updatePublishJob(jobID, func(j *MarketPublishJob) {
			j.State = "done"
			j.Percent = 100
			j.ReleaseURL = relURL
			j.CommitURL = commitURL
			j.Message = msg
			j.FinishedAt = m.now().UTC().Format(time.RFC3339)
		})
		return
	}

	// Community contributor flow: Fork -> Upload asset to fork Release -> Commit entry on branch -> Open PR.
	m.updatePublishJob(jobID, func(j *MarketPublishJob) {
		j.State = "preparing"
		j.Percent = 15
		j.Message = "正在准备个人投稿仓库（Fork）…"
	})
	forkRepo, err := m.ensureUserMarketFork(ctx, token, acc.Login)
	if err != nil {
		fail(fmt.Errorf("准备投稿仓库失败：%w", err))
		return
	}

	m.updatePublishJob(jobID, func(j *MarketPublishJob) {
		j.State = "uploading"
		j.Percent = 40
		j.Message = "正在上传扩展包附件…"
	})
	submitTag := "submit-" + entry.Artifact.Tag
	relTitle := fmt.Sprintf("投稿：%s v%s", entry.Name, entry.Version)
	relNotes := fmt.Sprintf("社区扩展投稿附件（由 @%s 通过星枢客户端提交）\n\n- Entry ID: `%s`\n- SHA-256: `%s`\n- Size: `%d` bytes",
		acc.Login, entry.ID, entry.Artifact.SHA256, entry.Artifact.Size)
	relURL, assetDownloadURL, err := m.ensureReleaseAndUploadAsset(ctx, token, forkRepo, submitTag, relTitle, relNotes, entry.Artifact.File, upload.DiskPath, true)
	if err != nil {
		fail(fmt.Errorf("上传投稿附件失败：%w", err))
		return
	}

	m.updatePublishJob(jobID, func(j *MarketPublishJob) {
		j.State = "committing"
		j.Percent = 70
		j.ReleaseURL = relURL
		j.Message = "正在生成条目清单并创建投稿分支…"
	})
	branchName := fmt.Sprintf("submit/%s-v%s-%s", entry.ID, entry.Version, strings.ToLower(rand.Text()[:4]))
	if err := m.createBranchFromUpstreamMain(ctx, token, forkRepo, branchName); err != nil {
		fail(fmt.Errorf("创建投稿分支失败：%w", err))
		return
	}
	commitMsg := fmt.Sprintf("feat(market): submit %s v%s by @%s", entry.ID, entry.Version, acc.Login)
	commitURL, err := m.putRepoFile(ctx, token, forkRepo, branchName, entryPath, commitMsg, entryJSON)
	if err != nil {
		fail(fmt.Errorf("写入条目文件失败：%w", err))
		return
	}

	m.updatePublishJob(jobID, func(j *MarketPublishJob) {
		j.State = "opening_pr"
		j.Percent = 88
		j.CommitURL = commitURL
		j.Message = "正在向官方市场提交审核请求（PR）…"
	})
	prTitle := fmt.Sprintf("[扩展投稿] %s (%s v%s)", entry.Name, entry.ID, entry.Version)
	prBody := fmt.Sprintf(
		"由 @%s 通过 **星枢 · AstralHub** 客户端一键提交。\n\n"+
			"| 字段 | 值 |\n| :--- | :--- |\n"+
			"| 扩展 ID | `%s` |\n"+
			"| 类型 | `%s` |\n"+
			"| 游戏 | %s (`%s`) |\n"+
			"| 版本 | `v%s` |\n"+
			"| 文件大小 | `%d` bytes |\n"+
			"| SHA-256 | `%s` |\n"+
			"| 投稿附件 | %s |\n\n"+
			"### 简介\n%s\n",
		acc.Login, entry.ID, entry.Kind, entry.GameName, entry.GameKey,
		entry.Version, entry.Artifact.Size, entry.Artifact.SHA256,
		assetDownloadURL, entry.Summary,
	)
	if entry.Changelog != "" {
		prBody += "\n### 更新说明\n" + entry.Changelog + "\n"
	}
	prURL, err := m.openMarketPR(ctx, token, acc.Login, branchName, prTitle, prBody)
	if err != nil {
		fail(fmt.Errorf("发起审核 PR 失败：%w", err))
		return
	}

	msg := fmt.Sprintf("「%s」v%s 已提交审核，审核通过后将自动上架扩展市场", entry.Name, entry.Version)
	m.hub.AddLog("info", fmt.Sprintf("[扩展市场] %s (%s)", msg, prURL))
	m.updatePublishJob(jobID, func(j *MarketPublishJob) {
		j.State = "done"
		j.Percent = 100
		j.PRURL = prURL
		j.ReleaseURL = relURL
		j.CommitURL = commitURL
		j.Message = msg
		j.FinishedAt = m.now().UTC().Format(time.RFC3339)
	})
}

// ==================== GitHub REST Helpers ====================

func (m *MarketManager) ensureUserMarketFork(ctx context.Context, token, login string) (string, error) {
	parts := strings.Split(officialMarketRepo, "/")
	repoName := parts[len(parts)-1]
	forkRepo := login + "/" + repoName

	// If user already has the fork (or is the owner), verify existence.
	status, _, err := m.ghRequestJSON(ctx, http.MethodGet, m.ghAPIBase()+"/repos/"+forkRepo, token, nil, nil)
	if err == nil && status == http.StatusOK {
		// Best-effort sync fork's main branch with upstream.
		_, _, _ = m.ghRequestJSON(ctx, http.MethodPost, m.ghAPIBase()+"/repos/"+forkRepo+"/merge-upstream", token, map[string]string{"branch": "main"}, nil)
		return forkRepo, nil
	}

	// Create fork from officialMarketRepo.
	var forkResp struct {
		FullName string `json:"full_name"`
	}
	fStatus, raw, err := m.ghRequestJSON(ctx, http.MethodPost, m.ghAPIBase()+"/repos/"+officialMarketRepo+"/forks", token, map[string]any{"default_branch_only": true}, &forkResp)
	if err != nil {
		return "", err
	}
	if fStatus != http.StatusAccepted && fStatus != http.StatusOK && fStatus != http.StatusCreated {
		return "", errors.New(extractGitHubErr(fStatus, raw))
	}
	if strings.TrimSpace(forkResp.FullName) != "" {
		forkRepo = strings.TrimSpace(forkResp.FullName)
	}
	// Poll until fork repo is ready (GitHub creates forks asynchronously).
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		st, _, err := m.ghRequestJSON(ctx, http.MethodGet, m.ghAPIBase()+"/repos/"+forkRepo+"/git/ref/heads/main", token, nil, nil)
		if err == nil && st == http.StatusOK {
			return forkRepo, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(1 * time.Second):
		}
	}
	return "", errors.New("等待个人投稿仓库（Fork）初始化超时，请稍后重试")
}

func (m *MarketManager) ensureReleaseAndUploadAsset(ctx context.Context, token, repo, tag, title, notes, assetName, diskPath string, allowClobber bool) (releaseHTMLURL, assetDownloadURL string, err error) {
	type ghAsset struct {
		ID                 int64  `json:"id"`
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	}
	type ghRelease struct {
		ID        int64     `json:"id"`
		HTMLURL   string    `json:"html_url"`
		UploadURL string    `json:"upload_url"`
		Assets    []ghAsset `json:"assets"`
	}

	var rel ghRelease
	st, raw, err := m.ghRequestJSON(ctx, http.MethodGet, m.ghAPIBase()+"/repos/"+repo+"/releases/tags/"+url.PathEscape(tag), token, nil, &rel)
	if err != nil {
		return "", "", err
	}
	if st == http.StatusNotFound {
		st, raw, err = m.ghRequestJSON(ctx, http.MethodPost, m.ghAPIBase()+"/repos/"+repo+"/releases", token, map[string]any{
			"tag_name": tag,
			"name":     title,
			"body":     notes,
			"draft":    false,
		}, &rel)
		if err != nil {
			return "", "", err
		}
		if st != http.StatusCreated && st != http.StatusOK {
			return "", "", errors.New(extractGitHubErr(st, raw))
		}
	} else if st != http.StatusOK {
		return "", "", errors.New(extractGitHubErr(st, raw))
	}

	for _, a := range rel.Assets {
		if a.Name == assetName {
			if !allowClobber {
				return "", "", fmt.Errorf("版本 %s 已存在同名发布文件 %s，请递增版本号后再发布", tag, assetName)
			}
			_, _, _ = m.ghRequestJSON(ctx, http.MethodDelete, fmt.Sprintf("%s/repos/%s/releases/assets/%d", m.ghAPIBase(), repo, a.ID), token, nil, nil)
		}
	}

	uploadBase := rel.UploadURL
	if idx := strings.Index(uploadBase, "{"); idx >= 0 {
		uploadBase = uploadBase[:idx]
	}
	if uploadBase == "" {
		return "", "", errors.New("GitHub Release 未返回上传地址")
	}
	// Validate upload URL origin strictly so bearer token & package bytes can never be sent to an untrusted host.
	parsedUpload, parseErr := url.Parse(uploadBase)
	if parseErr != nil {
		return "", "", fmt.Errorf("无效的上传地址：%w", parseErr)
	}
	if !m.allowTestHTTP {
		if !strings.EqualFold(parsedUpload.Scheme, "https") || !strings.EqualFold(parsedUpload.Hostname(), "uploads.github.com") {
			return "", "", fmt.Errorf("拒绝向非官方上传域名发送凭证：%s", parsedUpload.Host)
		}
	}
	uploadURL := uploadBase + "?name=" + url.QueryEscape(assetName)

	f, err := os.Open(diskPath)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, f)
	if err != nil {
		return "", "", err
	}
	req.ContentLength = fi.Size()
	req.Header.Set("User-Agent", "AstralHub-Market/"+m.hub.version)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := m.ghHTTPClient(8 * time.Minute).Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	respRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", "", errors.New(extractGitHubErr(resp.StatusCode, respRaw))
	}
	var uploaded ghAsset
	_ = json.Unmarshal(respRaw, &uploaded)
	return rel.HTMLURL, uploaded.BrowserDownloadURL, nil
}

func (m *MarketManager) createBranchFromUpstreamMain(ctx context.Context, token, forkRepo, branch string) error {
	// Best-effort sync fork main first.
	_, _, _ = m.ghRequestJSON(ctx, http.MethodPost, m.ghAPIBase()+"/repos/"+forkRepo+"/merge-upstream", token, map[string]string{"branch": "main"}, nil)

	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	st, raw, err := m.ghRequestJSON(ctx, http.MethodGet, m.ghAPIBase()+"/repos/"+forkRepo+"/git/ref/heads/main", token, nil, &ref)
	if err != nil {
		return err
	}
	if st != http.StatusOK || ref.Object.SHA == "" {
		return errors.New(extractGitHubErr(st, raw))
	}

	cSt, cRaw, err := m.ghRequestJSON(ctx, http.MethodPost, m.ghAPIBase()+"/repos/"+forkRepo+"/git/refs", token, map[string]string{
		"ref": "refs/heads/" + branch,
		"sha": ref.Object.SHA,
	}, nil)
	if err != nil {
		return err
	}
	if cSt != http.StatusCreated && cSt != http.StatusOK {
		return errors.New(extractGitHubErr(cSt, cRaw))
	}
	return nil
}

func (m *MarketManager) putRepoFile(ctx context.Context, token, repo, branch, filePath, message string, content []byte) (string, error) {
	contentsURL := m.ghAPIBase() + "/repos/" + repo + "/contents/" + filePath
	// Check if file already exists on branch so we pass its current blob sha on update.
	var existing struct {
		SHA string `json:"sha"`
	}
	getSt, _, _ := m.ghRequestJSON(ctx, http.MethodGet, contentsURL+"?ref="+url.QueryEscape(branch), token, nil, &existing)

	body := map[string]any{
		"message": message,
		"content": base64.StdEncoding.EncodeToString(content),
		"branch":  branch,
	}
	if getSt == http.StatusOK && existing.SHA != "" {
		body["sha"] = existing.SHA
	}
	var putResp struct {
		Commit struct {
			HTMLURL string `json:"html_url"`
		} `json:"commit"`
	}
	st, raw, err := m.ghRequestJSON(ctx, http.MethodPut, contentsURL, token, body, &putResp)
	if err != nil {
		return "", err
	}
	if st != http.StatusCreated && st != http.StatusOK {
		return "", errors.New(extractGitHubErr(st, raw))
	}
	return putResp.Commit.HTMLURL, nil
}

func (m *MarketManager) openMarketPR(ctx context.Context, token, headOwner, branch, title, body string) (string, error) {
	var pr struct {
		HTMLURL string `json:"html_url"`
	}
	st, raw, err := m.ghRequestJSON(ctx, http.MethodPost, m.ghAPIBase()+"/repos/"+officialMarketRepo+"/pulls", token, map[string]any{
		"title": title,
		"head":  headOwner + ":" + branch,
		"base":  "main",
		"body":  body,
	}, &pr)
	if err != nil {
		return "", err
	}
	if st != http.StatusCreated && st != http.StatusOK {
		return "", errors.New(extractGitHubErr(st, raw))
	}
	return pr.HTMLURL, nil
}

// ==================== Publish & Account HTTP Routes ====================

func (h *Hub) registerMarketPublishRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/console/market/account", func(w http.ResponseWriter, _ *http.Request) {
		writeConsoleJSON(w, http.StatusOK, h.market.GetAccount())
	})

	mux.HandleFunc("GET /api/console/market/account/avatar", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		data, ct, err := h.market.FetchAccountAvatar(ctx)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "private, max-age=3600")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})

	mux.HandleFunc("POST /api/console/market/account/login-token", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "登录请求无效"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		acc, err := h.market.LoginWithGitHubToken(ctx, req.Token)
		if err != nil {
			writeConsoleJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, acc)
	})

	mux.HandleFunc("POST /api/console/market/account/login-gh-cli", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		acc, err := h.market.LoginFromLocalGHCLI(ctx)
		if err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, acc)
	})

	mux.HandleFunc("POST /api/console/market/account/device/start", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		res, err := h.market.StartGitHubDeviceFlow(ctx)
		if err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/console/market/account/device/poll", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		state, acc, err := h.market.PollGitHubDeviceFlow(ctx)
		if err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]any{"state": state, "error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, map[string]any{"state": state, "account": acc})
	})

	mux.HandleFunc("POST /api/console/market/account/logout", func(w http.ResponseWriter, _ *http.Request) {
		if err := h.market.LogoutAccount(); err != nil {
			writeConsoleJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, h.market.GetAccount())
	})

	mux.HandleFunc("POST /api/console/market/publish/inspect", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, marketMaxArtifactBytes+1<<20)
		mr, err := r.MultipartReader()
		if err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "请通过表单上传 .yotta-workflow 或 .ynp 文件"})
			return
		}
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "读取上传文件失败：" + err.Error()})
				return
			}
			if part.FormName() == "file" {
				ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
				res, iErr := h.market.InspectPublishPackage(ctx, part.FileName(), part)
				cancel()
				_ = part.Close()
				if iErr != nil {
					writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": iErr.Error()})
					return
				}
				writeConsoleJSON(w, http.StatusOK, res)
				return
			}
			_ = part.Close()
		}
		writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "未收到上传文件"})
	})

	mux.HandleFunc("POST /api/console/market/publish", func(w http.ResponseWriter, r *http.Request) {
		var req MarketPublishRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&req); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "发布参数无效：" + err.Error()})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		job, status, err := h.market.StartPublish(ctx, req)
		if err != nil {
			writeConsoleJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, status, job)
	})

	mux.HandleFunc("GET /api/console/market/publish/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		job, ok := h.market.GetPublishJob(r.PathValue("id"))
		if !ok {
			writeConsoleJSON(w, http.StatusNotFound, map[string]string{"error": "未找到该发布任务"})
			return
		}
		writeConsoleJSON(w, http.StatusOK, job)
	})
}
