package core

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const (
	idFloor = int64(100000000)
	idSpan  = int64(1900000000)
)

func derivedID(seed string, reserved map[string]struct{}) string {
	normalized := norm.NFKC.String(strings.TrimSpace(cases.Fold().String(seed)))
	for counter := 0; ; counter++ {
		digest := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d", normalized, counter)))
		value := strconv.FormatInt(idFloor+int64(binary.BigEndian.Uint64(digest[:8])%uint64(idSpan)), 10)
		if _, found := reserved[value]; !found {
			return value
		}
	}
}

func LocalSeriesID(seed string) string { return derivedID(seed, nil) }

func LocalEpisodeID(seriesID, originalName string, reserved map[string]struct{}) string {
	return derivedID(seriesID+"\x00episode\x00"+originalName, reserved)
}

func loadXML(existing, tag string) *xmlNode {
	if existing != "" {
		if root, err := parseXML(existing); err == nil && root.Name.Local == tag {
			return root
		}
	}
	return &xmlNode{Name: xml.Name{Local: tag}}
}

func uniqueValue(root *xmlNode, provider string) string {
	for _, node := range root.Children("uniqueid") {
		if strings.EqualFold(node.Attr("type"), provider) && strings.TrimSpace(node.Text()) != "" {
			return strings.TrimSpace(node.Text())
		}
	}
	return ""
}

func legacyNumericID(root *xmlNode) string {
	for _, provider := range []string{"local", "home"} {
		value := uniqueValue(root, provider)
		if len(value) >= 4 && strings.EqualFold(value[:4], "home") {
			value = value[4:]
		}
		if value != "" {
			if _, err := strconv.ParseUint(value, 10, 64); err == nil {
				return value
			}
		}
	}
	return ""
}

func ensureUnique(root *xmlNode, provider, value string, isDefault bool) {
	var node *xmlNode
	for _, candidate := range root.Children("uniqueid") {
		if strings.EqualFold(candidate.Attr("type"), provider) {
			node = candidate
			break
		}
	}
	if node == nil {
		node = &xmlNode{Name: xml.Name{Local: "uniqueid"}, Attrs: []xml.Attr{{Name: xml.Name{Local: "type"}, Value: provider}}}
		root.Append(node)
	}
	node.SetAttr("default", strconv.FormatBool(isDefault))
	node.SetText(value)
}

func updateEpisodeGuide(root *xmlNode, tmdb, tvdb string) {
	data := map[string]any{}
	if node := root.Child("episodeguide"); node != nil && node.Text() != "" {
		decoder := json.NewDecoder(strings.NewReader(node.Text()))
		decoder.UseNumber()
		if loaded := map[string]any{}; decoder.Decode(&loaded) == nil {
			data = loaded
		}
	}
	data["tmdb"], data["tvdb"] = tmdb, tvdb
	imdb := root.ChildText("imdbid")
	if imdb == "" {
		imdb = uniqueValue(root, "imdb")
	}
	if imdb != "" {
		data["imdb"] = imdb
	}
	encoder := &strings.Builder{}
	jsonEncoder := json.NewEncoder(encoder)
	jsonEncoder.SetEscapeHTML(false)
	_ = jsonEncoder.Encode(data)
	root.SetChildText("episodeguide", strings.TrimSuffix(encoder.String(), "\n"))
}

func ensureSeriesIdentity(root *xmlNode, localID string) error {
	legacy := legacyNumericID(root)
	directID := root.ChildText("id")
	providedTMDB := root.ChildText("tmdbid")
	if providedTMDB == "" {
		providedTMDB = uniqueValue(root, "tmdb")
	}
	providedTVDB := root.ChildText("tvdbid")
	if providedTVDB == "" {
		providedTVDB = uniqueValue(root, "tvdb")
	}
	tmdb, tvdb := providedTMDB, providedTVDB
	if tvdb == "" {
		if _, err := strconv.ParseUint(directID, 10, 64); err == nil {
			tvdb = directID
		}
	}
	if tvdb == "" {
		tvdb = legacy
		if tvdb == "" {
			tvdb = localID
		}
		if tvdb == "" {
			tvdb = tmdb
		}
	}
	if tmdb == "" {
		if legacy != "" {
			tmdb = legacy
		} else if providedTVDB != "" || isDigits(directID) {
			tmdb = localID
			if tmdb == "" {
				tmdb = tvdb
			}
		} else {
			tmdb = tvdb
		}
	}
	if tvdb == "" {
		tvdb = tmdb
	}
	if tvdb == "" || tmdb == "" {
		return fmt.Errorf("无法确定剧集关联 ID")
	}
	for _, provider := range []string{"local", "home"} {
		for _, node := range root.Children("uniqueid") {
			if strings.EqualFold(node.Attr("type"), provider) {
				removeXMLNode(root, node)
			}
		}
	}
	root.SetChildText("id", tvdb)
	root.SetChildText("tmdbid", tmdb)
	root.SetChildText("tvdbid", tvdb)
	ensureUnique(root, "tmdb", tmdb, false)
	ensureUnique(root, "tvdb", tvdb, true)
	updateEpisodeGuide(root, tmdb, tvdb)
	return nil
}

func isDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func removeXMLNode(parent, target *xmlNode) {
	parts := parent.Parts[:0]
	for _, part := range parent.Parts {
		if part.child != target {
			parts = append(parts, part)
		}
	}
	parent.Parts = parts
}

func SeriesIDFromNFO(text string) string {
	root, err := parseXML(text)
	if err != nil {
		return ""
	}
	for _, tag := range []string{"id", "tvdbid", "tmdbid"} {
		if value := root.ChildText(tag); value != "" {
			return value
		}
	}
	return firstNonempty(uniqueValue(root, "tvdb"), uniqueValue(root, "tmdb"))
}

func SeriesIdentityFromNFO(text string) []*xmlNode {
	root, err := parseXML(text)
	if err != nil {
		return nil
	}
	var result []*xmlNode
	for _, tag := range []string{"tvdbid", "tmdbid", "imdbid"} {
		for _, node := range root.Children(tag) {
			if strings.TrimSpace(node.Text()) != "" {
				result = append(result, node.clone())
			}
		}
	}
	for _, node := range root.Children("uniqueid") {
		provider := strings.ToLower(node.Attr("type"))
		if provider != "local" && provider != "home" && strings.TrimSpace(node.Text()) != "" {
			result = append(result, node.clone())
		}
	}
	return result
}

func EpisodeIdentityFromNFO(text string) string {
	if text == "" {
		return ""
	}
	root, err := parseXML(text)
	if err != nil {
		return ""
	}
	return firstNonempty(root.ChildText("id"), uniqueValue(root, "tvdb"), uniqueValue(root, "tmdb"))
}

func firstNonempty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func replaceSeasonIdentity(root *xmlNode, nodes []*xmlNode) {
	root.RemoveChildren("tvdbid", "tmdbid", "imdbid", "uniqueid")
	for _, source := range nodes {
		node := source.clone()
		if node.Name.Local == "uniqueid" {
			node.RemoveAttr("default")
		}
		root.Append(node)
	}
}

