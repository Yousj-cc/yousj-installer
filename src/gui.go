package main

// Native Gio window, frameless, night-city black/amber liquid-glass look.
// No local HTTP server, no browser/WebView shell.

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

//go:embed font-sc.otf
var fontSC []byte

//go:embed logo.png
var logoPNG []byte

var (
	colBG     = color.NRGBA{0x13, 0x12, 0x09, 0xff}
	colCard   = color.NRGBA{0x1c, 0x1a, 0x12, 0xff}
	colGlass  = color.NRGBA{0x2a, 0x26, 0x18, 0xff}
	colAmber  = color.NRGBA{0xf0, 0xb4, 0x29, 0xff}
	colCream  = color.NRGBA{0xf5, 0xef, 0xe0, 0xff}
	colMuted  = color.NRGBA{0xa8, 0xa0, 0x8a, 0xff}
	colLine   = color.NRGBA{0x33, 0x2e, 0x1d, 0xff}
	colDarkTx = color.NRGBA{0x1a, 0x16, 0x05, 0xff}
)

type mode int

const (
	modePack mode = iota
	modeInstall
	modeUninstall
)

type gui struct {
	win  *app.Window
	th   *material.Theme
	mode mode
	p    *payload

	winBtn [2]widget.Clickable
	drag   widget.Clickable

	// installer state
	step        int // 0 welcome, 1 path, 2 options, 3 progress, 4 done
	pathEd      widget.Editor
	desktop     widget.Bool
	startMenu   widget.Bool
	autostart   widget.Bool
	launchNow   widget.Bool
	nextBtn     widget.Clickable
	backBtn     widget.Clickable
	finishBtn   widget.Clickable
	retryBtn    widget.Clickable
	existingDir string
	existingVer string
	upgrade     bool

	// uninstall state
	keepData widget.Bool

	// pack tool state
	packName, packExe, packIcon, packVer widget.Editor
	packBtn                              widget.Clickable
	packMsg                              string

	progress atomic.Value // float64
	status   atomic.Value // string
	errMsg   atomic.Value // string
	done     atomic.Bool
}

func runGUI(m mode, p *payload, prefillExe string) {
	go func() {
		title := "Yousj Installer"
		if p != nil {
			title = p.cfg.Name + " 安装"
			if m == modeUninstall {
				title = "卸载 " + p.cfg.Name
			}
		}
		w := new(app.Window)
		w.Option(app.Title(title), app.Size(unit.Dp(760), unit.Dp(540)),
			app.MinSize(unit.Dp(640), unit.Dp(460)), app.Decorated(false))
		g := newGUI(w, m, p, prefillExe)
		go func() {
			for {
				time.Sleep(120 * time.Millisecond)
				w.Invalidate()
			}
		}()
		var ops op.Ops
		for {
			switch e := w.Event().(type) {
			case app.DestroyEvent:
				os.Exit(0)
			case app.FrameEvent:
				gtx := app.NewContext(&ops, e)
				g.frame(gtx)
				e.Frame(gtx.Ops)
			}
		}
	}()
	app.Main()
}

func newGUI(w *app.Window, m mode, p *payload, prefillExe string) *gui {
	th := material.NewTheme()
	if face, err := opentype.Parse(fontSC); err == nil {
		th.Shaper = text.NewShaper(text.WithCollection([]font.FontFace{{Font: font.Font{Typeface: "SC"}, Face: face}}))
		th.Face = "SC"
	}
	th.Palette.Bg = colBG
	th.Palette.Fg = colCream
	th.Palette.ContrastBg = colAmber
	th.Palette.ContrastFg = colDarkTx
	g := &gui{win: w, th: th, mode: m, p: p}
	g.progress.Store(0.0)
	g.status.Store("")
	g.errMsg.Store("")
	g.desktop.Value = true
	g.startMenu.Value = true
	g.launchNow.Value = true
	g.keepData.Value = true
	g.pathEd.SingleLine = true
	if p != nil {
		dir, ver, ok := detectInstalled(p.cfg.Name)
		if ok {
			g.existingDir, g.existingVer, g.upgrade = dir, ver, true
			g.pathEd.SetText(dir)
		} else {
			g.pathEd.SetText(defaultInstallDir(p.cfg.Name))
		}
	}
	for _, ed := range []*widget.Editor{&g.packName, &g.packExe, &g.packIcon, &g.packVer} {
		ed.SingleLine = true
	}
	g.packVer.SetText("1.0.0")
	if prefillExe != "" {
		g.packExe.SetText(prefillExe)
		base := filepath.Base(prefillExe)
		g.packName.SetText(strings.TrimSuffix(base, filepath.Ext(base)))
	}
	return g
}

