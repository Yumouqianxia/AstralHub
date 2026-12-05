package console

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"astralhub.local/astralhub/internal/config"
)

type Companion struct {
	hub       *Hub
	url       string
	hubURL    string
	client    *http.Client
	mu        sync.Mutex
	session   string
	lastLogID string
}

type companionSnapshot struct {
	HubURL  string              `json:"hubUrl"`
	Version string              `json:"version"`
	Session string              `json:"session"`
	Config  config.GlobalConfig `json:"config"`
	Logs    []struct {
		ID    string `json:"id"`
		Level string `json:"level"`
		Text  string `json:"text"`
	} `json:"logs"`
}

func NewCompanion(hub *Hub, url, hubURL string) *Companion {
	return &Companion{
		hub: hub, url: url, hubURL: hubURL,
		client: &http.Client{Timeout: 900 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
}

func (c *Companion) Run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		c.mu.Lock()
		snap, err := c.request(ctx, http.MethodGet, "/v1/astralhub?after="+url.QueryEscape(c.lastLogID)+"&session="+url.QueryEscape(c.session), nil)
		if err == nil {
			c.apply(snap)
		} else {
			c.hub.mu.Lock()
			c.hub.companionReady = false
			c.hub.companionVer = ""
			c.hub.lastEngineSeen = time.Time{}
			c.hub.mu.Unlock()
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (c *Companion) request(ctx context.Context, method, path string, body []byte) (companionSnapshot, error) {
	var snap companionSnapshot
	req, err := http.NewRequestWithContext(ctx, method, c.url+path, bytes.NewReader(body))
	if err != nil {
		return snap, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return snap, fmt.Errorf("鸣潮 Companion 未连接")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&failure)
		if failure.Error != "" {
			return snap, fmt.Errorf("鸣潮 Companion：%s", failure.Error)
		}
		return snap, fmt.Errorf("鸣潮 Companion 桥接未就绪（HTTP %d）", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&snap); err != nil {
		return snap, err
	}
	if snap.HubURL != c.hubURL || snap.Version == "" || snap.Session == "" {
		return snap, fmt.Errorf("鸣潮 Companion 未转发到当前星枢地址")
	}
	return snap, nil
}

func (c *Companion) apply(snap companionSnapshot) {
	c.hub.mu.Lock()
	defer c.hub.mu.Unlock()
	c.hub.companionReady = true
	c.hub.companionVer = snap.Version
	snap.Config.Normalize()
	c.hub.state.Global.GlobalConfig = snap.Config
	if c.session != snap.Session {
		c.session = snap.Session
		c.lastLogID = ""
	}
	for _, entry := range snap.Logs {
		c.hub.addLogLocked(entry.Level, "[鸣潮] "+entry.Text)
		c.lastLogID = entry.ID
	}
}

func (c *Companion) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PATCH /api/console/wuwa/config", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
		if err != nil {
			writeConsoleJSON(w, http.StatusBadRequest, map[string]string{"error": "设置内容过大"})
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		// Verify the destination before sending changes to a Companion on this port.
		if _, err := c.request(r.Context(), http.MethodGet, "/v1/astralhub", nil); err != nil {
			writeConsoleJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		snap, err := c.request(r.Context(), http.MethodPatch, "/v1/astralhub/config", body)
		if err != nil {
			writeConsoleJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		c.apply(snap)
		writeConsoleJSON(w, http.StatusOK, snap.Config)
	})
}
