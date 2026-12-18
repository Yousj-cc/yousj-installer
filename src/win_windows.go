//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Shortcuts are created by the installer itself (the app needs no such
// feature). Paths travel via environment variables and the PowerShell
// script is pure ASCII, so Chinese paths cannot garble.
func createShortcut(folder, name, exePath string) error {
	script := `$ErrorActionPreference='Stop';` +
		`$dir=[Environment]::GetFolderPath($env:YOUSJ_FOLDER);` +
		`if(-not $dir){throw 'folder not found'};` +
		`$lnk=Join-Path $dir ($env:YOUSJ_NAME+'.lnk');` +
		`$ws=New-Object -ComObject WScript.Shell;` +
		`$sc=$ws.CreateShortcut($lnk);` +
		`$sc.TargetPath=$env:YOUSJ_EXE;` +
		`$sc.WorkingDirectory=[IO.Path]::GetDirectoryName($env:YOUSJ_EXE);` +
		`$sc.IconLocation=$env:YOUSJ_EXE+',0';` +
		`$sc.Description=$env:YOUSJ_NAME;` +
		`$sc.Save()`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.Env = append(os.Environ(),
		"YOUSJ_FOLDER="+folder, "YOUSJ_NAME="+name, "YOUSJ_EXE="+exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("创建快捷方式失败：%s", strings.TrimSpace(string(out)))
	}
	return nil
}

func removeShortcut(folder, name string) {
	script := `$dir=[Environment]::GetFolderPath($env:YOUSJ_FOLDER);` +
		`if($dir){Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $dir ($env:YOUSJ_NAME+'.lnk'))}`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.Env = append(os.Environ(), "YOUSJ_FOLDER="+folder, "YOUSJ_NAME="+name)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Run()
}

const uninstallKeyRoot = `Software\Microsoft\Windows\CurrentVersion\Uninstall\`

func registerUninstall(cfg AppConfig, dir string) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKeyRoot+cfg.Name, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	pub := cfg.Publisher
	if pub == "" {
		pub = "Yousj"
	}
	k.SetStringValue("DisplayName", cfg.Name)
	k.SetStringValue("DisplayVersion", cfg.Version)
	k.SetStringValue("Publisher", pub)
	k.SetStringValue("InstallLocation", dir)
	k.SetStringValue("UninstallString", `"`+filepath.Join(dir, "uninstall.exe")+`" --uninstall`)
	k.SetStringValue("DisplayIcon", filepath.Join(dir, filepath.FromSlash(cfg.Exe)))
	k.SetDWordValue("NoModify", 1)
	k.SetDWordValue("NoRepair", 1)
}

func unregisterUninstall(name string) {
	registry.DeleteKey(registry.CURRENT_USER, uninstallKeyRoot+name)
}

// detectInstalled returns install dir + version of an existing install.
func detectInstalled(name string) (string, string, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, uninstallKeyRoot+name, registry.QUERY_VALUE)
	if err != nil {
		return "", "", false
	}
	defer k.Close()
	dir, _, err1 := k.GetStringValue("InstallLocation")
	ver, _, _ := k.GetStringValue("DisplayVersion")
	if err1 != nil || dir == "" {
		return "", "", false
	}
	if _, err := os.Stat(dir); err != nil {
		return "", "", false
	}
	return dir, ver, true
}

func setAutostart(name, exePath string, on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if on {
		return k.SetStringValue(name, `"`+exePath+`"`)
	}
	k.DeleteValue(name)
	return nil
}

func defaultInstallDir(name string) string {
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "Programs", name)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, name)
}

func scheduleSelfDelete(dir string, keepData bool) {
	self, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Base(self), "uninstall.exe") {
		return
	}
	// Delayed delete of the running uninstaller (and folder if empty).
	script := `Start-Sleep -Milliseconds 800; Remove-Item -Force -ErrorAction SilentlyContinue $env:YOUSJ_SELF; ` +
		`Remove-Item -Force -ErrorAction SilentlyContinue $env:YOUSJ_DIR`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.Env = append(os.Environ(), "YOUSJ_SELF="+self, "YOUSJ_DIR="+dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Start()
}

// runningPIDs returns PIDs whose image path is exactly exePath
// (the old version installed at the target location), excluding ourselves.
func runningPIDs(exePath string) []uint32 {
	target, err := filepath.Abs(exePath)
	if err != nil {
		target = exePath
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil
	}
	self := uint32(os.Getpid())
	base := filepath.Base(target)
	var pids []uint32
	for {
		if entry.ProcessID != self && entry.ProcessID != 0 {
			name := windows.UTF16ToString(entry.ExeFile[:])
			if strings.EqualFold(name, base) {
				if img := processImagePath(entry.ProcessID); img != "" && strings.EqualFold(img, target) {
					pids = append(pids, entry.ProcessID)
				}
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return pids
}

func processImagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

// closeRunningInDir terminates any residual process running an EXE from
// inside dir (old version helpers, a lingering uninstaller, a windowless
// leftover), excluding ourselves. Returns how many were closed.
func closeRunningInDir(dir string) int {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	prefix := strings.ToLower(abs) + `\`
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return 0
	}
	self := uint32(os.Getpid())
	closed := 0
	for {
		if entry.ProcessID != self && entry.ProcessID != 0 {
			if img := processImagePath(entry.ProcessID); img != "" &&
				strings.HasPrefix(strings.ToLower(img), prefix) {
				if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, entry.ProcessID); err == nil {
					if err := windows.TerminateProcess(h, 0); err == nil {
						closed++
					}
					windows.CloseHandle(h)
				}
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	if closed > 0 {
		time.Sleep(300 * time.Millisecond)
	}
	return closed
}

// closeRunningApp automatically terminates the old version running from
// exePath so an upgrade can overwrite it without asking the user to close
// anything. Returns how many processes were closed. Waits until they are
// actually gone (max ~5s) so the file lock is released before we write.
func closeRunningApp(exePath string) int {
	pids := runningPIDs(exePath)
	if len(pids) == 0 {
		return 0
	}
	closed := 0
	for _, pid := range pids {
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
		if err != nil {
			continue
		}
		if err := windows.TerminateProcess(h, 0); err == nil {
			closed++
		}
		windows.CloseHandle(h)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(runningPIDs(exePath)) == 0 {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	return closed
}

func launchApp(exePath string) error {
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	return cmd.Start()
}
