package console

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type NotificationTriggers struct {
	OnQueueDone bool `json:"onQueueDone"`
	OnTaskDone  bool `json:"onTaskDone"`
	OnError     bool `json:"onError"`
	OnStopped   bool `json:"onStopped"`
}

type SystemNotifyConfig struct {
	Enabled bool `json:"enabled"`
}

type WeComNotifyConfig struct {
	Enabled bool   `json:"enabled"`
	Webhook string `json:"webhook"`
}

type DingTalkNotifyConfig struct {
	Enabled bool   `json:"enabled"`
	Webhook string `json:"webhook"`
	Secret  string `json:"secret,omitempty"`
}

type FeishuNotifyConfig struct {
	Enabled bool   `json:"enabled"`
	Webhook string `json:"webhook"`
	Secret  string `json:"secret,omitempty"`
}

type GenericWebhookConfig struct {
	Enabled      bool              `json:"enabled"`
	URL          string            `json:"url"`
	Method       string            `json:"method,omitempty"`
	Headers      map[string]string `json:"headers,omitempty"`
	BodyTemplate string            `json:"bodyTemplate,omitempty"`
}

type BarkNotifyConfig struct {
	Enabled   bool   `json:"enabled"`
	ServerURL string `json:"serverUrl"`
	DeviceKey string `json:"deviceKey"`
	Group     string `json:"group,omitempty"`
	Sound     string `json:"sound,omitempty"`
	Level     string `json:"level,omitempty"`
	Icon      string `json:"icon,omitempty"`
	URL       string `json:"url,omitempty"`
}

type PushPlusNotifyConfig struct {
	Enabled bool   `json:"enabled"`
	Token   string `json:"token"`
	Topic   string `json:"topic,omitempty"`
}

type DiscordNotifyConfig struct {
	Enabled  bool   `json:"enabled"`
	Webhook  string `json:"webhook"`
	Username string `json:"username,omitempty"`
}

type TelegramNotifyConfig struct {
	Enabled  bool   `json:"enabled"`
	BotToken string `json:"botToken"`
	ChatID   string `json:"chatId"`
}

