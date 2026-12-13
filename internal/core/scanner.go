package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type mediaGroup struct {
	parent string
	stem   string
}

func isManagedImage(path, root string) bool {
	name := strings.ToLower(filepath.Base(path))
	parent := filepath.Dir(path)
	if strings.EqualFold(name, PosterName) {
		if pathKey(parent) == pathKey(root) {
			return true
		}
		if _, found := SeasonFromDir(filepath.Base(parent)); found {
			return true
		}
	}
	if seasonPosterPattern.MatchString(name) {
		if pathKey(parent) == pathKey(root) {
			return true
		}
		if _, found := SeasonFromDir(filepath.Base(parent)); found {
			return true
		}
	}
	return false
}

func iterMediaFiles(root string) ([]string, []string) {
	var files, errorsFound []string
	stack := []string{root}
	visited := map[string]struct{}{}
	for len(stack) > 0 {
		folder := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		resolved, err := resolvedRoot(folder)
		if err != nil {
			errorsFound = append(errorsFound, fmt.Sprintf("%s：%v", folder, err))
			continue
		}
		marker := pathKey(resolved)
		if _, found := visited[marker]; found {
			continue
		}
		visited[marker] = struct{}{}
		entries, err := os.ReadDir(folder)
		if err != nil {
			errorsFound = append(errorsFound, fmt.Sprintf("%s：%v", folder, err))
			continue
		}
		for _, entry := range entries {
			path := filepath.Join(folder, entry.Name())
			info, err := os.Stat(path)
			if err != nil {
				errorsFound = append(errorsFound, fmt.Sprintf("%s：%v", path, err))
				continue
			}
			if info.IsDir() {
				if !strings.HasPrefix(entry.Name(), ".") {
					stack = append(stack, path)
				}
			} else if info.Mode().IsRegular() {
				files = append(files, path)
			}
		}
	}
	return files, errorsFound
}

func safeStat(path string) (int64, int64, string) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0, fmt.Sprintf("%s：%v", path, err)
	}
	return info.Size(), info.ModTime().Unix(), ""
}

func readNFOFields(path string) (map[string]string, error) {
	text, found, err := readTextFile(path)
	if err != nil {
		return nil, err
	}
	if !found {
		return map[string]string{}, nil
	}
	return ParseNFO(text), nil
}

func nfoEpisodeCode(fields map[string]string) string {
	season, err1 := strconv.Atoi(fields["season"])
	episode, err2 := strconv.Atoi(fields["episode"])
	if err1 != nil || season < 1 {
		season = 1
	}
	if err2 != nil || episode < 1 {
		episode = 1
	}
	return fmt.Sprintf("S%02dE%02d", season, episode)
}

