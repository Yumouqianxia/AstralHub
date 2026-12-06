package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type bundledPlugin struct {
	Path      string
	Filename  string
	PackageID string
	Version   string
	Name      string
}

type yottaPluginView struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Version         string `json:"version"`
	Enabled         bool   `json:"enabled"`
	Loaded          bool   `json:"loaded"`
	RestartRequired bool   `json:"restartRequired"`
}

func resolveBundledPluginsDir() string {
	if explicit := strings.TrimSpace(os.Getenv("ASTRALHUB_BUNDLED_PLUGINS_DIR")); explicit != "" {
		if info, err := os.Stat(explicit); err == nil && info.IsDir() {
			return explicit
		}
		return ""
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		for _, cand := range []string{
			filepath.Join(exeDir, "plugins"),
			filepath.Join(exeDir, "resources", "plugins"),
		} {
			if info, statErr := os.Stat(cand); statErr == nil && info.IsDir() {
				return cand
			}
		}
	}
	return ""
}

func inspectBundledYNP(path string) (bundledPlugin, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return bundledPlugin{}, err
	}
	defer zr.Close()

	var (
		pkgID   string
		pkgVer  string
		pkgName string
	)
	for _, f := range zr.File {
		switch f.Name {
		case "yotta-node-package.json":
			rc, err := f.Open()
			if err != nil {
				return bundledPlugin{}, err
			}
			var doc struct {
				PackageID      string `json:"packageId"`
				PackageVersion string `json:"packageVersion"`
			}
			decErr := json.NewDecoder(io.LimitReader(rc, 2<<20)).Decode(&doc)
			_ = rc.Close()
			if decErr != nil {
				return bundledPlugin{}, fmt.Errorf("parse yotta-node-package.json: %w", decErr)
			}
			pkgID = strings.TrimSpace(doc.PackageID)
			pkgVer = strings.TrimSpace(doc.PackageVersion)
		case "yotta-plugin.json":
			rc, err := f.Open()
			if err != nil {
				continue
			}
			var desc struct {
				Name string `json:"name"`
			}
			if json.NewDecoder(io.LimitReader(rc, 1<<20)).Decode(&desc) == nil {
				pkgName = strings.TrimSpace(desc.Name)
			}
			_ = rc.Close()
		}
	}
	if pkgID == "" || pkgVer == "" {
		return bundledPlugin{}, errors.New("missing packageId or packageVersion in yotta-node-package.json")
	}
	if pkgName == "" {
		pkgName = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	return bundledPlugin{
		Path:      path,
		Filename:  filepath.Base(path),
		PackageID: pkgID,
		Version:   pkgVer,
		Name:      pkgName,
	}, nil
}

func discoverBundledPlugins(dir string) []bundledPlugin {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(ent.Name()), ".ynp") {
			names = append(names, ent.Name())
		}
	}
	sort.Strings(names)
	// Deduplicate by PackageID, keeping the highest version if multiple .ynp exist for the same plugin.
	byID := map[string]bundledPlugin{}
	for _, name := range names {
		full := filepath.Join(dir, name)
		bp, err := inspectBundledYNP(full)
		if err != nil {
			continue
		}
		if prev, exists := byID[bp.PackageID]; !exists || compareSemver(bp.Version, prev.Version) > 0 {
			byID[bp.PackageID] = bp
		}
	}
	out := make([]bundledPlugin, 0, len(byID))
	for _, bp := range byID {
		out = append(out, bp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PackageID < out[j].PackageID })
	return out
}

type provisionSummary struct {
	Imported  []bundledPlugin
	Restarted bool
}

func listEnginePlugins(ctx context.Context, client *http.Client, baseURL string) ([]yottaPluginView, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/v1/plugins", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET /v1/plugins returned HTTP %d", resp.StatusCode)
	}
	var body struct {
		Plugins []yottaPluginView `json:"plugins"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&body); err != nil {
		return nil, err
	}
	return body.Plugins, nil
}

func importEnginePluginPath(ctx context.Context, client *http.Client, baseURL, diskPath string) error {
	payload, _ := json.Marshal(map[string]string{"path": diskPath})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+"/v1/plugins/import", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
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
		return fmt.Errorf("POST /v1/plugins/import returned HTTP %d", resp.StatusCode)
	}
	return nil
}

// ensureBundledPlugins inspects the bundled plugins directory, installs any missing or older
// built-in foundation plugins (such as PP-OCRv6), and restarts the managed Yotta engine once if needed.
func ensureBundledPlugins(
	ctx context.Context,
	baseURL string,
	pluginsDir string,
	restartFn func(context.Context) error,
	logFn func(level, msg string),
) (provisionSummary, error) {
	var summary provisionSummary
	bundled := discoverBundledPlugins(pluginsDir)
	if len(bundled) == 0 {
		return summary, nil
	}

	client := &http.Client{Timeout: 90 * time.Second}
	installedList, err := listEnginePlugins(ctx, client, baseURL)
	if err != nil {
		return summary, err
	}
	installedByID := make(map[string]yottaPluginView, len(installedList))
	for _, p := range installedList {
		installedByID[p.ID] = p
	}

	needsRestart := false
	for _, bp := range bundled {
		cur, exists := installedByID[bp.PackageID]
		if exists && compareSemver(cur.Version, bp.Version) >= 0 {
			if cur.Enabled && !cur.Loaded && cur.RestartRequired {
				needsRestart = true
			}
			continue
		}
		action := "安装"
		if exists {
			action = fmt.Sprintf("升级（v%s → v%s）", cur.Version, bp.Version)
		}
		if logFn != nil {
			logFn("info", fmt.Sprintf("正在自动%s内置基础插件「%s」v%s…", action, bp.Name, bp.Version))
		}
		if err := importEnginePluginPath(ctx, client, baseURL, bp.Path); err != nil {
			if logFn != nil {
				logFn("warn", fmt.Sprintf("自动装载内置插件「%s」失败：%v", bp.Name, err))
			}
			return summary, err
		}
		summary.Imported = append(summary.Imported, bp)
		needsRestart = true
	}

	if !needsRestart {
		return summary, nil
	}

	if restartFn != nil {
		if err := restartFn(ctx); err != nil {
			if logFn != nil {
				logFn("warn", fmt.Sprintf("内置基础插件已导入，但自动重载引擎失败（%v），请重启星枢生效", err))
			}
			return summary, err
		}
		summary.Restarted = true
	}

	if logFn != nil && len(summary.Imported) > 0 {
		names := make([]string, 0, len(summary.Imported))
		for _, bp := range summary.Imported {
			names = append(names, fmt.Sprintf("%s v%s", bp.Name, bp.Version))
		}
		logFn("info", "已自动装载内置基础插件："+strings.Join(names, "、")+"（已就绪）")
	}
	return summary, nil
}