type SMTPNotifyConfig struct {
	Enabled  bool   `json:"enabled"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	UseTLS   bool   `json:"useTls"`
	From     string `json:"from"`
	To       string `json:"to"`
}

type NotificationConfig struct {
	Triggers NotificationTriggers `json:"triggers"`
	System   SystemNotifyConfig   `json:"system"`
	WeCom    WeComNotifyConfig    `json:"wecom"`
	DingTalk DingTalkNotifyConfig `json:"dingtalk"`
	Feishu   FeishuNotifyConfig   `json:"feishu"`
	Webhook  GenericWebhookConfig `json:"webhook"`
	Bark     BarkNotifyConfig     `json:"bark"`
	PushPlus PushPlusNotifyConfig `json:"pushplus"`
	Discord  DiscordNotifyConfig  `json:"discord"`
	Telegram TelegramNotifyConfig `json:"telegram"`
	SMTP     SMTPNotifyConfig     `json:"smtp"`
}

func DefaultNotificationConfig() NotificationConfig {
	return NotificationConfig{
		Triggers: NotificationTriggers{
			OnQueueDone: true,
			OnTaskDone:  false,
			OnError:     true,
			OnStopped:   false,
		},
		System: SystemNotifyConfig{
			Enabled: true,
		},
		Webhook: GenericWebhookConfig{
			Method: "POST",
		},
		Bark: BarkNotifyConfig{
			ServerURL: "https://api.day.app",
			Group:     "AstralHub",
			Level:     "active",
		},
		Discord: DiscordNotifyConfig{
			Username: "星枢 · AstralHub",
		},
		SMTP: SMTPNotifyConfig{
			Port:   587,
			UseTLS: true,
		},
	}
}

func normalizeNotificationConfig(cfg NotificationConfig) NotificationConfig {
	cfg.WeCom.Webhook = strings.TrimSpace(cfg.WeCom.Webhook)
	cfg.DingTalk.Webhook = strings.TrimSpace(cfg.DingTalk.Webhook)
	cfg.DingTalk.Secret = strings.TrimSpace(cfg.DingTalk.Secret)
	cfg.Feishu.Webhook = strings.TrimSpace(cfg.Feishu.Webhook)
	cfg.Feishu.Secret = strings.TrimSpace(cfg.Feishu.Secret)

	cfg.Webhook.URL = strings.TrimSpace(cfg.Webhook.URL)
	method := strings.ToUpper(strings.TrimSpace(cfg.Webhook.Method))
	if method != "PUT" {
		method = "POST"
	}
	cfg.Webhook.Method = method
	if len(cfg.Webhook.Headers) > 0 {
		clean := make(map[string]string, len(cfg.Webhook.Headers))
		for k, v := range cfg.Webhook.Headers {
			k = strings.TrimSpace(k)
			if k != "" {
				clean[k] = strings.TrimSpace(v)
			}
		}
		cfg.Webhook.Headers = clean
	}

	cfg.Bark.ServerURL = strings.TrimRight(strings.TrimSpace(cfg.Bark.ServerURL), "/")
	if cfg.Bark.ServerURL == "" {
		cfg.Bark.ServerURL = "https://api.day.app"
	}
	cfg.Bark.DeviceKey = strings.TrimSpace(cfg.Bark.DeviceKey)
	cfg.Bark.Group = strings.TrimSpace(cfg.Bark.Group)
	if cfg.Bark.Group == "" {
		cfg.Bark.Group = "AstralHub"
	}
	cfg.Bark.Sound = strings.TrimSpace(cfg.Bark.Sound)
	switch strings.TrimSpace(cfg.Bark.Level) {
	case "active", "timeSensitive", "passive", "critical":
		cfg.Bark.Level = strings.TrimSpace(cfg.Bark.Level)
	default:
		cfg.Bark.Level = "active"
	}
	cfg.Bark.Icon = strings.TrimSpace(cfg.Bark.Icon)
	cfg.Bark.URL = strings.TrimSpace(cfg.Bark.URL)

	cfg.PushPlus.Token = strings.TrimSpace(cfg.PushPlus.Token)
	cfg.PushPlus.Topic = strings.TrimSpace(cfg.PushPlus.Topic)

	cfg.Discord.Webhook = strings.TrimSpace(cfg.Discord.Webhook)
	cfg.Discord.Username = strings.TrimSpace(cfg.Discord.Username)
	if cfg.Discord.Username == "" {
		cfg.Discord.Username = "星枢 · AstralHub"
	}

	cfg.Telegram.BotToken = strings.TrimSpace(cfg.Telegram.BotToken)
	cfg.Telegram.ChatID = strings.TrimSpace(cfg.Telegram.ChatID)

	cfg.SMTP.Host = strings.TrimSpace(cfg.SMTP.Host)
	if cfg.SMTP.Port <= 0 || cfg.SMTP.Port > 65535 {
		cfg.SMTP.Port = 587
	}
	cfg.SMTP.Username = strings.TrimSpace(cfg.SMTP.Username)
	cfg.SMTP.From = strings.TrimSpace(cfg.SMTP.From)
	cfg.SMTP.To = strings.TrimSpace(cfg.SMTP.To)
	return cfg
}

type NotificationEvent struct {
	Kind      string    `json:"kind"` // queue_done, task_done, error, stopped, test
	Level     string    `json:"level"`
	Title     string    `json:"title"`
	Message   string    `json:"message"`
	Game      string    `json:"game,omitempty"`
	Task      string    `json:"task,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

type ChannelResult struct {
	Channel   string `json:"channel"`
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	LatencyMS int64  `json:"latencyMs"`
}

type Notifier struct {
	mu         sync.RWMutex
	path       string
	cfg        NotificationConfig
	httpClient *http.Client
	systemSend func(title, message string, isError bool) error
	logFn      func(level, text string)
	queue      chan NotificationEvent
	nowFn      func() time.Time
}

func NewNotifier(path string, logFn func(level, text string)) *Notifier {
	n := &Notifier{
		path: path,
		cfg:  DefaultNotificationConfig(),
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		systemSend: sendSystemNotification,
		logFn:      logFn,
		queue:      make(chan NotificationEvent, 32),
		nowFn:      time.Now,
	}
	n.load()
	go n.worker()
	return n
}

func (n *Notifier) SetPath(path string) {
	n.mu.Lock()
	n.path = path
	n.mu.Unlock()
	n.load()
}

func (n *Notifier) load() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.path == "" {
		return
	}
	raw, err := os.ReadFile(n.path)
	if err != nil {
		return
	}
	cfg := DefaultNotificationConfig()
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return
	}
	n.cfg = normalizeNotificationConfig(cfg)
}

