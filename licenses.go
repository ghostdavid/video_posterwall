package main

import (
	"embed"
	"strings"

	"video_posterwall_go/internal/core"
)

//go:embed LICENSE third_party_licenses/*
var licenseFiles embed.FS

var aboutText = loadAboutText()

func loadAboutText() string {
	return "软件版本：v" + core.AppVersion + "\n以下是许可证和第三方调用声明\n\n" + loadLicenseText()
}

func loadLicenseText() string {
	entries, err := licenseFiles.ReadDir("third_party_licenses")
	if err != nil {
		panic(err)
	}
	paths := []string{"LICENSE"}
	for _, entry := range entries {
		if !entry.IsDir() {
			paths = append(paths, "third_party_licenses/"+entry.Name())
		}
	}
	var text strings.Builder
	for index, path := range paths {
		payload, err := licenseFiles.ReadFile(path)
		if err != nil {
			panic(err)
		}
		if index > 0 {
			text.WriteString("\n\n")
		}
		text.WriteString("===== ")
		text.WriteString(path)
		text.WriteString(" =====\n\n")
		text.Write(payload)
		if len(payload) > 0 && payload[len(payload)-1] != '\n' {
			text.WriteByte('\n')
		}
	}
	return text.String()
}