func uniqueStrings(values ...string) []string {
	seen := map[string]bool{}
	var result []string
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

func validOriginalName(original, videoName string) bool {
	if original == "" || strings.TrimSpace(original) != original || filepath.Base(original) != original ||
		!strings.EqualFold(filepath.Ext(original), filepath.Ext(videoName)) {
		return false
	}
	_, err := ValidateShowName(original)
	return err == nil
}

func restoreOriginalName(videoName string, fields map[string]string, showNames []string) (string, string) {
	original := fields["original_filename"]
	valid := validOriginalName(original, videoName)
	if valid {
		for _, showName := range showNames {
			recoveredOriginal, _, originalManaged := StripStandardPrefixes(original, showName)
			recoveredVideo, videoPrefix, videoManaged := StripStandardPrefixes(videoName, showName)
			if originalManaged && videoManaged && strings.EqualFold(recoveredOriginal, recoveredVideo) {
				return recoveredOriginal, videoPrefix
			}
		}
	}
	if valid && strings.EqualFold(videoName, original) {
		return videoName, ""
	}
	if valid && fields["storage_filename"] != "" && strings.EqualFold(videoName, fields["storage_filename"]) {
		prefix := nfoEpisodeCode(fields) + "."
		videoPrefixed := len(videoName) > len(prefix) && strings.EqualFold(videoName[:len(prefix)], prefix)
		originalPrefixed := len(original) > len(prefix) && strings.EqualFold(original[:len(prefix)], prefix)
		if videoPrefixed && !originalPrefixed {
			return original, prefix
		}
		return original, ""
	}
	if valid {
		for _, showName := range showNames {
			if HasStandardPrefix(videoName, original, showName) {
				return original, videoName[:len(videoName)-len(original)]
			}
		}
	}
	if valid {
		for _, showName := range showNames {
			if strings.EqualFold(videoName, AddShowPrefix(original, showName)) {
				return original, showName + "."
			}
			stripped, prefix, found := StripEpisodePrefix(videoName, showName)
			if found && strings.EqualFold(stripped, original) {
				return original, prefix
			}
			expected := AddEpisodePrefix(original, showName, nfoEpisodeCode(fields))
			if strings.EqualFold(videoName, expected) {
				return original, showName + "."
			}
		}
	}
	for _, showName := range showNames {
		if stripped, prefix, found := StripStandardPrefixes(videoName, showName); found {
			return stripped, prefix
		}
	}
	for _, showName := range showNames {
		if stripped, found := StripShowPrefix(videoName, showName); found {
			if len(stripped) < 5 || !isDigits(stripped[:4]) || stripped[4] != '.' {
				return stripped, showName + "."
			}
		}
	}
	return videoName, ""
}

func ScanAlbum(root string, settings Settings) (*Album, error) {
	root, err := resolvedRoot(root)
	if err != nil {
		return nil, err
	}
	folderShowName, source := ParseShowName(filepath.Base(root))
	var managedPaths map[string]struct{}
	generated := fileExists(filepath.Join(root, RecoveryFileName))
	if generated {
		snapshot, recoveryErr := loadRecoverySnapshot(root)
		if recoveryErr != nil {
			return nil, fmt.Errorf("读取恢复配置失败：%w", recoveryErr)
		}
		managedPaths = recoveryMediaPaths(snapshot)
	}
	savedFields, err := readNFOFields(filepath.Join(root, TVShowName))
	if err != nil {
		return nil, fmt.Errorf("读取根 NFO 失败：%w", err)
	}
	savedShowName := firstNonempty(strings.TrimSpace(savedFields["showtitle"]), strings.TrimSpace(savedFields["title"]))
	showName := folderShowName
	if settings.ShowNameSet {
		showName = strings.TrimSpace(settings.ShowName)
		source = "沿用界面中编辑的剧名"
	} else if savedShowName != "" {
		showName = savedShowName
		source = "取自已有 tvshow.nfo"
	}
	seasonCount := max(1, settings.SeasonCount)
	if generated {
		entries, readErr := os.ReadDir(root)
		if readErr != nil {
			return nil, fmt.Errorf("读取已生成专辑的季目录失败：%w", readErr)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				if season, found := SeasonFromDir(entry.Name()); found {
					seasonCount = min(99, max(seasonCount, season))
				}
			}
		}
	}
	album := &Album{
		Root: root, ShowName: showName, NameSource: source, SeasonCount: seasonCount,
		SeriesID:     firstNonempty(savedFields["id"], savedFields["tvdbid"], savedFields["tmdbid"]),
		BackendLabel: "CPU 多线程", SeasonNFOs: map[int]string{}, SeasonPlannedPoster: map[int]bool{},
	}
	files, scanErrors := iterMediaFiles(root)
	videos := map[mediaGroup][]*FileInfo{}
	images := map[mediaGroup][]*FileInfo{}
	seasonOfDir := map[string]int{}
	rootKey := pathKey(root)
	unexpectedPlacement := func(path string) bool {
		if !generated || pathKey(filepath.Dir(path)) == rootKey {
			return false
		}
		relative, relErr := recoveryRelative(root, path)
		if relErr != nil {
			return true
		}
		_, known := managedPaths[strings.ToLower(filepath.ToSlash(relative))]
		return !known
	}
	for _, path := range files {
		ext := strings.ToLower(filepath.Ext(path))
		if !VideoExtensions[ext] && !ImageExtensions[ext] {
			album.IgnoredFiles++
			continue
		}
		if ImageExtensions[ext] && isManagedImage(path, root) {
			album.IgnoredFiles++
			continue
		}
		if unexpectedPlacement(path) {
			relative, relErr := filepath.Rel(root, path)
			if relErr != nil {
				relative = path
			}
			album.PlacementErrors = append(album.PlacementErrors, filepath.ToSlash(relative))
		}
		size, mtime, statError := safeStat(path)
		if statError != "" {
			scanErrors = append(scanErrors, statError)
		}
		info := &FileInfo{Path: path, Size: size, Mtime: mtime, Ext: ext}
		parent := pathKey(filepath.Dir(path))
		if _, found := seasonOfDir[parent]; !found {
			season, ok := SeasonFromDir(filepath.Base(filepath.Dir(path)))
			if !ok {
				season = 1
			}
			seasonOfDir[parent] = season
		}
		stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		key := mediaGroup{parent: parent, stem: strings.ToLower(stem)}
		if VideoExtensions[ext] {
			videos[key] = append(videos[key], info)
		} else {
			images[key] = append(images[key], info)
		}
	}
	album.ScanErrors = scanErrors
	for _, scanError := range scanErrors {
		album.Warnings = append(album.Warnings, "扫描访问失败："+scanError)
	}
	keys := make([]mediaGroup, 0, len(videos))
	for key := range videos {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		left, right := naturalKey(keys[i].stem), naturalKey(keys[j].stem)
		if left != right {
			return left < right
		}
		return keys[i].parent < keys[j].parent
	})
	for index, key := range keys {
		candidates := videos[key]
		sort.Slice(candidates, func(i, j int) bool {
			left, right := videoPriority[candidates[i].Ext], videoPriority[candidates[j].Ext]
			if left != right {
				return left < right
			}
			return strings.ToLower(candidates[i].Name()) < strings.ToLower(candidates[j].Name())
		})
		covers := images[key]
		sort.Slice(covers, func(i, j int) bool {
			left, right := imagePriority[covers[i].Ext], imagePriority[covers[j].Ext]
			if left != right {
				return left < right
			}
			return strings.ToLower(covers[i].Name()) < strings.ToLower(covers[j].Name())
		})
		video := candidates[0]
		var cover *FileInfo
		if len(covers) > 0 {
			cover = covers[0]
		}
		var issues []string
		review := len(candidates) > 1
		if len(candidates) > 1 {
			var names []string
			for _, other := range candidates[1:] {
				names = append(names, other.Name())
			}
			issues = append(issues, fmt.Sprintf("同名视频有多个，已采用 %s，忽略 %s", video.Name(), strings.Join(names, "、")))
		}
		if cover == nil {
			issues = append(issues, "缺少同名封面图")
		}
		if len(covers) > 1 {
			var names []string
			for _, other := range covers[1:] {
				names = append(names, other.Name())
			}
			issues = append(issues, fmt.Sprintf("同名封面有多张，已采用 %s，忽略 %s", cover.Name(), strings.Join(names, "、")))
		}
		season := seasonOfDir[key.parent]
		if generated && key.parent == rootKey {
			season = 0
		} else {
			season = min(season, seasonCount)
		}
		existingPath := strings.TrimSuffix(video.Path, filepath.Ext(video.Path)) + ".nfo"
		var existingText string
		existingLoaded := false
		fields := map[string]string{}
		if isFile(existingPath) {
			payload, readErr := os.ReadFile(existingPath)
			if readErr != nil {
				review = true
				issues = append(issues, fmt.Sprintf("已有 NFO 读取失败：%v", readErr))
			} else {
				existingLoaded = true
				existingText = strings.ToValidUTF8(string(payload), "�")
				fields = ParseNFO(existingText)
			}
		}
		showNames := uniqueStrings(append([]string{strings.TrimSpace(fields["showtitle"])}, uniqueStrings(savedShowName, showName)...)...)
		originalField := fields["original_filename"]
		originalValid := validOriginalName(originalField, video.Name())
		original, appliedPrefix := restoreOriginalName(video.Name(), fields, showNames)
		original, removedCharacters := SanitizeVideoFileName(original)
		if len(removedCharacters) > 0 {
			cleanup := fmt.Sprintf("文件名清理：%s -> %s；处理：%s", video.Name(), original, strings.Join(removedCharacters, "、"))
			issues = append(issues, cleanup)
			album.Warnings = append(album.Warnings, cleanup)
		}
		managedVideo := false
		managedOriginal := false
		for _, candidate := range showNames {
			managedVideo = managedVideo || HasStandardNamePrefix(video.Name(), candidate)
			managedOriginal = managedOriginal || originalValid && HasStandardNamePrefix(originalField, candidate)
		}
		recovery := (managedVideo || managedOriginal) && appliedPrefix == ""
		if recovery {
			issues = append(issues, "管理命名缺少可验证的 original_filename，已阻止生成以避免叠加前缀")
		}
		if originalField != "" && !originalValid {
			issues = append(issues, "已有 NFO 的 original_filename 含 Windows 非法字符、路径分隔符或扩展名不匹配，已按实际磁盘文件名恢复")
		}
		sourceKey := pathKey(filepath.Dir(video.Path))
		if relative, relErr := filepath.Rel(root, filepath.Dir(video.Path)); relErr == nil {
			sourceKey = strings.ToLower(filepath.ToSlash(relative))
			if sourceKey == "." {
				sourceKey = ""
			}
		}
		var altCovers []*FileInfo
		if len(covers) > 1 {
			altCovers = covers[1:]
		}
		episode := &Episode{
			Order: index, Key: pathKey(video.Path), Video: video, Season: season, EpisodeNo: 1,
			Title: strings.TrimSuffix(original, filepath.Ext(original)), Cover: cover, AltCovers: altCovers,
			ExistingNFOPath: existingPath, ExistingNFOText: existingText, HasExistingNFO: existingLoaded,
			OriginalVideoName: original, AppliedPrefix: appliedPrefix, PersistentID: fields["id"],
			SourceKey: sourceKey, RecoveryRequired: recovery, ReviewRequired: review,
			NFOFields: fields, Issues: issues, Status: "待处理",
		}
		if season == 0 {
			episode.EpisodeNo = 0
			episode.Status = "未分配季"
		}
		if unexpectedPlacement(video.Path) {
			episode.ReviewRequired = true
			episode.Issues = append(episode.Issues, "异常位置：新增视频及同名封面必须放入专辑根目录，不能自行放入季目录")
		}
		if !existingLoaded {
			episode.ExistingNFOPath = ""
		}
		album.Episodes = append(album.Episodes, episode)
	}
	sort.SliceStable(album.Episodes, func(i, j int) bool {
		if album.Episodes[i].Season != album.Episodes[j].Season {
			return album.Episodes[i].Season < album.Episodes[j].Season
		}
		return album.Episodes[i].Order < album.Episodes[j].Order
	})
	for index, episode := range album.Episodes {
		episode.Order = index
	}
	for key, values := range images {
		if _, found := videos[key]; !found {
			album.OrphanImages = append(album.OrphanImages, values...)
		}
	}
	if len(album.Episodes) == 0 {
		album.Warnings = append(album.Warnings, "文件夹及其子目录中没有识别到视频文件")
	}
	if len(album.OrphanImages) > 0 {
		album.Warnings = append(album.Warnings, fmt.Sprintf("有 %d 张图片没有同名视频，已跳过", len(album.OrphanImages)))
	}
	if len(album.PlacementErrors) > 0 {
		sort.Strings(album.PlacementErrors)
		album.Warnings = append(album.Warnings, fmt.Sprintf("异常：发现 %d 个未经本软件整理而放入季目录或其它子目录的新增媒体；新增视频及同名封面必须放在专辑根目录，已阻止生成", len(album.PlacementErrors)))
	}
	if generated {
		unassigned := 0
		for _, episode := range album.Episodes {
			if episode.Season == 0 {
				unassigned++
			}
		}
		album.Warnings = append(album.Warnings, fmt.Sprintf("已读取既有生成记录；根目录中有 %d 个未分配季的视频，可在列表中分配或保持未分配", unassigned))
	}
	if strings.Contains(source, "没有【】") {
		album.Warnings = append(album.Warnings, fmt.Sprintf("剧集名取自整个文件夹名：%s（建议用【剧集名】命名）", showName))
	}
	if isFile(filepath.Join(root, TVShowName)) {
		album.Warnings = append(album.Warnings, "专辑根目录已存在 tvshow.nfo，生成时会更新它")
	}
	return album, nil
}

