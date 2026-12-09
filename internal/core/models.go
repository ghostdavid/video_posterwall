package core

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const (
	AppName       = "视频专辑海报墙生成器"
	AppNameEn     = "video_posterwall"
	AppVersion    = "2.1.0"
	PosterName    = "poster.jpg"
	TVShowName    = "tvshow.nfo"
	SeasonNFOName = "season.nfo"
)

var VideoExtensions = extensionSet(".mp4", ".m4v", ".mkv", ".avi", ".mov", ".wmv", ".flv", ".webm", ".ts", ".m2ts", ".mts", ".mpg", ".mpeg", ".3gp", ".rmvb", ".rm", ".vob", ".divx", ".f4v", ".asf", ".ogv", ".m4b", ".mk3d")
var ImageExtensions = extensionSet(".jpg", ".jpeg", ".jpe", ".jfif", ".png", ".webp", ".bmp", ".gif", ".tif", ".tiff", ".tbn", ".avif", ".heic", ".heif", ".ico")

var videoPriority = priorityList(".mp4", ".mkv", ".m4v", ".mov", ".avi", ".wmv", ".flv", ".webm", ".ts", ".m2ts", ".mts", ".mpg", ".mpeg", ".vob", ".rmvb", ".rm", ".3gp", ".divx", ".f4v", ".asf", ".ogv", ".m4b", ".mk3d")
var imagePriority = priorityList(".jpg", ".jpeg", ".jpe", ".jfif", ".png", ".webp", ".tbn", ".avif", ".heic", ".heif", ".bmp", ".gif", ".tif", ".tiff", ".ico")

func extensionSet(values ...string) map[string]bool {
	result := make(map[string]bool, len(values))
	for _, value := range values {
		result[value] = true
	}
	return result
}

func priorityList(values ...string) map[string]int {
	result := make(map[string]int, len(values))
	for index, value := range values {
		result[value] = index
	}
	return result
}

func DefaultThreads() int {
	return max(1, min(8, runtime.NumCPU()))
}

func SeasonDirName(season int) string { return fmt.Sprintf("Season %d", season) }

func SeasonPosterName(season int) string { return fmt.Sprintf("season%02d-poster.jpg", season) }

func SeasonDirPath(root string, season int) string {
	plain := filepath.Join(root, SeasonDirName(season))
	padded := filepath.Join(root, fmt.Sprintf("Season %02d", season))
	if isDir(plain) || !isDir(padded) {
		return plain
	}
	return padded
}

func FormatSize(size int64) string {
	if size < 0 {
		return "—"
	}
	value := float64(size)
	for _, unit := range []string{"B", "KB", "MB", "GB", "TB"} {
		if value < 1024 || unit == "TB" {
			if unit == "B" {
				return fmt.Sprintf("%.0f %s", value, unit)
			}
			return fmt.Sprintf("%.1f %s", value, unit)
		}
		value /= 1024
	}
	return fmt.Sprintf("%d B", size)
}

func FormatDuration(seconds float64) string {
	if seconds <= 0 {
		return "—"
	}
	total := int(seconds + 0.5)
	hours, remainder := total/3600, total%3600
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, remainder/60, remainder%60)
	}
	return fmt.Sprintf("%d:%02d", remainder/60, remainder%60)
}

