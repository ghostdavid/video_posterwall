package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"video_posterwall_go/internal/core"
)

type episodeRow struct {
	key     string
	label   string
	season  int
	episode *core.Episode
}

type detailField struct {
	name  string
	value string
}

var episodeColumns = []ui.TableColumn{
	{Title: "✓", Width: 38, Align: ui.Center},
	{Title: "季", Width: 58, Align: ui.Center},
	{Title: "集", Width: 44, Align: ui.Center},
	{Title: "单集标题", Width: 190},
	{Title: "视频文件", Width: 180},
	{Title: "视频信息", Width: 180},
	{Title: "封面图", Width: 150},
	{Title: "封面信息", Width: 160},
	{Title: "NFO / 元数据", Width: 190},
	{Title: "目标路径", Width: 230},
	{Title: "状态", Width: 240},
}

var detailColumns = []ui.TableColumn{{Title: "字段", Width: 145}, {Title: "值", Width: 430}}

func buildEpisodeRows(album *core.Album) []episodeRow {
	if album == nil {
		return nil
	}
	rows := make([]episodeRow, 0, len(album.Episodes)+album.SeasonCount)
	for season := 1; season <= album.SeasonCount; season++ {
		rows = append(rows, episodeRow{key: "season:" + strconv.Itoa(season), label: fmt.Sprintf("第 %d 季", season), season: season})
		for _, episode := range album.Episodes {
			if episode.Season == season {
				rows = append(rows, episodeRow{key: "episode:" + episode.Key, label: episode.Title, season: season, episode: episode})
			}
		}
	}
	return rows
}

func (u *nativeUI) episodePanel(c *ui.Context, snapshot Snapshot) {
	busy := u.busy()
	album := snapshot.Album
	ui.Column(c).Fill().MinWidth(0).MinHeight(0).Radius(5).Background(c.Theme().Surface).Border(1, ui.Hex("#d2dbe5")).Children(func() {
		ui.Row(c).Gap(5).Wrap().Padding(6).Children(func() {
			if ui.Button(c, "全选").Disabled(busy || album == nil).Clicked() {
				for _, episode := range album.Episodes {
					u.checked[episode.Key] = true
				}
			}
			if ui.Button(c, "清空选择").Disabled(busy || album == nil).Clicked() {
				u.checked = map[string]bool{}
			}
			if ui.Button(c, "上移").Disabled(busy || album == nil).Clicked() {
				u.moveSelected(-1)
			}
			if ui.Button(c, "下移").Disabled(busy || album == nil).Clicked() {
				u.moveSelected(1)
			}
			if ui.Button(c, "刷新列表").Disabled(busy || album == nil).Clicked() {
				u.localStatus = fmt.Sprintf("列表已刷新：%d 个条目 / %d 季（未扫描磁盘）", len(album.Episodes), album.SeasonCount)
			}
			if ui.Button(c, "删除所选 NFO").TextColor(c.Theme().Danger).Disabled(busy || album == nil).Clicked() {
				u.deleteSelectedNFOs()
			}
		})
		if len(u.rows) == 0 {
			message := "请选择视频专辑文件夹，或直接输入路径后重新载入"
			if album != nil {
				message = "文件夹及其子目录中没有识别到视频文件"
			}
			ui.Box(c).Grow(1).FillWidth().Center().Children(func() {
				ui.Text(c, message).TextColor(c.Theme().TextMuted)
			})
			return
		}
		ui.Table(c, &u.table, episodeColumns, len(u.rows), func(row, col int) {
			u.episodeCell(c, row, col)
		}).Grow(1).KeepScrollbars(true).Disabled(busy)
	})
}

