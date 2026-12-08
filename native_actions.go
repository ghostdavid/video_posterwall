package main

import (
	"fmt"
	"path/filepath"
	"strings"
)

func (u *nativeUI) generate() {
	if u.busy() || u.app.Snapshot().Album == nil || !u.preview(true) {
		return
	}
	settings := u.readSettings(true)
	album := u.app.Snapshot().Album
	counts := map[string]int{}
	rootChange := false
	for _, action := range album.Plan {
		if action.Enabled {
			counts[action.Kind]++
			rootChange = rootChange || action.Kind == "rename_root"
		}
	}
	lines := []string{
		fmt.Sprintf("剧集名：%s，关联 ID：%s，季数：%d，条目：%d", album.ShowName, album.SeriesID, album.SeasonCount, len(album.Episodes)), "",
		fmt.Sprintf("规范剧集根目录 %d 个", counts["rename_root"]),
		fmt.Sprintf("创建季目录 %d 个", counts["mkdir"]),
		fmt.Sprintf("写入/更新 NFO %d 个（含各季 season.nfo 与单集 NFO）", counts["write"]),
		fmt.Sprintf("写入专辑/季封面 %d 个", counts["write_bytes"]),
		fmt.Sprintf("移动/重命名视频与封面 %d 个（保留原始文件名字段，不改内容、不覆盖）", counts["move"]),
		fmt.Sprintf("删除/清理文件 %d 个", counts["delete"]), "",
		"目标剧集目录：" + firstValue(album.PlannedRoot, album.Root),
		"原内容保存在内存中，可用「撤销本次操作」恢复。",
	}
	u.confirmDialog("确认生成", strings.Join(lines, "\n"), func(yes bool) {
		if !yes {
			u.app.Log("用户取消写盘")
			return
		}
		start := func() {
			if err := u.app.Generate(settings); err != nil {
				u.showDialog("无法生成", err.Error())
			}
		}
		if counts["move"] == 0 && !rootChange {
			start()
			return
		}
		warning := fmt.Sprintf("本次将把 %d 个视频/封面文件移动到 Season N 目录，并添加“%s”及当前 SxxEyy 前缀，原始文件名字段保持不变。\n", counts["move"], album.ShowName)
		if rootChange {
			warning += "剧集根目录将改为：" + album.PlannedRoot + "\n"
		}
		warning += "文件内容不会被修改，也不会覆盖已有文件，但目录结构和文件名会变化。\n\n确定继续执行吗？"
		u.confirmDialog("二次确认：即将规范目录和媒体文件名", warning, func(yes bool) {
			if !yes {
				u.app.Log("用户在二次确认中取消")
				return
			}
			start()
		})
	})
}

func (u *nativeUI) clearPrefixes() {
	if u.busy() || u.app.Snapshot().Album == nil {
		return
	}
	u.confirmDialog("确认恢复原始文件名", "将在原目录中重命名视频、配对封面和单集 NFO，移除本工具管理的剧名和季集前缀。\n\n不会修改视频/图片内容，不会覆盖已有文件，也不会改变季目录或 NFO 内容。操作后自动刷新，可用「撤销本次操作」恢复。\n\n是否继续？", func(yes bool) {
		if !yes {
			return
		}
		if err := u.app.ClearPrefixes(); err != nil {
			u.showDialog("无法恢复原始文件名", err.Error())
		}
	})
}

func (u *nativeUI) undo() {
	if u.busy() {
		return
	}
	u.confirmDialog("确认撤销", "将恢复本次移动或改名的视频与封面，恢复被覆盖/删除的 NFO 与封面，删除本次新建的文件与空的季目录，最后恢复根目录名。\n\n是否继续？", func(yes bool) {
		if !yes {
			return
		}
		if err := u.app.Undo(); err != nil {
			u.showDialog("撤销失败", err.Error())
		}
	})
}

func (u *nativeUI) deleteSelectedNFOs() {
	album := u.app.Snapshot().Album
	if u.busy() || album == nil {
		return
	}
	seen := map[string]bool{}
	paths := []string{}
	for _, episode := range album.Episodes {
		if !u.checked[episode.Key] {
			continue
		}
		for _, path := range []string{episode.ExistingNFOPath, episode.NFOPath} {
			if path != "" && !seen[path] {
				seen[path] = true
				paths = append(paths, path)
			}
		}
	}
	if len(paths) == 0 {
		u.showDialog("提示", "请先勾选带 NFO 的子视频，或确认所选条目当前存在可删除的 NFO 文件。")
		return
	}
	names := make([]string, 0, min(8, len(paths)))
	for _, path := range paths[:min(8, len(paths))] {
		names = append(names, filepath.Base(path))
	}
	text := strings.Join(names, "、")
	if len(paths) > 8 {
		text += fmt.Sprintf(" 等共 %d 个", len(paths))
	}
	u.confirmDialog("确认删除 NFO", "将删除以下单集 NFO 文件：\n"+text+"\n\n视频和图片原文件不受影响。删除后可用「撤销本次操作」恢复。\n\n是否继续？", func(yes bool) {
		if !yes {
			return
		}
		if err := u.app.DeleteNFOs(paths); err != nil {
			u.showDialog("删除 NFO 失败", err.Error())
		}
	})
}

func (u *nativeUI) moveSelected(delta int) {
	episode := u.selectedEpisode()
	if episode == nil {
		u.localStatus = "请选中某个子视频行再调整顺序"
		return
	}
	if err := u.app.MoveEpisode(episode.Key, delta); err != nil {
		u.localStatus = err.Error()
	}
}

func (u *nativeUI) changeSeason(key string, season int) {
	if err := u.app.ChangeSeason(key, season); err != nil {
		u.localStatus = err.Error()
	}
}

func (u *nativeUI) useSelectedPoster() {
	episode := u.selectedEpisode()
	if episode == nil || episode.Cover == nil {
		u.showDialog("提示", "请先在表格中选中一个带同名封面的子视频行。")
		return
	}
	u.settings.PosterSource = episode.Cover.Path
	u.settings.PosterRemove = false
	u.preview(false)
}

func (u *nativeUI) useSeasonPoster(number int) {
	if u.seasonChoice == "" {
		u.showDialog("提示", "该季没有可选的条目封面，请用「自定义选图…」。")
		return
	}
	u.settings.SeasonPosters[number] = u.seasonChoice
	u.settings.SeasonPosterRemove = removeSeasonNumber(u.settings.SeasonPosterRemove, number)
	u.preview(false)
}

func (u *nativeUI) chooseSeasonPoster(number int) {
	u.chooseImage(func(path string) {
		u.settings.SeasonPosters[number] = path
		u.settings.SeasonPosterRemove = removeSeasonNumber(u.settings.SeasonPosterRemove, number)
		u.preview(false)
	})
}

func (u *nativeUI) clearSeasonPoster(number int) {
	delete(u.settings.SeasonPosters, number)
	if !u.settings.RemovesSeasonPoster(number) {
		u.settings.SeasonPosterRemove = append(u.settings.SeasonPosterRemove, number)
	}
	u.preview(false)
}

func removeSeasonNumber(values []int, number int) []int {
	result := values[:0]
	for _, value := range values {
		if value != number {
			result = append(result, value)
		}
	}
	return result
}
