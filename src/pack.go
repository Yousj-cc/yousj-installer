package main

import (
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// pack builds an installer EXE from an app. Reuse is one command:
//
//	yousj-installer pack --name "My App" --exe app.exe --icon icon.png
//	yousj-installer pack --name "My App" --dir ./dist --exe app.exe --version 1.2.0
//
// Only name + icon change per app; no config file needed.
func runPackCLI(args []string) int {
	fs := flag.NewFlagSet("pack", flag.ContinueOnError)
	name := fs.String("name", "", "应用名")
	exe := fs.String("exe", "", "主程序 exe（文件，或 --dir 内的文件名）")
	dir := fs.String("dir", "", "整个应用目录（里面所有文件一起打包）")
	icon := fs.String("icon", "", "图标 png（欢迎页显示）")
	version := fs.String("version", "1.0.0", "版本号")
	publisher := fs.String("publisher", "Yousj", "发布者")
	out := fs.String("out", "", "输出安装包路径（默认 <name>-Setup-v<version>.exe）")
	base := fs.String("base", "", "基础安装引导 exe（默认用自己；跨平台打包时指向 Windows 版）")
	var dataDirs multiFlag
	fs.Var(&dataDirs, "data-dir", "保留数据的目录名（可多次，默认 YousjData）")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *exe == "" && fs.NArg() > 0 {
		*exe = fs.Arg(0)
	}
	if *exe == "" {
		fmt.Fprintln(os.Stderr, "用法: yousj-installer pack --name \"应用名\" --exe app.exe [--icon icon.png] [--version 1.0.0]")
		return 2
	}
	outPath, err := packApp(packOptions{
		Name: *name, Exe: *exe, Dir: *dir, Icon: *icon, Version: *version,
		Publisher: *publisher, Out: *out, Base: *base, DataDirs: dataDirs,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "打包失败：", err)
		return 1
	}
	st, _ := os.Stat(outPath)
	fmt.Printf("安装包已生成：%s（%.2f MB）\n", outPath, float64(st.Size())/1024/1024)
	return 0
}

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

type packOptions struct {
	Name, Exe, Dir, Icon, Version, Publisher, Out, Base string
	DataDirs                                            []string
}

func packApp(o packOptions) (string, error) {
	var files map[string]string
	exeName := filepath.Base(o.Exe)
	if o.Dir != "" {
		var err error
		files, err = collectDirFiles(o.Dir)
		if err != nil {
			return "", err
		}
		if _, ok := files[filepath.ToSlash(exeName)]; !ok {
			return "", fmt.Errorf("目录 %s 里没有主程序 %s", o.Dir, exeName)
		}
	} else {
		if _, err := os.Stat(o.Exe); err != nil {
			return "", fmt.Errorf("找不到主程序 %s", o.Exe)
		}
		files = map[string]string{exeName: o.Exe}
	}
	name := o.Name
	if name == "" {
		name = strings.TrimSuffix(exeName, filepath.Ext(exeName))
	}
	version := o.Version
	if version == "" {
		version = "1.0.0"
	}
	cfg := AppConfig{
		Name: name, Version: version, Exe: exeName, Publisher: o.Publisher,
		DataDirs: o.DataDirs,
	}
	if len(cfg.DataDirs) == 0 {
		cfg.DataDirs = []string{"YousjData"}
	}
	if o.Icon != "" {
		b, err := os.ReadFile(o.Icon)
		if err != nil {
			return "", fmt.Errorf("读图标失败：%v", err)
		}
		cfg.IconB64 = base64.StdEncoding.EncodeToString(b)
	}
	zipData, err := zipFiles(files)
	if err != nil {
		return "", err
	}
	basePath := o.Base
	if basePath == "" {
		self, err := os.Executable()
		if err != nil {
			return "", err
		}
		basePath = self
	}
	base, err := baseExeBytes(basePath)
	if err != nil {
		return "", err
	}
	out, err := appendPayload(base, zipData, cfg)
	if err != nil {
		return "", err
	}
	outPath := o.Out
	if outPath == "" {
		outPath = fmt.Sprintf("%s-Setup-v%s.exe", strings.ReplaceAll(name, " ", ""), version)
	}
	if err := os.WriteFile(outPath, out, 0o755); err != nil {
		return "", err
	}
	return outPath, nil
}
