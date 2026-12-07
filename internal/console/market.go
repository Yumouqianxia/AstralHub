package console

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	officialMarketSourceID      = "astralhub-official"
	officialMarketSourceName    = "星枢官方市场"
	officialMarketRepo          = "Yumouqianxia/AstralHub-Market"
	officialMarketCNBBaseURL    = "https://cnb.cool/" + officialMarketRepo + "/-/releases/download"
	officialMarketGitHubBaseURL = "https://github.com/" + officialMarketRepo + "/releases/download"
	officialMarketIndexTag      = "market-index"
	officialMarketIndexFile     = "catalog.signed.json"
	marketCatalogFormat         = "astralhub.market.signed-catalog"
	marketCatalogSignPrefix     = "astralhub-market-catalog-v1\n"
	officialMarketKeyID         = "market-2026-main"
	officialMarketPubKeyB64     = "+wehqac7mARta0HtOJnK1NlCuCHkJX6oIsRn0RftnoQ="

	marketMaxCatalogBytes  = 10 << 20  // 10 MiB
	marketMaxArtifactBytes = 512 << 20 // 512 MiB
	marketCacheTTL         = 5 * time.Minute
)

var (
	reMarketEntryID   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
	reMarketSHA256Hex = regexp.MustCompile(`^[a-f0-9]{64}$`)
	reMarketASCIIFile = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	reMarketTag       = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	reVersionSuffix   = regexp.MustCompile(`\s+v\d+(?:\.\d+)*$`)
)

// ==================== Catalog & State Schema ====================

type MarketDepRef struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

