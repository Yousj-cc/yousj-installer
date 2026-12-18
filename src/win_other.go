//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
)

// Non-Windows stubs so the pack CLI builds and runs anywhere (CI, Linux).
// The installer GUI itself targets Windows.

func createShortcut(folder, name, exePath string) error { return nil }
func removeShortcut(folder, name string)                {}
func registerUninstall(cfg AppConfig, dir string)       {}
func unregisterUninstall(name string)                   {}
func detectInstalled(name string) (string, string, bool) {
	return "", "", false
}
func setAutostart(name, exePath string, on bool) error { return nil }
func defaultInstallDir(name string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, name)
}
func scheduleSelfDelete(dir string, keepData bool) {}
func closeRunningApp(exePath string) int            { return 0 }
func closeRunningInDir(dir string) int              { return 0 }
func launchApp(exePath string) error {
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	return cmd.Start()
}