func (n *Notifier) Config() NotificationConfig {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.cfg
}

func (n *Notifier) UpdateConfig(next NotificationConfig) (NotificationConfig, error) {
	clean := normalizeNotificationConfig(next)
	if err := validateNotificationConfig(clean); err != nil {
		return NotificationConfig{}, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.path != "" {
		if err := os.MkdirAll(filepath.Dir(n.path), 0o700); err != nil {
			return NotificationConfig{}, err
		}
		raw, err := json.MarshalIndent(clean, "", "  ")
		if err != nil {
			return NotificationConfig{}, err
		}
		tmp := n.path + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o600); err != nil {
			return NotificationConfig{}, err
		}
		if err := os.Rename(tmp, n.path); err != nil {
			_ = os.Remove(tmp)
			return NotificationConfig{}, err
		}
	}
	n.cfg = clean
	return clean, nil
}

func validateNotificationConfig(cfg NotificationConfig) error {
	checkURL := func(name, raw string) error {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%s 地址必须是有效的 http(s) URL", name)
		}
		return nil
	}
	if cfg.WeCom.Enabled {
		if err := checkURL("企业微信 Webhook", cfg.WeCom.Webhook); err != nil {
			return err
		}
	}
	if cfg.DingTalk.Enabled {
		if err := checkURL("钉钉 Webhook", cfg.DingTalk.Webhook); err != nil {
			return err
		}
	}
	if cfg.Feishu.Enabled {
		if err := checkURL("飞书 Webhook", cfg.Feishu.Webhook); err != nil {
			return err
		}
	}
	if cfg.Webhook.Enabled {
		if err := checkURL("自定义 Webhook", cfg.Webhook.URL); err != nil {
			return err
		}
	}
	if cfg.Bark.Enabled {
		if err := checkURL("Bark 服务器", cfg.Bark.ServerURL); err != nil {
			return err
		}
		if cfg.Bark.DeviceKey == "" {
			return errors.New("Bark 已启用但 Device Key 不能为空")
		}
	}
	if cfg.PushPlus.Enabled && cfg.PushPlus.Token == "" {
		return errors.New("PushPlus 已启用但 Token 不能为空")
	}
	if cfg.Discord.Enabled {
		if err := checkURL("Discord Webhook", cfg.Discord.Webhook); err != nil {
			return err
		}
	}
	if cfg.Telegram.Enabled && (cfg.Telegram.BotToken == "" || cfg.Telegram.ChatID == "") {
		return errors.New("Telegram 已启用但 Bot Token 和 Chat ID 均不能为空")
	}
	if cfg.SMTP.Enabled && (cfg.SMTP.Host == "" || cfg.SMTP.From == "" || cfg.SMTP.To == "") {
		return errors.New("SMTP 邮件已启用但服务器、发件人和收件人均不能为空")
	}
	return nil
}

func (n *Notifier) EnabledExternalCount() int {
	cfg := n.Config()
	count := 0
	for _, on := range []bool{
		cfg.WeCom.Enabled,
		cfg.DingTalk.Enabled,
		cfg.Feishu.Enabled,
		cfg.Webhook.Enabled,
		cfg.Bark.Enabled,
		cfg.PushPlus.Enabled,
		cfg.Discord.Enabled,
		cfg.Telegram.Enabled,
		cfg.SMTP.Enabled,
	} {
		if on {
			count++
		}
	}
	return count
}

// Dispatch enqueues an asynchronous notification if the trigger is enabled.
func (n *Notifier) Dispatch(ev NotificationEvent) {
	if n == nil {
		return
	}
	cfg := n.Config()
	switch ev.Kind {
	case "queue_done":
		if !cfg.Triggers.OnQueueDone {
			return
		}
	case "task_done":
		if !cfg.Triggers.OnTaskDone {
			return
		}
	case "error":
		if !cfg.Triggers.OnError {
			return
		}
	case "stopped":
		if !cfg.Triggers.OnStopped {
			return
		}
	}
	if !cfg.System.Enabled && n.EnabledExternalCount() == 0 {
		return
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = n.nowFn()
	}
	select {
	case n.queue <- ev:
	default:
		n.log("warn", "通知队列已满，已跳过一条非关键提醒")
	}
}

