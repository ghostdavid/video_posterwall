package core

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	phaseRoot    = -1
	phaseMkdir   = 0
	phasePoster  = 1
	phaseNFO     = 2
	phaseMove    = 4
	phaseCleanup = 5
)

func nameVariants(episode *Episode, baseName, showName string) map[string]struct{} {
	result := map[string]struct{}{baseName: {}, AddShowPrefix(baseName, showName): {}}
	if episode.Season > 0 {
		result[AddEpisodePrefix(baseName, showName, episode.Code())] = struct{}{}
		result[AddEpisodeCodePrefix(baseName, episode.Code())] = struct{}{}
		if standard, err := AddStandardPrefix(baseName, showName, episode.Code()); err == nil {
			result[standard] = struct{}{}
		}
	}
	if episode.AppliedPrefix != "" {
		result[episode.AppliedPrefix+baseName] = struct{}{}
	}
	return result
}

func registerRename(album *Album, source, target string) {
	if filepath.Base(source) == filepath.Base(target) {
		return
	}
	pair := [2]string{pathKey(source), pathKey(target)}
	album.renamePairs[pair] = struct{}{}
	album.renamePairs[[2]string{pair[1], pair[0]}] = struct{}{}
}

func rebasePath(path, sourceRoot, targetRoot string) (string, error) {
	absolute := absolutePath(path)
	relative, err := filepath.Rel(sourceRoot, absolute)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return "", fmt.Errorf("计划路径超出剧集目录：%s", path)
	}
	return filepath.Join(targetRoot, relative), nil
}