type FileInfo struct {
	Path     string  `json:"path"`
	Size     int64   `json:"size"`
	Mtime    int64   `json:"mtime"`
	Ext      string  `json:"ext"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	Duration float64 `json:"duration"`
	Codec    string  `json:"codec"`
	Format   string  `json:"format"`
	Note     string  `json:"note"`
}

func (f *FileInfo) Name() string {
	if f == nil {
		return ""
	}
	return filepath.Base(f.Path)
}

func (f *FileInfo) DimensionText() string {
	if f != nil && f.Width > 0 && f.Height > 0 {
		return fmt.Sprintf("%d×%d", f.Width, f.Height)
	}
	return "—"
}

func (f *FileInfo) Summary() string {
	if f == nil {
		return "—"
	}
	kind := strings.ToUpper(strings.TrimPrefix(f.Ext, "."))
	if kind == "" {
		kind = "文件"
	}
	parts := []string{kind, FormatSize(f.Size)}
	if f.Width > 0 && f.Height > 0 {
		parts = append(parts, f.DimensionText())
	}
	if f.Duration > 0 {
		parts = append(parts, FormatDuration(f.Duration))
	}
	if f.Codec != "" {
		parts = append(parts, f.Codec)
	}
	if f.Format != "" && !strings.EqualFold(f.Format, strings.TrimPrefix(f.Ext, ".")) {
		parts = append(parts, f.Format)
	}
	return strings.Join(parts, " · ")
}

type Episode struct {
	Order             int               `json:"order"`
	Key               string            `json:"key"`
	Video             *FileInfo         `json:"video"`
	Title             string            `json:"title"`
	Season            int               `json:"season"`
	EpisodeNo         int               `json:"episode_no"`
	Cover             *FileInfo         `json:"cover"`
	AltCovers         []*FileInfo       `json:"alt_covers"`
	SeasonDir         string            `json:"season_dir"`
	NFOPath           string            `json:"nfo_path"`
	ExistingNFOPath   string            `json:"existing_nfo_path"`
	ExistingNFOText   string            `json:"-"`
	HasExistingNFO    bool              `json:"has_nfo"`
	OriginalVideoName string            `json:"original_video_name"`
	AppliedPrefix     string            `json:"applied_prefix"`
	PersistentID      string            `json:"persistent_id"`
	SourceKey         string            `json:"source_key"`
	RecoveryRequired  bool              `json:"recovery_required"`
	ReviewRequired    bool              `json:"review_required"`
	NFOFields         map[string]string `json:"nfo_fields"`
	Fingerprint       string            `json:"fingerprint"`
	Issues            []string          `json:"issues"`
	PlannedNFO        string            `json:"-"`
	Status            string            `json:"status"`
}

func (e *Episode) Code() string { return fmt.Sprintf("S%02dE%02d", e.Season, e.EpisodeNo) }

func (e *Episode) Identity() string {
	if e.PersistentID != "" {
		return "id:" + strings.ToLower(e.PersistentID)
	}
	if e.OriginalVideoName != "" {
		return "name:" + strings.ToLower(e.OriginalVideoName) + "|dir:" + e.SourceKey
	}
	if e.Video != nil {
		return "path:" + pathKey(e.Video.Path)
	}
	return ""
}

func (e *Episode) IssueText() string {
	if len(e.Issues) == 0 {
		return "正常"
	}
	return strings.Join(e.Issues, "；")
}

type Action struct {
	Phase      int    `json:"phase"`
	Kind       string `json:"kind"`
	Dst        string `json:"dst"`
	Src        string `json:"src,omitempty"`
	Data       []byte `json:"-"`
	Desc       string `json:"desc"`
	Group      string `json:"group"`
	Enabled    bool   `json:"enabled"`
	SkipReason string `json:"skip_reason"`
}

type Album struct {
	Root                string         `json:"root"`
	ShowName            string         `json:"show_name"`
	SeriesID            string         `json:"series_id"`
	PlannedRoot         string         `json:"planned_root"`
	NameSource          string         `json:"name_source"`
	SeasonCount         int            `json:"season_count"`
	Episodes            []*Episode     `json:"episodes"`
	OrphanImages        []*FileInfo    `json:"orphan_images"`
	IgnoredFiles        int            `json:"ignored_files"`
	TVShowNFO           string         `json:"-"`
	SeasonNFOs          map[int]string `json:"-"`
	SeasonPlannedPoster map[int]bool   `json:"-"`
	Plan                []*Action      `json:"plan"`
	Warnings            []string       `json:"warnings"`
	ScanErrors          []string       `json:"scan_errors"`
	BackendLabel        string         `json:"backend_label"`
	writableFiles       map[string]struct{}
	allowedDirs         map[string]struct{}
	mediaPaths          map[string]struct{}
	renamePairs         map[[2]string]struct{}
}

func (a *Album) CoverCount() int {
	count := 0
	for _, episode := range a.Episodes {
		if episode.Cover != nil {
			count++
		}
	}
	return count
}

func (a *Album) HasPrefix() bool {
	for _, episode := range a.Episodes {
		if episode.AppliedPrefix != "" {
			return true
		}
	}
	return false
}

type Settings struct {
	Backend            string         `json:"backend"`
	SeasonCount        int            `json:"season_count"`
	ShowName           string         `json:"show_name"`
	ShowNameSet        bool           `json:"show_name_set"`
	PosterSource       string         `json:"poster_source"`
	PosterRemove       bool           `json:"poster_remove"`
	SeasonPosters      map[int]string `json:"season_posters"`
	SeasonPosterRemove []int          `json:"season_poster_remove"`
}

func (s Settings) RemovesSeasonPoster(season int) bool {
	for _, value := range s.SeasonPosterRemove {
		if value == season {
			return true
		}
	}
	return false
}

type UndoEntry struct {
	Kind          string
	Path          string
	Src           string
	OriginalBytes []byte
	Mode          uint32
	AtimeNS       int64
	MtimeNS       int64
	Root          string
	Writable      map[string]struct{}
	Dirs          map[string]struct{}
	Media         map[string]struct{}
	Renames       map[[2]string]struct{}
}

type JobSummary struct {
	OK        int      `json:"ok"`
	Skipped   int      `json:"skipped"`
	Failed    int      `json:"failed"`
	Messages  []string `json:"messages"`
	Cancelled bool     `json:"cancelled"`
	Root      string   `json:"root"`
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
