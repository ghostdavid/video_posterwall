package core

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
)

var mp4Containers = map[string]bool{"moov": true, "trak": true, "mdia": true, "minf": true, "stbl": true, "edts": true, "dinf": true, "udta": true}
var mp4Extensions = extensionSet(".mp4", ".m4v", ".mov", ".3gp", ".m4b")
var mkvExtensions = extensionSet(".mkv", ".webm", ".mk3d")
var aviExtensions = extensionSet(".avi", ".divx")
var mkvMasters = map[uint64]bool{0x18538067: true, 0x1549A966: true, 0x1654AE6B: true, 0xAE: true, 0xE0: true}

type atom struct {
	kind       string
	start, end uint64
}

func atoms(buffer []byte, start, end uint64) []atom {
	var result []atom
	for position := start; position+8 <= end && position+8 <= uint64(len(buffer)); {
		size := uint64(binary.BigEndian.Uint32(buffer[position : position+4]))
		kind := string(buffer[position+4 : position+8])
		header := uint64(8)
		if size == 1 {
			if position+16 > end || position+16 > uint64(len(buffer)) {
				break
			}
			size = binary.BigEndian.Uint64(buffer[position+8 : position+16])
			header = 16
		} else if size == 0 {
			size = end - position
		}
		if size < header || position+size > end || position+size > uint64(len(buffer)) {
			break
		}
		result = append(result, atom{kind: kind, start: position + header, end: position + size})
		position += size
	}
	return result
}

func walkMP4(buffer []byte, start, end uint64, depth int, visit func(atom)) {
	if depth > 6 {
		return
	}
	for _, item := range atoms(buffer, start, end) {
		visit(item)
		if mp4Containers[item.kind] {
			walkMP4(buffer, item.start, item.end, depth+1, visit)
		}
	}
}

type videoMetadata struct {
	width, height int
	duration      float64
	codec, format string
	note          string
}

func probeMP4(path string, out *videoMetadata) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	total := uint64(info.Size())
	var moov []byte
	for position := uint64(0); position+8 <= total; {
		header := make([]byte, 16)
		if _, err = file.Seek(int64(position), io.SeekStart); err != nil {
			return err
		}
		read, readErr := io.ReadFull(file, header)
		if readErr != nil && read < 8 {
			break
		}
		size := uint64(binary.BigEndian.Uint32(header[:4]))
		kind := string(header[4:8])
		headerLength := uint64(8)
		if size == 1 {
			if read < 16 {
				break
			}
			size = binary.BigEndian.Uint64(header[8:16])
			headerLength = 16
		} else if size == 0 {
			size = total - position
		}
		if size < headerLength || position+size > total {
			break
		}
		if kind == "moov" {
			length := min(size-headerLength, 16*1024*1024)
			moov = make([]byte, length)
			if _, err = file.Seek(int64(position+headerLength), io.SeekStart); err != nil {
				return err
			}
			_, err = io.ReadFull(file, moov)
			if err != nil {
				return err
			}
			break
		}
		position += size
	}
	if moov == nil {
		return nil
	}
	out.format = "MP4"
	walkMP4(moov, 0, uint64(len(moov)), 0, func(item atom) {
		switch item.kind {
		case "mvhd":
			if item.start+24 > item.end {
				return
			}
			version := moov[item.start]
			var timescale, duration uint64
			if version == 1 {
				if item.start+32 > item.end {
					return
				}
				timescale = uint64(binary.BigEndian.Uint32(moov[item.start+20 : item.start+24]))
				duration = binary.BigEndian.Uint64(moov[item.start+24 : item.start+32])
			} else {
				timescale = uint64(binary.BigEndian.Uint32(moov[item.start+12 : item.start+16]))
				duration = uint64(binary.BigEndian.Uint32(moov[item.start+16 : item.start+20]))
			}
			if timescale > 0 && duration > 0 {
				out.duration = float64(duration) / float64(timescale)
			}
		case "stsd":
			if item.start+44 > item.end {
				return
			}
			entry := item.start + 8
			if entry+36 > item.end {
				return
			}
			codec := strings.TrimRight(string(moov[entry+4:entry+8]), "\x00")
			width := int(binary.BigEndian.Uint16(moov[entry+32 : entry+34]))
			height := int(binary.BigEndian.Uint16(moov[entry+34 : entry+36]))
			if width > 0 && width < 20000 && height > 0 && height < 20000 {
				out.width, out.height = width, height
				if codec != "" {
					out.codec = codec
				}
			}
		}
	})
	return nil
}

func vintLength(first byte) int {
	mask := byte(0x80)
	for length := 1; length <= 8; length++ {
		if first&mask != 0 {
			return length
		}
		mask >>= 1
	}
	return 0
}

func ebmlSize(buffer []byte, position int) (uint64, int, bool, bool) {
	if position >= len(buffer) {
		return 0, 0, false, false
	}
	length := vintLength(buffer[position])
	if length == 0 || position+length > len(buffer) {
		return 0, 0, false, false
	}
	value := uint64(buffer[position] & byte((1<<(8-length))-1))
	for offset := 1; offset < length; offset++ {
		value = value<<8 | uint64(buffer[position+offset])
	}
	unknown := value == uint64(1)<<(7*length)-1
	return value, length, unknown, true
}