type MarketArtifact struct {
	Tag    string `json:"tag,omitempty"`
	File   string `json:"file,omitempty"`
	URL    string `json:"url,omitempty"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type MarketEntry struct {
	ID                  string          `json:"id"`
	Kind                string          `json:"kind"` // plugin | workflow | bundle
	GameKey             string          `json:"gameKey"`
	GameName            string          `json:"gameName"`
	GameIconText        string          `json:"gameIconText,omitempty"`
	Name                string          `json:"name"`
	Summary             string          `json:"summary"`
	Author              string          `json:"author"`
	Version             string          `json:"version"`
	Changelog           string          `json:"changelog,omitempty"`
	SourceURL           string          `json:"sourceUrl,omitempty"`
	Tags                []string        `json:"tags,omitempty"`
	MinAstralHubVersion string          `json:"minAstralHubVersion,omitempty"`
	PackageID           string          `json:"packageId,omitempty"`
	Mode                string          `json:"mode,omitempty"` // queue | daemon
	DefaultEnabled      *bool           `json:"defaultEnabled,omitempty"`
	Requires            []MarketDepRef  `json:"requires,omitempty"`
	Includes            []MarketDepRef  `json:"includes,omitempty"`
	Artifact            *MarketArtifact `json:"artifact,omitempty"`
}

type MarketCatalogPayload struct {
	SchemaVersion int           `json:"schemaVersion"`
	SourceID      string        `json:"sourceId"`
	SourceName    string        `json:"sourceName"`
	Sequence      int64         `json:"sequence"`
	IssuedAt      string        `json:"issuedAt"`
	ExpiresAt     string        `json:"expiresAt"`
	Entries       []MarketEntry `json:"entries"`
	Revoked       []string      `json:"revoked"`
}

type SignedMarketCatalog struct {
	Format        string          `json:"format"`
	SchemaVersion int             `json:"schemaVersion"`
	KeyID         string          `json:"keyId"`
	Signature     string          `json:"signature"`
	Payload       json.RawMessage `json:"payload"`
}

type MarketCustomSource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	AddedAt string `json:"addedAt"`
	Enabled bool   `json:"enabled"`
}

type MarketInstallRecord struct {
	SourceID    string `json:"sourceId"`
	EntryID     string `json:"entryId"`
	Kind        string `json:"kind"`
	Version     string `json:"version"`
	SHA256      string `json:"sha256,omitempty"`
	PackageID   string `json:"packageId,omitempty"`
	WorkflowID  string `json:"workflowId,omitempty"`
	GameID      string `json:"gameId,omitempty"`
	TaskID      string `json:"taskId,omitempty"`
	InstalledAt string `json:"installedAt"`
}

type MarketSequenceRecord struct {
	Sequence      int64  `json:"sequence"`
	CatalogSHA256 string `json:"catalogSha256"`
	UpdatedAt     string `json:"updatedAt"`
}

type MarketState struct {
	SchemaVersion  int                             `json:"schemaVersion"`
	OfficialMirror string                          `json:"officialMirror,omitempty"` // "cnb" (default domestic) | "github" (international)
	Installed      map[string]MarketInstallRecord  `json:"installed"`
	Sequences      map[string]MarketSequenceRecord `json:"sequences"`
	CustomSources  []MarketCustomSource            `json:"customSources"`
}

// ==================== API View Models ====================

type MarketSourceStatus struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Official   bool   `json:"official"`
	Verified   bool   `json:"verified"`
	URL        string `json:"url,omitempty"`
	MirrorUsed string `json:"mirrorUsed,omitempty"`
	Sequence   int64  `json:"sequence,omitempty"`
	EntryCount int    `json:"entryCount"`
	FetchedAt  string `json:"fetchedAt,omitempty"`
	Error      string `json:"error,omitempty"`
}

type MarketEntryView struct {
	MarketEntry
	SourceID         string `json:"sourceId"`
	SourceName       string `json:"sourceName"`
	TrustedOfficial  bool   `json:"trustedOfficial"`
	Status           string `json:"status"` // available | installed | update_available | revoked
	InstalledVersion string `json:"installedVersion,omitempty"`
	Loaded           *bool  `json:"loaded,omitempty"`
}

type MarketCatalogResponse struct {
	Sources        []MarketSourceStatus `json:"sources"`
	Entries        []MarketEntryView    `json:"entries"`
	ActiveJob      *MarketJob           `json:"activeJob,omitempty"`
	AppVersion     string               `json:"appVersion"`
	EngineOnline   bool                 `json:"engineOnline"`
	OfficialMirror string               `json:"officialMirror"`
}

type MarketPlanItem struct {
	EntryID            string `json:"entryId"`
	Kind               string `json:"kind"`
	Name               string `json:"name"`
	Version            string `json:"version"`
	InstalledVersion   string `json:"installedVersion,omitempty"`
	Action             string `json:"action"` // install | update | skip
	Size               int64  `json:"size"`
	SHA256             string `json:"sha256"`
	PackageID          string `json:"packageId,omitempty"`
	ExistingGameID     string `json:"existingGameId,omitempty"`
	ExistingTaskID     string `json:"existingTaskId,omitempty"`
	ExistingWorkflowID string `json:"existingWorkflowId,omitempty"`
}

type MarketPlan struct {
	PlanID              string           `json:"planId"`
	ExpiresAt           string           `json:"expiresAt,omitempty"`
	SourceID            string           `json:"sourceId"`
	SourceName          string           `json:"sourceName"`
	TrustedOfficial     bool             `json:"trustedOfficial"`
	EntryID             string           `json:"entryId"`
	EntryName           string           `json:"entryName"`
	EntryKind           string           `json:"entryKind"`
	EntryVersion        string           `json:"entryVersion"`
	TargetGameID        string           `json:"targetGameId,omitempty"`
	Items               []MarketPlanItem `json:"items"`
	TotalDownloadBytes  int64            `json:"totalDownloadBytes"`
	NeedsRestart        bool             `json:"needsRestart"`
	HasExecutablePlugin bool             `json:"hasExecutablePlugin"`
	RequiresRiskConfirm bool             `json:"requiresRiskConfirm"`
	Warnings            []string         `json:"warnings,omitempty"`

	// Internal resolved entries used by execution (omitted from JSON)
	resolvedEntries map[string]MarketEntry
	targetEntry     MarketEntry
	expiresAtTime   time.Time
}

type MarketJob struct {
	ID                 string           `json:"id"`
	SourceID           string           `json:"sourceId"`
	EntryID            string           `json:"entryId"`
	EntryName          string           `json:"entryName"`
	State              string           `json:"state"` // queued | downloading | verifying | installing_plugins | restarting_engine | installing_workflows | done | error
	Percent            int              `json:"percent"`
	Message            string           `json:"message"`
	Error              string           `json:"error,omitempty"`
	DownloadedBytes    int64            `json:"downloadedBytes"`
	TotalDownloadBytes int64            `json:"totalDownloadBytes"`
	InstalledPlugins   []string         `json:"installedPlugins,omitempty"`
	InstalledWorkflows []string         `json:"installedWorkflows,omitempty"`
	RestartedEngine    bool             `json:"restartedEngine"`
	Warnings           []string         `json:"warnings,omitempty"`
	StartedAt          string           `json:"startedAt"`
	FinishedAt         string           `json:"finishedAt,omitempty"`
	Snapshot           *ConsoleSnapshot `json:"snapshot,omitempty"`
}

type cachedMarketSource struct {
	status    MarketSourceStatus
	payload   MarketCatalogPayload
	fetchedAt time.Time
	expiresAt time.Time
}

type yottaPluginInfo struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Version         string `json:"version"`
	Enabled         bool   `json:"enabled"`
	Loaded          bool   `json:"loaded"`
	RestartRequired bool   `json:"restartRequired"`
}

// ==================== MarketManager ====================

type MarketManager struct {
	hub       *Hub
	statePath string

	mu         sync.Mutex
	state      MarketState
	cache      map[string]cachedMarketSource
	plans      map[string]MarketPlan
	jobs       map[string]*MarketJob
	latestJob  string
	installing bool

	// Account & publish state
	authGen         uint64
	authToken       string
	account         MarketAccountInfo
	avatarCacheURL  string
	avatarCacheCT   string
	avatarCacheData []byte
	deviceSession   *marketDeviceSession
	stagedUploads   map[string]stagedPublishUpload
	publishJobs     map[string]*MarketPublishJob

	// Injectable config for tests (production uses compile-time official constants).
	officialCNBBaseURL    string
	officialGitHubBaseURL string
	officialPubKeys       map[string]string
	githubAPIBaseURL      string
	githubWebBaseURL      string
	allowTestHTTP         bool
	nowFn                 func() time.Time
}

func NewMarketManager(h *Hub, statePath string) *MarketManager {
	m := &MarketManager{
		hub:                   h,
		statePath:             statePath,
		cache:                 map[string]cachedMarketSource{},
		plans:                 map[string]MarketPlan{},
		jobs:                  map[string]*MarketJob{},
		stagedUploads:         map[string]stagedPublishUpload{},
		publishJobs:           map[string]*MarketPublishJob{},
		officialCNBBaseURL:    officialMarketCNBBaseURL,
		officialGitHubBaseURL: officialMarketGitHubBaseURL,
		officialPubKeys: map[string]string{
			officialMarketKeyID: officialMarketPubKeyB64,
		},
		nowFn: time.Now,
	}
	m.loadState()
	m.loadAuth()
	return m
}

func (m *MarketManager) now() time.Time {
	if m.nowFn != nil {
		return m.nowFn()
	}
	return time.Now()
}

func defaultMarketState() MarketState {
	return MarketState{
		SchemaVersion: 1,
		Installed:     map[string]MarketInstallRecord{},
		Sequences:     map[string]MarketSequenceRecord{},
		CustomSources: []MarketCustomSource{},
	}
}

func (m *MarketManager) loadState() {
	m.state = defaultMarketState()
	if strings.TrimSpace(m.statePath) == "" {
		return
	}
	raw, err := os.ReadFile(m.statePath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && m.hub != nil {
			m.hub.AddLog("warn", fmt.Sprintf("[扩展市场] 读取状态文件失败：%v", err))
		}
		return
	}
	var loaded MarketState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		if m.hub != nil {
			m.hub.AddLog("warn", fmt.Sprintf("[扩展市场] 解析状态文件失败，已回退默认状态：%v", err))
		}
		return
	}
	if loaded.Installed == nil {
		loaded.Installed = map[string]MarketInstallRecord{}
	}
	if loaded.Sequences == nil {
		loaded.Sequences = map[string]MarketSequenceRecord{}
	}
	if loaded.CustomSources == nil {
		loaded.CustomSources = []MarketCustomSource{}
	}
	loaded.SchemaVersion = 1
	m.state = loaded
}

func (m *MarketManager) saveStateLocked() error {
	if strings.TrimSpace(m.statePath) == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(m.statePath), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(m.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.statePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.statePath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ==================== Safe HTTP & SSRF Guards ====================

func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	if addr.Is4() {
		b := addr.As4()
		// CGNAT 100.64.0.0/10
		if b[0] == 100 && b[1] >= 64 && b[1] <= 127 {
			return false
		}
		// TEST-NET / benchmark / reserved
		if b[0] == 0 || b[0] == 127 || b[0] >= 240 {
			return false
		}
		if b[0] == 198 && (b[1] == 18 || b[1] == 19) {
			return false
		}
		return true
	}
	// Reject special-use / deprecated / transition IPv6 ranges (site-local, 6to4, Teredo, NAT64, doc, discard).
	if addr.Is6() {
		b := addr.As16()
		// Deprecated site-local fec0::/10
		if b[0] == 0xfe && (b[1]&0xc0) == 0xc0 {
			return false
		}
		// 6to4 2002::/16
		if b[0] == 0x20 && b[1] == 0x02 {
			return false
		}
		// Teredo 2001:0000::/32
		if b[0] == 0x20 && b[1] == 0x01 && b[2] == 0x00 && b[3] == 0x00 {
			return false
		}
		// Documentation 2001:db8::/32
		if b[0] == 0x20 && b[1] == 0x01 && b[2] == 0x0d && b[3] == 0xb8 {
			return false
		}
		// NAT64 well-known 64:ff9b::/96 and local-use 64:ff9b:1::/48
		if b[0] == 0x00 && b[1] == 0x64 && b[2] == 0xff && b[3] == 0x9b {
			return false
		}
		// Discard-only 100::/64
		if b[0] == 0x01 && b[1] == 0x00 && b[2] == 0x00 && b[3] == 0x00 &&
			b[4] == 0x00 && b[5] == 0x00 && b[6] == 0x00 && b[7] == 0x00 {
			return false
		}
	}
	return true
}

func validatePublicHTTPSURL(rawURL string, allowTestHTTP bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("无效 URL：%w", err)
	}
	if u.User != nil {
		return nil, errors.New("URL 不允许包含用户名或密码")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return nil, errors.New("URL 缺少主机名")
	}
	if allowTestHTTP {
		if u.Scheme != "http" && u.Scheme != "https" {
			return nil, fmt.Errorf("不支持的协议 %q", u.Scheme)
		}
		return u, nil
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, errors.New("仅允许 HTTPS 地址")
	}
	if p := u.Port(); p != "" && p != "443" {
		return nil, errors.New("仅允许标准 HTTPS 443 端口")
	}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return nil, errors.New("禁止访问本地回环地址")
	}
	if ip := net.ParseIP(host); ip != nil && !isPublicIP(ip) {
		return nil, errors.New("禁止访问内网或本地 IP 地址")
	}
	return u, nil
}

func (m *MarketManager) buildHTTPClient(timeout time.Duration, allowHTTPSRedirects bool) *http.Client {
	dialer := &net.Dialer{Timeout: 12 * time.Second, KeepAlive: 30 * time.Second}
	var proxyFn func(*http.Request) (*url.URL, error)
	if allowHTTPSRedirects {
		// Official Ed25519+SHA256 verified mirrors may use system proxy (e.g. for GitHub fallback).
		// Third-party feeds (allowHTTPSRedirects == false) strictly disable environment proxies
		// so HTTP_PROXY/HTTPS_PROXY cannot bypass the public-IP dialer SSRF guard.
		proxyFn = http.ProxyFromEnvironment
	}
	transport := &http.Transport{
		Proxy:                 proxyFn,
		TLSHandshakeTimeout:   12 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if m.allowTestHTTP {
				return dialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if port != "443" {
				return nil, fmt.Errorf("拒绝连接非 443 端口：%s", port)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("DNS 解析失败：%w", err)
			}
			var publicIPs []net.IP
			for _, ipAddr := range ips {
				if isPublicIP(ipAddr.IP) {
					publicIPs = append(publicIPs, ipAddr.IP)
				}
			}
			if len(publicIPs) == 0 {
				return nil, fmt.Errorf("目标主机 %q 解析到非公网地址，已拒绝连接", host)
			}
			var lastErr error
			for _, ip := range publicIPs {
				conn, dErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if dErr == nil {
					return conn, nil
				}
				lastErr = dErr
			}
			return nil, lastErr
		},
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if !allowHTTPSRedirects {
				return errors.New("第三方源禁止 HTTP 重定向")
			}
			if len(via) >= 6 {
				return errors.New("重定向次数过多")
			}
			if _, err := validatePublicHTTPSURL(req.URL.String(), m.allowTestHTTP); err != nil {
				return fmt.Errorf("重定向目标被安全策略拒绝：%w", err)
			}
			return nil
		},
	}
}

func (m *MarketManager) fetchBytesLimited(ctx context.Context, rawURL string, maxBytes int64, timeout time.Duration, allowRedirects bool) ([]byte, error) {
	if _, err := validatePublicHTTPSURL(rawURL, m.allowTestHTTP); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AstralHub-Market/"+m.hub.version)
	req.Header.Set("Accept", "application/json, application/octet-stream")

	resp, err := m.buildHTTPClient(timeout, allowRedirects).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return nil, fmt.Errorf("响应体超过限制 (%d > %d)", resp.ContentLength, maxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("响应体超过大小上限 (%d bytes)", maxBytes)
	}
	return data, nil
}

// ==================== Catalog Verification & Fetch ====================

func (m *MarketManager) verifyOfficialCatalogBytes(raw []byte) (MarketCatalogPayload, string, error) {
	var signed SignedMarketCatalog
	if err := json.Unmarshal(raw, &signed); err != nil {
		return MarketCatalogPayload{}, "", fmt.Errorf("解析官方签名目录失败：%w", err)
	}
	if signed.Format != marketCatalogFormat || signed.SchemaVersion != 1 {
		return MarketCatalogPayload{}, "", fmt.Errorf("官方目录格式不支持：%s (v%d)", signed.Format, signed.SchemaVersion)
	}
	pubB64, ok := m.officialPubKeys[strings.TrimSpace(signed.KeyID)]
	if !ok {
		return MarketCatalogPayload{}, "", fmt.Errorf("未知的官方签名密钥 ID：%q", signed.KeyID)
	}
	pubBytes, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return MarketCatalogPayload{}, "", errors.New("内置官方公钥无效")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signed.Signature))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return MarketCatalogPayload{}, "", errors.New("官方目录签名编码无效")
	}
	if len(signed.Payload) == 0 {
		return MarketCatalogPayload{}, "", errors.New("官方目录 payload 为空")
	}
	var compactPayload bytes.Buffer
	if err := json.Compact(&compactPayload, signed.Payload); err != nil {
		return MarketCatalogPayload{}, "", fmt.Errorf("官方目录 payload JSON 无效：%w", err)
	}
	msg := append([]byte(marketCatalogSignPrefix), compactPayload.Bytes()...)
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), msg, sigBytes) {
		return MarketCatalogPayload{}, "", errors.New("官方目录 Ed25519 签名校验失败，内容可能被篡改")
	}

	var payload MarketCatalogPayload
	if err := json.Unmarshal(compactPayload.Bytes(), &payload); err != nil {
		return MarketCatalogPayload{}, "", fmt.Errorf("解析目录内容失败：%w", err)
	}
	if payload.SchemaVersion != 1 {
		return MarketCatalogPayload{}, "", fmt.Errorf("目录 schemaVersion 不支持：%d", payload.SchemaVersion)
	}
	if payload.SourceID != officialMarketSourceID {
		return MarketCatalogPayload{}, "", fmt.Errorf("官方目录 sourceId 异常：%q", payload.SourceID)
	}
	if payload.Sequence <= 0 {
		return MarketCatalogPayload{}, "", errors.New("官方目录 sequence 必须大于 0")
	}
	exp, err := time.Parse(time.RFC3339, strings.TrimSpace(payload.ExpiresAt))
	if err != nil {
		return MarketCatalogPayload{}, "", fmt.Errorf("官方目录 expiresAt 无效：%w", err)
	}
	if m.now().After(exp) {
		return MarketCatalogPayload{}, "", fmt.Errorf("官方目录签名已于 %s 过期", payload.ExpiresAt)
	}
	if err := validateMarketEntries(payload.Entries, true, m.allowTestHTTP); err != nil {
		return MarketCatalogPayload{}, "", err
	}

	sum := sha256.Sum256(compactPayload.Bytes())
	sumHex := hex.EncodeToString(sum[:])

	// Anti-rollback monotonic sequence check & durable persistence
	m.mu.Lock()
	prev, hasPrev := m.state.Sequences[officialMarketSourceID]
	if hasPrev {
		if payload.Sequence < prev.Sequence {
			m.mu.Unlock()
			return MarketCatalogPayload{}, "", fmt.Errorf("拒绝回滚的官方市场目录（收到 seq=%d < 本地 seq=%d）", payload.Sequence, prev.Sequence)
		}
		if payload.Sequence == prev.Sequence && prev.CatalogSHA256 != "" && prev.CatalogSHA256 != sumHex {
			m.mu.Unlock()
			return MarketCatalogPayload{}, "", fmt.Errorf("检测到同序号官方目录内容不一致（seq=%d），已拒绝加载", payload.Sequence)
		}
	}
	if !hasPrev || payload.Sequence > prev.Sequence || prev.CatalogSHA256 != sumHex {
		oldSeq := m.state.Sequences[officialMarketSourceID]
		m.state.Sequences[officialMarketSourceID] = MarketSequenceRecord{
			Sequence:      payload.Sequence,
			CatalogSHA256: sumHex,
			UpdatedAt:     m.now().UTC().Format(time.RFC3339),
		}
		if saveErr := m.saveStateLocked(); saveErr != nil {
			if hasPrev {
				m.state.Sequences[officialMarketSourceID] = oldSeq
			} else {
				delete(m.state.Sequences, officialMarketSourceID)
			}
			m.mu.Unlock()
			return MarketCatalogPayload{}, "", fmt.Errorf("持久化官方市场防回滚序号失败：%w", saveErr)
		}
	}
	m.mu.Unlock()

	return payload, sumHex, nil
}

func validateMarketEntries(entries []MarketEntry, official bool, allowTestHTTP bool) error {
	byID := make(map[string]MarketEntry, len(entries))
	seenPkgID := map[string]string{}
	for _, e := range entries {
		if !reMarketEntryID.MatchString(e.ID) {
			return fmt.Errorf("非法条目 ID：%q", e.ID)
		}
		if _, dup := byID[e.ID]; dup {
			return fmt.Errorf("重复条目 ID：%q", e.ID)
		}
		if strings.TrimSpace(e.Name) == "" || strings.TrimSpace(e.Version) == "" {
			return fmt.Errorf("条目 %q 缺少名称或版本号", e.ID)
		}
		switch e.Kind {
		case "plugin":
			pkgID := strings.TrimSpace(e.PackageID)
			if pkgID == "" {
				return fmt.Errorf("插件条目 %q 缺少 packageId", e.ID)
			}
			if prevID, dup := seenPkgID[pkgID]; dup {
				return fmt.Errorf("插件 %q 与 %q 声明了重复的 packageId %q", e.ID, prevID, pkgID)
			}
			seenPkgID[pkgID] = e.ID
			if err := validateMarketArtifact(e.ID, e.Kind, e.Artifact, official, allowTestHTTP); err != nil {
				return err
			}
		case "workflow":
			if err := validateMarketArtifact(e.ID, e.Kind, e.Artifact, official, allowTestHTTP); err != nil {
				return err
			}
		case "bundle":
			if len(e.Includes) == 0 {
				return fmt.Errorf("整合包 %q 缺少 includes 列表", e.ID)
			}
		default:
			return fmt.Errorf("条目 %q 类型不受支持：%q", e.ID, e.Kind)
		}
		byID[e.ID] = e
	}

	// Validate full dependency & bundle graph (missing refs, exact version locks, no plugin->workflow deps, acyclic).
	const (
		gUnvisited = 0
		gVisiting  = 1
		gVisited   = 2
	)
	visit := make(map[string]int, len(entries))
	var checkGraph func(id string) error
	checkGraph = func(id string) error {
		switch visit[id] {
		case gVisiting:
			return fmt.Errorf("目录依赖图存在循环依赖：%q", id)
		case gVisited:
			return nil
		}
		visit[id] = gVisiting
		e := byID[id]
		checkDep := func(ref MarketDepRef, field string) error {
			if strings.TrimSpace(ref.ID) == "" || strings.TrimSpace(ref.Version) == "" {
				return fmt.Errorf("条目 %q 的 %s 必须显式指定 id 和 version", e.ID, field)
			}
			target, ok := byID[ref.ID]
			if !ok {
				return fmt.Errorf("条目 %q 的 %s 引用了不存在的条目 %q", e.ID, field, ref.ID)
			}
			if target.Version != ref.Version {
				return fmt.Errorf("条目 %q 的 %s 锁定版本不匹配：%s 需要 %s，目录中为 %s", e.ID, field, ref.ID, ref.Version, target.Version)
			}
			if e.Kind == "plugin" && target.Kind == "workflow" {
				return fmt.Errorf("插件 %q 不允许依赖工作流 %q", e.ID, target.ID)
			}
			return checkGraph(target.ID)
		}
		for _, dep := range e.Requires {
			if err := checkDep(dep, "requires"); err != nil {
				return err
			}
		}
		for _, inc := range e.Includes {
			if err := checkDep(inc, "includes"); err != nil {
				return err
			}
		}
		visit[id] = gVisited
		return nil
	}
	for _, e := range entries {
		if err := checkGraph(e.ID); err != nil {
			return err
		}
	}
	return nil
}

func validateMarketArtifact(entryID, kind string, a *MarketArtifact, official bool, allowTestHTTP bool) error {
	if a == nil {
		return fmt.Errorf("条目 %q 缺少 artifact 信息", entryID)
	}
	if a.Size <= 0 || a.Size > marketMaxArtifactBytes {
		return fmt.Errorf("条目 %q 文件大小超出合法范围：%d", entryID, a.Size)
	}
	if !reMarketSHA256Hex.MatchString(strings.ToLower(strings.TrimSpace(a.SHA256))) {
		return fmt.Errorf("条目 %q 缺少合法的 64 位 SHA-256 摘要", entryID)
	}
	if official {
		if !reMarketTag.MatchString(a.Tag) || strings.Contains(a.Tag, "..") {
			return fmt.Errorf("官方条目 %q tag 非法：%q", entryID, a.Tag)
		}
		if !reMarketASCIIFile.MatchString(a.File) || strings.Contains(a.File, "..") {
			return fmt.Errorf("官方条目 %q 文件名非法：%q", entryID, a.File)
		}
		if kind == "plugin" && !strings.HasSuffix(strings.ToLower(a.File), ".ynp") {
			return fmt.Errorf("插件 %q 文件扩展名必须为 .ynp", entryID)
		}
		if kind == "workflow" && !strings.HasSuffix(strings.ToLower(a.File), ".yotta-workflow") {
			return fmt.Errorf("工作流 %q 文件扩展名必须为 .yotta-workflow", entryID)
		}
	} else {
		if strings.TrimSpace(a.URL) == "" {
			return fmt.Errorf("第三方条目 %q 缺少 artifact.url", entryID)
		}
		if _, err := validatePublicHTTPSURL(a.URL, allowTestHTTP); err != nil {
			return fmt.Errorf("第三方条目 %q 下载地址不安全：%w", entryID, err)
		}
	}
	return nil
}

func (m *MarketManager) officialMirrorOrder() []struct {
	id   string
	name string
	base string
} {
	m.mu.Lock()
	pref := normalizeOfficialMirror(m.state.OfficialMirror)
	m.mu.Unlock()
	cnb := struct {
		id   string
		name string
		base string
	}{"cnb", "国内线路", strings.TrimRight(m.officialCNBBaseURL, "/")}
	gh := struct {
		id   string
		name string
		base string
	}{"github", "国际线路", strings.TrimRight(m.officialGitHubBaseURL, "/")}
	if pref == "github" {
		return []struct {
			id   string
			name string
			base string
		}{gh, cnb}
	}
	return []struct {
		id   string
		name string
		base string
	}{cnb, gh}
}

func normalizeOfficialMirror(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "github", "global", "intl", "international":
		return "github"
	default:
		return "cnb"
	}
}

func (m *MarketManager) OfficialMirror() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return normalizeOfficialMirror(m.state.OfficialMirror)
}

func (m *MarketManager) SetOfficialMirror(mirror string) (string, error) {
	norm := normalizeOfficialMirror(mirror)
	m.mu.Lock()
	prev := m.state.OfficialMirror
	m.state.OfficialMirror = norm
	if err := m.saveStateLocked(); err != nil {
		m.state.OfficialMirror = prev
		m.mu.Unlock()
		return "", err
	}
	delete(m.cache, officialMarketSourceID)
	m.mu.Unlock()
	return norm, nil
}

func (m *MarketManager) fetchOfficialCatalog(ctx context.Context) (cachedMarketSource, error) {
	ordered := m.officialMirrorOrder()
	var errs []string
	for _, mirror := range ordered {
		fullURL := mirror.base + "/" + officialMarketIndexTag + "/" + officialMarketIndexFile
		raw, err := m.fetchBytesLimited(ctx, fullURL, marketMaxCatalogBytes, 15*time.Second, true)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", mirror.name, err))
			continue
		}
		payload, _, err := m.verifyOfficialCatalogBytes(raw)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s 校验失败: %v", mirror.name, err))
			continue
		}
		now := m.now()
		expTime, _ := time.Parse(time.RFC3339, strings.TrimSpace(payload.ExpiresAt))
		return cachedMarketSource{
			status: MarketSourceStatus{
				ID:         officialMarketSourceID,
				Name:       officialMarketSourceName,
				Official:   true,
				Verified:   true,
				URL:        fullURL,
				MirrorUsed: mirror.name,
				Sequence:   payload.Sequence,
				EntryCount: len(payload.Entries),
				FetchedAt:  now.UTC().Format(time.RFC3339),
			},
			payload:   payload,
			fetchedAt: now,
			expiresAt: expTime,
		}, nil
	}
	return cachedMarketSource{
		status: MarketSourceStatus{
			ID:       officialMarketSourceID,
			Name:     officialMarketSourceName,
			Official: true,
			Verified: false,
			Error:    strings.Join(errs, "；"),
		},
	}, fmt.Errorf("拉取官方市场目录失败：%s", strings.Join(errs, "；"))
}

func (m *MarketManager) fetchCustomSourceCatalog(ctx context.Context, src MarketCustomSource) (cachedMarketSource, error) {
	raw, err := m.fetchBytesLimited(ctx, src.URL, marketMaxCatalogBytes, 15*time.Second, false)
	if err != nil {
		return cachedMarketSource{
			status: MarketSourceStatus{
				ID:       src.ID,
				Name:     src.Name,
				Official: false,
				Verified: false,
				URL:      src.URL,
				Error:    err.Error(),
			},
		}, err
	}

	var payload MarketCatalogPayload
	// Accept either SignedMarketCatalog envelope or plain MarketCatalogPayload JSON.
	var maybeSigned SignedMarketCatalog
	if json.Unmarshal(raw, &maybeSigned) == nil && maybeSigned.Format == marketCatalogFormat && len(maybeSigned.Payload) > 0 {
		if err := json.Unmarshal(maybeSigned.Payload, &payload); err != nil {
			return cachedMarketSource{}, fmt.Errorf("解析第三方源目录失败：%w", err)
		}
	} else {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return cachedMarketSource{}, fmt.Errorf("解析第三方源 JSON 失败：%w", err)
		}
	}
	if err := validateMarketEntries(payload.Entries, false, m.allowTestHTTP); err != nil {
		return cachedMarketSource{
			status: MarketSourceStatus{
				ID:       src.ID,
				Name:     src.Name,
				Official: false,
				Verified: false,
				URL:      src.URL,
				Error:    err.Error(),
			},
		}, err
	}
	now := m.now()
	name := strings.TrimSpace(src.Name)
	if name == "" {
		name = strings.TrimSpace(payload.SourceName)
	}
	if name == "" {
		name = src.ID
	}
	payload.SourceID = src.ID
	payload.SourceName = name
	return cachedMarketSource{
		status: MarketSourceStatus{
			ID:         src.ID,
			Name:       name,
			Official:   false,
			Verified:   false,
			URL:        src.URL,
			Sequence:   payload.Sequence,
			EntryCount: len(payload.Entries),
			FetchedAt:  now.UTC().Format(time.RFC3339),
		},
		payload:   payload,
		fetchedAt: now,
	}, nil
}

func (m *MarketManager) hasCustomSourceLocked(sourceID string) bool {
	for _, s := range m.state.CustomSources {
		if s.ID == sourceID {
			return true
		}
	}
	return false
}

func (m *MarketManager) getSourceCatalog(ctx context.Context, sourceID string, forceRefresh bool) (cachedMarketSource, error) {
	if !forceRefresh {
		m.mu.Lock()
		exists := sourceID == officialMarketSourceID || m.hasCustomSourceLocked(sourceID)
		cached, ok := m.cache[sourceID]
		seqFloor := m.state.Sequences[officialMarketSourceID].Sequence
		m.mu.Unlock()
		if !exists {
			return cachedMarketSource{}, fmt.Errorf("未找到市场源 %q", sourceID)
		}
		now := m.now()
		notExpired := cached.expiresAt.IsZero() || !now.After(cached.expiresAt)
		seqOK := sourceID != officialMarketSourceID || cached.payload.Sequence >= seqFloor
		if ok && cached.status.Error == "" && now.Sub(cached.fetchedAt) < marketCacheTTL && notExpired && seqOK {
			return cached, nil
		}
	}

	var res cachedMarketSource
	var err error
	if sourceID == officialMarketSourceID {
		res, err = m.fetchOfficialCatalog(ctx)
	} else {
		m.mu.Lock()
		var custom *MarketCustomSource
		for i := range m.state.CustomSources {
			if m.state.CustomSources[i].ID == sourceID {
				cp := m.state.CustomSources[i]
				custom = &cp
				break
			}
		}
		m.mu.Unlock()
		if custom == nil {
			return cachedMarketSource{}, fmt.Errorf("未找到市场源 %q", sourceID)
		}
		res, err = m.fetchCustomSourceCatalog(ctx, *custom)
	}
	if err == nil {
		m.mu.Lock()
		if sourceID == officialMarketSourceID {
			// Never overwrite a newer verified sequence with a slower older fetch.
			if prev, ok := m.cache[sourceID]; !ok || res.payload.Sequence >= prev.payload.Sequence {
				m.cache[sourceID] = res
			} else {
				res = prev
			}
		} else if m.hasCustomSourceLocked(sourceID) {
			m.cache[sourceID] = res
		}
		m.mu.Unlock()
	}
	return res, err
}

// ==================== Live Local Inspection ====================

func (m *MarketManager) fetchLocalYottaPlugins(ctx context.Context) (map[string]yottaPluginInfo, bool) {
	out := map[string]yottaPluginInfo{}
	base := m.hub.getEngineURL()
	if base == "" {
		return out, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/plugins", nil)
	if err != nil {
		return out, false
	}
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return out, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, false
	}
	var body struct {
		Plugins []yottaPluginInfo `json:"plugins"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return out, false
	}
	for _, p := range body.Plugins {
		if strings.TrimSpace(p.ID) != "" {
			out[strings.TrimSpace(p.ID)] = p
		}
	}
	return out, true
}

