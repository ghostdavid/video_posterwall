# 构建目录

- `appicon.svg` 是蓝色播放图标的矢量源，用于应用内标题栏。
- `appicon.png` 是同设计的 1024px PNG，由 `mygo.json` 的 `icon` 引用，并通过 `Window.SetIcon` 设置任务栏图标。
- `windows/icon.ico` 是同设计的 16、20、24、32、48、64、128、256px 多尺寸图标，用于 EXE 资源；修改图标时须同步更新 SVG、PNG 与 ICO。
- `windows/info.json` 保存四位文件/产品版本及中性 `0000` 字符串键；构建入口会校验这些版本与 `internal/core/models.go` 的 `AppVersion` 一致。
- `windows/app.exe.manifest` 声明 DPI、Windows 兼容性和 UTF-8 活动代码页，其 `assemblyIdentity` 的 `version` 同步使用四位应用版本。

明确需要公开构建时，从项目根目录执行 `build_exe.bat --clean`。构建脚本通过 `goversioninfo` 生成临时 Windows 资源，再执行带 `mygo_nowebview` 标签以及 `-trimpath -ldflags="-H=windowsgui -s -w"` 参数的 `go build`；临时 `.syso` 在构建结束后删除。

项目 `LICENSE` 与 `third_party_licenses/` 中的声明由程序嵌入，可通过主界面右下角的 **关于** 查看，无需额外的许可文件分发目录。
