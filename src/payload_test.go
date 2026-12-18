package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPackInstallUpgradeUninstall(t *testing.T) {
	tmp := t.TempDir()
	appExe := filepath.Join(tmp, "MyApp.exe")
	os.WriteFile(appExe, []byte("MZ-fake-v1"), 0o755)
	base := filepath.Join(tmp, "base.exe")
	os.WriteFile(base, []byte("MZ-base-installer"), 0o755)
	out := filepath.Join(tmp, "MyApp-Setup.exe")
	if _, err := packApp(packOptions{
		Name: "My App", Exe: appExe, Version: "1.0.0", Base: base, Out: out,
	}); err != nil {
		t.Fatal(err)
	}
	p, err := readPayload(out)
	if err != nil || p == nil {
		t.Fatalf("payload: %v %v", p, err)
	}
	if p.cfg.Name != "My App" || p.cfg.Exe != "MyApp.exe" {
		t.Fatalf("cfg %+v", p.cfg)
	}
	installDir := filepath.Join(tmp, "installed")
	if err := installPayload(p, InstallOptions{Dir: installDir}, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(installDir, "MyApp.exe")); string(b) != "MZ-fake-v1" {
		t.Fatalf("installed exe %q", b)
	}
	// user data appears after install
	save := filepath.Join(installDir, "YousjData", "saves", "world", "level.dat")
	os.MkdirAll(filepath.Dir(save), 0o755)
	os.WriteFile(save, []byte("save-data"), 0o644)

	// upgrade v2 overwrites exe, preserves data
	os.WriteFile(appExe, []byte("MZ-fake-v2"), 0o755)
	out2 := filepath.Join(tmp, "MyApp-Setup2.exe")
	packApp(packOptions{Name: "My App", Exe: appExe, Version: "2.0.0", Base: base, Out: out2})
	p2, _ := readPayload(out2)
	if err := installPayload(p2, InstallOptions{Dir: installDir}, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(installDir, "MyApp.exe")); string(b) != "MZ-fake-v2" {
		t.Fatalf("upgraded exe %q", b)
	}
	if b, _ := os.ReadFile(save); string(b) != "save-data" {
		t.Fatalf("save lost on upgrade: %q", b)
	}
	// uninstall keep data
	if err := uninstallApp(p2.cfg, installDir, true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(installDir, "MyApp.exe")); !os.IsNotExist(err) {
		t.Fatal("exe should be removed")
	}
	if b, _ := os.ReadFile(save); string(b) != "save-data" {
		t.Fatalf("save lost on uninstall-keep: %q", b)
	}
}
