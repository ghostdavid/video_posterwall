package main

import (
	"strings"

	"github.com/egoist/mygo"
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
}

func (u *nativeUI) dialogView(c *ui.Context) {
	if u.dialog == nil && len(u.dialogQueue) > 0 {
		request := u.dialogQueue[0]
		u.dialogQueue = u.dialogQueue[1:]
		u.dialog = &request
		u.dialogOpen = true
	}
	if u.dialog == nil {
		return
	}
	request := u.dialog
	result := 0
	modal := ui.Modal(c, &u.dialogOpen, func() {
		ui.Text(c, request.title).FontSize(17).Bold().TextColor(ui.Hex("#173f70"))
		ui.Scroll(c).MaxHeight(420).KeepScrollbars(true).Children(func() {
			ui.Text(c, request.text).Selectable()
		})
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if request.confirm {
				if ui.Button(c, "取消").AutoFocus().Clicked() {
					result = 1
				}
				if ui.PrimaryButton(c, "确定").Clicked() {
					result = 2
				}
			} else if ui.PrimaryButton(c, "关闭").AutoFocus().Clicked() {
				result = 2
			}
		})
		if author := strings.TrimSpace(localAuthor); author != "" {
			ui.Text(c, author).FontSize(11).TextColor(c.Theme().TextMuted).AlignSelf(ui.End).SingleLine()
		}
	}).Width(620).MaxWidthPercent(90)
	if modal.Dismissed() {
		if request.confirm {
			result = 1
		} else {
			result = 2
		}
	}
	if result == 0 {
		return
	}
	u.dialog = nil
	u.dialogOpen = false
	if request.done != nil {
		request.done(!request.confirm || result == 2)
	}
	if len(u.dialogQueue) > 0 {
		c.Invalidate()
	}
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
	u.window.Invalidate()
}

func (u *nativeUI) chooseDirectory() {
	if u.busy() {
		return
	}
	u.pickerBusy = true
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: u.window, Title: "选择视频专辑文件夹", DefaultPath: strings.TrimSpace(u.root), Directory: true,
		})
		u.window.Update(func() {
			u.pickerBusy = false
			if err != nil {
				u.showDialog("选择文件夹失败", err.Error())
				return
			}
			if len(paths) > 0 && paths[0] != "" {
				u.root = paths[0]
				u.loadAlbum(true, paths[0])
			}
		})
	}()
}

func (u *nativeUI) chooseImage(done func(string)) {
	if u.busy() {
		return
	}
	u.pickerBusy = true
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: u.window, Title: "选择封面图片", DefaultPath: strings.TrimSpace(u.root),
			Filters: []mygo.FileFilter{{Name: "图片文件", Extensions: []string{
				"jpg", "jpeg", "jpe", "jfif", "png", "webp", "bmp", "gif", "tif", "tiff", "tbn", "avif", "heic", "heif", "ico",
			}}},
		})
		u.window.Update(func() {
			u.pickerBusy = false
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
