package console

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNotifierProvidersAndSignatures(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]map[string]any{}
	seenQuery := map[string]string{}
	seenHeaders := map[string]string{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var doc map[string]any
		_ = json.Unmarshal(body, &doc)
		mu.Lock()
		seen[r.URL.Path] = doc
		seenQuery[r.URL.Path] = r.URL.RawQuery
		seenHeaders[r.URL.Path] = r.Header.Get("X-Custom-Token")
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/wecom", "/dingtalk":
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		case "/feishu":
			_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
		case "/bark/push":
			_, _ = w.Write([]byte(`{"code":200,"message":"success"}`))
		case "/discord", "/webhook":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	var sysCalled bool
	n := NewNotifier(filepath.Join(t.TempDir(), "notifications.json"), nil)
	n.httpClient = srv.Client()
	n.systemSend = func(title, message string, isErr bool) error {
		sysCalled = true
		return nil
	}

	fixedTime := time.Date(2026, 12, 6, 17, 30, 0, 0, time.UTC)
	cfg := DefaultNotificationConfig()
	cfg.System.Enabled = true
	cfg.WeCom = WeComNotifyConfig{Enabled: true, Webhook: srv.URL + "/wecom"}
	cfg.DingTalk = DingTalkNotifyConfig{Enabled: true, Webhook: srv.URL + "/dingtalk?access_token=abc", Secret: "SECtest123"}
	cfg.Feishu = FeishuNotifyConfig{Enabled: true, Webhook: srv.URL + "/feishu", Secret: "FSsecret456"}
	cfg.Webhook = GenericWebhookConfig{
		Enabled:      true,
		URL:          srv.URL + "/webhook",
		Method:       "POST",
		Headers:      map[string]string{"X-Custom-Token": "tok-99"},
		BodyTemplate: `{"t":"{{title}}","m":"{{message}}","g":"{{game}}"}`,
	}
	cfg.Bark = BarkNotifyConfig{Enabled: true, ServerURL: srv.URL + "/bark", DeviceKey: "dev-key", Group: "AstralHub", Level: "timeSensitive"}
	cfg.Discord = DiscordNotifyConfig{Enabled: true, Webhook: srv.URL + "/discord", Username: "AstralHub"}

	if _, err := n.UpdateConfig(cfg); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}

	ev := NotificationEvent{
		Kind:      "queue_done",
		Level:     "info",
		Title:     `测试 "标题"`,
		Message:   "队列执行完成",
		Game:      "鸣潮",
		Task:      "周常乐园",
		Timestamp: fixedTime,
	}
	results := n.SendNow(context.Background(), n.Config(), ev, "")
	if len(results) != 7 {
		t.Fatalf("expected 7 channel results, got %d: %+v", len(results), results)
	}
	for _, r := range results {
		if !r.OK {
			t.Errorf("channel %s failed: %s", r.Channel, r.Error)
		}
	}
	if !sysCalled {
		t.Error("expected system notifier to be called")
	}

	// Verify DingTalk HMAC query parameters
	if q := seenQuery["/dingtalk"]; !strings.Contains(q, "timestamp=") || !strings.Contains(q, "sign=") {
		t.Fatalf("dingtalk query missing timestamp/sign: %q", q)
	}

	// Verify Feishu signature formula
	fsBody := seen["/feishu"]
	ts, _ := fsBody["timestamp"].(string)
	sign, _ := fsBody["sign"].(string)
	mac := hmac.New(sha256.New, []byte(ts+"\nFSsecret456"))
	wantSign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if sign != wantSign {
		t.Fatalf("feishu sign = %q, want %q", sign, wantSign)
	}

	// Verify generic webhook custom header and JSON-escaped title
	if seenHeaders["/webhook"] != "tok-99" {
		t.Fatalf("webhook custom header = %q, want tok-99", seenHeaders["/webhook"])
	}
	if gotTitle, _ := seen["/webhook"]["t"].(string); gotTitle != `测试 "标题"` {
		t.Fatalf("webhook rendered title = %q, want %q", gotTitle, `测试 "标题"`)
	}
}

func TestNotifierConfigValidationAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	n := NewNotifier(path, nil)

	bad := DefaultNotificationConfig()
	bad.WeCom = WeComNotifyConfig{Enabled: true, Webhook: "ftp://invalid"}
	if _, err := n.UpdateConfig(bad); err == nil {
		t.Fatal("expected validation error for non-http webhook URL")
	}

	good := DefaultNotificationConfig()
	good.Triggers.OnTaskDone = true
	good.Feishu = FeishuNotifyConfig{Enabled: true, Webhook: "https://open.feishu.cn/open-apis/bot/v2/hook/test"}
	if _, err := n.UpdateConfig(good); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}

	reloaded := NewNotifier(path, nil)
	if !reloaded.Config().Triggers.OnTaskDone || !reloaded.Config().Feishu.Enabled {
		t.Fatalf("reloaded config did not persist: %+v", reloaded.Config())
	}
}

func TestHubNotificationRoutes(t *testing.T) {
	dir := t.TempDir()
	hub, err := NewHub(filepath.Join(dir, "hub-state.json"), "", "1.0.5")
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	hub.SetDataDir(dir)
	hub.notifier.systemSend = func(title, message string, isErr bool) error { return nil }

	mux := http.NewServeMux()
	hub.RegisterRoutes(mux)

	// GET default config
	req := httptest.NewRequest(http.MethodGet, "/api/console/notifications", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/console/notifications status=%d body=%s", rec.Code, rec.Body.String())
	}

	// POST test system channel
	testReq := httptest.NewRequest(http.MethodPost, "/api/console/notifications/test", bytes.NewBufferString(`{"channel":"system"}`))
	testRec := httptest.NewRecorder()
	mux.ServeHTTP(testRec, testReq)
	if testRec.Code != http.StatusOK {
		t.Fatalf("POST /api/console/notifications/test status=%d body=%s", testRec.Code, testRec.Body.String())
	}
	var resp struct {
		Results []ChannelResult `json:"results"`
	}
	if err := json.Unmarshal(testRec.Body.Bytes(), &resp); err != nil || len(resp.Results) != 1 || !resp.Results[0].OK {
		t.Fatalf("unexpected test result: %s", testRec.Body.String())
	}
}