func (n *Notifier) worker() {
	for ev := range n.queue {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		results := n.SendNow(ctx, n.Config(), ev, "")
		cancel()
		for _, r := range results {
			if !r.OK {
				n.log("warn", fmt.Sprintf("[通知] %s 推送失败：%s", r.Name, r.Error))
			} else if r.Channel != "system" {
				n.log("debug", fmt.Sprintf("[通知] %s 推送成功（%dms）", r.Name, r.LatencyMS))
			}
		}
	}
}

func (n *Notifier) log(level, text string) {
	if n.logFn != nil {
		n.logFn(level, text)
	}
}

// SendNow synchronously dispatches an event using the provided configuration.
// If onlyChannel is non-empty, only that single channel is tested (even if its Enabled flag is false).
func (n *Notifier) SendNow(ctx context.Context, cfg NotificationConfig, ev NotificationEvent, onlyChannel string) []ChannelResult {
	cfg = normalizeNotificationConfig(cfg)
	if ev.Timestamp.IsZero() {
		ev.Timestamp = n.nowFn()
	}
	onlyChannel = strings.ToLower(strings.TrimSpace(onlyChannel))

	type channelTask struct {
		id      string
		name    string
		enabled bool
		run     func(context.Context) error
	}
	tasks := []channelTask{
		{"system", "Windows 系统通知", cfg.System.Enabled, func(ctx context.Context) error {
			return n.sendSystem(ev)
		}},
		{"wecom", "企业微信", cfg.WeCom.Enabled, func(ctx context.Context) error {
			return n.sendWeCom(ctx, cfg.WeCom, ev)
		}},
		{"dingtalk", "钉钉机器人", cfg.DingTalk.Enabled, func(ctx context.Context) error {
			return n.sendDingTalk(ctx, cfg.DingTalk, ev)
		}},
		{"feishu", "飞书机器人", cfg.Feishu.Enabled, func(ctx context.Context) error {
			return n.sendFeishu(ctx, cfg.Feishu, ev)
		}},
		{"webhook", "自定义 Webhook", cfg.Webhook.Enabled, func(ctx context.Context) error {
			return n.sendGenericWebhook(ctx, cfg.Webhook, ev)
		}},
		{"bark", "Bark", cfg.Bark.Enabled, func(ctx context.Context) error {
			return n.sendBark(ctx, cfg.Bark, ev)
		}},
		{"pushplus", "PushPlus", cfg.PushPlus.Enabled, func(ctx context.Context) error {
			return n.sendPushPlus(ctx, cfg.PushPlus, ev)
		}},
		{"discord", "Discord", cfg.Discord.Enabled, func(ctx context.Context) error {
			return n.sendDiscord(ctx, cfg.Discord, ev)
		}},
		{"telegram", "Telegram", cfg.Telegram.Enabled, func(ctx context.Context) error {
			return n.sendTelegram(ctx, cfg.Telegram, ev)
		}},
		{"smtp", "SMTP 邮件", cfg.SMTP.Enabled, func(ctx context.Context) error {
			return n.sendSMTP(ctx, cfg.SMTP, ev)
		}},
	}

	var selected []channelTask
	for _, t := range tasks {
		if onlyChannel != "" {
			if t.id == onlyChannel {
				selected = append(selected, t)
			}
			continue
		}
		if t.enabled {
			selected = append(selected, t)
		}
	}
	results := make([]ChannelResult, len(selected))
	var wg sync.WaitGroup
	for i, task := range selected {
		wg.Add(1)
		go func(idx int, t channelTask) {
			defer wg.Done()
			start := time.Now()
			err := t.run(ctx)
			res := ChannelResult{
				Channel:   t.id,
				Name:      t.name,
				OK:        err == nil,
				LatencyMS: time.Since(start).Milliseconds(),
			}
			if err != nil {
				res.Error = err.Error()
			}
			results[idx] = res
		}(i, task)
	}
	wg.Wait()
	return results
}