func (u *nativeUI) episodeCell(c *ui.Context, row, col int) {
	item := u.rows[row]
	if item.episode == nil {
		values := u.seasonRowValues(item.season)
		if col >= 0 && col < len(values) {
			nativeCellText(c, values[col], true, false)
		}
		return
	}
	episode := item.episode
	switch col {
	case 0:
		checked := u.checked[episode.Key]
		ui.Checkbox(c.Key("check:"+episode.Key), &checked, "").Label("选择 " + episode.Title).OnChange(func() {
			u.checked[episode.Key] = checked
		})
	case 1:
		choice := strconv.Itoa(episode.Season)
		options := make([]string, min(99, max(1, int(u.seasonCount))))
		for index := range options {
			options[index] = strconv.Itoa(index + 1)
		}
		ui.Select(c.Key("season:"+episode.Key), &choice, options).Label("调整 " + episode.Title + " 的季").Width(48).OnChange(func() {
			season, err := strconv.Atoi(choice)
			if err == nil {
				u.changeSeason(episode.Key, season)
			}
		})
	case 2:
		nativeCellText(c, strconv.Itoa(episode.EpisodeNo), false, false)
	case 3:
		nativeCellText(c, "　　└ "+episode.Title, false, false)
	case 4:
		nativeCellText(c, fileName(episode.Video), false, false)
	case 5:
		nativeCellText(c, fileSummary(episode.Video), false, false)
	case 6:
		nativeCellText(c, fileName(episode.Cover), false, false)
	case 7:
		nativeCellText(c, fileSummary(episode.Cover), false, false)
	case 8:
		nativeCellText(c, existingNFOSummary(episode), false, false)
	case 9:
		nativeCellText(c, shortTarget(episode.NFOPath), false, false)
	case 10:
		status := firstValue(episode.Status, "待处理") + "｜" + episode.IssueText()
		if episode.Fingerprint != "" {
			status += "｜指纹 " + episode.Fingerprint[:min(8, len(episode.Fingerprint))]
		}
		nativeCellText(c, status, false, strings.HasPrefix(episode.Status, "条目已整组跳过"))
	}
}

func nativeCellText(c *ui.Context, value string, bold, danger bool) {
	if value == "" {
		value = "—"
	}
	text := ui.Text(c, value).SingleLine().Tooltip(value)
	if bold {
		text.Bold()
	}
	if danger {
		text.TextColor(c.Theme().Danger)
	}
}

func (u *nativeUI) seasonRowValues(season int) []string {
	album := u.currentAlbum
	if album == nil {
		return make([]string, len(episodeColumns))
	}
	episodes := episodesInSeason(album, season)
	cover := ""
	for _, episode := range episodes {
		if episode.Cover != nil {
			cover = filepath.Base(episode.Cover.Path)
			break
		}
	}
	directory := u.seasonDirectory(album, season)
	return []string{
		"", "", "", fmt.Sprintf("第 %d 季", season), fmt.Sprintf("共 %d 集", len(episodes)), "季标题行", cover,
		u.seasonPosterText(album, season, u.app.EffectiveSeasonPoster(season)),
		filepath.Join(filepath.Base(directory), core.SeasonNFOName), filepath.Base(directory) + string(filepath.Separator), "季级元数据",
	}
}

func fileName(info *core.FileInfo) string {
	if info == nil {
		return "—"
	}
	return filepath.Base(info.Path)
}

func fileSummary(info *core.FileInfo) string {
	if info == nil {
		return "—"
	}
	value := info.Summary()
	if info.Note != "" {
		value += "（" + info.Note + "）"
	}
	return value
}

