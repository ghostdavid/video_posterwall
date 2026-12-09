package core

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

func decodeImage(path string) (image.Image, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	value, format, err := image.Decode(file)
	if err != nil {
		return nil, "", fmt.Errorf("无法解码图片：%w", err)
	}
	return value, format, nil
}

func ProbeCover(info *FileInfo) *FileInfo {
	file, err := os.Open(info.Path)
	if err != nil {
		info.Note = "图片解析失败：" + err.Error()
		info.Format = strings.ToUpper(strings.TrimPrefix(info.Ext, "."))
		return info
	}
	configuration, format, err := image.DecodeConfig(file)
	_ = file.Close()
	if err == nil {
		info.Width, info.Height = configuration.Width, configuration.Height
		info.Format = strings.ToUpper(format)
		return info
	}
	info.Format = strings.ToUpper(strings.TrimPrefix(info.Ext, "."))
	info.Note = "Go 无法解析该图片，可能是格式不受支持或文件损坏"
	return info
}

func PosterBytes(path string) ([]byte, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		return os.ReadFile(path)
	}
	value, _, err := decodeImage(path)
	if err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, value, &jpeg.Options{Quality: 92}); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func CoverFingerprint(path string) (string, error) {
	value, _, err := decodeImage(path)
	if err != nil {
		return "", err
	}
	destination := image.NewGray(image.Rect(0, 0, 9, 8))
	xdraw.CatmullRom.Scale(destination, destination.Bounds(), value, value.Bounds(), xdraw.Over, nil)
	var hash uint64
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			hash <<= 1
			left := color.GrayModel.Convert(destination.At(x, y)).(color.Gray).Y
			right := color.GrayModel.Convert(destination.At(x+1, y)).(color.Gray).Y
			if right > left {
				hash |= 1
			}
		}
	}
	return fmt.Sprintf("%016x", hash), nil
}

func ComputeFingerprints(album *Album, threads int) {
	var wait sync.WaitGroup
	semaphore := make(chan struct{}, NormalizeThreads(threads))
	for _, episode := range album.Episodes {
		if episode.Cover == nil {
			continue
		}
		wait.Add(1)
		go func(episode *Episode) {
			defer wait.Done()
			episode.Fingerprint = ""
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			hash, err := CoverFingerprint(episode.Cover.Path)
			if err != nil {
				episode.Issues = append(episode.Issues, "封面图无法解码")
				return
			}
			episode.Fingerprint = hash
		}(episode)
	}
	wait.Wait()
}

func LoadImage(path string) (image.Image, error) {
	payload, _, err := ImageData(path)
	if err != nil {
		return nil, err
	}
	value, _, err := image.Decode(bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("无法解码图片：%w", err)
	}
	return value, nil
}

func ImageData(path string) ([]byte, string, error) {
	extension := strings.ToLower(filepath.Ext(path))
	if !ImageExtensions[extension] {
		return nil, "", fmt.Errorf("只允许读取支持的图片文件")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() {
		return nil, "", fmt.Errorf("图片路径不是普通文件")
	}
	if info.Size() > 64*1024*1024 {
		return nil, "", fmt.Errorf("图片超过 64 MB 预览限制")
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	mime := map[string]string{
		".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".jpe": "image/jpeg", ".jfif": "image/jpeg", ".tbn": "image/jpeg",
		".png": "image/png", ".webp": "image/webp", ".bmp": "image/bmp", ".gif": "image/gif",
		".tif": "image/tiff", ".tiff": "image/tiff", ".avif": "image/avif", ".ico": "image/x-icon",
		".heic": "image/heic", ".heif": "image/heif",
	}[extension]
	return payload, mime, nil
}
