package main

import (
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type dialogRequest struct {
	title   string
	text    string
	confirm bool
	done    func(bool)
}

func (u *nativeUI) showDialog(title, text string) {
	u.queueDialog(dialogRequest{title: title, text: text})
}

func (u *nativeUI) confirmDialog(title, text string, done func(bool)) {
	u.queueDialog(dialogRequest{title: title, text: text, confirm: true, done: done})
}

func (u *nativeUI) queueDialog(request dialogRequest) {
	u.dialogQueue = append(u.dialogQueue, request)
	if u.dialog != nil {
		return
	}
	u.showNextDialog()
}

func (u *nativeUI) showNextDialog() {
	if len(u.dialogQueue) == 0 {
		return
	}
	request := u.dialogQueue[0]
	u.dialogQueue = u.dialogQueue[1:]
	u.dialog = &request
	u.dialogResult = 0
	u.dialogRevision.Update(func(value int) int { return value + 1 })
	u.dialogOpen.Set(true)
}

func (u *nativeUI) finishDialog() {
	request := u.dialog
	if request == nil {
		return
	}
	result := u.dialogResult
	if result == 0 {
		if request.confirm {
			result = 1
		} else {
			result = 2
		}
	}
	u.dialog = nil
	u.dialogResult = 0
	u.dialogRevision.Update(func(value int) int { return value + 1 })
	if request.done != nil {
		request.done(!request.confirm || result == 2)
	}
	u.showNextDialog()
}

func (u *nativeUI) dialogView() {
	ui.Watch(u.dialogOpen.Get, func(open, previous bool) {
		if previous && !open {
			u.finishDialog()
		}
	})
	ui.Dynamic(func() {
		u.dialogRevision.Get()
		if u.dialog == nil {
			return
		}
		request := u.dialog
		ui.Dialog(u.dialogOpen, func(panel ui.Element) {
			panel.Style(s.Width(620), s.MaxWidth(s.Percent(90)))
			ui.Text(request.title).Style(s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(s.Hex("#173f70")))
			ui.ScrollView().Style(s.MaxHeight(420)).KeepScrollbars(true).Children(func() {
				ui.Text(request.text).Selectable()
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				if request.confirm {
					ui.Button("取消").AutoFocus().OnClick(func() {
						u.dialogResult = 1
						u.dialogOpen.Set(false)
					})
					ui.PrimaryButton("确定").OnClick(func() {
						u.dialogResult = 2
						u.dialogOpen.Set(false)
					})
				} else {
					ui.PrimaryButton("关闭").AutoFocus().OnClick(func() {
						u.dialogResult = 2
						u.dialogOpen.Set(false)
					})
				}
			})
			if author := strings.TrimSpace(localAuthor); author != "" {
				ui.Text(author).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.AlignSelf(s.End), s.SingleLine(true))
			}
		})
	})
}

func (u *nativeUI) closeRequested(event *mygo.CloseEvent) {
	if u.closeApproved || !u.app.IsBusy() {
		return
	}
	event.PreventDefault()
	if u.closePromptPending {
		return
	}
	u.closePromptPending = true
	u.confirmDialog("仍有任务在运行", "后台任务尚未结束，现在关闭窗口可能留下未完成的写盘结果。仍要退出吗？", func(yes bool) {
		u.closePromptPending = false
		if !yes {
			return
		}
		u.closeApproved = true
		u.app.Cancel()
		u.window.Close()
	})
}

func (u *nativeUI) chooseDirectory() {
	if u.busy() {
		return
	}
	u.pickerBusy.Set(true)
	defaultPath := strings.TrimSpace(u.root.Peek())
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: u.window, Title: "选择视频专辑文件夹", DefaultPath: defaultPath, Directory: true,
		})
		u.window.Update(func() {
			u.pickerBusy.Set(false)
			if err != nil {
				u.showDialog("选择文件夹失败", err.Error())
				return
			}
			if len(paths) > 0 && paths[0] != "" {
				u.root.Set(paths[0])
				u.loadAlbum(true, paths[0])
			}
		})
	}()
}

func (u *nativeUI) chooseImage(done func(string)) {
	if u.busy() {
		return
	}
	u.pickerBusy.Set(true)
	defaultPath := strings.TrimSpace(u.root.Peek())
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: u.window, Title: "选择封面图片", DefaultPath: defaultPath,
			Filters: []mygo.FileFilter{{Name: "图片文件", Extensions: []string{
				"jpg", "jpeg", "jpe", "jfif", "png", "webp", "bmp", "gif", "tif", "tiff", "tbn", "avif", "heic", "heif", "ico",
			}}},
		})
		u.window.Update(func() {
			u.pickerBusy.Set(false)
			if err != nil {
				u.showDialog("选择图片失败", err.Error())
				return
			}
			if len(paths) > 0 && paths[0] != "" {
				done(paths[0])
			}
		})
	}()
}
