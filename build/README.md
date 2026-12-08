# 构建目录

- `appicon.png` 是应用图标的 PNG 源文件，由 `mygo.json` 的 `icon` 引用。
- `windows/icon.ico` 是发布构建的图标资源。
- `windows/info.json` 保存四位文件/产品版本及中性 `0000` 字符串键。
- `windows/app.exe.manifest` 声明 DPI、Windows 兼容性和 UTF-8 活动代码页。
- `native/` 是原生编译的中间输出目录，`bin/` 保存最终版本化交付文件；两者均由 `.gitignore` 忽略。

日常构建只需项目根目录的 `build_exe.bat --local --clean`，无需生成公开版。明确需要公开构建时才使用 `build_exe.bat --clean`。构建脚本通过 `goversioninfo` 生成临时 Windows 资源，再执行带 `mygo_nowebview` 标签的 `go build`；本地署名版追加 `local` 标签。临时 `.syso` 在构建结束后删除。