func normalizeWorkflowTitle(s string) string {
	s = strings.TrimSpace(s)
	s = reVersionSuffix.ReplaceAllString(s, "")
	s = strings.TrimPrefix(s, "鸣潮 · ")
	s = strings.TrimPrefix(s, "鸣潮·")
	s = strings.ReplaceAll(s, "（纯后台不抢鼠标）", "")
	s = strings.ReplaceAll(s, "(纯后台不抢鼠标)", "")
	return strings.ToLower(strings.TrimSpace(s))
}

func (m *MarketManager) ownedWorkflowRefsOtherSource(sourceID string) (ownedTasks map[string]bool, ownedWfs map[string]bool) {
	ownedTasks = map[string]bool{}
	ownedWfs = map[string]bool{}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.state.Installed {
		if r.SourceID != "" && r.SourceID != sourceID {
			if r.TaskID != "" {
				ownedTasks[r.TaskID] = true
			}
			if r.WorkflowID != "" {
				ownedWfs[r.WorkflowID] = true
			}
		}
	}
	return ownedTasks, ownedWfs
}

func (m *MarketManager) findExistingWorkflowTask(sourceID string, entry MarketEntry, targetGameID string, rec *MarketInstallRecord) (gameID, taskID, workflowID string) {
	ownedOtherTasks, ownedOtherWfs := m.ownedWorkflowRefsOtherSource(sourceID)

	m.hub.mu.Lock()
	defer m.hub.mu.Unlock()

	// 1. Check persisted market install record first (exact match scoped to this source+entry).
	if rec != nil && (rec.TaskID != "" || rec.WorkflowID != "") {
		for _, g := range m.hub.state.Games {
			if targetGameID != "" && g.ID != targetGameID {
				continue
			}
			for _, t := range g.Tasks {
				if t.Source != "workflow" {
					continue
				}
				if (rec.TaskID != "" && t.ID == rec.TaskID) || (rec.WorkflowID != "" && t.WorkflowID == rec.WorkflowID) {
					return g.ID, t.ID, t.WorkflowID
				}
			}
		}
	}

	// 2. Fallback adoption: ONLY for official source adopting a uniquely matched manually-imported workflow
	// that is NOT owned by any other marketplace source (prevents cross-source hijacking & ambiguity).
	if sourceID != officialMarketSourceID {
		return "", "", ""
	}
	wantNorm := normalizeWorkflowTitle(entry.Name)
	if wantNorm == "" {
		return "", "", ""
	}
	type matchHit struct{ gID, tID, wfID string }
	var hits []matchHit
	for _, g := range m.hub.state.Games {
		if targetGameID != "" && g.ID != targetGameID {
			continue
		}
		if targetGameID == "" && entry.GameKey != "" && entry.GameKey != "common" {
			if !strings.EqualFold(g.ID, entry.GameKey) && strings.TrimSpace(g.Name) != strings.TrimSpace(entry.GameName) {
				continue
			}
		}
		for _, t := range g.Tasks {
			if t.Source != "workflow" {
				continue
			}
			if ownedOtherTasks[t.ID] || ownedOtherWfs[t.WorkflowID] {
				continue
			}
			if normalizeWorkflowTitle(t.Title) == wantNorm {
				hits = append(hits, matchHit{g.ID, t.ID, t.WorkflowID})
			}
		}
	}
	if len(hits) == 1 {
		return hits[0].gID, hits[0].tID, hits[0].wfID
	}
	return "", "", ""
}