func (n *Notifier) sendSystem(ev NotificationEvent) error {
	if n.systemSend == nil {
		return errors.New("当前系统不支持桌面通知")
	}
	return n.systemSend(ev.Title, ev.Message, ev.Level == "error")
}

func (n *Notifier) postJSON(ctx context.Context, method, targetURL string, headers map[string]string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bytes.NewReader(body))
	if err != nil {
		return 0, nil, errors.New("无效的请求地址")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "AstralHub-Notifier/1.0")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := n.httpClient.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("网络请求失败：%s", sanitizeNetErr(err))
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	return resp.StatusCode, respBody, nil
}

func sanitizeNetErr(err error) string {
	var uerr *url.Error
	if errors.As(err, &uerr) && uerr.Err != nil {
		return uerr.Err.Error()
	}
	return err.Error()
}

func (n *Notifier) sendWeCom(ctx context.Context, cfg WeComNotifyConfig, ev NotificationEvent) error {
	if cfg.Webhook == "" {
		return errors.New("企业微信 Webhook 不能为空")
	}
	content := ev.Message
	if ev.Title != "" {
		content = fmt.Sprintf("**%s**\n%s", ev.Title, ev.Message)
	}
	payload, _ := json.Marshal(map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"content": content,
		},
	})
	code, respBody, err := n.postJSON(ctx, http.MethodPost, cfg.Webhook, nil, payload)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	var res struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if json.Unmarshal(respBody, &res) == nil && res.ErrCode != 0 {
		return fmt.Errorf("企业微信拒绝（%d）：%s", res.ErrCode, res.ErrMsg)
	}
	return nil
}

func signDingTalkURL(rawURL, secret string, now time.Time) (string, error) {
	if secret == "" {
		return rawURL, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", errors.New("钉钉 Webhook URL 无效")
	}
	ts := strconv.FormatInt(now.UnixMilli(), 10)
	stringToSign := ts + "\n" + secret
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(stringToSign))
	sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	q := u.Query()
	q.Set("timestamp", ts)
	q.Set("sign", sign)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (n *Notifier) sendDingTalk(ctx context.Context, cfg DingTalkNotifyConfig, ev NotificationEvent) error {
	if cfg.Webhook == "" {
		return errors.New("钉钉 Webhook 不能为空")
	}
	targetURL, err := signDingTalkURL(cfg.Webhook, cfg.Secret, ev.Timestamp)
	if err != nil {
		return err
	}
	title := ev.Title
	if title == "" {
		title = "星枢通知"
	}
	payload, _ := json.Marshal(map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"title": title,
			"text":  fmt.Sprintf("### %s\n\n%s", title, ev.Message),
		},
	})
	code, respBody, err := n.postJSON(ctx, http.MethodPost, targetURL, nil, payload)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	var res struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if json.Unmarshal(respBody, &res) == nil && res.ErrCode != 0 {
		return fmt.Errorf("钉钉拒绝（%d）：%s", res.ErrCode, res.ErrMsg)
	}
	return nil
}

