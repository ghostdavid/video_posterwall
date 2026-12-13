package core

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	bracketPattern       = regexp.MustCompile(`【+(.*?)】+`)
	legacyFolderPattern  = regexp.MustCompile(`^(.*?)\s*\(\d{4}\)$`)
	invalidNamePattern   = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
	seasonDirPattern     = regexp.MustCompile(`(?i)^season\s*(\d+)$`)
	episodeCodePattern   = regexp.MustCompile(`(?i)(^|[^A-Z0-9])S\d{2}E\d{2,}([^A-Z0-9]|$)`)
	episodePrefixPattern = regexp.MustCompile(`(?i)^(S\d{2}E\d{2,})\.(.+)$`)
	seasonPosterPattern  = regexp.MustCompile(`(?i)^season\d+-poster\.(jpg|jpeg|png|webp)$`)
	naturalPartPattern   = regexp.MustCompile(`(\d+)`)
)

func ValidateShowName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("剧名不能为空")
	}
	if invalidNamePattern.MatchString(name) || !utf8.ValidString(name) {
		return "", fmt.Errorf(`剧名不能包含 < > : " / \ | ? * 或控制字符`)
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || name == "." || name == ".." {
		return "", fmt.Errorf("剧名不能以句点或空格结尾")
	}
	prefix, _, _ := strings.Cut(name, ".")
	switch strings.ToUpper(prefix) {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return "", fmt.Errorf("剧名使用了 Windows 保留设备名")
	}
	return name, nil
}

func SanitizeVideoFileName(name string) (string, []string) {
	var cleaned strings.Builder
	removed := []string{}
	seen := map[string]bool{}
	record := func(value string) {
		if !seen[value] {
			seen[value] = true
			removed = append(removed, value)
		}
	}
	for _, char := range name {
		if char < 32 || char == 127 || strings.ContainsRune(`<>:"/\|?*`, char) || char == '／' || char == '＼' {
			label := string(char)
			if char < 32 || char == 127 {
				label = fmt.Sprintf("U+%04X", char)
			}
			record(label)
			continue
		}
		cleaned.WriteRune(char)
	}
	result := strings.TrimRight(cleaned.String(), " .")
	if result != cleaned.String() {
		record("末尾空格或句点")
	}
	extension := filepath.Ext(result)
	if result == "" || result == "." || result == ".." || strings.TrimSuffix(result, extension) == "" {
		if extension == "." || extension == ".." {
			extension = ""
		}
		result = "未命名" + extension
		record("空主文件名已改为未命名")
	}
	return result, removed
}

func ParseShowName(folderName string) (string, string) {
	raw := folderName
	if match := bracketPattern.FindStringSubmatch(raw); len(match) > 1 {
		name := strings.TrimSpace(match[1])
		name = strings.TrimLeft(name, "【")
		name = strings.TrimRight(name, "】")
		name = strings.Trim(strings.TrimSpace(name), "【】")
		name = strings.TrimSpace(name)
		if name != "" {
			return name, "取自文件夹名中第一对【】之间的文本"
		}
	}
	if match := legacyFolderPattern.FindStringSubmatch(strings.TrimSpace(raw)); len(match) > 1 && strings.TrimSpace(match[1]) != "" {
		return strings.TrimSpace(match[1]), "取自旧版标准剧集目录名，已移除末尾年份"
	}
	name := strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), "【】"))
	if name == "" {
		name = "Untitled"
	}
	return name, "文件夹名中没有【】，已使用整个文件夹名"
}

func SeasonFromDir(name string) (int, bool) {
	match := seasonDirPattern.FindStringSubmatch(strings.TrimSpace(name))
	if len(match) < 2 {
		return 0, false
	}
	value, err := strconv.Atoi(match[1])
	return value, err == nil
}

func AddShowPrefix(filename, showName string) string { return showName + "." + filename }

func AddEpisodeCodePrefix(filename, code string) string {
	if len(filename) > len(code) && strings.EqualFold(filename[:len(code)], code) && filename[len(code)] == '.' {
		return filename
	}
	return code + "." + filename
}

func AddEpisodePrefix(filename, showName, code string) string {
	if location := episodeCodePattern.FindStringIndex(filename); location != nil {
		start, end := location[0], location[1]
		if start < end && !isASCIILetterDigit(filename[start]) {
			start++
		}
		if end > start && end < len(filename) && !isASCIILetterDigit(filename[end-1]) {
			end--
		}
		return showName + "." + filename[:start] + code + filename[end:]
	}
	return showName + "." + code + "." + filename
}

func isASCIILetterDigit(value byte) bool {
	return value >= 'A' && value <= 'Z' || value >= 'a' && value <= 'z' || value >= '0' && value <= '9'
}

func StripStandardPrefix(filename, showName string) (string, string, bool) {
	pattern := regexp.MustCompile(`(?i)^(` + regexp.QuoteMeta(showName) + `\.(?:\d{4}\.)?S\d{2}E\d{2,}\.)`)
	location := pattern.FindStringIndex(filename)
	if location == nil || location[1] >= len(filename) {
		return filename, "", false
	}
	prefix := filename[:location[1]]
	return filename[location[1]:], prefix, true
}

func StripStandardPrefixes(filename, showName string) (string, string, bool) {
	original := filename
	var prefixes strings.Builder
	for {
		stripped, prefix, ok := StripStandardPrefix(original, showName)
		if !ok {
			break
		}
		original = stripped
		prefixes.WriteString(prefix)
	}
	return original, prefixes.String(), prefixes.Len() > 0
}

