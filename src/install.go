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
	// Upgrade while the old version is open: close it automatically and
	// start installing right away, never ask the user to close it manually.
	exeDest := filepath.Join(opts.Dir, filepath.FromSlash(p.cfg.Exe))
	if progress != nil {
		progress(0.01, "正在检查旧版本")
	}
	if n := closeRunningApp(exeDest) + closeRunningInDir(opts.Dir); n > 0 && progress != nil {
		progress(0.02, "已自动关闭旧版本，开始安装")
	}
	// Real byte progress across all payload files.
	var totalBytes int64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || strings.Contains(f.Name, "..") || isDataPath(f.Name, p.cfg.DataDirs) {
			continue
		}
		totalBytes += int64(f.UncompressedSize64)
	}
	var doneBytes int64
	report := func(status string) {
		if progress == nil {
			return
		}
		frac := 0.02
		if totalBytes > 0 {
			frac = 0.02 + 0.88*float64(doneBytes)/float64(totalBytes)
		}
		if frac > 0.90 {
			frac = 0.90
		}
		progress(frac, status)
	}
	var installed []string
	for _, f := range zr.File {
		rel := filepath.FromSlash(f.Name)
		if strings.Contains(f.Name, "..") {
			continue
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
		base := filepath.Base(f.Name)
		report("正在安装 " + base)
		err := extractOne(f, dest, func(n int64) {
			doneBytes += n
			report("正在安装 " + base)
		}, func(s string) { report(s) })
		if err != nil {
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

// extractOne streams one zip entry to dest (reporting real bytes written).
// If dest is locked by a still-running old version, it closes that process
// automatically and retries with visible status, giving up with a clear
// error after ~20s instead of silently hanging.
func extractOne(f *zip.File, dest string, onBytes func(int64), status func(string)) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	tmp := dest + ".yousj-tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return fmt.Errorf("写入 %s 失败：%v", filepath.Base(dest), err)
	}
	buf := make([]byte, 256*1024)
	for {
		n, rerr := rc.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				os.Remove(tmp)
				return fmt.Errorf("写入 %s 失败：%v", filepath.Base(dest), werr)
			}
			if onBytes != nil {
				onBytes(int64(n))
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			os.Remove(tmp)
			return rerr
		}
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	// Atomic replace via temp file. Failure is not only a running old
	// version: residual processes, antivirus scanning/locking the new EXE,
	// a read-only attribute, or a directory without write permission all
	// surface here. Handle each: auto-close residual processes, clear
	// read-only, rename the old file aside (Windows allows renaming even
	// a running EXE), retry while AV scans, then report the real error.
	os.Chmod(dest, 0o666) // clear read-only if present; ignore errors
	deadline := time.Now().Add(20 * time.Second)
	var lastErr error
	for {
		if err := os.Rename(tmp, dest); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if status != nil {
			status("文件被占用，正在自动关闭旧版并重试…")
		}
		closeRunningApp(dest)
		closeRunningInDir(filepath.Dir(dest))
		os.Chmod(dest, 0o666)
		if err := os.Rename(tmp, dest); err == nil {
			return nil
		} else {
			lastErr = err
		}
		aside := dest + ".yousj-old"
		os.Remove(aside)
		if err := os.Rename(dest, aside); err == nil {
			if err := os.Rename(tmp, dest); err == nil {
				os.Remove(aside) // best effort; a locked leftover is harmless
				return nil
			} else {
				lastErr = err
			}
			os.Rename(aside, dest) // roll back
		}
		if time.Now().After(deadline) {
			os.Remove(tmp)
			return fmt.Errorf("写入 %s 失败：%v。已自动关闭旧版并重试，仍失败多半是杀毒软件拦截或安装目录无写入权限，可点重试，或换个安装路径", filepath.Base(dest), lastErr)
		}
		time.Sleep(300 * time.Millisecond)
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