func signFeishu(secret string, now time.Time) (string, string) {
	ts := strconv.FormatInt(now.Unix(), 10)
	stringToSign := ts + "\n" + secret
	mac := hmac.New(sha256.New, []byte(stringToSign))
	return ts, base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (n *Notifier) sendFeishu(ctx context.Context, cfg FeishuNotifyConfig, ev NotificationEvent) error {
	if cfg.Webhook == "" {
		return errors.New("飞书 Webhook 不能为空")
	}
	text := ev.Message
	if ev.Title != "" {
		text = ev.Title + "\n" + ev.Message
	}
	bodyMap := map[string]any{
		"msg_type": "text",
		"content": map[string]string{
			"text": text,
		},
	}
	if cfg.Secret != "" {
		ts, sign := signFeishu(cfg.Secret, ev.Timestamp)
		bodyMap["timestamp"] = ts
		bodyMap["sign"] = sign
	}
	payload, _ := json.Marshal(bodyMap)
	code, respBody, err := n.postJSON(ctx, http.MethodPost, cfg.Webhook, nil, payload)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	var res struct {
		Code       int    `json:"code"`
		Msg        string `json:"msg"`
		StatusCode int    `json:"StatusCode"`
		StatusMsg  string `json:"StatusMessage"`
	}
	if json.Unmarshal(respBody, &res) == nil {
		if res.Code != 0 {
			return fmt.Errorf("飞书拒绝（%d）：%s", res.Code, res.Msg)
		}
		if res.StatusCode != 0 {
			return fmt.Errorf("飞书拒绝（%d）：%s", res.StatusCode, res.StatusMsg)
		}
	}
	return nil
}

func renderWebhookPayload(tpl string, ev NotificationEvent) []byte {
	tpl = strings.TrimSpace(tpl)
	ts := ev.Timestamp.Format(time.RFC3339)
	if tpl == "" {
		raw, _ := json.Marshal(map[string]any{
			"source":    "AstralHub",
			"kind":      ev.Kind,
			"level":     ev.Level,
			"title":     ev.Title,
			"message":   ev.Message,
			"game":      ev.Game,
			"task":      ev.Task,
			"timestamp": ts,
		})
		return raw
	}
	jsonInner := func(s string) string {
		b, _ := json.Marshal(s)
		if len(b) >= 2 {
			return string(b[1 : len(b)-1])
		}
		return s
	}
	repl := strings.NewReplacer(
		"{{title}}", jsonInner(ev.Title),
		"{{message}}", jsonInner(ev.Message),
		"{{level}}", jsonInner(ev.Level),
		"{{kind}}", jsonInner(ev.Kind),
		"{{game}}", jsonInner(ev.Game),
		"{{task}}", jsonInner(ev.Task),
		"{{time}}", jsonInner(ts),
	)
	return []byte(repl.Replace(tpl))
}

func (n *Notifier) sendGenericWebhook(ctx context.Context, cfg GenericWebhookConfig, ev NotificationEvent) error {
	if cfg.URL == "" {
		return errors.New("自定义 Webhook URL 不能为空")
	}
	payload := renderWebhookPayload(cfg.BodyTemplate, ev)
	code, _, err := n.postJSON(ctx, cfg.Method, cfg.URL, cfg.Headers, payload)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("Webhook 返回 HTTP %d", code)
	}
	return nil
}

func (n *Notifier) sendBark(ctx context.Context, cfg BarkNotifyConfig, ev NotificationEvent) error {
	if cfg.ServerURL == "" || cfg.DeviceKey == "" {
		return errors.New("Bark 服务器地址和 Device Key 均不能为空")
	}
	bodyMap := map[string]any{
		"device_key": cfg.DeviceKey,
		"title":      ev.Title,
		"body":       ev.Message,
		"level":      cfg.Level,
		"group":      cfg.Group,
	}
	if cfg.Sound != "" {
		bodyMap["sound"] = cfg.Sound
	}
	if cfg.Icon != "" {
		bodyMap["icon"] = cfg.Icon
	}
	if cfg.URL != "" {
		bodyMap["url"] = cfg.URL
	}
	payload, _ := json.Marshal(bodyMap)
	code, respBody, err := n.postJSON(ctx, http.MethodPost, cfg.ServerURL+"/push", nil, payload)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	var res struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(respBody, &res) == nil && res.Code != 200 {
		return fmt.Errorf("Bark 拒绝（%d）：%s", res.Code, res.Message)
	}
	return nil
}

func (n *Notifier) sendPushPlus(ctx context.Context, cfg PushPlusNotifyConfig, ev NotificationEvent) error {
	if cfg.Token == "" {
		return errors.New("PushPlus Token 不能为空")
	}
	bodyMap := map[string]any{
		"token":    cfg.Token,
		"title":    ev.Title,
		"content":  ev.Message,
		"template": "txt",
	}
	if cfg.Topic != "" {
		bodyMap["topic"] = cfg.Topic
	}
	payload, _ := json.Marshal(bodyMap)
	code, respBody, err := n.postJSON(ctx, http.MethodPost, "https://www.pushplus.plus/send", nil, payload)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	var res struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if json.Unmarshal(respBody, &res) == nil && res.Code != 200 {
		return fmt.Errorf("PushPlus 拒绝（%d）：%s", res.Code, res.Msg)
	}
	return nil
}