func (g *gui) label(gtx layout.Context, size float32, c color.NRGBA, s string) layout.Dimensions {
	l := material.Label(g.th, unit.Sp(size), s)
	l.Color = c
	return l.Layout(gtx)
}

func (g *gui) btn(gtx layout.Context, click *widget.Clickable, s string, primary bool) layout.Dimensions {
	b := material.Button(g.th, click, s)
	b.TextSize = unit.Sp(15)
	b.CornerRadius = unit.Dp(12)
	b.Inset = layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(10), Left: unit.Dp(22), Right: unit.Dp(22)}
	if primary {
		b.Background = colAmber
		b.Color = colDarkTx
	} else {
		b.Background = colGlass
		b.Color = colCream
	}
	return b.Layout(gtx)
}

func (g *gui) editor(gtx layout.Context, ed *widget.Editor, hint string) layout.Dimensions {
	e := material.Editor(g.th, ed, hint)
	e.Color = colCream
	e.HintColor = colMuted
	e.TextSize = unit.Sp(15)
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, colCard, clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(10)).Op(gtx.Ops))
			return layout.Dimensions{Size: gtx.Constraints.Min}
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(11)).Layout(gtx, e.Layout)
		})
}

func (g *gui) check(gtx layout.Context, b *widget.Bool, s string) layout.Dimensions {
	c := material.CheckBox(g.th, b, s)
	c.Color = colCream
	c.IconColor = colAmber
	c.TextSize = unit.Sp(16)
	return c.Layout(gtx)
}

func (g *gui) iconWidget(gtx layout.Context, size int) layout.Dimensions {
	data := logoPNG
	if g.p != nil {
		if b := g.p.cfg.iconPNG(); len(b) > 0 {
			data = b
		}
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return g.label(gtx, 48, colAmber, "Y")
	}
	opImg := paint.NewImageOp(img)
	sz := gtx.Dp(unit.Dp(size))
	gtx.Constraints = layout.Exact(image.Pt(sz, sz))
	return widget.Image{Src: opImg, Fit: widget.Contain}.Layout(gtx)
}

func (g *gui) frame(gtx layout.Context) layout.Dimensions {
	paint.FillShape(gtx.Ops, colBG, clip.Rect{Max: gtx.Constraints.Max}.Op())
	// amber glow strip at top (liquid-glass accent)
	paint.FillShape(gtx.Ops, colAmber, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, gtx.Dp(3))}.Op())
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(g.titleBar),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(28)).Layout(gtx, g.content)
		}),
	)
}

func (g *gui) titleBar(gtx layout.Context) layout.Dimensions {
	if g.winBtn[0].Clicked(gtx) {
		g.win.Perform(system.ActionMinimize)
	}
	if g.winBtn[1].Clicked(gtx) {
		g.win.Perform(system.ActionClose)
	}
	title := "Yousj Installer"
	if g.p != nil {
		title = g.p.cfg.Name
	}
	return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(10), Top: unit.Dp(10), Bottom: unit.Dp(4)}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 16, colAmber, "Y  ") }),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return g.drag.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						if g.drag.Pressed() {
							g.win.Perform(system.ActionMove)
						}
						return g.label(gtx, 15, colCream, title)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.btn(gtx, &g.winBtn[0], "—", false) }),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.btn(gtx, &g.winBtn[1], "✕", false) }),
			)
		})
}

func spacer(h int) layout.FlexChild {
	return layout.Rigid(layout.Spacer{Height: unit.Dp(h)}.Layout)
}

func (g *gui) content(gtx layout.Context) layout.Dimensions {
	switch g.mode {
	case modePack:
		return g.packContent(gtx)
	case modeUninstall:
		return g.uninstallContent(gtx)
	default:
		return g.installContent(gtx)
	}
}

func (g *gui) navRow(gtx layout.Context, back, next string, onBack, onNext func()) layout.Dimensions {
	if back != "" && g.backBtn.Clicked(gtx) && onBack != nil {
		onBack()
	}
	if next != "" && g.nextBtn.Clicked(gtx) && onNext != nil {
		onNext()
	}
	children := []layout.FlexChild{layout.Flexed(1, layout.Spacer{}.Layout)}
	if back != "" {
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.btn(gtx, &g.backBtn, back, false) }),
			layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout))
	}
	if next != "" {
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.btn(gtx, &g.nextBtn, next, true) }))
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
}

