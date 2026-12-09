package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"unicode/utf8"

	"github.com/josephspurrier/goversioninfo"
	"video_posterwall_go/internal/core"
)

func readLocalAuthor(root string) (string, error) {
	path := filepath.Join(root, ".local", "author.txt")
	payload, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("缺少或无法读取本地署名文件；请创建 UTF-8 文件（可空白）：%s", path)
	}
	if !utf8.Valid(payload) {
		return "", fmt.Errorf("本地署名不是有效 UTF-8 文本")
	}
	text := strings.TrimPrefix(string(payload), "\ufeff")
	if strings.TrimSpace(text) == "" {
		return "", nil
	}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) != 1 {
		return "", fmt.Errorf("非空本地署名必须是 UTF-8 单行文本")
	}
	author := strings.TrimSpace(lines[0])
	for _, char := range author {
		if char < 32 || char == 127 {
			return "", fmt.Errorf("本地署名含控制字符")
		}
	}
	return author, nil
}

func copyFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	if err := os.MkdirAll(filepath.Dir(destination), 0o777); err != nil {
		return err
	}
	output, err := os.Create(destination)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func writeWindowsResources(root, destination string) error {
	path := filepath.Join(root, "build", "windows", "info.json")
	payload, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var source struct {
		Fixed struct {
			FileVersion    string `json:"file_version"`
			ProductVersion string `json:"product_version"`
		} `json:"fixed"`
		Info map[string]map[string]string `json:"info"`
	}
	if err := json.Unmarshal(payload, &source); err != nil {
		return fmt.Errorf("解析 Windows 版本配置失败：%w", err)
	}
	expected := core.AppVersion + ".0"
	if source.Fixed.FileVersion != expected || source.Fixed.ProductVersion != expected {
		return fmt.Errorf("Windows 固定版本必须为 %s", expected)
	}
	stringsByName := source.Info["0000"]
	if stringsByName == nil {
		return fmt.Errorf("Windows 版本配置缺少中性 0000 字符串表")
	}
	if stringsByName["FileVersion"] != expected || stringsByName["ProductVersion"] != expected {
		return fmt.Errorf("Windows 字符串版本必须与固定版本 %s 一致", expected)
	}
	fileVersion, err := goversioninfo.NewFileVersion(source.Fixed.FileVersion)
	if err != nil {
		return err
	}
	productVersion, err := goversioninfo.NewFileVersion(source.Fixed.ProductVersion)
	if err != nil {
		return err
	}
	resource := goversioninfo.VersionInfo{
		FixedFileInfo: goversioninfo.FixedFileInfo{
			FileVersion: fileVersion, ProductVersion: productVersion,
			FileFlagsMask: "3f", FileFlags: "00", FileOS: "040004", FileType: "01", FileSubType: "00",
		},
		StringFileInfo: goversioninfo.StringFileInfo{
			Comments: stringsByName["Comments"], CompanyName: stringsByName["CompanyName"],
			FileDescription: stringsByName["FileDescription"], FileVersion: source.Fixed.FileVersion,
			InternalName: core.AppNameEn + ".exe", LegalCopyright: stringsByName["LegalCopyright"],
			OriginalFilename: core.AppNameEn + ".exe", ProductName: stringsByName["ProductName"],
			ProductVersion: source.Fixed.ProductVersion,
		},
		VarFileInfo: goversioninfo.VarFileInfo{Translation: goversioninfo.Translation{
			LangID: goversioninfo.LangID(0), CharsetID: goversioninfo.CsUnicode,
		}},
		IconPath:     filepath.Join(root, "build", "windows", "icon.ico"),
		ManifestPath: filepath.Join(root, "build", "windows", "app.exe.manifest"),
	}
	resource.Build()
	resource.Walk()
	return resource.WriteSyso(destination, "amd64")
}

func run() error {
	local := flag.Bool("local", false, "构建使用本机署名文件的本地交付版")
	clean := flag.Bool("clean", false, "清理原生构建输出")
	flag.Parse()
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, "mygo.json")); err != nil {
		return fmt.Errorf("请在 video_posterwall_go 项目根目录执行构建")
	}
	home, _ := os.UserHomeDir()
	pathEntries := []string{filepath.Join(goruntime.GOROOT(), "bin"), filepath.Join(home, "go", "bin"), os.Getenv("PATH")}
	os.Setenv("PATH", strings.Join(pathEntries, string(os.PathListSeparator)))
	if *local {
		author, err := readLocalAuthor(root)
		if err != nil {
			return err
		}
		resource := filepath.Join(root, ".local", "build", "author.txt")
		if err := os.MkdirAll(filepath.Dir(resource), 0o777); err != nil {
			return err
		}
		if err := os.WriteFile(resource, []byte(author), 0o666); err != nil {
			return fmt.Errorf("无法暂存本地署名资源")
		}
	}
	output := filepath.Join(root, "build", "native")
	resource := filepath.Join(root, core.AppNameEn+"-res.syso")
	if *clean {
		if err := os.RemoveAll(output); err != nil {
			return fmt.Errorf("清理原生构建输出失败：%w", err)
		}
	}
	if err := os.MkdirAll(filepath.Join(output, "windows-amd64"), 0o777); err != nil {
		return err
	}
	defer os.Remove(resource)
	if err := writeWindowsResources(root, resource); err != nil {
		return fmt.Errorf("生成 Windows 版本资源失败：%w", err)
	}
	tags := []string{"mygo_nowebview"}
	if *local {
		tags = append(tags, "local")
	}
	built := filepath.Join(output, "windows-amd64", core.AppNameEn+".exe")
	arguments := []string{"build", "-trimpath", "-ldflags", "-H=windowsgui -s -w", "-tags", strings.Join(tags, ","), "-o", built, "."}
	command := exec.Command("go", arguments...)
	command.Dir = root
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("MyGo 原生构建失败：%w", err)
	}
	distributionName := core.AppNameEn + "-v" + core.AppVersion
	if *local {
		destination := filepath.Join(root, ".local", "dist", distributionName, distributionName+".exe")
		if err := copyFile(built, destination); err != nil {
			return fmt.Errorf("复制本地交付程序失败：%w", err)
		}
		fmt.Printf("\n本地构建完成：%s\n", destination)
	} else {
		binary := filepath.Join(root, "build", "bin", distributionName+".exe")
		if err := copyFile(built, binary); err != nil {
			return fmt.Errorf("复制公开构建程序失败：%w", err)
		}
		fmt.Printf("\n公开构建完成：%s\n", binary)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "构建已停止："+err.Error())
		os.Exit(2)
	}
}
