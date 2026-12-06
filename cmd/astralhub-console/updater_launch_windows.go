//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	winDetachedProcess     = 0x00000008
	winCreateNewProcGroup  = 0x00000200
	winCreateNoWindow      = 0x08000000
	delayedInstallerScript = `$pids = @($env:ASTRALHUB_WAIT_PIDS -split ',' | Where-Object { $_ -match '^\d+$' } | ForEach-Object { [int]$_ }); ` +
		`for ($i = 0; $i -lt 60; $i++) { ` +
		`$alive = $false; foreach ($p in $pids) { if (Get-Process -Id $p -ErrorAction SilentlyContinue) { $alive = $true; break } }; ` +
		`if (-not $alive) { break }; Start-Sleep -Milliseconds 150 }; ` +
		`Start-Sleep -Milliseconds 250; ` +
		`Start-Process -FilePath $env:ASTRALHUB_INSTALLER_PATH -WorkingDirectory (Split-Path -Parent $env:ASTRALHUB_INSTALLER_PATH)`
)

func startInstallerAfterExit(installerPath string) error {
	waitPIDs := []string{strconv.Itoa(os.Getpid())}
	if rawParent := strings.TrimSpace(os.Getenv("ASTRALHUB_PARENT_PID")); rawParent != "" {
		if _, err := strconv.Atoi(rawParent); err == nil {
			waitPIDs = append(waitPIDs, rawParent)
		}
	} else if ppid := os.Getppid(); ppid > 0 {
		waitPIDs = append(waitPIDs, strconv.Itoa(ppid))
	}

	psExe := "powershell.exe"
	if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
		cand := filepath.Join(sysRoot, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if _, err := os.Stat(cand); err == nil {
			psExe = cand
		}
	}
	cmd := exec.Command(psExe, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", delayedInstallerScript)
	cmd.Dir = filepath.Dir(installerPath)
	cmd.Env = append(os.Environ(),
		"ASTRALHUB_INSTALLER_PATH="+installerPath,
		"ASTRALHUB_WAIT_PIDS="+strings.Join(waitPIDs, ","),
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: winCreateNoWindow | winCreateNewProcGroup | winDetachedProcess,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动更新引导进程失败：%w", err)
	}
	return nil
}