func (m *MarketManager) getInstallRecord(sourceID, entryID string) (MarketInstallRecord, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.state.Installed[sourceID+":"+entryID]; ok {
		return r, true
	}
	if sourceID == officialMarketSourceID {
		if r, ok := m.state.Installed[entryID]; ok {
			return r, true
		}
	}
	return MarketInstallRecord{}, false
}

type entryStatusResult struct {
	status       string
	installedVer string
	loaded       *bool
}

func (m *MarketManager) computeEntryStatus(sourceID string, entry MarketEntry, revoked map[string]bool, localPlugins map[string]yottaPluginInfo, byID map[string]MarketEntry) (status, installedVer string, loaded *bool) {
	res := m.computeEntryStatusMemo(sourceID, entry, revoked, localPlugins, byID, map[string]bool{}, map[string]entryStatusResult{})
	return res.status, res.installedVer, res.loaded
}

func (m *MarketManager) computeEntryStatusMemo(sourceID string, entry MarketEntry, revoked map[string]bool, localPlugins map[string]yottaPluginInfo, byID map[string]MarketEntry, visiting map[string]bool, memo map[string]entryStatusResult) entryStatusResult {
	if cached, ok := memo[entry.ID]; ok {
		return cached
	}
	if visiting[entry.ID] {
		return entryStatusResult{status: "available"}
	}
	visiting[entry.ID] = true
	defer delete(visiting, entry.ID)

	var out entryStatusResult
	if revoked[entry.ID] {
		out = entryStatusResult{status: "revoked"}
		memo[entry.ID] = out
		return out
	}
	rec, hasRec := m.getInstallRecord(sourceID, entry.ID)

	switch entry.Kind {
	case "plugin":
		if p, ok := localPlugins[strings.TrimSpace(entry.PackageID)]; ok {
			l := p.Loaded
			installedVer := strings.TrimSpace(p.Version)
			if installedVer == strings.TrimSpace(entry.Version) && p.Loaded {
				out = entryStatusResult{status: "installed", installedVer: installedVer, loaded: &l}
			} else {
				out = entryStatusResult{status: "update_available", installedVer: installedVer, loaded: &l}
			}
		} else {
			out = entryStatusResult{status: "available"}
		}

	case "workflow":
		var recPtr *MarketInstallRecord
		if hasRec {
			recPtr = &rec
		}
		_, taskID, wfID := m.findExistingWorkflowTask(sourceID, entry, "", recPtr)
		if hasRec && taskID != "" && wfID != "" {
			if rec.Version == entry.Version && (entry.Artifact == nil || strings.EqualFold(rec.SHA256, entry.Artifact.SHA256)) {
				out = entryStatusResult{status: "installed", installedVer: rec.Version}
			} else {
				out = entryStatusResult{status: "update_available", installedVer: rec.Version}
			}
		} else if taskID != "" && wfID != "" {
			out = entryStatusResult{status: "update_available", installedVer: "本地已导入"}
		} else {
			out = entryStatusResult{status: "available"}
		}

	case "bundle":
		refs := make([]MarketDepRef, 0, len(entry.Requires)+len(entry.Includes))
		refs = append(refs, entry.Requires...)
		refs = append(refs, entry.Includes...)
		allInstalled := len(refs) > 0
		anyInstalled := false
		for _, inc := range refs {
			sub, ok := byID[inc.ID]
			if !ok {
				allInstalled = false
				continue
			}
			subRes := m.computeEntryStatusMemo(sourceID, sub, revoked, localPlugins, byID, visiting, memo)
			if subRes.status == "installed" {
				anyInstalled = true
			} else {
				allInstalled = false
				if subRes.status == "update_available" {
					anyInstalled = true
				}
			}
		}
		if allInstalled {
			out = entryStatusResult{status: "installed", installedVer: entry.Version}
		} else if anyInstalled {
			if hasRec {
				out = entryStatusResult{status: "update_available", installedVer: rec.Version}
			} else {
				out = entryStatusResult{status: "update_available", installedVer: "部分已装"}
			}
		} else {
			out = entryStatusResult{status: "available"}
		}
	default:
		out = entryStatusResult{status: "available"}
	}

	memo[entry.ID] = out
	return out
}

