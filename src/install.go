package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type InstallOptions struct {
	Dir          string
	Desktop      bool
	StartMenu    bool
	Autostart    bool
	LaunchAfter  bool
}

type installManifest struct {
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Exe       string   `json:"exe"`
	Files     []string `json:"files"` // relative paths installed (for uninstall)
	DataDirs  []string `json:"dataDirs,omitempty"`
	Installed string   `json:"installed"`
}

const manifestName = ".yousj-install.json"

// isDataPath reports whether a relative path lives inside a preserved data
// dir. Such paths are never overwritten or deleted by install/upgrade.
func isDataPath(rel string, dataDirs []string) bool {
	rel = filepath.ToSlash(rel)
	for _, d := range dataDirs {
		d = strings.Trim(filepath.ToSlash(d), "/")
		if d == "" {
			continue
		}
		if rel == d || strings.HasPrefix(rel, d+"/") {
			return true
		}
	}
	return false
}

// installPayload extracts the payload zip into opts.Dir. Existing files are
// overwritten (upgrade), data dirs are left untouched, and files that only
// exist in the old install (saves, mods, settings) are never deleted.
// progress receives 0..1 and a status line.
func installPayload(p *payload, opts InstallOptions, progress func(float64, string)) error {
	if err := os.MkdirAll(opts.Dir, 0o755); err != nil {
		return fmt.Errorf("创建安装目录失败：%v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(p.zipData), int64(len(p.zipData)))
	if err != nil {
		return fmt.Errorf("安装包数据打不开：%v", err)
	}
	var installed []string
	total := len(zr.File)
	for i, f := range zr.File {
		rel := filepath.FromSlash(f.Name)
		if strings.Contains(f.Name, "..") {
			continue
		}
		if progress != nil {
			progress(float64(i)/float64(max(total, 1)), "正在安装 "+filepath.Base(f.Name))
		}
		if f.FileInfo().IsDir() {
			os.MkdirAll(filepath.Join(opts.Dir, rel), 0o755)
			continue
		}
		if isDataPath(f.Name, p.cfg.DataDirs) {
			continue // never touch user data
		}
		dest := filepath.Join(opts.Dir, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := extractOne(f, dest); err != nil {
			return err
		}
		installed = append(installed, filepath.ToSlash(rel))
	}
	// Uninstaller: this same binary, config-only payload, in the install dir.
	if progress != nil {
		progress(0.92, "正在创建卸载程序")
	}
	if err := writeUninstaller(p.cfg, opts.Dir); err != nil {
		return err
	}
	man := installManifest{
		Name: p.cfg.Name, Version: p.cfg.Version, Exe: p.cfg.Exe,
		Files: installed, DataDirs: p.cfg.DataDirs,
		Installed: time.Now().Format("2006-01-02 15:04:05"),
	}
	mb, _ := json.MarshalIndent(man, "", "  ")
	os.WriteFile(filepath.Join(opts.Dir, manifestName), mb, 0o644)

	exePath := filepath.Join(opts.Dir, filepath.FromSlash(p.cfg.Exe))
	if progress != nil {
		progress(0.96, "正在创建快捷方式")
	}
	if opts.Desktop {
		if err := createShortcut("Desktop", p.cfg.Name, exePath); err != nil {
			return err
		}
	}
	if opts.StartMenu {
		if err := createShortcut("Programs", p.cfg.Name, exePath); err != nil {
			return err
		}
	}
	if opts.Autostart {
		if err := setAutostart(p.cfg.Name, exePath, true); err != nil {
			return err
		}
	}
	registerUninstall(p.cfg, opts.Dir)
	if progress != nil {
		progress(1, "安装完成")
	}
	return nil
}

// extractOne writes one zip entry, retrying while the old version's EXE is
// still locked (upgrade while the app is closing).
func extractOne(f *zip.File, dest string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		tmp := dest + ".yousj-tmp"
		if err := os.WriteFile(tmp, data, 0o755); err == nil {
			if err := os.Rename(tmp, dest); err == nil {
				return nil
			}
			os.Remove(tmp)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("写入 %s 失败，旧版本可能还在运行，先关掉它再装", filepath.Base(dest))
		}
		time.Sleep(400 * time.Millisecond)
	}
}

func writeUninstaller(cfg AppConfig, dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	base, err := baseExeBytes(self)
	if err != nil {
		return err
	}
	emptyZip, err := zipFiles(map[string]string{})
	if err != nil {
		return err
	}
	out, err := appendPayload(base, emptyZip, cfg)
	if err != nil {
		return err
	}
	dest := filepath.Join(dir, "uninstall.exe")
	if samePath(self, dest) {
		return nil
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		tmp := dest + ".yousj-tmp"
		if err := os.WriteFile(tmp, out, 0o755); err == nil {
			if err := os.Rename(tmp, dest); err == nil {
				return nil
			}
			os.Remove(tmp)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("创建卸载程序失败")
		}
		time.Sleep(400 * time.Millisecond)
	}
}

func samePath(a, b string) bool {
	aa, e1 := filepath.Abs(a)
	bb, e2 := filepath.Abs(b)
	return e1 == nil && e2 == nil && strings.EqualFold(aa, bb)
}

// uninstallApp removes installed files. keepData=true preserves data dirs
// (saves/mods/settings) and any files not in the manifest.
func uninstallApp(cfg AppConfig, dir string, keepData bool, progress func(float64, string)) error {
	var man installManifest
	if b, err := os.ReadFile(filepath.Join(dir, manifestName)); err == nil {
		json.Unmarshal(b, &man)
	}
	files := man.Files
	if len(files) == 0 && cfg.Exe != "" {
		files = []string{cfg.Exe}
	}
	for i, rel := range files {
		if progress != nil {
			progress(float64(i)/float64(max(len(files), 1)), "正在删除 "+filepath.Base(rel))
		}
		if keepData && isDataPath(rel, cfg.DataDirs) {
			continue
		}
		os.Remove(filepath.Join(dir, filepath.FromSlash(rel)))
	}
	removeShortcut("Desktop", cfg.Name)
	removeShortcut("Programs", cfg.Name)
	setAutostart(cfg.Name, "", false)
	unregisterUninstall(cfg.Name)
	os.Remove(filepath.Join(dir, manifestName))
	if !keepData {
		for _, d := range cfg.DataDirs {
			os.RemoveAll(filepath.Join(dir, filepath.FromSlash(d)))
		}
		// remove the whole folder if nothing foreign remains
		os.Remove(dir)
	} else {
		// clean now-empty subdirs, keep data
		removeEmptyDirs(dir, cfg.DataDirs)
	}
	if progress != nil {
		progress(1, "卸载完成")
	}
	// Self-delete the uninstaller on Windows via a delayed helper is complex;
	// leave uninstall.exe when data is kept, schedule delete otherwise.
	scheduleSelfDelete(dir, keepData)
	return nil
}

func removeEmptyDirs(root string, keep []string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || isDataPath(e.Name(), keep) {
			continue
		}
		removeEmptyDirs(filepath.Join(root, e.Name()), keep)
		os.Remove(filepath.Join(root, e.Name())) // only succeeds when empty
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
