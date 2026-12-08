package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"unicode/utf8"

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

func run() error {
	local := flag.Bool("local", false, "构建使用本机署名文件的本地交付版")
	clean := flag.Bool("clean", false, "清理 Wails 构建输出")
	flag.Parse()
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, "wails.json")); err != nil {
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
	arguments := []string{"build", "-platform", "windows/amd64", "-trimpath"}
	if *clean {
		arguments = append(arguments, "-clean", "-f")
	}
	if *local {
		arguments = append(arguments, "-tags", "local")
	}
	command := exec.Command("wails", arguments...)
	command.Dir = root
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("Wails 构建失败：%w", err)
	}
	distributionName := "video_posterwall-v" + core.AppVersion
	binary := filepath.Join(root, "build", "bin", distributionName+".exe")
	if *local {
		destination := filepath.Join(root, ".local", "dist", distributionName, distributionName+".exe")
		if err := copyFile(binary, destination); err != nil {
			return fmt.Errorf("复制本地交付程序失败：%w", err)
		}
		fmt.Printf("\n本地构建完成：%s\n", destination)
	} else {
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