// ==================== Catalog Aggregation ====================

func (m *MarketManager) GetCatalog(ctx context.Context, forceRefresh bool) MarketCatalogResponse {
	m.mu.Lock()
	customs := append([]MarketCustomSource(nil), m.state.CustomSources...)
	var activeJob *MarketJob
	if m.latestJob != "" {
		if j, ok := m.jobs[m.latestJob]; ok {
			cp := *j
			activeJob = &cp
		}
	}
	m.mu.Unlock()

	localPlugins, engineOnline := m.fetchLocalYottaPlugins(ctx)

	var sources []MarketSourceStatus
	var entries []MarketEntryView

	appendSource := func(srcID string, force bool) {
		cached, err := m.getSourceCatalog(ctx, srcID, force)
		if err != nil {
			if cached.status.ID == "" {
				cached.status = MarketSourceStatus{ID: srcID, Name: srcID, Error: err.Error()}
			}
			sources = append(sources, cached.status)
			return
		}
		sources = append(sources, cached.status)
		revoked := map[string]bool{}
		for _, rid := range cached.payload.Revoked {
			revoked[rid] = true
		}
		byID := map[string]MarketEntry{}
		for _, e := range cached.payload.Entries {
			byID[e.ID] = e
		}
		for _, e := range cached.payload.Entries {
			st, instVer, loaded := m.computeEntryStatus(cached.status.ID, e, revoked, localPlugins, byID)
			entries = append(entries, MarketEntryView{
				MarketEntry:      e,
				SourceID:         cached.status.ID,
				SourceName:       cached.status.Name,
				TrustedOfficial:  cached.status.Official,
				Status:           st,
				InstalledVersion: instVer,
				Loaded:           loaded,
			})
		}
	}

	appendSource(officialMarketSourceID, forceRefresh)
	for _, cs := range customs {
		if !cs.Enabled {
			continue
		}
		appendSource(cs.ID, forceRefresh)
	}

	return MarketCatalogResponse{
		Sources:        sources,
		Entries:        entries,
		ActiveJob:      activeJob,
		AppVersion:     m.hub.version,
		EngineOnline:   engineOnline,
		OfficialMirror: m.OfficialMirror(),
	}
}

// ==================== Dependency Resolver & Planner ====================

func compareSemver(a, b string) int {
	parse := func(s string) [3]int {
		s = strings.TrimPrefix(strings.TrimSpace(s), "v")
		if idx := strings.IndexAny(s, "-+"); idx >= 0 {
			s = s[:idx]
		}
		parts := strings.Split(s, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			v, _ := strconv.Atoi(parts[i])
			out[i] = v
		}
		return out
	}
	pa, pb := parse(a), parse(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func (m *MarketManager) ResolvePlan(ctx context.Context, sourceID, entryID, targetGameID string) (MarketPlan, error) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		sourceID = officialMarketSourceID
	}
	entryID = strings.TrimSpace(entryID)
	if entryID == "" {
		return MarketPlan{}, errors.New("缺少 entryId")
	}

	cached, err := m.getSourceCatalog(ctx, sourceID, false)
	if err != nil {
		return MarketPlan{}, err
	}
	revoked := map[string]bool{}
	for _, rid := range cached.payload.Revoked {
		revoked[rid] = true
	}
	byID := map[string]MarketEntry{}
	for _, e := range cached.payload.Entries {
		byID[e.ID] = e
	}
	root, ok := byID[entryID]
	if !ok {
		return MarketPlan{}, fmt.Errorf("未在源 %q 中找到条目 %q", cached.status.Name, entryID)
	}
	if revoked[root.ID] {
		return MarketPlan{}, fmt.Errorf("条目 %q 已被下架/撤销，禁止安装", root.Name)
	}

	// DFS topological sort with cycle & version-conflict detection.
	const (
		stateUnvisited = 0
		stateVisiting  = 1
		stateVisited   = 2
	)
	visitState := map[string]int{}
	pinnedVer := map[string]string{}
	var ordered []MarketEntry

	var dfs func(id string, requiredVer string) error
	dfs = func(id string, requiredVer string) error {
		if revoked[id] {
			return fmt.Errorf("依赖条目 %q 已被撤销，无法继续安装", id)
		}
		e, exists := byID[id]
		if !exists {
			return fmt.Errorf("缺失依赖条目：%q", id)
		}
		if requiredVer != "" && e.Version != requiredVer {
			return fmt.Errorf("依赖 %q 版本锁定不匹配：需要 %s，目录中为 %s", id, requiredVer, e.Version)
		}
		if prev, ok := pinnedVer[id]; ok && prev != e.Version {
			return fmt.Errorf("依赖 %q 存在版本冲突：%s vs %s", id, prev, e.Version)
		}
		pinnedVer[id] = e.Version

		if m.hub.version != "" && m.hub.version != "dev" && strings.TrimSpace(e.MinAstralHubVersion) != "" {
			if compareSemver(m.hub.version, e.MinAstralHubVersion) < 0 {
				return fmt.Errorf("条目「%s」需要星枢 v%s 及以上版本（当前 v%s）", e.Name, e.MinAstralHubVersion, m.hub.version)
			}
		}

		switch visitState[id] {
		case stateVisiting:
			return fmt.Errorf("检测到循环依赖：%q", id)
		case stateVisited:
			return nil
		}
		visitState[id] = stateVisiting
		for _, dep := range e.Requires {
			if err := dfs(dep.ID, dep.Version); err != nil {
				return err
			}
		}
		for _, inc := range e.Includes {
			if err := dfs(inc.ID, inc.Version); err != nil {
				return err
			}
		}
		visitState[id] = stateVisited
		if e.Kind == "plugin" || e.Kind == "workflow" {
			ordered = append(ordered, e)
		}
		return nil
	}

	if err := dfs(root.ID, root.Version); err != nil {
		return MarketPlan{}, err
	}

	// Ensure all plugins come before all workflows (preserving relative topological order).
	var plugins, workflows []MarketEntry
	for _, e := range ordered {
		if e.Kind == "plugin" {
			plugins = append(plugins, e)
		} else if e.Kind == "workflow" {
			workflows = append(workflows, e)
		}
	}
	finalOrder := append(plugins, workflows...)

	localPlugins, _ := m.fetchLocalYottaPlugins(ctx)
	plan := MarketPlan{
		SourceID:        cached.status.ID,
		SourceName:      cached.status.Name,
		TrustedOfficial: cached.status.Official,
		EntryID:         root.ID,
		EntryName:       root.Name,
		EntryKind:       root.Kind,
		EntryVersion:    root.Version,
		TargetGameID:    strings.TrimSpace(targetGameID),
		resolvedEntries: map[string]MarketEntry{},
		targetEntry:     root,
	}

	for _, e := range finalOrder {
		plan.resolvedEntries[e.ID] = e
		item := MarketPlanItem{
			EntryID:   e.ID,
			Kind:      e.Kind,
			Name:      e.Name,
			Version:   e.Version,
			PackageID: e.PackageID,
		}
		if e.Artifact != nil {
			item.Size = e.Artifact.Size
			item.SHA256 = strings.ToLower(strings.TrimSpace(e.Artifact.SHA256))
		}

		switch e.Kind {
		case "plugin":
			if p, ok := localPlugins[strings.TrimSpace(e.PackageID)]; ok {
				item.InstalledVersion = strings.TrimSpace(p.Version)
				if item.InstalledVersion == strings.TrimSpace(e.Version) && p.Loaded {
					item.Action = "skip"
				} else {
					item.Action = "update"
				}
			} else {
				item.Action = "install"
			}
		case "workflow":
			rec, hasRec := m.getInstallRecord(cached.status.ID, e.ID)
			var recPtr *MarketInstallRecord
			if hasRec {
				recPtr = &rec
			}
			gID, tID, wfID := m.findExistingWorkflowTask(cached.status.ID, e, plan.TargetGameID, recPtr)
			item.ExistingGameID = gID
			item.ExistingTaskID = tID
			item.ExistingWorkflowID = wfID
			if hasRec && tID != "" && wfID != "" {
				item.InstalledVersion = rec.Version
				if rec.Version == e.Version && e.Artifact != nil && strings.EqualFold(rec.SHA256, e.Artifact.SHA256) {
					item.Action = "skip"
				} else {
					item.Action = "update"
				}
			} else if tID != "" && wfID != "" {
				item.InstalledVersion = "本地已导入"
				item.Action = "update"
			} else {
				item.Action = "install"
			}
		}

		if item.Action != "skip" {
			plan.TotalDownloadBytes += item.Size
			if item.Kind == "plugin" {
				plan.NeedsRestart = true
				plan.HasExecutablePlugin = true
			}
		}
		plan.Items = append(plan.Items, item)
	}

	plan.RequiresRiskConfirm = !plan.TrustedOfficial && plan.HasExecutablePlugin
	if plan.RequiresRiskConfirm {
		plan.Warnings = append(plan.Warnings, "该第三方源包含可执行 .ynp 插件，插件将以本机用户权限运行。请务必核对来源可信度与 SHA-256 摘要后再确认安装。")
	}

	// Issue server-pinned PlanID (10 min TTL) so third-party consent is cryptographically bound to these exact digests.
	now := m.now()
	plan.PlanID = "plan-" + rand.Text()[:12]
	plan.expiresAtTime = now.Add(10 * time.Minute)
	plan.ExpiresAt = plan.expiresAtTime.UTC().Format(time.RFC3339)

	m.mu.Lock()
	for pid, p := range m.plans {
		if now.After(p.expiresAtTime) {
			delete(m.plans, pid)
		}
	}
	m.plans[plan.PlanID] = plan
	m.mu.Unlock()

	return plan, nil
}

