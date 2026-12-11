package main

import (
	"os"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"video_posterwall_go/internal/core"
)

type previewState struct {
	path    string
	bitmap  *ui.Bitmap
	loading bool
	err     string
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (u *nativeUI) showPreview(path, empty string, width, height float32) *ui.Signal[previewState] {
	state := ui.NewSignalFunc(previewState{path: path, loading: path != ""}, nil)
	c := ui.Current()
	active := true
	ui.OnCleanup(func() { active = false })
	if path != "" {
		go func() {
			value, err := core.LoadImage(path)
			c.Post(func() {
				if !active {
					return
				}
				updated := previewState{path: path}
				if err != nil {
					updated.err = err.Error()
				} else {
					updated.bitmap = ui.NewBitmap(value)
				}
				state.Set(updated)
			})
		}()
	}
	widthValue := s.Length(s.Fill)
	if width > 0 {
		widthValue = s.Px(width)
	}
	ui.Box().Style(s.Width(widthValue), s.Height(height), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip), s.Radius(4), s.Background(s.Hex("#f3f6fa")), s.BorderWidth(1), s.BorderColor(s.Hex("#d8e0ea"))).Children(func() {
		ui.Dynamic(func() {
			current := state.Get()
			switch {
			case current.bitmap != nil:
				ui.Image(current.bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)).Label("封面预览")
			case current.loading:
				ui.Text("正在读取封面…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
			case current.err != "":
				ui.Text("图片无法预览").Style(s.FontSize(11), s.TextColor(s.Palette.Danger), s.TextAlign(s.Center)).Tooltip(current.err)
			default:
				ui.Text(empty).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.Padding(4))
			}
		})
	})
	return state
}
