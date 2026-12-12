package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"video_posterwall_go/internal/core"
)

const nativeTitleBarHeight = 44

func (u *nativeUI) titleBarView() {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Label("窗口标题栏").Style(
		s.Gap(8),
		s.Align(s.Center),
		s.Background(s.Palette.Background),
		s.Dynamic(func() s.Attr {
			current := bar.Get()
			return s.Of(
				s.Height(max(float32(nativeTitleBarHeight), current.Height)),
				s.Padding(0, current.Right+12, 0, current.Left+12),
			)
		}),
	).Children(func() {
		if icon, err := ui.ParseSVG(appIconSVG); err == nil {
			ui.Image(icon).Fit(ui.Contain).Style(s.Width(24), s.Height(24)).Label(core.AppName + "图标")
		}
		ui.Text(core.AppName).Style(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true))
	})
}