// ==================== Async Atomic-Staged Installer ====================

func (m *MarketManager) StartInstall(ctx context.Context, sourceID, entryID, targetGameID, planID string, confirmThirdPartyExec bool) (*MarketJob, int, error) {
	if m.hub.getEngineURL() == "" {
		return nil, http.StatusServiceUnavailable, errors.New("本地 Yotta 引擎未在线，请先等待引擎连接就绪")
	}

	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		sourceID = officialMarketSourceID
	}
	entryID = strings.TrimSpace(entryID)
	planID = strings.TrimSpace(planID)

	var plan MarketPlan
	var havePinnedPlan bool
	if planID != "" {
		m.mu.Lock()
		p, ok := m.plans[planID]
		if ok && !m.now().After(p.expiresAtTime) && p.SourceID == sourceID && p.EntryID == entryID {
			plan = p
			havePinnedPlan = true
			delete(m.plans, planID)
		}
		m.mu.Unlock()
		if !havePinnedPlan {
			return nil, http.StatusPreconditionRequired, errors.New("安装计划已过期或与当前条目不匹配，请重新点击安装确认")
		}
	} else {
		var err error
		plan, err = m.ResolvePlan(ctx, sourceID, entryID, targetGameID)
		if err != nil {
			return nil, http.StatusBadRequest, err
		}
	}

	if plan.RequiresRiskConfirm && (!confirmThirdPartyExec || !havePinnedPlan) {
		return nil, http.StatusPreconditionRequired, errors.New("安装第三方可执行插件需要先获取安装计划并明确风险确认（planId + confirmThirdPartyExec=true）")
	}

	if err := m.hub.TryBeginMaintenance(); err != nil {
		return nil, http.StatusConflict, err
	}

	m.mu.Lock()
	if m.installing {
		m.mu.Unlock()
		m.hub.EndMaintenance()
		return nil, http.StatusConflict, errors.New("已有扩展安装任务正在进行中，请等待完成")
	}
	m.installing = true
	jobID := "mkt-" + rand.Text()[:10]
	job := &MarketJob{
		ID:                 jobID,
		SourceID:           plan.SourceID,
		EntryID:            plan.EntryID,
		EntryName:          plan.EntryName,
		State:              "queued",
		Percent:            2,
		Message:            fmt.Sprintf("已准备安装「%s」…", plan.EntryName),
		TotalDownloadBytes: plan.TotalDownloadBytes,
		StartedAt:          m.now().UTC().Format(time.RFC3339),
	}
	m.jobs[jobID] = job
	m.latestJob = jobID
	cp := *job
	m.mu.Unlock()

	go m.executeInstallJob(jobID, plan)
	return &cp, http.StatusAccepted, nil
}

func (m *MarketManager) updateJob(jobID string, fn func(j *MarketJob)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[jobID]; ok {
		fn(j)
	}
}

func (m *MarketManager) GetJob(jobID string) (*MarketJob, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if jobID == "" {
		jobID = m.latestJob
	}
	j, ok := m.jobs[jobID]
	if !ok {
		return nil, false
	}
	cp := *j
	return &cp, true
}

func (m *MarketManager) downloadAndVerifyArtifact(ctx context.Context, jobID string, official bool, entry MarketEntry, dstPath string, baseDownloaded int64, totalBytes int64) error {
	art := entry.Artifact
	if art == nil {
		return fmt.Errorf("条目 %q 缺少下载信息", entry.ID)
	}
	var urls []string
	allowRedirects := false
	if official {
		allowRedirects = true
		for _, mirror := range m.officialMirrorOrder() {
			urls = append(urls, mirror.base+"/"+url.PathEscape(art.Tag)+"/"+url.PathEscape(art.File))
		}
	} else {
		urls = []string{art.URL}
	}

	var errs []string
	for _, u := range urls {
		err := m.streamDownloadVerify(ctx, u, dstPath, art.Size, strings.ToLower(strings.TrimSpace(art.SHA256)), allowRedirects, func(written int64) {
			cur := baseDownloaded + written
			pct := 5
			if totalBytes > 0 {
				pct = 5 + int((cur*50)/totalBytes)
				if pct > 55 {
					pct = 55
				}
			}
			m.updateJob(jobID, func(j *MarketJob) {
				j.State = "downloading"
				j.DownloadedBytes = cur
				j.Percent = pct
				j.Message = fmt.Sprintf("正在下载 %s v%s…", entry.Name, entry.Version)
			})
		})
		if err == nil {
			return nil
		}
		_ = os.Remove(dstPath)
		errs = append(errs, err.Error())
	}
	return fmt.Errorf("下载并校验 %s 失败：%s", entry.Name, strings.Join(errs, "；"))
}

func (m *MarketManager) streamDownloadVerify(ctx context.Context, rawURL, dstPath string, expectedSize int64, expectedSHA256 string, allowRedirects bool, onProgress func(int64)) error {
	if _, err := validatePublicHTTPSURL(rawURL, m.allowTestHTTP); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "AstralHub-Market/"+m.hub.version)

	resp, err := m.buildHTTPClient(5*time.Minute, allowRedirects).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > 0 && resp.ContentLength > marketMaxArtifactBytes {
		return fmt.Errorf("文件过大 (%d bytes)", resp.ContentLength)
	}

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, marketMaxArtifactBytes+1)
	buf := make([]byte, 64*1024)
	var written int64
	lastReport := time.Time{}

	for {
		n, rErr := limited.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > marketMaxArtifactBytes {
				return errors.New("文件超过大小安全上限")
			}
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				return wErr
			}
			_, _ = hasher.Write(buf[:n])
			if onProgress != nil && (time.Since(lastReport) > 120*time.Millisecond || rErr == io.EOF) {
				onProgress(written)
				lastReport = time.Now()
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return rErr
		}
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if expectedSize > 0 && written != expectedSize {
		return fmt.Errorf("文件大小不匹配：期望 %d，实际 %d", expectedSize, written)
	}
	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actualSHA, expectedSHA256) {
		return fmt.Errorf("SHA-256 校验失败：期望 %s，实际 %s", expectedSHA256[:12], actualSHA[:12])
	}
	return nil
}