func existingNFOSummary(episode *core.Episode) string {
	if !episode.HasExistingNFO {
		return "无"
	}
	parts := []string{}
	for _, key := range []string{"title", "season", "episode", "thumb"} {
		if value := episode.NFOFields[key]; value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	return filepath.Base(episode.ExistingNFOPath) + "：" + strings.Join(parts, " / ")
}

func shortTarget(path string) string {
	if path == "" {
		return "—"
	}
	return filepath.Join(filepath.Base(filepath.Dir(path)), filepath.Base(path))
}

func episodesInSeason(album *core.Album, season int) []*core.Episode {
	result := []*core.Episode{}
	for _, episode := range album.Episodes {
		if episode.Season == season {
			result = append(result, episode)
		}
	}
	return result
}

func (u *nativeUI) seasonDirectory(album *core.Album, season int) string {
	prefix := fmt.Sprintf("创建第 %d 季目录", season)
	for _, action := range album.Plan {
		if action.Kind == "mkdir" && strings.HasPrefix(action.Desc, prefix) {
			return action.Dst
		}
	}
	return filepath.Join(album.Root, core.SeasonDirName(season))
}

func (u *nativeUI) seasonPosterText(album *core.Album, season int, source string) string {
	if u.settings.RemovesSeasonPoster(season) {
		return "已清除（生成时删除季封面）"
	}
	if custom := u.settings.SeasonPosters[season]; custom != "" {
		return "自定义：" + filepath.Base(custom)
	}
	first := ""
	for _, episode := range episodesInSeason(album, season) {
		if episode.Cover != nil {
			first = episode.Cover.Path
			break
		}
	}
	if source != "" {
		if samePath(source, first) {
			return "默认：本季首个条目的封面（" + filepath.Base(source) + "）"
		}
		return "沿用/迁移已有 " + filepath.Base(source)
	}
	if first != "" {
		return "默认：本季首个条目的封面（" + filepath.Base(first) + "）"
	}
	return "本季暂无可用封面"
}

func (u *nativeUI) selectedTableRow() *episodeRow {
	if u.selectedRow < 0 || u.selectedRow >= len(u.rows) {
		return nil
	}
	return &u.rows[u.selectedRow]
}

func (u *nativeUI) selectedEpisode() *core.Episode {
	row := u.selectedTableRow()
	if row == nil {
		return nil
	}
	return row.episode
}

func (u *nativeUI) detailsPanel(c *ui.Context, snapshot Snapshot) {
	ui.Column(c).Fill().MinWidth(0).MinHeight(0).Radius(5).Background(c.Theme().Surface).Border(1, ui.Hex("#d2dbe5")).Children(func() {
		ui.Tabs(c, &u.tab, "详情", "运行日志")
		if u.tab == 1 {
			u.logsView(c, snapshot.Logs)
			return
		}
		u.detailPage(c, snapshot.Album)
	})
}

func (u *nativeUI) detailPage(c *ui.Context, album *core.Album) {
	row := u.selectedTableRow()
	caption := "选中一行查看详情"
	previewPath := ""
	emptyPreview := "选中季标题行预览季封面，选中子视频行预览该条目封面"
	fields := []detailField{}
	season := 0
	if album != nil && row != nil {
		if row.episode == nil {
			season = row.season
			caption, previewPath, emptyPreview, fields = u.seasonDetails(album, season)
		} else {
			caption = fmt.Sprintf("第 %d 季 · 第 %d 集 · %s", row.episode.Season, row.episode.EpisodeNo, row.episode.Title)
			if row.episode.Cover != nil {
				previewPath = row.episode.Cover.Path
			}
			emptyPreview = "该条目没有同名封面图"
			fields = episodeDetails(album, row.episode)
		}
	}
	ui.Column(c).Grow(1).MinHeight(0).Padding(7).Gap(6).Children(func() {
		ui.Text(c, caption).Bold().TextColor(c.Theme().Accent).SingleLine()
		u.showPreview(c, &u.detailPreview, previewPath, emptyPreview, 0, 150)
		if season > 0 {
			u.seasonSettings(c, album, season)
		}
		ui.Text(c, "元数据信息").Bold()
		u.detailTable.Key = func(row int) any { return fields[row].name }
		u.detailTable.Label = func(row int) string { return fields[row].name + "：" + fields[row].value }
		ui.Table(c, &u.detailTable, detailColumns, len(fields), func(row, col int) {
			if col == 0 {
				nativeCellText(c, fields[row].name, true, false)
			} else {
				nativeCellText(c, fields[row].value, false, false)
			}
		}).Grow(1).MinHeight(180).KeepScrollbars(true)
	})
}

func (u *nativeUI) seasonDetails(album *core.Album, season int) (string, string, string, []detailField) {
	episodes := episodesInSeason(album, season)
	directory := u.seasonDirectory(album, season)
	nfo := filepath.Join(directory, core.SeasonNFOName)
	source := u.app.EffectiveSeasonPoster(season)
	fields := []detailField{
		{"类型", "季"}, {"季标题 / title", fmt.Sprintf("第 %d 季", season)}, {"季名称 / seasonname", "不再写入"},
		{"季编号 / seasonnumber", strconv.Itoa(season)}, {"排序 / sorttitle", fmt.Sprintf("季 %02d", season)},
		{"所属剧集 / showtitle", album.ShowName}, {"剧集关联 ID", firstValue(album.SeriesID, "待生成")},
		{"本季条目数", fmt.Sprintf("%d 个", len(episodes))}, {"季目录", directory}, {"season.nfo", nfo},
		{"季封面", firstValue(source, "无")}, {"季封面来源", u.seasonPosterText(album, season, source)},
		{"season.nfo 封面引用", "不写入；由本地图片自动发现"},
	}
	return fmt.Sprintf("第 %d 季 · 季级元数据", season), source, "该季暂无封面；可在本页下方设置", fields
}

func episodeDetails(album *core.Album, episode *core.Episode) []detailField {
	runtime := "—"
	if episode.Video != nil && episode.Video.Duration > 0 {
		runtime = fmt.Sprintf("%d 分钟", max(1, int(episode.Video.Duration/60+0.5)))
	}
	return []detailField{
		{"类型", "单集"}, {"单集标题 / title", episode.Title}, {"所属剧集 / showtitle", album.ShowName},
		{"剧集关联 ID", firstValue(album.SeriesID, "待生成")}, {"单集 ID", firstValue(episode.PersistentID, episode.NFOFields["id"], "待生成")},
		{"季 / season", strconv.Itoa(episode.Season)}, {"集 / episode", strconv.Itoa(episode.EpisodeNo)}, {"时长 / runtime", runtime},
		{"封面（本地同名图）", fileNameOrNone(episode.Cover)}, {"原始视频名", firstValue(episode.OriginalVideoName, "—")},
		{"视频文件", fileName(episode.Video)}, {"视频信息", fileSummary(episode.Video)}, {"封面信息", fileSummary(episode.Cover)},
		{"目标季目录", firstValue(episode.SeasonDir, "—")}, {"NFO 文件", firstValue(episode.NFOPath, "—")},
		{"磁盘上已有 NFO", firstValue(episode.ExistingNFOPath, "无")}, {"已有 NFO 标题", firstValue(episode.NFOFields["title"], "—")},
		{"已有 NFO 季 / 集", firstValue(episode.NFOFields["season"], "—") + " / " + firstValue(episode.NFOFields["episode"], "—")},
		{"已有 NFO 封面", firstValue(episode.NFOFields["thumb"], "—")}, {"状态", firstValue(episode.Status, "待处理") + "；" + episode.IssueText()},
	}
}

func fileNameOrNone(info *core.FileInfo) string {
	if info == nil {
		return "无"
	}
	return filepath.Base(info.Path)
}

func (u *nativeUI) seasonSettings(c *ui.Context, album *core.Album, season int) {
	choices := []string{}
	for _, episode := range episodesInSeason(album, season) {
		if episode.Cover != nil {
			choices = append(choices, episode.Cover.Path)
		}
	}
	if u.seasonChoiceNumber != season {
		u.seasonChoiceNumber = season
		u.seasonChoice = ""
	}
	valid := false
	for _, choice := range choices {
		if choice == u.seasonChoice {
			valid = true
			break
		}
	}
	if !valid && len(choices) > 0 {
		u.seasonChoice = choices[0]
	}
	ui.Column(c).Padding(7).Gap(6).Radius(4).Border(1, ui.Hex("#d8e0ea")).Children(func() {
		ui.Text(c, fmt.Sprintf("第 %d 季封面设置", season)).Bold()
		if len(choices) == 0 {
			ui.Text(c, "本季没有可用的条目封面").TextColor(c.Theme().TextMuted)
		} else {
			ui.Select(c, &u.seasonChoice, choices).Label("选择本季条目封面").FillWidth().Disabled(u.busy())
		}
		ui.Row(c).Gap(5).Wrap().Children(func() {
			if ui.Button(c, "用条目封面").Disabled(u.busy() || len(choices) == 0).Clicked() {
				u.useSeasonPoster(season)
			}
			if ui.Button(c, "自定义选图…").Disabled(u.busy()).Clicked() {
				u.chooseSeasonPoster(season)
			}
			if ui.Button(c, "清除季封面").Disabled(u.busy()).Clicked() {
				u.clearSeasonPoster(season)
			}
		})
		info := u.seasonPosterText(album, season, u.app.EffectiveSeasonPoster(season))
		ui.Text(c, info).TextColor(c.Theme().TextMuted)
	})
}

func (u *nativeUI) logsView(c *ui.Context, logs []string) {
	u.logs.FollowEnd = true
	ui.List(c, &u.logs, len(logs), func(row int) {
		ui.Text(c, logs[row]).SingleLine().Font("Consolas").FontSize(12).TextColor(ui.Hex("#d7e2ec")).Padding(2, 10).Tooltip(logs[row])
	}).Grow(1).FillWidth().RowWidth(1800).KeepScrollbars(true).Background(ui.Hex("#11161c"))
}
