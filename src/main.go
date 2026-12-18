package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "pack" {
		os.Exit(runPackCLI(args[1:]))
	}
	if len(args) > 0 && (args[0] == "--version" || args[0] == "version") {
		fmt.Println("Yousj Installer v" + installerVersion)
		return
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	p, err := readPayload(self)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	uninstall := false
	for _, a := range args {
		if a == "--uninstall" {
			uninstall = true
		}
	}
	if strings.Contains(strings.ToLower(filepath.Base(self)), "uninstall") {
		uninstall = true
	}
	if p != nil && len(p.zipData) > 0 && !uninstall {
		// Installer: user walks the wizard themselves (path, options,
		// overwrite old version). No silent background replacement.
		runGUI(modeInstall, p, "")
		return
	}
	if p != nil && uninstall {
		runGUI(modeUninstall, p, "")
		return
	}
	// Pack tool. An exe dragged onto this program arrives as an argument.
	prefill := ""
	if len(args) > 0 {
		if _, err := os.Stat(args[0]); err == nil {
			prefill = args[0]
		}
	}
	runGUI(modePack, nil, prefill)
}