func (m *MarketManager) executeInstallJob(jobID string, plan MarketPlan) {
	defer func() {
		m.mu.Lock()
		m.installing = false
		m.mu.Unlock()
		m.hub.EndMaintenance()
	}()

	fail := func(err error) {
		m.hub.AddLog("error", fmt.Sprintf("[扩展市场] 安装「%s」失败：%v", plan.EntryName, err))
		m.updateJob(jobID, func(j *MarketJob) {
			j.State = "error"
			j.Error = err.Error()
			j.Message = "安装失败：" + err.Error()
			j.FinishedAt = m.now().UTC().Format(time.RFC3339)
		})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	tmpDir, err := os.MkdirTemp("", "astralhub-market-*")
	if err != nil {
		fail(err)
		return
	}
	defer os.RemoveAll(tmpDir)

	// Phase 1: Download & SHA-256 verify ALL required artifacts BEFORE touching Yotta or state.json!
	type stagedFile = marketStagedFile
	var stagedPlugins []marketStagedFile
	var stagedWorkflows []marketStagedFile

	var downloadedSoFar int64
	for idx, item := range plan.Items {
		if item.Action == "skip" {
			continue
		}
		entry := plan.resolvedEntries[item.EntryID]
		fileName := entry.ID
		if entry.Artifact != nil && strings.TrimSpace(entry.Artifact.File) != "" {
			fileName = filepath.Base(entry.Artifact.File)
		} else if entry.Kind == "plugin" {
			fileName += ".ynp"
		} else if entry.Kind == "workflow" {
			fileName += ".yotta-workflow"
		}
		localPath := filepath.Join(tmpDir, fmt.Sprintf("%02d_%s", idx, sanitizeTempFilename(fileName)))
		if err := m.downloadAndVerifyArtifact(ctx, jobID, plan.TrustedOfficial, entry, localPath, downloadedSoFar, plan.TotalDownloadBytes); err != nil {
			fail(err)
			return
		}
		downloadedSoFar += item.Size
		sf := stagedFile{item: item, entry: entry, diskPath: localPath, fileName: fileName}
		if entry.Kind == "plugin" {
			stagedPlugins = append(stagedPlugins, sf)
		} else if entry.Kind == "workflow" {
			stagedWorkflows = append(stagedWorkflows, sf)
		}
	}

	m.updateJob(jobID, func(j *MarketJob) {
		j.State = "verifying"
		j.DownloadedBytes = downloadedSoFar
		j.Percent = 58
		j.Message = "所有安装包 SHA-256 校验通过，开始部署…"
	})

	var warnings []string

	// Phase 2: Batch-import all plugins first, then restart Yotta engine AT MOST ONCE.
	var importedPlugins []string
	if len(stagedPlugins) > 0 {
		for i, sp := range stagedPlugins {
			m.updateJob(jobID, func(j *MarketJob) {
				j.State = "installing_plugins"
				j.Percent = 60 + ((i * 14) / len(stagedPlugins))
				j.Message = fmt.Sprintf("正在导入插件 %s v%s…", sp.entry.Name, sp.entry.Version)
			})
			if err := m.hub.importSinglePluginPath(ctx, sp.diskPath); err != nil {
				fail(fmt.Errorf("导入插件 %s 失败：%w", sp.entry.Name, err))
				return
			}
			importedPlugins = append(importedPlugins, fmt.Sprintf("%s v%s", sp.entry.Name, sp.entry.Version))
		}

		m.updateJob(jobID, func(j *MarketJob) {
			j.State = "restarting_engine"
			j.Percent = 76
			j.Message = "正在重载本地 Yotta 引擎使插件生效…"
		})
		restarted, warn := m.hub.maybeRestartEngine(ctx)
		if warn != "" {
			warnings = append(warnings, warn)
		}
		m.updateJob(jobID, func(j *MarketJob) {
			j.RestartedEngine = restarted
		})

		// Verify engine online and every imported plugin is loaded==true BEFORE mounting dependent workflows.
		verifyErr := m.waitAndVerifyPluginsLoaded(ctx, stagedPlugins)
		if verifyErr != nil {
			detail := verifyErr.Error()
			if warn != "" {
				detail = warn + "；" + detail
			}
			fail(fmt.Errorf("插件已导入但未通过引擎激活校验，已中止后续工作流部署：%s", detail))
			return
		}

		// Record installed plugins in market-state.json.
		nowStr := m.now().UTC().Format(time.RFC3339)
		m.mu.Lock()
		for _, sp := range stagedPlugins {
			m.state.Installed[plan.SourceID+":"+sp.entry.ID] = MarketInstallRecord{
				SourceID:    plan.SourceID,
				EntryID:     sp.entry.ID,
				Kind:        sp.entry.Kind,
				Version:     sp.entry.Version,
				SHA256:      sp.item.SHA256,
				PackageID:   sp.entry.PackageID,
				InstalledAt: nowStr,
			}
		}
		if err := m.saveStateLocked(); err != nil {
			m.mu.Unlock()
			fail(fmt.Errorf("保存插件安装记录失败：%w", err))
			return
		}
		m.mu.Unlock()
	}

	// Phase 3: Import / upgrade workflows IN PLACE with parameter migration.
	var importedWorkflows []string
	if len(stagedWorkflows) > 0 {
		for i, sw := range stagedWorkflows {
			m.updateJob(jobID, func(j *MarketJob) {
				j.State = "installing_workflows"
				j.Percent = 84 + ((i * 12) / len(stagedWorkflows))
				j.Message = fmt.Sprintf("正在部署工作流 %s v%s…", sw.entry.Name, sw.entry.Version)
			})
			wfWarn, err := m.installOrUpgradeWorkflow(ctx, plan.SourceID, plan.TargetGameID, sw.entry, sw.item, sw.diskPath, sw.fileName)
			if err != nil {
				fail(fmt.Errorf("部署工作流 %s 失败：%w", sw.entry.Name, err))
				return
			}
			if wfWarn != "" {
				warnings = append(warnings, wfWarn)
			}
			importedWorkflows = append(importedWorkflows, fmt.Sprintf("%s v%s", sw.entry.Name, sw.entry.Version))
		}
	}

	// Record parent bundle entry if installing a bundle.
	if plan.EntryKind == "bundle" {
		m.mu.Lock()
		m.state.Installed[plan.SourceID+":"+plan.EntryID] = MarketInstallRecord{
			SourceID:    plan.SourceID,
			EntryID:     plan.EntryID,
			Kind:        plan.EntryKind,
			Version:     plan.EntryVersion,
			InstalledAt: m.now().UTC().Format(time.RFC3339),
		}
		_ = m.saveStateLocked()
		m.mu.Unlock()
	}

	snap := m.hub.Snapshot()
	summary := fmt.Sprintf("「%s」v%s 安装完成（%d 个插件，%d 条工作流）",
		plan.EntryName, plan.EntryVersion, len(importedPlugins), len(importedWorkflows))
	if len(importedPlugins) == 0 && len(importedWorkflows) == 0 {
		summary = fmt.Sprintf("「%s」v%s 已是最新版本，无需重复安装", plan.EntryName, plan.EntryVersion)
	}
	m.hub.AddLog("info", "[扩展市场] "+summary)

	m.updateJob(jobID, func(j *MarketJob) {
		j.State = "done"
		j.Percent = 100
		j.Message = summary
		j.InstalledPlugins = importedPlugins
		j.InstalledWorkflows = importedWorkflows
		j.Warnings = warnings
		j.FinishedAt = m.now().UTC().Format(time.RFC3339)
		j.Snapshot = &snap
	})
}

type marketStagedFile struct {
	item     MarketPlanItem
	entry    MarketEntry
	diskPath string
	fileName string
}

func (m *MarketManager) waitAndVerifyPluginsLoaded(ctx context.Context, staged []marketStagedFile) error {
	deadline := time.Now().Add(15 * time.Second)
	var lastMissing string
	for {
		plugins, online := m.fetchLocalYottaPlugins(ctx)
		if online {
			allOK := true
			lastMissing = ""
			for _, sp := range staged {
				p, ok := plugins[strings.TrimSpace(sp.entry.PackageID)]
				if !ok {
					allOK = false
					lastMissing = fmt.Sprintf("插件 %s 未在 Yotta 中注册", sp.entry.Name)
					break
				}
				if !p.Loaded {
					allOK = false
					lastMissing = fmt.Sprintf("插件 %s (v%s) 尚未处于已加载状态", sp.entry.Name, p.Version)
					break
				}
				if strings.TrimSpace(p.Version) != strings.TrimSpace(sp.entry.Version) {
					allOK = false
					lastMissing = fmt.Sprintf("插件 %s 版本未生效（当前 %s，期望 %s）", sp.entry.Name, p.Version, sp.entry.Version)
					break
				}
			}
			if allOK {
				return nil
			}
		} else {
			lastMissing = "等待 Yotta 引擎恢复在线超时"
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return errors.New(lastMissing)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}
	}
}

type yottaWorkflowParamsPayload struct {
	Revision  int                        `json:"revision"`
	Values    map[string]json.RawMessage `json:"values"`
	Variables []struct {
		Name      string `json:"name"`
		Parameter struct {
			ID string `json:"id"`
		} `json:"parameter"`
	} `json:"variables"`
	Targets []struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
	} `json:"targets"`
}