type ebmlElement struct {
	id          uint64
	start, end  int
	unknownSize bool
}

func ebmlElements(buffer []byte, start, end int) []ebmlElement {
	var result []ebmlElement
	for position := start; position+2 <= end; {
		idLength := vintLength(buffer[position])
		if idLength == 0 || position+idLength >= end {
			break
		}
		var id uint64
		for _, value := range buffer[position : position+idLength] {
			id = id<<8 | uint64(value)
		}
		size, sizeLength, unknown, ok := ebmlSize(buffer, position+idLength)
		if !ok {
			break
		}
		contentStart := position + idLength + sizeLength
		contentEnd := end
		if !unknown {
			if size > uint64(end) || uint64(contentStart)+size > uint64(end) {
				contentEnd = end
			} else {
				contentEnd = contentStart + int(size)
			}
		}
		result = append(result, ebmlElement{id: id, start: contentStart, end: contentEnd, unknownSize: unknown})
		if unknown || contentEnd <= position {
			break
		}
		position = contentEnd
	}
	return result
}

func probeMKV(path string, out *videoMetadata) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	buffer, err := io.ReadAll(io.LimitReader(file, 8*1024*1024))
	if err != nil {
		return err
	}
	scale := float64(1000000)
	var durationRaw float64
	out.format = "Matroska"
	var walk func(int, int, int)
	walk = func(start, end, depth int) {
		if depth > 6 {
			return
		}
		for _, element := range ebmlElements(buffer, start, end) {
			if element.start < 0 || element.end > len(buffer) || element.start > element.end {
				continue
			}
			payload := buffer[element.start:element.end]
			switch element.id {
			case 0x2AD7B1:
				var value uint64
				for _, item := range payload {
					value = value<<8 | uint64(item)
				}
				if value != 0 {
					scale = float64(value)
				}
			case 0x4489:
				if len(payload) >= 8 {
					durationRaw = math.Float64frombits(binary.BigEndian.Uint64(payload[:8]))
				} else if len(payload) >= 4 {
					durationRaw = float64(math.Float32frombits(binary.BigEndian.Uint32(payload[:4])))
				}
			case 0xB0:
				out.width = int(bytesToUint(payload))
			case 0xBA:
				out.height = int(bytesToUint(payload))
			case 0x86:
				out.codec = strings.TrimRight(string(payload), "\x00")
			}
			if mkvMasters[element.id] {
				walk(element.start, element.end, depth+1)
			}
		}
	}
	walk(0, len(buffer), 0)
	if durationRaw > 0 {
		seconds := durationRaw * scale / 1e9
		if seconds < 10 && durationRaw > 60 {
			seconds = durationRaw
		}
		if seconds >= 1 && seconds < 86400 {
			out.duration = seconds
		}
	}
	return nil
}

func bytesToUint(payload []byte) uint64 {
	var result uint64
	for _, value := range payload {
		result = result<<8 | uint64(value)
	}
	return result
}

func probeAVI(path string, out *videoMetadata) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	buffer, err := io.ReadAll(io.LimitReader(file, 512*1024))
	if err != nil {
		return err
	}
	index := strings.Index(string(buffer), "avih")
	out.format = "AVI"
	if index < 0 || index+44 > len(buffer) {
		return nil
	}
	start := index + 4
	microseconds := binary.LittleEndian.Uint32(buffer[start : start+4])
	frames := binary.LittleEndian.Uint32(buffer[start+16 : start+20])
	width := int(binary.LittleEndian.Uint32(buffer[start+32 : start+36]))
	height := int(binary.LittleEndian.Uint32(buffer[start+36 : start+40]))
	if width > 0 && width < 20000 && height > 0 && height < 20000 {
		out.width, out.height = width, height
	}
	if microseconds > 0 && frames > 0 {
		out.duration = float64(frames) * float64(microseconds) / 1000000
	}
	return nil
}

func ProbeVideo(info *FileInfo) *FileInfo {
	data := &videoMetadata{}
	var err error
	switch {
	case mp4Extensions[info.Ext]:
		err = probeMP4(info.Path, data)
	case mkvExtensions[info.Ext]:
		err = probeMKV(info.Path, data)
	case aviExtensions[info.Ext]:
		err = probeAVI(info.Path, data)
	default:
		data.format = strings.ToUpper(strings.TrimPrefix(info.Ext, "."))
		if data.format == "" {
			data.format = "VIDEO"
		}
		data.note = "此格式未内置解析，仅显示基础信息"
	}
	if err != nil {
		info.Note = fmt.Sprintf("视频头解析失败：%v", err)
		data.format = strings.ToUpper(strings.TrimPrefix(info.Ext, "."))
	}
	if data.width > 0 {
		info.Width = data.width
	}
	if data.height > 0 {
		info.Height = data.height
	}
	if data.duration > 0 {
		info.Duration = data.duration
	}
	if data.codec != "" {
		info.Codec = data.codec
	}
	if data.format != "" {
		info.Format = data.format
	}
	if data.note != "" && info.Note == "" {
		info.Note = data.note
	}
	return info
}