func (g *gui) progressBar(gtx layout.Context) layout.Dimensions {
	frac := g.progress.Load().(float64)
	h := gtx.Dp(12)
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, colCard, clip.UniformRRect(image.Rect(0, 0, w, h), h/2).Op(gtx.Ops))
	if frac > 0 {
		fw := int(float64(w) * frac)
		if fw < h {
			fw = h
		}
		paint.FillShape(gtx.Ops, colAmber, clip.UniformRRect(image.Rect(0, 0, fw, h), h/2).Op(gtx.Ops))
	}
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func (g *gui) installContent(gtx layout.Context) layout.Dimensions {
	cfg := g.p.cfg
	switch g.step {
	case 0: // welcome
		sub := "版本 v" + cfg.Version
		if g.upgrade {
			sub = "检测到已安装 v" + g.existingVer + "，将覆盖升级到 v" + cfg.Version + "，数据全部保留"
		}
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			spacer(18),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.iconWidget(gtx, 104) }),
			spacer(18),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 30, colCream, cfg.Name) }),
			spacer(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 15, colMuted, sub) }),
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.navRow(gtx, "", "开始安装", nil, func() { g.step = 1 })
			}),
		)
	case 1: // path
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 22, colCream, "安装到哪里") }),
			spacer(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.label(gtx, 14, colMuted, "覆盖升级时保持原路径，已下载内容和存档模组数据不动")
			}),
			spacer(18),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.editor(gtx, &g.pathEd, "安装路径") }),
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.navRow(gtx, "上一步", "下一步", func() { g.step = 0 }, func() {
					if strings.TrimSpace(g.pathEd.Text()) != "" {
						g.step = 2
					}
				})
			}),
		)
	case 2: // options
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 22, colCream, "选项") }),
			spacer(18),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.check(gtx, &g.desktop, "在桌面创建快捷方式") }),
			spacer(10),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.check(gtx, &g.startMenu, "在开始菜单创建快捷方式") }),
			spacer(10),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.check(gtx, &g.autostart, "开机自动启动") }),
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.navRow(gtx, "上一步", "安装", func() { g.step = 1 }, func() { g.startInstall() })
			}),
		)
	case 3: // progress
		if g.done.Load() {
			g.step = 4
		}
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			spacer(60),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.iconWidget(gtx, 72) }),
			spacer(20),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.label(gtx, 18, colCream, "正在安装 "+cfg.Name+" …")
			}),
			spacer(20),
			layout.Rigid(g.progressBar),
			spacer(12),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.label(gtx, 13, colMuted, g.status.Load().(string))
			}),
		)
	default: // done
		errMsg := g.errMsg.Load().(string)
		if g.finishBtn.Clicked(gtx) {
			if errMsg == "" && g.launchNow.Value {
				launchApp(filepath.Join(strings.TrimSpace(g.pathEd.Text()), filepath.FromSlash(cfg.Exe)))
			}
			os.Exit(0)
		}
		title := "安装完成"
		if errMsg != "" {
			title = "安装失败"
		}
		children := []layout.FlexChild{
			spacer(50),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.iconWidget(gtx, 84) }),
			spacer(18),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 26, colCream, title) }),
			spacer(10),
		}
		if errMsg != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.label(gtx, 14, colMuted, errMsg)
			}))
		} else {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return g.label(gtx, 14, colMuted, cfg.Name+" v"+cfg.Version+" 已装到 "+strings.TrimSpace(g.pathEd.Text()))
				}),
				spacer(16),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return g.check(gtx, &g.launchNow, "立即运行 "+cfg.Name)
				}),
			)
		}
		if errMsg != "" && g.retryBtn.Clicked(gtx) {
			g.errMsg.Store("")
			g.done.Store(false)
			g.progress.Store(0.0)
			g.startInstall()
		}
		children = append(children,
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				row := []layout.FlexChild{layout.Flexed(1, layout.Spacer{}.Layout)}
				if errMsg != "" {
					row = append(row,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.btn(gtx, &g.retryBtn, "重试安装", true) }),
						layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout))
				}
				row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return g.btn(gtx, &g.finishBtn, "完成", errMsg == "")
				}))
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, row...)
			}),
		)
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, children...)
	}
}