func (n *Notifier) sendDiscord(ctx context.Context, cfg DiscordNotifyConfig, ev NotificationEvent) error {
	if cfg.Webhook == "" {
		return errors.New("Discord Webhook 不能为空")
	}
	content := ev.Message
	if ev.Title != "" {
		content = fmt.Sprintf("**%s**\n%s", ev.Title, ev.Message)
	}
	bodyMap := map[string]any{
		"content": content,
	}
	if cfg.Username != "" {
		bodyMap["username"] = cfg.Username
	}
	payload, _ := json.Marshal(bodyMap)
	code, _, err := n.postJSON(ctx, http.MethodPost, cfg.Webhook, nil, payload)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("Discord 返回 HTTP %d", code)
	}
	return nil
}

func (n *Notifier) sendTelegram(ctx context.Context, cfg TelegramNotifyConfig, ev NotificationEvent) error {
	if cfg.BotToken == "" || cfg.ChatID == "" {
		return errors.New("Telegram Bot Token 和 Chat ID 均不能为空")
	}
	text := ev.Message
	if ev.Title != "" {
		text = ev.Title + "\n" + ev.Message
	}
	payload, _ := json.Marshal(map[string]any{
		"chat_id": cfg.ChatID,
		"text":    text,
	})
	endpoint := "https://api.telegram.org/bot" + cfg.BotToken + "/sendMessage"
	code, respBody, err := n.postJSON(ctx, http.MethodPost, endpoint, nil, payload)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("Telegram 返回 HTTP %d", code)
	}
	var res struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if json.Unmarshal(respBody, &res) == nil && !res.OK {
		return fmt.Errorf("Telegram 拒绝：%s", res.Description)
	}
	return nil
}

func (n *Notifier) sendSMTP(ctx context.Context, cfg SMTPNotifyConfig, ev NotificationEvent) error {
	if cfg.Host == "" || cfg.From == "" || cfg.To == "" {
		return errors.New("SMTP 服务器、发件人和收件人均不能为空")
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	tlsCfg := &tls.Config{
		ServerName: cfg.Host,
		MinVersion: tls.VersionTLS12,
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}

	var client *smtp.Client
	if cfg.UseTLS && cfg.Port == 465 {
		conn, err := tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
		if err != nil {
			return fmt.Errorf("SMTP SSL 连接失败：%w", err)
		}
		c, err := smtp.NewClient(conn, cfg.Host)
		if err != nil {
			_ = conn.Close()
			return fmt.Errorf("SMTP 握手失败：%w", err)
		}
		client = c
	} else {
		conn, err := dialer.DialContext(ctx, "tcp", addr)
		if err != nil {
			return fmt.Errorf("SMTP 连接失败：%w", err)
		}
		c, err := smtp.NewClient(conn, cfg.Host)
		if err != nil {
			_ = conn.Close()
			return fmt.Errorf("SMTP 握手失败：%w", err)
		}
		client = c
		if cfg.UseTLS {
			if ok, _ := client.Extension("STARTTLS"); ok {
				if err := client.StartTLS(tlsCfg); err != nil {
					_ = client.Close()
					return fmt.Errorf("SMTP STARTTLS 失败：%w", err)
				}
			}
		}
	}
	defer client.Close()

	if cfg.Username != "" {
		auth := smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP 认证失败：%w", err)
		}
	}
	if err := client.Mail(cfg.From); err != nil {
		return fmt.Errorf("SMTP 发件人无效：%w", err)
	}
	recipients := []string{}
	for _, r := range strings.Split(cfg.To, ",") {
		if r = strings.TrimSpace(r); r != "" {
			recipients = append(recipients, r)
			if err := client.Rcpt(r); err != nil {
				return fmt.Errorf("SMTP 收件人无效（%s）：%w", r, err)
			}
		}
	}
	if len(recipients) == 0 {
		return errors.New("SMTP 收件人不能为空")
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP 准备正文失败：%w", err)
	}
	subject := mime.BEncoding.Encode("utf-8", ev.Title)
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n",
		cfg.From, strings.Join(recipients, ", "), subject, ev.Message)
	if _, err := io.WriteString(w, msg); err != nil {
		return fmt.Errorf("SMTP 写入失败：%w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("SMTP 提交失败：%w", err)
	}
	_ = client.Quit()
	return nil
}
