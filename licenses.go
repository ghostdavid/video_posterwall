package main

import (
	"embed"
	"strings"
)

//go:embed LICENSE third_party_licenses/*
var licenseFiles embed.FS

var licenseText = loadLicenseText()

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
	text.WriteString("video_posterwall\n许可证与第三方声明\n")
	for _, path := range paths {
		payload, err := licenseFiles.ReadFile(path)
		if err != nil {
			panic(err)
		}
		text.WriteString("\n\n===== ")
		text.WriteString(path)
		text.WriteString(" =====\n\n")
		text.Write(payload)
		if len(payload) > 0 && payload[len(payload)-1] != '\n' {
			text.WriteByte('\n')
		}
	}
	return text.String()
}