func AddStandardPrefix(filename, showName, code string) (string, error) {
	showName, err := ValidateShowName(showName)
	if err != nil {
		return "", err
	}
	original, _, found := StripStandardPrefixes(filename, showName)
	if !found {
		original = filename
	}
	matched, _ := regexp.MatchString(`(?i)^`+regexp.QuoteMeta(code)+`\.`, original)
	if matched {
		return showName + "." + original, nil
	}
	return showName + "." + code + "." + original, nil
}

func HasStandardNamePrefix(filename, showName string) bool {
	_, _, found := StripStandardPrefix(filename, showName)
	return found
}

func HasStandardPrefix(filename, original, showName string) bool {
	if original == "" || len(filename) < len(original) || !strings.EqualFold(filename[len(filename)-len(original):], original) {
		return false
	}
	prefix := filename[:len(filename)-len(original)]
	matched, _ := regexp.MatchString(`(?i)^(?:`+regexp.QuoteMeta(showName)+`\.(?:\d{4}\.)?(?:S\d{2}E\d{2,}\.)?|S\d{2}E\d{2,}\.)$`, prefix)
	return matched
}

func StripShowPrefix(filename, showName string) (string, bool) {
	prefix := showName + "."
	if len(filename) > len(prefix) && strings.EqualFold(filename[:len(prefix)], prefix) {
		return filename[len(prefix):], true
	}
	return filename, false
}

func StripEpisodePrefix(filename, showName string) (string, string, bool) {
	remainder, found := StripShowPrefix(filename, showName)
	if !found {
		return filename, "", false
	}
	match := episodePrefixPattern.FindStringSubmatch(remainder)
	if len(match) < 3 {
		return filename, "", false
	}
	return match[2], showName + "." + match[1] + ".", true
}

func naturalKey(text string) string {
	parts := naturalPartPattern.FindAllStringSubmatch(text, -1)
	if len(parts) == 0 {
		return strings.ToLower(text)
	}
	var result strings.Builder
	remaining := text
	for len(remaining) > 0 {
		location := naturalPartPattern.FindStringIndex(remaining)
		if location == nil {
			result.WriteString(strings.ToLower(remaining))
			break
		}
		result.WriteString(strings.ToLower(remaining[:location[0]]))
		number := remaining[location[0]:location[1]]
		for len(number) > 1 && number[0] == '0' {
			number = number[1:]
		}
		result.WriteString(strings.Repeat("0", max(0, 12-len(number))) + number)
		result.WriteByte('|')
		remaining = remaining[location[1]:]
	}
	return result.String()
}

func BaseCoverName(episode *Episode) string {
	if episode.Cover == nil {
		return ""
	}
	base := strings.TrimSuffix(BaseVideoName(episode), filepath.Ext(BaseVideoName(episode)))
	return base + filepath.Ext(episode.Cover.Path)
}

func BaseNFOName(episode *Episode) string {
	base := BaseVideoName(episode)
	return strings.TrimSuffix(base, filepath.Ext(base)) + ".nfo"
}

func BaseVideoName(episode *Episode) string {
	if episode.OriginalVideoName != "" {
		return episode.OriginalVideoName
	}
	return episode.Video.Name()
}

func fitVideoFileName(original, code string, extensionBytes int) (string, int, int) {
	extension := filepath.Ext(original)
	prefix := ""
	body := strings.TrimSuffix(original, extension)
	if code != "" {
		prefix = code + "."
		if len(body) > len(prefix) && strings.EqualFold(body[:len(prefix)], prefix) {
			body = body[len(prefix):]
		}
	}
	for rounds := 0; ; rounds++ {
		requiredBytes := len(prefix) + len(body) + extensionBytes
		if requiredBytes <= 255 {
			return prefix + body + extension, rounds, requiredBytes
		}
		characters := []rune(body)
		if len(characters) == 0 {
			return prefix + body + extension, rounds, requiredBytes
		}
		keep := len(characters) * 3 / 4
		if keep == len(characters) {
			keep--
		}
		if keep < 1 && len(characters) > 1 {
			keep = 1
		}
		body = string(characters[:max(0, keep)])
	}
}

func EpisodeStorageNames(episode *Episode, showName string) (string, string, string, string, error) {
	if _, err := ValidateShowName(showName); err != nil {
		return "", "", "", "", err
	}
	original, _, found := StripStandardPrefixes(BaseVideoName(episode), showName)
	if !found {
		original = BaseVideoName(episode)
	}
	extensionBytes := max(len(filepath.Ext(original)), len(".nfo"))
	if episode.Cover != nil {
		extensionBytes = max(extensionBytes, len(filepath.Ext(episode.Cover.Path)))
	}
	videoName, rounds, requiredBytes := fitVideoFileName(original, episode.Code(), extensionBytes)
	note := ""
	if rounds > 0 {
		note = fmt.Sprintf("文件名较长：原始主文件名已按每轮保留 75%% 的方式从尾部截断 %d 轮，目标 %d UTF-8 字节（上限 255）", rounds, requiredBytes)
	}
	stem := strings.TrimSuffix(videoName, filepath.Ext(videoName))
	nfoName := stem + ".nfo"
	coverName := ""
	if episode.Cover != nil {
		coverName = stem + filepath.Ext(episode.Cover.Path)
	}
	return videoName, nfoName, coverName, note, nil
}