func (g *gui) startInstall() {
	g.step = 3
	opts := InstallOptions{
		Dir:       strings.TrimSpace(g.pathEd.Text()),
		Desktop:   g.desktop.Value,
		StartMenu: g.startMenu.Value,
		Autostart: g.autostart.Value,
	}
	go func() {
		err := installPayload(g.p, opts, func(f float64, s string) {
			g.progress.Store(f)
			g.status.Store(s)
		})
		if err != nil {
			g.errMsg.Store(err.Error())
		}
		g.done.Store(true)
	}()
}

func (g *gui) uninstallContent(gtx layout.Context) layout.Dimensions {
	cfg := g.p.cfg
	dir := g.existingDir
	if dir == "" {
		if self, err := os.Executable(); err == nil {
			dir = filepath.Dir(self)
		}
	}
	switch g.step {
	case 0:
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			spacer(24),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.iconWidget(gtx, 88) }),
			spacer(16),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 26, colCream, "卸载 "+cfg.Name) }),
			spacer(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 14, colMuted, dir) }),
			spacer(20),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.check(gtx, &g.keepData, "保留我的数据（存档、模组、设置）")
			}),
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.navRow(gtx, "取消", "卸载", func() { os.Exit(0) }, func() {
					g.step = 3
					go func() {
						err := uninstallApp(cfg, dir, g.keepData.Value, func(f float64, s string) {
							g.progress.Store(f)
							g.status.Store(s)
						})
						if err != nil {
							g.errMsg.Store(err.Error())
						}
						g.done.Store(true)
					}()
				})
			}),
		)
	case 3:
		if g.done.Load() {
			g.step = 4
		}
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			spacer(80),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 18, colCream, "正在卸载 …") }),
			spacer(20),
			layout.Rigid(g.progressBar),
			spacer(12),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.label(gtx, 13, colMuted, g.status.Load().(string))
			}),
		)
	default:
		if g.finishBtn.Clicked(gtx) {
			os.Exit(0)
		}
		msg := "已卸载，数据已保留"
		if !g.keepData.Value {
			msg = "已卸载，数据已一并删除"
		}
		if e := g.errMsg.Load().(string); e != "" {
			msg = e
		}
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			spacer(70),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 26, colCream, "卸载完成") }),
			spacer(10),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 14, colMuted, msg) }),
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, layout.Spacer{}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.btn(gtx, &g.finishBtn, "完成", true) }),
				)
			}),
		)
	}
}

func (g *gui) packContent(gtx layout.Context) layout.Dimensions {
	if g.packBtn.Clicked(gtx) {
		out, err := packApp(packOptions{
			Name: strings.TrimSpace(g.packName.Text()),
			Exe:  strings.TrimSpace(g.packExe.Text()),
			Icon: strings.TrimSpace(g.packIcon.Text()),
			Version: strings.TrimSpace(g.packVer.Text()),
		})
		if err != nil {
			g.packMsg = "打包失败：" + err.Error()
		} else {
			g.packMsg = "安装包已生成：" + out
		}
	}
	field := func(label string, ed *widget.Editor, hint string) []layout.FlexChild {
		return []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.label(gtx, 13, colMuted, label) }),
			spacer(5),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.editor(gtx, ed, hint) }),
			spacer(12),
		}
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.iconWidget(gtx, 44) }),
				layout.Rigid(layout.Spacer{Width: unit.Dp(14)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return g.label(gtx, 24, colCream, "Yousj Installer 打包工具")
				}),
			)
		}),
		spacer(6),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return g.label(gtx, 13, colMuted, "把应用 exe 拖到本程序图标上，或填下面四项，点打包就生成安装包")
		}),
		spacer(18),
	}
	children = append(children, field("应用名", &g.packName, "如 Yousj Launcher")...)
	children = append(children, field("主程序 exe 路径", &g.packExe, `C:\app\app.exe`)...)
	children = append(children, field("图标 png（可空）", &g.packIcon, `C:\app\icon.png`)...)
	children = append(children, field("版本号", &g.packVer, "1.0.0")...)
	if g.packMsg != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return g.label(gtx, 13, colAmber, g.packMsg)
		}), spacer(10))
	}
	children = append(children,
		layout.Flexed(1, layout.Spacer{}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				layout.Flexed(1, layout.Spacer{}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.btn(gtx, &g.packBtn, "打包生成安装包", true) }),
			)
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}
