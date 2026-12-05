package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// GlobalConfig mirrors ok-ww's unified global config tabs (Game Hotkey,
// Character Config, Monthly Card / Recovery, and Background Trigger toggles).
type GlobalConfig struct {
	// Game Hotkeys
	ResonanceKey  string `json:"resonanceKey"`
	EchoKey       string `json:"echoKey"`
	LiberationKey string `json:"liberationKey"`
	ToolKey       string `json:"toolKey"`
	GuidebookKey  string `json:"guidebookKey"`
	BagKey        string `json:"bagKey"`
	DodgeKey      string `json:"dodgeKey"`

	// Character Config (ok-ww Character Config tab)
	SuomingDPS    bool `json:"suomingDps"`
	ChisaDPS      bool `json:"chisaDps"`
	IunoC6        bool `json:"iunoC6"`
	UseLiberation bool `json:"useLiberation"`

	// Protection & Recovery
	CheckMonthlyCard bool `json:"checkMonthlyCard"`
	MonthlyCardHour  int  `json:"monthlyCardHour"`
	MaxReviveRetries int  `json:"maxReviveRetries"`

	// Phase 2 Background Trigger defaults
	TriggerAutoCombat bool `json:"triggerAutoCombat"`
	TriggerAutoPick   bool `json:"triggerAutoPick"`
	TriggerSkipDialog bool `json:"triggerSkipDialog"`
	TriggerAutoLogin  bool `json:"triggerAutoLogin"`
	TriggerFastTravel bool `json:"triggerFastTravel"`
}

func DefaultGlobalConfig() GlobalConfig {
	return GlobalConfig{
		ResonanceKey:      "e",
		EchoKey:           "q",
		LiberationKey:     "r",
		ToolKey:           "t",
		GuidebookKey:      "f2",
		BagKey:            "b",
		DodgeKey:          "shift",
		SuomingDPS:        false,
		ChisaDPS:          false,
		IunoC6:            false,
		UseLiberation:     true,
		CheckMonthlyCard:  true,
		MonthlyCardHour:   4,
		MaxReviveRetries:  3,
		TriggerAutoCombat: false,
		TriggerAutoPick:   true,
		TriggerSkipDialog: true,
		TriggerAutoLogin:  true,
		TriggerFastTravel: false,
	}
}

func (c *GlobalConfig) Normalize() {
	def := DefaultGlobalConfig()
	normKey := func(v, fallback string) string {
		s := strings.ToLower(strings.TrimSpace(v))
		if s == "" || len(s) > 16 {
			return fallback
		}
		return s
	}
	c.ResonanceKey = normKey(c.ResonanceKey, def.ResonanceKey)
	c.EchoKey = normKey(c.EchoKey, def.EchoKey)
	c.LiberationKey = normKey(c.LiberationKey, def.LiberationKey)
	c.ToolKey = normKey(c.ToolKey, def.ToolKey)
	c.GuidebookKey = normKey(c.GuidebookKey, def.GuidebookKey)
	c.BagKey = normKey(c.BagKey, def.BagKey)
	c.DodgeKey = normKey(c.DodgeKey, def.DodgeKey)
	if c.MonthlyCardHour < 0 || c.MonthlyCardHour > 23 {
		c.MonthlyCardHour = def.MonthlyCardHour
	}
	if c.MaxReviveRetries < 0 || c.MaxReviveRetries > 10 {
		c.MaxReviveRetries = def.MaxReviveRetries
	}
}

func DefaultConfigPath() string {
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		return filepath.Join(appData, "Yotta", "wuwa-global-config.json")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".yotta", "wuwa-global-config.json")
	}
	return filepath.Join(os.TempDir(), "wuwa-global-config.json")
}

func LoadFile(path string) (GlobalConfig, error) {
	cfg := DefaultGlobalConfig()
	if strings.TrimSpace(path) == "" {
		path = DefaultConfigPath()
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return DefaultGlobalConfig(), err
	}
	cfg.Normalize()
	return cfg, nil
}
