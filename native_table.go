package main

import (
	"fmt"
	"os"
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
	status  string
}

type detailField struct {
	name  string
	value string
}

var episodeColumnTitles = []string{"✓", "季", "集", "单集标题", "状态"}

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
				rows = append(rows, episodeRow{key: "episode:" + episode.Key, label: episode.Title, season: season, episode: episode, status: episodeStatus(episode)})
			}
		}
	}
	return rows
}

func episodeStatus(episode *core.Episode) string {
	status := firstValue(episode.Status, "待处理") + "｜" + episode.IssueText()
	if episode.Fingerprint != "" {
		status += "｜指纹 " + episode.Fingerprint[:min(8, len(episode.Fingerprint))]
	}
	return status
}

func episodeSeasonSelectWidth(c *ui.Context) float32 {
	theme := c.Theme()
	textWidth, _ := c.MeasureText(0, ui.Span{Text: "99", Font: theme.Font, Size: theme.FontSize})
	return textWidth + 2*theme.Space(3.5) + theme.Space(1.5) + theme.Space(2.5) + 2
}

func (u *nativeUI) episodeTableColumns(c *ui.Context) []ui.TableColumn {
	columns := []ui.TableColumn{
		{Title: episodeColumnTitles[0], Align: ui.Center},
		{Title: episodeColumnTitles[1], Align: ui.Center},
		{Title: episodeColumnTitles[2], Align: ui.Center},
		{Title: episodeColumnTitles[3]},
		{Title: episodeColumnTitles[4]},
	}
	theme := c.Theme()
	cellExtra := 2*theme.Space(2.5) + theme.Space(2)
	minimums := []float32{38, episodeSeasonSelectWidth(c) + cellExtra, 44, 0, 0}
	desired := append([]float32(nil), minimums...)
	font := theme.Font
	fontSize := theme.FontSize
	for index, title := range episodeColumnTitles {
		width, _ := c.MeasureText(0, ui.Span{Text: title, Font: font, Size: fontSize, Weight: 600})
		desired[index] = max(desired[index], width+cellExtra)
	}
	minimums[3] = desired[3]
	minimums[4] = desired[4]
	for _, row := range u.rows {
		values := u.episodeRowValues(row)
		for index, value := range values {
			if value == "" {
				continue
			}
			width, _ := c.MeasureText(0, ui.Span{Text: value, Font: font, Size: fontSize})
			desired[index] = max(desired[index], width+cellExtra)
		}
	}
	totalDesired := float32(0)
	for index := range desired {
		totalDesired += desired[index]
		columns[index].Width = desired[index]
		columns[index].MinWidth = minimums[index]
	}
	windowWidth, _ := c.Size()
	available := max(0, u.episodePanelWidth(windowWidth)-2-theme.ScrollbarStyle.TrackWidth-4)
	if available <= 0 || len(u.table.Columns.Widths) > 0 {
		return columns
	}
	if totalDesired <= available {
		extra := available - totalDesired
		columns[3].Width += extra * 0.45
		columns[4].Width += extra * 0.55
		return columns
	}
	columns[3].Width = max(minimums[3], available-(totalDesired-desired[3]))
	return columns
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
			ui.Spacer(c).MinWidth(8)
			ui.Text(c, "季数")
			if ui.NumberInput(c, &u.seasonCount, 1, 99, 1).Label("季数").Width(82).Disabled(busy).Changed() {
				u.preview(false)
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
		if ui.Table(c, &u.table, u.episodeTableColumns(c), len(u.rows), func(row, col int) {
			u.episodeCell(c, row, col)
		}).Grow(1).KeepScrollbars(true).Disabled(busy).Changed() {
			u.showAlbumDetail = false
			u.albumSelectionKey = ""
		}
	})
}

func (u *nativeUI) episodeCell(c *ui.Context, row, col int) {
	item := u.rows[row]
	if item.episode == nil {
		values := u.episodeRowValues(item)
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
		ui.Select(c.Key("season:"+episode.Key), &choice, options).Label("调整 " + episode.Title + " 的季").MinWidth(0).Width(episodeSeasonSelectWidth(c)).OnChange(func() {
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
		nativeCellText(c, item.status, false, strings.HasPrefix(episode.Status, "条目已整组跳过"))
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

func (u *nativeUI) episodeRowValues(item episodeRow) []string {
	if item.episode != nil {
		return []string{"", strconv.Itoa(item.episode.Season), strconv.Itoa(item.episode.EpisodeNo), "　　└ " + item.episode.Title, item.status}
	}
	count := 0
	if u.currentAlbum != nil {
		count = len(episodesInSeason(u.currentAlbum, item.season))
	}
	return []string{"", "", "", fmt.Sprintf("第 %d 季", item.season), fmt.Sprintf("共 %d 集 · 季级元数据", count)}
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
	if album != nil && u.showAlbumDetail {
		u.albumDetailPage(c, album)
		return
	}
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

func (u *nativeUI) albumDetailPage(c *ui.Context, album *core.Album) {
	info, source, _ := u.albumPoster(album)
	ui.Column(c).Grow(1).MinHeight(0).Padding(7).Gap(6).Children(func() {
		ui.Text(c, "专辑封面").Bold().TextColor(c.Theme().Accent).SingleLine()
		u.showPreview(c, &u.detailPreview, source, "未设置专辑封面", 0, 220)
		targetRoot := firstValue(album.PlannedRoot, album.Root)
		fields := []detailField{
			{"类型", "专辑封面"},
			{"状态", info},
			{"来源文件", firstValue(source, "无")},
			{"生成目标", filepath.Join(targetRoot, core.PosterName)},
		}
		if source != "" {
			if stat, err := os.Stat(source); err == nil && stat.Mode().IsRegular() {
				fields = append(fields,
					detailField{"文件名", filepath.Base(source)},
					detailField{"文件大小", core.FormatSize(stat.Size())},
					detailField{"图片格式", strings.ToUpper(strings.TrimPrefix(filepath.Ext(source), "."))},
				)
			}
			for _, episode := range album.Episodes {
				if episode.Cover != nil && samePath(episode.Cover.Path, source) {
					fields = append(fields, detailField{"封面信息", fileSummary(episode.Cover)})
					break
				}
			}
			if u.detailPreview.bitmap != nil {
				width, height := u.detailPreview.bitmap.Size()
				fields = append(fields, detailField{"图片尺寸", fmt.Sprintf("%d×%d", width, height)})
			}
		}
		ui.Text(c, "封面信息").Bold()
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
