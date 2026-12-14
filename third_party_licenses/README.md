# 第三方许可与专利声明

本目录按 `go.mod` 的直接和间接模块声明收集许可文本，同时保留构建工具及 Go 标准库的声明。收集范围不是 `go list -m all` 的全部模块，后者还包含依赖自身的测试和工具模块。当前应用（`mygo_nowebview`）与构建入口的实际依赖闭包已逐项核对，表中“应用”和“构建工具”条目均有对应声明；保留工具或间接依赖声明不代表其代码会链接进最终应用。

| 模块或组件 | 版本 | 当前范围 | 文件前缀 |
| --- | --- | --- | --- |
| Go 标准库 | 构建工具链版本 | 工具链 | `Go` |
| `github.com/egoist/mygo` | `v1.0.0-beta.11` | 应用与 CLI | `mygo` |
| `github.com/josephspurrier/goversioninfo` | `v1.7.0` | 构建工具 | `goversioninfo` |
| `github.com/ProtonMail/go-crypto` | `v1.4.1` | 工具 / 间接声明 | `go-crypto` |
| `github.com/akavel/rsrc` | `v0.10.2` | 构建工具 | `rsrc` |
| `github.com/cloudflare/circl` | `v1.6.2` | 工具 / 间接声明 | `circl` |
| `github.com/ebitengine/purego` | `v0.11.1` | 应用 | `purego` |
| `github.com/go-text/typesetting` | `v0.3.5` | 应用 | `typesetting` |
| `github.com/klauspost/compress` | `v1.18.6` | 工具 / 间接声明 | `compress` |
| `github.com/ulikunitz/xz` | `v0.5.15` | 工具 / 间接声明 | `xz` |
| `go.digitalxero.dev/rpm` | `v0.3.4` | 工具 / 间接声明 | `rpm` |
| `golang.org/x/crypto` | `v0.57.0` | 工具 / 间接声明 | `x-crypto` |
| `golang.org/x/net` | `v0.59.0` | 应用 | `x-net` |
| `golang.org/x/image` | `v0.46.0` | 应用与构建工具 | `x-image` |
| `golang.org/x/sys` | `v0.48.0` | 应用与构建工具 | `x-sys` |
| `golang.org/x/text` | `v0.43.0` | 应用与构建工具 | `x-text` |

`licenses.go` 将本目录全部文件与项目根目录 `LICENSE` 嵌入应用，在主界面右下角的 **关于** 对话框中按文件名依次展示。
