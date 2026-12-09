# 构建目录

- `appicon.png` 是应用图标的 PNG 源文件，由 `mygo.json` 的 `icon` 引用。
- `windows/icon.ico` 是发布构建的图标资源。
- `windows/info.json` 保存四位文件/产品版本及中性 `0000` 字符串键。
- `windows/app.exe.manifest` 声明 DPI、Windows 兼容性和 UTF-8 活动代码页。

明确需要公开构建时，从项目根目录执行 `build_exe.bat --clean`。构建脚本通过 `goversioninfo` 生成临时 Windows 资源，再执行带 `mygo_nowebview` 标签的 `go build`；临时 `.syso` 在构建结束后删除。

项目 `LICENSE` 与 `third_party_licenses/` 中的声明由程序嵌入，可通过主界面页脚的 **许可…** 查看，无需额外的许可文件分发目录。