func (m *MarketManager) fetchWorkflowParams(ctx context.Context, engineURL, workflowID string) (*yottaWorkflowParamsPayload, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, engineURL+"/v1/workflows/"+url.PathEscape(workflowID)+"/parameters", nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out yottaWorkflowParamsPayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (m *MarketManager) patchWorkflowParams(ctx context.Context, engineURL, workflowID string, revision int, values map[string]json.RawMessage) error {
	if len(values) == 0 {
		return nil
	}
	body, err := json.Marshal(map[string]any{
		"revision": revision,
		"values":   values,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, engineURL+"/v1/workflows/"+url.PathEscape(workflowID)+"/parameters", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}

func (m *MarketManager) installOrUpgradeWorkflow(ctx context.Context, sourceID, targetGameID string, entry MarketEntry, item MarketPlanItem, diskPath, fileName string) (string, error) {
	engineURL := m.hub.getEngineURL()
	if engineURL == "" {
		return "", errors.New("Yotta 引擎未连接")
	}

	// 1. Snapshot old workflow parameter values BEFORE importing the new version.
	//    Fail fast if old parameters cannot be read so user settings are never silently discarded.
	var oldValues map[string]json.RawMessage
	if item.ExistingWorkflowID != "" {
		oldParams, err := m.fetchWorkflowParams(ctx, engineURL, item.ExistingWorkflowID)
		if err != nil {
			return "", fmt.Errorf("读取旧版工作流参数失败，为保护原有配置已中止升级：%w", err)
		}
		if len(oldParams.Values) > 0 {
			oldValues = oldParams.Values
		}
	}

	// 2. Import new workflow file via Yotta engine.
	imported, err := m.hub.importSingleWorkflowPath(ctx, diskPath, fileName)
	if err != nil {
		return "", err
	}

	// 3. Migrate matching user parameters (strictly parameter.id + @target/<role.id>) preserving exact raw JSON types.
	//    Fail before switching TaskState.WorkflowID if migration PATCH fails.
	if len(oldValues) > 0 {
		newParams, err := m.fetchWorkflowParams(ctx, engineURL, imported.ID)
		if err != nil {
			return "", fmt.Errorf("读取新版工作流参数定义失败，未切换原任务：%w", err)
		}
		allowedKeys := map[string]bool{}
		for _, v := range newParams.Variables {
			if id := strings.TrimSpace(v.Parameter.ID); id != "" {
				allowedKeys[id] = true
			}
		}
		for _, t := range newParams.Targets {
			if id := strings.TrimSpace(t.ID); id != "" {
				allowedKeys["@target/"+id] = true
			}
		}
		migrated := map[string]json.RawMessage{}
		for k, v := range oldValues {
			if allowedKeys[k] && len(v) > 0 {
				migrated[k] = v
			}
		}
		if len(migrated) > 0 {
			if pErr := m.patchWorkflowParams(ctx, engineURL, imported.ID, newParams.Revision, migrated); pErr != nil {
				return "", fmt.Errorf("迁移原有工作流参数失败，未切换原任务：%w", pErr)
			}
			m.hub.AddDebugLog(fmt.Sprintf("[扩展市场] 已为「%s」迁移 %d 项原有参数 (%s -> %s)", entry.Name, len(migrated), item.ExistingWorkflowID, imported.ID))
		}
	}

	// 4. Mount or upgrade TaskState IN PLACE in the target game space.
	gameID, taskID, defaultSlot, saveErr := m.mountOrReplaceMarketWorkflow(entry, item, targetGameID, imported)
	if saveErr != nil {
		return "", fmt.Errorf("保存工作流挂载状态失败：%w", saveErr)
	}

	// 5. Auto-bind default game target slot ONLY for roles that remain unbound (never overwrites migrated bindings).
	if defaultSlot != "" {
		m.hub.ensureWorkflowTargetBound(&http.Client{Timeout: 8 * time.Second}, engineURL, imported.ID, defaultSlot)
	}

	// 6. Persist market install record durably.
	m.mu.Lock()
	m.state.Installed[sourceID+":"+entry.ID] = MarketInstallRecord{
		SourceID:    sourceID,
		EntryID:     entry.ID,
		Kind:        entry.Kind,
		Version:     entry.Version,
		SHA256:      item.SHA256,
		WorkflowID:  imported.ID,
		GameID:      gameID,
		TaskID:      taskID,
		InstalledAt: m.now().UTC().Format(time.RFC3339),
	}
	recErr := m.saveStateLocked()
	m.mu.Unlock()
	if recErr != nil {
		return "", fmt.Errorf("保存工作流安装记录失败：%w", recErr)
	}

	return "", nil
}

func (m *MarketManager) mountOrReplaceMarketWorkflow(entry MarketEntry, item MarketPlanItem, targetGameID string, imported ImportedWorkflowSummary) (gameID, taskID, defaultSlot string, saveErr error) {
	m.hub.mu.Lock()
	defer m.hub.mu.Unlock()

	gameIdx := -1
	wantGame := strings.TrimSpace(targetGameID)
	if wantGame == "" {
		wantGame = strings.TrimSpace(item.ExistingGameID)
	}
	if wantGame != "" {
		for i, g := range m.hub.state.Games {
			if g.ID == wantGame {
				gameIdx = i
				break
			}
		}
	}
	if gameIdx < 0 && entry.GameKey != "" && entry.GameKey != "common" {
		for i, g := range m.hub.state.Games {
			if strings.EqualFold(g.ID, entry.GameKey) || strings.TrimSpace(g.Name) == strings.TrimSpace(entry.GameName) {
				gameIdx = i
				break
			}
		}
	}
	if gameIdx < 0 && entry.GameKey != "" && entry.GameKey != "common" {
		name := strings.TrimSpace(entry.GameName)
		if name == "" {
			name = entry.GameKey
		}
		icon := strings.TrimSpace(entry.GameIconText)
		if icon == "" {
			icon = firstRuneText(name)
		}
		m.hub.state.Games = append(m.hub.state.Games, GameSpace{
			ID:       makeGameID(entry.GameKey),
			Name:     name,
			IconText: icon,
			Subtitle: "由扩展市场自动创建",
			Tasks:    []TaskState{},
		})
		gameIdx = len(m.hub.state.Games) - 1
	}
	if gameIdx < 0 {
		for i, g := range m.hub.state.Games {
			if g.ID == m.hub.state.ActiveGame {
				gameIdx = i
				break
			}
		}
	}
	if gameIdx < 0 && len(m.hub.state.Games) > 0 {
		gameIdx = 0
	}
	if gameIdx < 0 {
		m.hub.state.Games = append(m.hub.state.Games, GameSpace{
			ID:       "default",
			Name:     "默认空间",
			IconText: "星",
			Tasks:    []TaskState{},
		})
		gameIdx = 0
	}

	g := &m.hub.state.Games[gameIdx]
	defaultSlot = strings.TrimSpace(g.DefaultTargetSlot)

	// In-place update if an existing task was matched!
	existingIdx := -1
	if item.ExistingTaskID != "" {
		for i, t := range g.Tasks {
			if t.ID == item.ExistingTaskID {
				existingIdx = i
				break
			}
		}
	}
	if existingIdx < 0 && item.ExistingWorkflowID != "" {
		for i, t := range g.Tasks {
			if t.Source == "workflow" && t.WorkflowID == item.ExistingWorkflowID {
				existingIdx = i
				break
			}
		}
	}

	mode := normalizeTaskMode(entry.Mode, imported.ID, entry.Name)
	if existingIdx >= 0 {
		g.Tasks[existingIdx].WorkflowID = imported.ID
		if strings.TrimSpace(g.Tasks[existingIdx].Title) == "" {
			g.Tasks[existingIdx].Title = entry.Name
		}
		if strings.TrimSpace(entry.Summary) != "" && strings.TrimSpace(g.Tasks[existingIdx].Subtitle) == "" {
			g.Tasks[existingIdx].Subtitle = entry.Summary
		}
		if g.Tasks[existingIdx].Mode == "" && mode != "" {
			g.Tasks[existingIdx].Mode = mode
		}
		taskID = g.Tasks[existingIdx].ID
	} else {
		enabled := mode != "daemon"
		if entry.DefaultEnabled != nil {
			enabled = *entry.DefaultEnabled
		}
		shortID := imported.ID
		if len(shortID) > 8 {
			shortID = shortID[:8]
		}
		taskID = fmt.Sprintf("wf-%s-%d", shortID, len(g.Tasks)+1)
		title := strings.TrimSpace(entry.Name)
		if title == "" {
			title = imported.Name
		}
		sub := strings.TrimSpace(entry.Summary)
		if sub == "" {
			sub = imported.Description
		}
		g.Tasks = append(g.Tasks, TaskState{
			ID:         taskID,
			Source:     "workflow",
			Mode:       mode,
			WorkflowID: imported.ID,
			Title:      title,
			Subtitle:   sub,
			Enabled:    enabled,
			Params:     map[string]any{},
		})
	}

	if m.hub.state.ActiveGame == "" {
		m.hub.state.ActiveGame = g.ID
	}
	if m.hub.state.ActiveGame == g.ID {
		m.hub.state.Tasks = append([]TaskState(nil), g.Tasks...)
	}
	saveErr = m.hub.saveLocked(m.hub.state)
	return g.ID, taskID, defaultSlot, saveErr
}

// ==================== Custom Sources Management ====================

func (m *MarketManager) ListCustomSources() []MarketCustomSource {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]MarketCustomSource(nil), m.state.CustomSources...)
	sort.Slice(out, func(i, j int) bool { return out[i].AddedAt < out[j].AddedAt })
	return out
}

func (m *MarketManager) AddCustomSource(ctx context.Context, name, rawURL string) (MarketCustomSource, error) {
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	if _, err := validatePublicHTTPSURL(rawURL, m.allowTestHTTP); err != nil {
		return MarketCustomSource{}, fmt.Errorf("自定义源地址无效：%w", err)
	}
	id := "custom-" + strings.ToLower(rand.Text()[:8])
	candidate := MarketCustomSource{
		ID:      id,
		Name:    name,
		URL:     rawURL,
		AddedAt: m.now().UTC().Format(time.RFC3339),
		Enabled: true,
	}
	// Validate the remote feed immediately before saving.
	cached, err := m.fetchCustomSourceCatalog(ctx, candidate)
	if err != nil {
		return MarketCustomSource{}, fmt.Errorf("校验第三方源失败：%w", err)
	}
	if candidate.Name == "" {
		candidate.Name = cached.status.Name
	}

	m.mu.Lock()
	for _, existing := range m.state.CustomSources {
		if strings.EqualFold(existing.URL, candidate.URL) {
			m.mu.Unlock()
			return MarketCustomSource{}, errors.New("该订阅源地址已存在")
		}
	}
	prevSources := append([]MarketCustomSource(nil), m.state.CustomSources...)
	m.state.CustomSources = append(m.state.CustomSources, candidate)
	if saveErr := m.saveStateLocked(); saveErr != nil {
		m.state.CustomSources = prevSources
		m.mu.Unlock()
		return MarketCustomSource{}, saveErr
	}
	m.cache[candidate.ID] = cached
	m.mu.Unlock()
	m.hub.AddLog("info", fmt.Sprintf("[扩展市场] 已添加第三方社区源「%s」（%d 条扩展）", candidate.Name, cached.status.EntryCount))
	return candidate, nil
}

func (m *MarketManager) RemoveCustomSource(id string) error {
	id = strings.TrimSpace(id)
	if id == "" || id == officialMarketSourceID {
		return errors.New("无法删除官方市场源")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := -1
	for i, s := range m.state.CustomSources {
		if s.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return errors.New("未找到指定的第三方源")
	}
	name := m.state.CustomSources[idx].Name
	prevSources := append([]MarketCustomSource(nil), m.state.CustomSources...)
	m.state.CustomSources = append(m.state.CustomSources[:idx], m.state.CustomSources[idx+1:]...)
	if err := m.saveStateLocked(); err != nil {
		m.state.CustomSources = prevSources
		return err
	}
	delete(m.cache, id)
	m.hub.AddLog("info", fmt.Sprintf("[扩展市场] 已移除第三方源「%s」", name))
	return nil
}

// ==================== HTTP Handlers ====================

func (h *Hub) registerMarketRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/console/market/catalog", func(w http.ResponseWriter, r *http.Request) {
		refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		writeConsoleJSON(w, http.StatusOK, h.market.GetCatalog(ctx, refresh))
	})

	mux.HandleFunc("POST /api/console/market/plan", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SourceID     string `json:"sourceId"`
			EntryID      string `json:"entryId"`
			TargetGameID string `json:"targetGameId"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的规划请求：" + err.Error()})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		plan, err := h.market.ResolvePlan(ctx, req.SourceID, req.EntryID, req.TargetGameID)
		if err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, plan)
	})

	mux.HandleFunc("POST /api/console/market/install", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SourceID              string `json:"sourceId"`
			EntryID               string `json:"entryId"`
			TargetGameID          string `json:"targetGameId"`
			PlanID                string `json:"planId"`
			ConfirmThirdPartyExec bool   `json:"confirmThirdPartyExec"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的安装请求：" + err.Error()})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		job, status, err := h.market.StartInstall(ctx, req.SourceID, req.EntryID, req.TargetGameID, req.PlanID, req.ConfirmThirdPartyExec)
		if err != nil {
			writeConsoleJSON(w, status, map[string]any{"error": err.Error(), "requiresRiskConfirm": status == http.StatusPreconditionRequired})
			return
		}
		writeConsoleJSON(w, status, job)
	})

	mux.HandleFunc("GET /api/console/market/job", func(w http.ResponseWriter, _ *http.Request) {
		job, ok := h.market.GetJob("")
		if !ok {
			writeConsoleJSON(w, http.StatusOK, map[string]any{"job": nil})
			return
		}
		writeConsoleJSON(w, http.StatusOK, map[string]any{"job": job})
	})

	mux.HandleFunc("GET /api/console/market/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		job, ok := h.market.GetJob(strings.TrimSpace(r.PathValue("id")))
		if !ok {
			writeConsoleJSON(w, http.StatusNotFound, map[string]string{"error": "未找到该安装任务"})
			return
		}
		writeConsoleJSON(w, http.StatusOK, job)
	})

	mux.HandleFunc("GET /api/console/market/sources", func(w http.ResponseWriter, _ *http.Request) {
		writeConsoleJSON(w, http.StatusOK, map[string]any{
			"sources":        h.market.ListCustomSources(),
			"officialMirror": h.market.OfficialMirror(),
		})
	})

	mux.HandleFunc("POST /api/console/market/config", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			OfficialMirror string `json:"officialMirror"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式无效：" + err.Error()})
			return
		}
		mirror, err := h.market.SetOfficialMirror(req.OfficialMirror)
		if err != nil {
			writeConsoleJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存线路设置失败：" + err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"officialMirror": mirror,
		})
	})

	mux.HandleFunc("POST /api/console/market/sources", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式无效：" + err.Error()})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		src, err := h.market.AddCustomSource(ctx, req.Name, req.URL)
		if err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, map[string]any{
			"source":  src,
			"sources": h.market.ListCustomSources(),
		})
	})

	mux.HandleFunc("DELETE /api/console/market/sources/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := h.market.RemoveCustomSource(r.PathValue("id")); err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeConsoleJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"sources": h.market.ListCustomSources(),
		})
	})

	h.registerMarketPublishRoutes(mux)
}