type ProgressFunc func(done, total int, message string)

func AnalyzeAlbum(ctx context.Context, album *Album, _ string, threads int, progress ProgressFunc) {
	type task struct {
		info  *FileInfo
		video bool
	}
	var tasks []task
	for _, episode := range album.Episodes {
		if episode.Video != nil {
			tasks = append(tasks, task{info: episode.Video, video: true})
		}
		if episode.Cover != nil {
			tasks = append(tasks, task{info: episode.Cover})
		}
	}
	total := max(1, len(tasks))
	if progress != nil {
		progress(0, total, "准备解析媒体信息")
	}
	jobs := make(chan task)
	var wait sync.WaitGroup
	var done int
	var doneLock sync.Mutex
	for range NormalizeThreads(threads) {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for item := range jobs {
				if item.video {
					ProbeVideo(item.info)
				} else {
					ProbeCover(item.info)
				}
				doneLock.Lock()
				done++
				current := done
				doneLock.Unlock()
				if progress != nil {
					progress(current, total, fmt.Sprintf("解析视频/封面信息 %d/%d", current, total))
				}
			}
		}()
	}
send:
	for _, item := range tasks {
		select {
		case jobs <- item:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wait.Wait()
	if ctx.Err() != nil {
		return
	}
	ComputeFingerprints(album, threads)
	album.BackendLabel = "CPU 多线程"
	if progress != nil {
		progress(total, total, "媒体信息解析完成")
	}
	AddDuplicateWarnings(album)
}

func AddDuplicateWarnings(album *Album) {
	buckets := map[string][]int{}
	for index, episode := range album.Episodes {
		if episode.Fingerprint != "" {
			buckets[episode.Fingerprint] = append(buckets[episode.Fingerprint], index)
		}
	}
	for _, hash := range sortedKeys(buckets) {
		indices := buckets[hash]
		if len(indices) < 2 {
			continue
		}
		var values []string
		for _, index := range indices {
			values = append(values, strconv.Itoa(index+1))
		}
		album.Warnings = append(album.Warnings, fmt.Sprintf("第 %s 项的封面图内容完全相同（指纹 %s）", strings.Join(values, "、"), hash[:8]))
	}
}
