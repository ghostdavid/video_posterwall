package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"video_posterwall_go/internal/core"
)

func (u *nativeUI) generate() {
	u.generateWithPosterCheck(true)
}

func (u *nativeUI) generateWithPosterCheck(checkPoster bool) {
	album := u.app.Snapshot().Album
	if u.busy() || album == nil || !u.preview(true) {
		return
	}
	if checkPoster {
		info, source, _ := u.albumPoster(album)
		reason := ""
		if source == "" || !fileExists(source) {
			reason = info
		} else if _, err := core.PosterBytes(source); err != nil {
			reason = "封面读取或转换失败：" + err.Error()
		}
		if reason != "" {
			u.confirmDialog("未设置专辑封面", "当前没有可用的专辑封面图（"+reason+"）。生成后专辑将没有 poster.jpg。\n\n选择“否”可返回设置封面；选择“是”将继续生成且不设置专辑封面。是否继续？", func(yes bool) {
				if yes {
					u.generateWithPosterCheck(false)
				}
			})
			return
		}
	}
	if err := u.app.Generate(u.readSettings(true)); err != nil {
		u.showDialog("无法生成", err.Error())
	}
}

func (u *nativeUI) restoreOriginal() {
	if u.busy() || u.app.Snapshot().Album == nil {
		return
	}
	u.confirmDialog("确认恢复原始目录结构", "将读取生成前保存的恢复配置，按相反顺序恢复原始目录结构、所有文件名称，以及被本工具更新或删除的 NFO 和封面。\n\n生成后被外部修改的 NFO/封面、同名目标冲突或不完整的文件会阻止不安全覆盖。完整恢复后配置自动删除；部分失败时保留供重试。\n\n是否继续？", func(yes bool) {
		if !yes {
			return
		}
		if err := u.app.RestoreOriginal(); err != nil {
			u.showDialog("无法恢复原始目录结构", err.Error())
		}
	})
}

func (u *nativeUI) cleanupStaleRecords() {
	if u.busy() || u.app.Snapshot().Album == nil {
		return
	}
	if err := u.app.PrepareCleanup(); err != nil {
		u.showDialog("无法检查无效记录", err.Error())
	}
}

func (u *nativeUI) deleteSelectedNFOs() {
	album := u.app.Snapshot().Album
	if u.busy() || album == nil {
		return
	}
	checked := u.checked.Peek()
	seen := map[string]bool{}
	paths := []string{}
	for _, episode := range album.Episodes {
		if !checked[episode.Key] {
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
		u.showDialog("提示", "请先选中带 NFO 的子视频，或确认所选条目当前存在可删除的 NFO 文件。")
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
	u.confirmDialog("确认删除 NFO", "将删除以下单集 NFO 文件：\n"+text+"\n\n视频和图片原文件不受影响；删除的 NFO 不会单独保留备份。\n\n是否继续？", func(yes bool) {
		if !yes {
			return
		}
		if err := u.app.DeleteNFOs(paths, u.readSettings(false).Threads); err != nil {
			u.showDialog("删除 NFO 失败", err.Error())
		}
	})
}

func (u *nativeUI) moveSelected(delta int) {
	episode := u.selectedEpisode()
	if episode == nil {
		u.localStatus.Set("请选中某个子视频行再调整顺序")
		return
	}
	if err := u.app.MoveEpisode(episode.Key, delta); err != nil {
		u.localStatus.Set(err.Error())
	}
	u.refresh()
}

func (u *nativeUI) changeSeason(key string, season int) {
	identities := []string{key}
	album := u.app.Snapshot().Album
	if album != nil && u.checked.Peek()[key] {
		identities = identities[:0]
		for _, episode := range album.Episodes {
			if u.checked.Peek()[episode.Key] {
				identities = append(identities, episode.Key)
			}
		}
	}
	matched, err := u.app.ChangeSeasons(identities, season)
	if err != nil {
		u.localStatus.Set(err.Error())
	} else if len(identities) > 1 {
		u.localStatus.Set(fmt.Sprintf("已将 %d 个选中条目同步设置为%s", matched, seasonDescription(season)))
	}
	u.refresh()
}

func seasonDescription(season int) string {
	if season == 0 {
		return "未分配季"
	}
	return fmt.Sprintf("第 %d 季", season)
}

func (u *nativeUI) useSelectedPoster() {
	episode := u.selectedEpisode()
	if episode == nil && u.showAlbumDetail.Peek() && u.albumSelectionKey != "" {
		for _, row := range u.rows.Peek() {
			if row.episode != nil && row.episode.Key == u.albumSelectionKey {
				episode = row.episode
				break
			}
		}
	}
	if episode == nil || episode.Cover == nil {
		u.showDialog("提示", "请先在表格中选中一个带同名封面的子视频行。")
		return
	}
	u.updateSettings(func(settings *core.Settings) {
		settings.PosterSource = episode.Cover.Path
		settings.PosterRemove = false
	})
	u.preview(false)
}

func (u *nativeUI) useSeasonPoster(number int, choice string) {
	if choice == "" {
		u.showDialog("提示", "该季没有可选的条目封面，请用「自定义选图…」。")
		return
	}
	u.updateSettings(func(settings *core.Settings) {
		settings.SeasonPosters[number] = choice
		settings.SeasonPosterRemove = removeSeasonNumber(settings.SeasonPosterRemove, number)
	})
	u.preview(false)
}

func (u *nativeUI) chooseSeasonPoster(number int) {
	u.chooseImage(func(path string) {
		u.updateSettings(func(settings *core.Settings) {
			settings.SeasonPosters[number] = path
			settings.SeasonPosterRemove = removeSeasonNumber(settings.SeasonPosterRemove, number)
		})
		u.preview(false)
	})
}

func (u *nativeUI) clearSeasonPoster(number int) {
	u.updateSettings(func(settings *core.Settings) {
		delete(settings.SeasonPosters, number)
		if !settings.RemovesSeasonPoster(number) {
			settings.SeasonPosterRemove = append(settings.SeasonPosterRemove, number)
		}
	})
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
