# Yousj Installer

咱们自己的安装引导，完全自研。原生 Windows 窗口、无白框，夜城黑黄液态玻璃，高 DPI 清晰。

## 两个角色，一个程序

- **打包工具**：`yousj-installer.exe` 直接打开是打包界面；把应用 exe 拖到它图标上自动填好，点打包生成安装包
- **安装包**：打包生成的 `Xxx-Setup-vX.Y.Z.exe`，用户走安装流程：欢迎页 → 选安装路径 → 选项打勾（桌面快捷方式默认勾、开始菜单、开机自启）→ 安装进度 → 完成页立即运行

快捷方式由安装引导自己创建，应用本身没这功能也行。带卸载程序 + 控制面板卸载项，卸载默认保留用户数据。检测到已装版本自动覆盖升级，原路径、数据目录不动。

## 一条命令打包任意应用

```bat
yousj-installer pack --name "My App" --exe app.exe --icon icon.png --version 1.0.0
yousj-installer pack --name "My App" --dir ./dist --exe app.exe --version 1.2.0
```

只改名字和图标，不用写配置文件。`--data-dir` 指定升级/卸载时保留的数据目录（默认 `YousjData`，可多次）。

## 构建

```bash
./build.sh   # 交叉编译 Windows EXE（mingw + Go/Gio）
```

联系：yousj@yousj.cc

## License

MIT + NO CLAUDE License (MITNC-1.0) — see [LICENSE](LICENSE). No Claude / Anthropic use permitted.