func clearManagedPoster(root *xmlNode, managedNames map[string]bool) {
	art := root.Child("art")
	if art == nil {
		return
	}
	poster := art.Child("poster")
	if poster == nil {
		return
	}
	current := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(poster.Text()), `\`, "/"))
	if managedNames[current] {
		removeXMLNode(art, poster)
		if len(art.Children("")) == 0 {
			removeXMLNode(root, art)
		}
	}
}

func updateNamedSeasons(root *xmlNode, seasonCount int) {
	found := map[int]bool{}
	for _, node := range root.Children("namedseason") {
		number, err := strconv.Atoi(node.Attr("number"))
		if err != nil {
			continue
		}
		if number > seasonCount && number != 0 {
			removeXMLNode(root, node)
		} else if number > 0 {
			node.SetText(fmt.Sprintf("第 %d 季", number))
			found[number] = true
		}
	}
	for number := 1; number <= seasonCount; number++ {
		if !found[number] {
			node := &xmlNode{Name: xml.Name{Local: "namedseason"}}
			node.SetAttr("number", strconv.Itoa(number))
			node.SetText(fmt.Sprintf("第 %d 季", number))
			root.Append(node)
		}
	}
}

func BuildTVShowNFO(showName string, existing string, seasonCount int, localID string) (string, error) {
	root := loadXML(existing, "tvshow")
	root.SetChildText("title", showName)
	if root.ChildText("originaltitle") == "" {
		root.SetChildText("originaltitle", showName)
	}
	root.SetChildText("showtitle", showName)
	root.SetChildText("sorttitle", "")
	root.RemoveChildren("season", "episode", "year")
	updateNamedSeasons(root, seasonCount)
	clearManagedPoster(root, map[string]bool{PosterName: true})
	if err := ensureSeriesIdentity(root, localID); err != nil {
		return "", err
	}
	return root.Serialize(), nil
}

func BuildSeasonNFO(season int, showName, existing string, identity []*xmlNode) string {
	root := loadXML(existing, "season")
	root.SetChildText("seasonnumber", strconv.Itoa(season))
	root.SetChildText("title", fmt.Sprintf("第 %d 季", season))
	root.SetChildText("showtitle", showName)
	root.SetChildText("sorttitle", fmt.Sprintf("季 %02d", season))
	root.RemoveChildren("seasonname")
	clearManagedPoster(root, map[string]bool{PosterName: true, SeasonPosterName(season): true})
	if identity != nil {
		replaceSeasonIdentity(root, identity)
	}
	return root.Serialize()
}

func updateFileInfo(root *xmlNode, episode *Episode) {
	info := episode.Video
	if info == nil {
		return
	}
	original := episode.OriginalVideoName
	if original == "" {
		original = info.Name()
	}
	root.SetChildText("original_filename", original)
	if episode.StorageVideoName != "" {
		root.SetChildText("storage_filename", episode.StorageVideoName)
	}
	stream := [][2]string{}
	if info.Codec != "" {
		stream = append(stream, [2]string{"codec", info.Codec})
	}
	if info.Width > 0 && info.Height > 0 {
		aspect := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", float64(info.Width)/float64(info.Height)), "0"), ".")
		stream = append(stream,
			[2]string{"aspect", aspect},
			[2]string{"width", strconv.Itoa(info.Width)},
			[2]string{"height", strconv.Itoa(info.Height)},
			[2]string{"resolution", strconv.Itoa(info.Height)})
	}
	if info.Duration > 0 {
		stream = append(stream, [2]string{"durationinseconds", strconv.Itoa(int(info.Duration + 0.5))})
	}
	if len(stream) == 0 {
		return
	}
	video := root.EnsureChild("fileinfo").EnsureChild("streamdetails").EnsureChild("video")
	for _, item := range stream {
		video.SetChildText(item[0], item[1])
	}
}

func ensureEpisodeIdentity(root *xmlNode, episodeID string) {
	for _, provider := range []string{"local", "home"} {
		for _, node := range root.Children("uniqueid") {
			if strings.EqualFold(node.Attr("type"), provider) {
				removeXMLNode(root, node)
			}
		}
	}
	value := firstNonempty(root.ChildText("id"), uniqueValue(root, "tvdb"), uniqueValue(root, "tmdb"), episodeID)
	if value == "" {
		return
	}
	root.SetChildText("id", value)
	if uniqueValue(root, "tmdb") == "" && uniqueValue(root, "tvdb") == "" {
		ensureUnique(root, "tmdb", value, false)
		ensureUnique(root, "tvdb", value, true)
	}
}

func updateEpisodeGroups(root *xmlNode, season, episode int) {
	groups := root.Child("episode_groups")
	if groups == nil {
		groups = &xmlNode{Name: xml.Name{Local: "episode_groups"}}
		root.Append(groups)
	}
	var group *xmlNode
	for _, node := range groups.Children("group") {
		if node.Attr("id") == "AIRED" {
			group = node
			break
		}
	}
	if group == nil {
		group = &xmlNode{Name: xml.Name{Local: "group"}}
		group.SetAttr("id", "AIRED")
		groups.Append(group)
	}
	group.SetAttr("episode", strconv.Itoa(episode))
	group.SetAttr("season", strconv.Itoa(season))
	group.SetAttr("name", "")
}

func BuildEpisodeNFO(episode *Episode, showName, existing, episodeID string) string {
	root := loadXML(existing, "episodedetails")
	root.SetChildText("title", episode.Title)
	root.SetChildText("showtitle", showName)
	root.SetChildText("season", strconv.Itoa(episode.Season))
	root.SetChildText("episode", strconv.Itoa(episode.EpisodeNo))
	if episode.Video != nil && episode.Video.Duration > 0 {
		root.SetChildText("runtime", strconv.Itoa(max(1, int(episode.Video.Duration/60+0.5))))
	}
	updateFileInfo(root, episode)
	ensureEpisodeIdentity(root, episodeID)
	updateEpisodeGroups(root, episode.Season, episode.EpisodeNo)
	return root.Serialize()
}

func ParseNFO(text string) map[string]string {
	root, err := parseXML(text)
	if err != nil {
		return map[string]string{"_error": "XML 解析失败：" + err.Error()}
	}
	fields := map[string]string{"_root": root.Name.Local}
	for _, tag := range []string{"title", "originaltitle", "showtitle", "season", "episode", "seasonnumber", "seasonname", "sorttitle", "runtime", "plot", "original_filename", "storage_filename", "thumb", "id", "tmdbid", "tvdbid", "episodeguide"} {
		if value := root.ChildText(tag); value != "" {
			fields[tag] = value
		}
	}
	if art := root.Child("art"); art != nil {
		for _, tag := range []string{"poster", "thumb", "fanart"} {
			if value := art.ChildText(tag); value != "" {
				fields["art."+tag] = value
			}
		}
	}
	if video := root.ChildPath("fileinfo", "streamdetails", "video"); video != nil {
		for _, tag := range []string{"codec", "width", "height", "durationinseconds"} {
			if value := video.ChildText(tag); value != "" {
				fields["video."+tag] = value
			}
		}
	}
	return fields
}
