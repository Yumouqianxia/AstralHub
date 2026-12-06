//go:build !windows

package main

import (
	"os/exec"
	"path/filepath"
)

func startInstallerAfterExit(installerPath string) error {
	cmd := exec.Command(installerPath)
	cmd.Dir = filepath.Dir(installerPath)
	return cmd.Start()
}