func rebaseKey(key, sourceRoot, targetRoot string) (string, error) {
	source := strings.TrimRight(pathKey(sourceRoot), `\/`)
	target := strings.TrimRight(pathKey(targetRoot), `\/`)
	if key == source {
		return target, nil
	}
	if strings.HasPrefix(key, source+`\`) || strings.HasPrefix(key, source+"/") {
		return target + key[len(source):], nil
	}
	return "", fmt.Errorf("白名单路径超出剧集目录：%s", key)
}

func rebaseForRootRename(album *Album, actions []*Action, targetRoot string) error {
	sourceRoot := album.Root
	for _, action := range actions {
		var err error
		action.Dst, err = rebasePath(action.Dst, sourceRoot, targetRoot)
		if err != nil {
			return err
		}
		if action.Src != "" {
			action.Src, err = rebasePath(action.Src, sourceRoot, targetRoot)
			if err != nil {
				return err
			}
		}
	}
	for _, episode := range album.Episodes {
		var err error
		episode.SeasonDir, err = rebasePath(episode.SeasonDir, sourceRoot, targetRoot)
		if err != nil {
			return err
		}
		if episode.NFOPath != "" {
			episode.NFOPath, err = rebasePath(episode.NFOPath, sourceRoot, targetRoot)
			if err != nil {
				return err
			}
		}
	}
	writable := map[string]struct{}{}
	for key := range album.writableFiles {
		value, err := rebaseKey(key, sourceRoot, targetRoot)
		if err != nil {
			return err
		}
		writable[value] = struct{}{}
	}
	dirs := map[string]struct{}{}
	for key := range album.allowedDirs {
		value, err := rebaseKey(key, sourceRoot, targetRoot)
		if err != nil {
			return err
		}
		dirs[value] = struct{}{}
	}
	media := map[string]struct{}{}
	for key := range album.mediaPaths {
		value, err := rebaseKey(key, sourceRoot, targetRoot)
		if err != nil {
			return err
		}
		media[value] = struct{}{}
	}
	renames := map[[2]string]struct{}{}
	for pair := range album.renamePairs {
		source, err := rebaseKey(pair[0], sourceRoot, targetRoot)
		if err != nil {
			return err
		}
		target, err := rebaseKey(pair[1], sourceRoot, targetRoot)
		if err != nil {
			return err
		}
		renames[[2]string{source, target}] = struct{}{}
	}
	album.writableFiles, album.allowedDirs, album.mediaPaths, album.renamePairs = writable, dirs, media, renames
	actions = append(actions, &Action{
		Phase: phaseRoot, Kind: "rename_root", Dst: targetRoot, Src: sourceRoot, Enabled: true,
		Desc: fmt.Sprintf("规范剧集目录名：%s -> %s", filepath.Base(sourceRoot), filepath.Base(targetRoot)),
	})
	album.Plan = actions
	album.PlannedRoot = targetRoot
	return nil
}

func buildWhitelists(album *Album) map[int]string {
	root := album.Root
	seasonDirs := map[int]string{}
	for number := 1; number <= album.SeasonCount; number++ {
		seasonDirs[number] = SeasonDirPath(root, number)
	}
	album.allowedDirs = map[string]struct{}{}
	for _, directory := range seasonDirs {
		album.allowedDirs[pathKey(directory)] = struct{}{}
	}
	writable := map[string]struct{}{pathKey(filepath.Join(root, TVShowName)): {}, pathKey(filepath.Join(root, PosterName)): {}}
	for number, directory := range seasonDirs {
		writable[pathKey(filepath.Join(directory, SeasonNFOName))] = struct{}{}
		writable[pathKey(filepath.Join(directory, PosterName))] = struct{}{}
		writable[pathKey(filepath.Join(directory, SeasonPosterName(number)))] = struct{}{}
		writable[pathKey(filepath.Join(root, SeasonPosterName(number)))] = struct{}{}
	}
	media := map[string]struct{}{}
	directories := []string{root}
	for _, directory := range seasonDirs {
		directories = append(directories, directory)
	}
	for _, episode := range album.Episodes {
		videoName := BaseVideoName(episode)
		coverName := BaseCoverName(episode)
		nfoName := BaseNFOName(episode)
		videoNames := nameVariants(episode, videoName, album.ShowName)
		nfoNames := nameVariants(episode, nfoName, album.ShowName)
		var coverNames map[string]struct{}
		if coverName != "" {
			coverNames = nameVariants(episode, coverName, album.ShowName)
		}
		for _, directory := range directories {
			for name := range nfoNames {
				writable[pathKey(filepath.Join(directory, name))] = struct{}{}
			}
			for name := range videoNames {
				media[pathKey(filepath.Join(directory, name))] = struct{}{}
			}
			for name := range coverNames {
				media[pathKey(filepath.Join(directory, name))] = struct{}{}
			}
		}
		videoPath := episode.Video.Path
		media[pathKey(videoPath)] = struct{}{}
		for name := range videoNames {
			media[pathKey(filepath.Join(filepath.Dir(videoPath), name))] = struct{}{}
		}
		sourceNFO := strings.TrimSuffix(videoPath, filepath.Ext(videoPath)) + ".nfo"
		writable[pathKey(sourceNFO)] = struct{}{}
		for name := range nfoNames {
			writable[pathKey(filepath.Join(filepath.Dir(sourceNFO), name))] = struct{}{}
		}
		if episode.ExistingNFOPath != "" {
			writable[pathKey(episode.ExistingNFOPath)] = struct{}{}
			for name := range nfoNames {
				writable[pathKey(filepath.Join(filepath.Dir(episode.ExistingNFOPath), name))] = struct{}{}
			}
		}
		if episode.Cover != nil {
			media[pathKey(episode.Cover.Path)] = struct{}{}
			for name := range coverNames {
				media[pathKey(filepath.Join(filepath.Dir(episode.Cover.Path), name))] = struct{}{}
			}
		}
	}
	album.writableFiles, album.mediaPaths = writable, media
	album.renamePairs = map[[2]string]struct{}{}
	return seasonDirs
}

func EffectiveSeasonPoster(album *Album, settings Settings, number int) string {
	return seasonPosterSource(album, settings, number, SeasonDirPath(album.Root, number))
}

func seasonPosterSource(album *Album, settings Settings, number int, seasonDir string) string {
	if settings.RemovesSeasonPoster(number) {
		return ""
	}
	if chosen := settings.SeasonPosters[number]; chosen != "" {
		return chosen
	}
	for _, existing := range []string{
		filepath.Join(seasonDir, SeasonPosterName(number)),
		filepath.Join(seasonDir, PosterName),
		filepath.Join(album.Root, SeasonPosterName(number)),
	} {
		if isFile(existing) {
			return existing
		}
	}
	for _, episode := range album.Episodes {
		if episode.Season == number && episode.Cover != nil {
			return episode.Cover.Path
		}
	}
	return ""
}

type planBuilder struct {
	album   *Album
	actions []*Action
	seen    map[string]struct{}
}

func (b *planBuilder) add(phase int, kind, destination string, source string, data []byte, description, group string) *Action {
	marker := pathKey(destination)
	enabled := true
	reason := ""
	switch kind {
	case "move":
		if source == "" || pathKey(source) == marker {
			return nil
		}
		if fileExists(destination) {
			enabled, reason = false, "目标季目录已有同名文件，为保护文件不覆盖"
		} else if _, found := b.seen[marker]; found {
			enabled, reason = false, "计划内有多个文件将移动到此路径"
		} else if _, found := b.album.mediaPaths[marker]; !found {
			enabled, reason = false, "移动路径不在允许清单内"
		} else if _, found := b.album.mediaPaths[pathKey(source)]; !found {
			enabled, reason = false, "移动来源不在允许清单内"
		} else {
			registerRename(b.album, source, destination)
		}
	case "delete":
		if !fileExists(destination) {
			return nil
		}
		if _, found := b.seen[marker]; found {
			enabled, reason = false, "计划内目标重复"
		}
	case "mkdir":
		if _, found := b.seen[marker]; found {
			enabled, reason = false, "重复目录"
		} else if fileExists(destination) && !isDir(destination) {
			enabled, reason = false, "目录目标已被同名文件占用"
		}
	default:
		if _, found := b.seen[marker]; found {
			enabled, reason = false, "计划内目标路径重复"
		} else if _, found := b.album.writableFiles[marker]; !found {
			enabled, reason = false, "目标不在允许写入的文件清单内"
		} else if isFile(destination) {
			if current, err := os.ReadFile(destination); err == nil && string(current) == string(data) {
				return nil
			}
		}
	}
	b.seen[marker] = struct{}{}
	action := &Action{Phase: phase, Kind: kind, Dst: destination, Src: source, Data: data, Desc: description, Group: group, Enabled: enabled, SkipReason: reason}
	b.actions = append(b.actions, action)
	return action
}

func sortActions(actions []*Action) {
	sort.SliceStable(actions, func(i, j int) bool {
		if actions[i].Phase != actions[j].Phase {
			return actions[i].Phase < actions[j].Phase
		}
		return pathKey(actions[i].Dst) < pathKey(actions[j].Dst)
	})
}

func BuildPlan(album *Album, settings Settings) ([]*Action, error) {
	if len(album.PlacementErrors) > 0 {
		album.Plan = nil
		return nil, fmt.Errorf("发现 %d 个位置异常的新增媒体，已阻止写盘；请将新增视频及同名封面移到专辑根目录后重新载入", len(album.PlacementErrors))
	}
	if len(album.ScanErrors) > 0 {
		album.Plan = nil
		return nil, fmt.Errorf("扫描不完整，已阻止写盘；请先处理运行日志中的访问错误")
	}
	blocked := 0
	for _, episode := range album.Episodes {
		if episode.RecoveryRequired || episode.ReviewRequired {
			blocked++
		}
	}
	if blocked > 0 {
		album.Plan = nil
		return nil, fmt.Errorf("有 %d 个条目缺少可靠原名或存在同名/NFO冲突，已阻止写盘；请查看状态列", blocked)
	}
	showName := album.ShowName
	if settings.ShowNameSet || settings.ShowName != "" {
		showName = settings.ShowName
	}
	validated, err := ValidateShowName(showName)
	if err != nil {
		return nil, err
	}
	album.ShowName = validated
	album.SeasonCount = max(1, settings.SeasonCount)
	counters := map[int]int{}
	for _, episode := range album.Episodes {
		if episode.Season <= 0 {
			episode.Season = 0
			episode.EpisodeNo = 0
			continue
		}
		episode.Season = min(episode.Season, album.SeasonCount)
		counters[episode.Season]++
		episode.EpisodeNo = counters[episode.Season]
	}
	seasonDirs := buildWhitelists(album)
	existingByEpisode := map[*Episode]string{}
	storageVideos := map[*Episode]string{}
	storageCovers := map[*Episode]string{}
	builder := &planBuilder{album: album, seen: map[string]struct{}{}}
	for _, episode := range album.Episodes {
		episode.SeasonDir = seasonDirs[episode.Season]
		episode.Title = strings.TrimSuffix(BaseVideoName(episode), filepath.Ext(BaseVideoName(episode)))
		episode.StorageNote = ""
		episode.StorageVideoName = ""
		storageVideos[episode] = BaseVideoName(episode)
		storageCovers[episode] = BaseCoverName(episode)
		if episode.Season == 0 {
			episode.SeasonDir = album.Root
			episode.NFOPath = ""
			extensionBytes := max(len(filepath.Ext(BaseVideoName(episode))), len(".nfo"))
			if episode.Cover != nil {
				extensionBytes = max(extensionBytes, len(filepath.Ext(episode.Cover.Path)))
			}
			videoName, rounds, requiredBytes := fitVideoFileName(BaseVideoName(episode), "", extensionBytes)
			storageVideos[episode] = videoName
			episode.StorageVideoName = videoName
			if episode.Cover != nil {
				stem := strings.TrimSuffix(videoName, filepath.Ext(videoName))
				storageCovers[episode] = stem + filepath.Ext(episode.Cover.Path)
			}
			if rounds > 0 {
				episode.StorageNote = fmt.Sprintf("文件名较长：原始主文件名已按每轮保留 75%% 的方式从尾部截断 %d 轮，目标 %d UTF-8 字节（上限 255），未分配季", rounds, requiredBytes)
			}
			album.mediaPaths[pathKey(filepath.Join(episode.SeasonDir, videoName))] = struct{}{}
			if storageCovers[episode] != "" {
				album.mediaPaths[pathKey(filepath.Join(episode.SeasonDir, storageCovers[episode]))] = struct{}{}
			}
			episode.Status = "未分配季"
			existingByEpisode[episode] = episode.ExistingNFOText
			continue
		}
		videoName, nfoName, coverName, note, err := EpisodeStorageNames(episode, album.ShowName)
		if err != nil {
			return nil, err
		}
		episodePrefix := episode.Code() + "."
		if note == "" && (len(videoName) <= len(episodePrefix) || !strings.EqualFold(videoName[:len(episodePrefix)], episodePrefix)) {
			return nil, fmt.Errorf("命名检查失败：%s 的目标名 %s 未包含季集号，且没有长文件名兼容原因", episode.Video.Name(), videoName)
		}
		storageVideos[episode], storageCovers[episode] = videoName, coverName
		episode.StorageVideoName = videoName
		episode.StorageNote = note
		episode.NFOPath = filepath.Join(episode.SeasonDir, nfoName)
		album.writableFiles[pathKey(episode.NFOPath)] = struct{}{}
		album.mediaPaths[pathKey(filepath.Join(episode.SeasonDir, videoName))] = struct{}{}
		if coverName != "" {
			album.mediaPaths[pathKey(filepath.Join(episode.SeasonDir, coverName))] = struct{}{}
		}
		existing, found, readErr := readTextFile(episode.NFOPath)
		if readErr != nil {
			return nil, fmt.Errorf("读取单集 NFO 失败：%w", readErr)
		}
		if !found || existing == "" {
			existing = episode.ExistingNFOText
		}
		existingByEpisode[episode] = existing
		episode.Status = "待处理"
	}
	for number := 1; number <= album.SeasonCount; number++ {
		directory := seasonDirs[number]
		builder.add(phaseMkdir, "mkdir", directory, "", nil, fmt.Sprintf("创建第 %d 季目录 %s", number, filepath.Base(directory)), "")
	}
	albumPoster := filepath.Join(album.Root, PosterName)
	if settings.PosterSource != "" {
		payload, readErr := PosterBytes(settings.PosterSource)
		if readErr != nil {
			album.Warnings = appendUnique(album.Warnings, fmt.Sprintf("专辑封面转换失败，本次不生成 %s：%v", PosterName, readErr))
		} else {
			builder.add(phasePoster, "write_bytes", albumPoster, "", payload, fmt.Sprintf("生成专辑封面 %s（来源：%s）", PosterName, filepath.Base(settings.PosterSource)), "")
		}
	} else if settings.PosterRemove && isFile(albumPoster) {
		builder.add(phasePoster, "delete", albumPoster, "", nil, "删除已有专辑封面 "+PosterName, "")
	}
	var originalNames []string
	for _, episode := range album.Episodes {
		originalNames = append(originalNames, strings.ToLower(BaseVideoName(episode)))
	}
	sort.Strings(originalNames)
	identitySeed := pathKey(album.Root) + "\n" + album.ShowName
	if len(originalNames) > 0 {
		identitySeed += "\n" + strings.Join(originalNames, "\n")
	}
	rootNFOText, _, readErr := readTextFile(filepath.Join(album.Root, TVShowName))
	if readErr != nil {
		return nil, fmt.Errorf("读取根 NFO 失败：%w", readErr)
	}
	album.TVShowNFO, err = BuildTVShowNFO(album.ShowName, rootNFOText, album.SeasonCount, LocalSeriesID(identitySeed))
	if err != nil {
		return nil, err
	}
	seriesID := SeriesIDFromNFO(album.TVShowNFO)
	if seriesID == "" {
		return nil, fmt.Errorf("生成的 tvshow.nfo 缺少剧集关联 ID")
	}
	album.SeriesID = seriesID
	seriesIdentity := SeriesIdentityFromNFO(album.TVShowNFO)
	usedIDs := map[string]struct{}{seriesID: {}}
	owners := map[string]string{}
	for _, episode := range album.Episodes {
		existingID := EpisodeIdentityFromNFO(existingByEpisode[episode])
		if existingID != "" {
			if owner, found := owners[existingID]; found {
				return nil, fmt.Errorf("多个单集 NFO 共用相同 ID %s：%s、%s", existingID, owner, episode.Video.Name())
			}
			owners[existingID] = episode.Video.Name()
			usedIDs[existingID] = struct{}{}
		}
	}
	for _, episode := range album.Episodes {
		existing := existingByEpisode[episode]
		existingID := EpisodeIdentityFromNFO(existing)
		episodeID := ""
		if existingID != "" {
			episode.PersistentID = existingID
		}
		if episode.Season == 0 {
			episode.PlannedNFO = ""
			continue
		}
		if existingID == "" {
			episodeID = LocalEpisodeID(seriesID, BaseVideoName(episode), usedIDs)
			usedIDs[episodeID] = struct{}{}
			episode.PersistentID = episodeID
		}
		episode.PlannedNFO = BuildEpisodeNFO(episode, album.ShowName, existing, episodeID)
	}
	album.SeasonNFOs = map[int]string{}
	album.SeasonPlannedPoster = map[int]bool{}
	for number := 1; number <= album.SeasonCount; number++ {
		directory := seasonDirs[number]
		named := filepath.Join(directory, SeasonPosterName(number))
		legacy := filepath.Join(directory, PosterName)
		oldRoot := filepath.Join(album.Root, SeasonPosterName(number))
		source := seasonPosterSource(album, settings, number, directory)
		removing := settings.RemovesSeasonPoster(number)
		if source != "" {
			payload, readErr := PosterBytes(source)
			if readErr != nil {
				album.SeasonPlannedPoster[number] = false
				album.Warnings = appendUnique(album.Warnings, fmt.Sprintf("第 %d 季封面转换失败：%v", number, readErr))
			} else {
				builder.add(phasePoster, "write_bytes", named, "", payload, fmt.Sprintf("第 %d 季封面 %s/%s", number, filepath.Base(directory), filepath.Base(named)), "")
				album.SeasonPlannedPoster[number] = true
			}
		} else {
			album.SeasonPlannedPoster[number] = false
		}
		if removing && isFile(named) {
			builder.add(phasePoster, "delete", named, "", nil, fmt.Sprintf("删除第 %d 季封面 %s", number, filepath.Base(named)), "")
		}
		if isFile(legacy) && (removing || album.SeasonPlannedPoster[number] || isFile(named)) {
			builder.add(phasePoster, "delete", legacy, "", nil, fmt.Sprintf("清理旧版重复季封面 %s/%s", filepath.Base(directory), PosterName), "")
		}
		if isFile(oldRoot) && (removing || album.SeasonPlannedPoster[number] || isFile(named)) {
			builder.add(phasePoster, "delete", oldRoot, "", nil, "清理旧位置季封面 "+filepath.Base(oldRoot), "")
		}
		seasonNFOText, _, readErr := readTextFile(filepath.Join(directory, SeasonNFOName))
		if readErr != nil {
			return nil, fmt.Errorf("读取第 %d 季 NFO 失败：%w", number, readErr)
		}
		album.SeasonNFOs[number] = BuildSeasonNFO(number, album.ShowName, seasonNFOText, seriesIdentity)
	}
	builder.add(phaseNFO, "write", filepath.Join(album.Root, TVShowName), "", []byte(album.TVShowNFO), "写入/更新 "+TVShowName+"（剧集名："+album.ShowName+"）", "")
	for number := 1; number <= album.SeasonCount; number++ {
		directory := seasonDirs[number]
		builder.add(phaseNFO, "write", filepath.Join(directory, SeasonNFOName), "", []byte(album.SeasonNFOs[number]), fmt.Sprintf("第 %d 季元数据 %s/%s", number, filepath.Base(directory), SeasonNFOName), "")
	}
	nfoActions := make([]*Action, len(album.Episodes))
	videoMoves := make([]*Action, len(album.Episodes))
	coverMoves := make([]*Action, len(album.Episodes))
	for index, episode := range album.Episodes {
		if episode.Season == 0 {
			continue
		}
		group := fmt.Sprintf("episode:%d", index)
		nfoActions[index] = builder.add(phaseNFO, "write", episode.NFOPath, "", []byte(episode.PlannedNFO), fmt.Sprintf("%s 单集 NFO：%s（季 %d / 第 %d 集）", episode.Code(), episode.Title, episode.Season, episode.EpisodeNo), group)
	}
	for index, episode := range album.Episodes {
		group := fmt.Sprintf("episode:%d", index)
		videoName := storageVideos[episode]
		videoDescription := "取消分季：将视频移回专辑根目录并恢复原名 " + episode.Video.Name()
		if episode.Season > 0 {
			videoDescription = fmt.Sprintf("第 %d 季：移动/重命名视频 %s", episode.Season, episode.Video.Name())
		}
		videoMoves[index] = builder.add(phaseMove, "move", filepath.Join(episode.SeasonDir, videoName), episode.Video.Path, nil, videoDescription, group)
		if episode.Cover != nil {
			coverName := storageCovers[episode]
			coverDescription := "取消分季：将同名封面移回专辑根目录并恢复原名 " + episode.Cover.Name()
			if episode.Season > 0 {
				coverDescription = fmt.Sprintf("第 %d 季：移动/重命名封面 %s", episode.Season, episode.Cover.Name())
			}
			coverMoves[index] = builder.add(phaseMove, "move", filepath.Join(episode.SeasonDir, coverName), episode.Cover.Path, nil, coverDescription, group)
		}
	}
	for index, episode := range album.Episodes {
		old := episode.ExistingNFOPath
		hasOld := false
		reason := ""
		if episode.Season == 0 {
			hasOld = old != "" && isFile(old) && pathKey(filepath.Dir(old)) != pathKey(album.Root)
		} else {
			hasOld = old != "" && isFile(old) && pathKey(old) != pathKey(episode.NFOPath)
			if old == "" || pathKey(old) != pathKey(episode.NFOPath) {
				if isFile(episode.NFOPath) {
					reason = "目标 NFO 已存在且不属于当前条目，为保护文件不覆盖"
				}
			}
		}
		group := []*Action{nfoActions[index], videoMoves[index], coverMoves[index]}
		if reason == "" {
			for _, action := range group {
				if action != nil && !action.Enabled {
					reason = action.SkipReason
					break
				}
			}
		}
		if reason != "" {
			disableGroup(group, reason)
			episode.Status = "条目已整组跳过：" + reason
			continue
		}
		if hasOld {
			cleanup := builder.add(phaseCleanup, "delete", old, "", nil, "清理原位置的旧 NFO："+filepath.Base(old), fmt.Sprintf("episode:%d", index))
			if cleanup != nil && !cleanup.Enabled {
				disableGroup(group, cleanup.SkipReason)
				episode.Status = "条目已整组跳过：" + cleanup.SkipReason
				continue
			}
		}
		if episode.Season == 0 {
			episode.Status = "未分配季：视频和同名封面保留在专辑根目录，不生成单集 NFO"
		}
	}
	desiredRoot := filepath.Join(filepath.Dir(album.Root), album.ShowName)
	album.PlannedRoot = desiredRoot
	album.Plan = builder.actions
	if pathKey(desiredRoot) != pathKey(album.Root) {
		if fileExists(desiredRoot) {
			sortActions(album.Plan)
			return album.Plan, fmt.Errorf("标准剧集目录已存在，无法安全改名：%s", desiredRoot)
		}
		if err := rebaseForRootRename(album, album.Plan, desiredRoot); err != nil {
			return album.Plan, err
		}
	}
	sortActions(album.Plan)
	for _, episode := range album.Episodes {
		if strings.HasPrefix(episode.Status, "条目已整组跳过") {
			return album.Plan, fmt.Errorf("有条目存在目标冲突，已阻止整批写盘；请查看状态列")
		}
	}
	for _, action := range album.Plan {
		if !action.Enabled {
			return album.Plan, fmt.Errorf("计划存在目标冲突，已阻止整批写盘：%s：%s", action.Desc, action.SkipReason)
		}
	}
	return album.Plan, nil
}

func disableGroup(actions []*Action, reason string) {
	for _, action := range actions {
		if action != nil {
			action.Enabled = false
			if action.SkipReason == "" {
				action.SkipReason = reason
			}
		}
	}
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
