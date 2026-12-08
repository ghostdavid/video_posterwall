# 视频专辑海报墙生成器（Go + MyGo 原生 UI）

视频专辑海报墙生成器适用于非剧集视频合集、文件夹的海报墙生成。它把「视频 + 同名封面」组成的视频专辑整理为单一剧集：`剧名/Season N/剧名.SxxEyy.原始文件名`，同时生成根 `tvshow.nfo`、季 `season.nfo`、单集 NFO、专辑封面和季封面。生成的 NFO 信息和目录结构支持 Jellyfin 和绿联影视中心，并兼容 Emby、Kodi 等媒体中心。

本项目使用 Go + MyGo 框架重写，原项目为 Python/PySide6 的 `video_posterwall`，开发目录为 `video_posterwall_go`。当前版本：`v2.0.0`。

![视频专辑海报墙生成器主界面](assets/mainwindow.png)

> **媒体安全约束**：视频与配对封面只在白名单路径间移动或受控改名；原始文件名字段逐字保留，媒体字节不读写、不覆盖已有目标。NFO 与封面使用同目录临时文件原子替换。操作前请备份，撤销记录仅保留在本次运行内存中。

## 1. 环境与运行

- Windows 11 64 位；Go 1.27.4 或更新版本；MyGo CLI 0.11.1。
- MyGo 通过 `go.mod` 的 `tool` 指令固定，无需 Node.js、npm、HTML/JavaScript 或 WebView2。
- 应用运行不需要 Python、PySide6、PyTorch、CuPy、ffprobe 或 FFmpeg。

在项目根目录运行开发模式：

```bat
set "PATH=C:\Program Files\Go\bin;%USERPROFILE%\go\bin;%PATH%"
go tool mygo dev
```

`go tool mygo dev` 会启动带实时重载的 MyGo 原生窗口，没有前端开发服务器。生产构建见第 9 节。

## 2. 整理专辑

1. 点击 **选择文件夹…**，或在 **专辑目录** 中直接输入/粘贴路径后按 Enter；程序自动递归扫描子目录。
2. 检查剧集名。已有 `tvshow.nfo` 时优先沿用其中的 `showtitle/title`，其次取目录名第一对 `【】`，旧版末尾 `(年份)` 可识别移除。
3. 设置季数，在「季」列分配视频，并用 **上移 / 下移** 调整同季顺序；同季第 N 个视频就是第 N 集。
4. 选中子视频行可设置整辑封面；选中季标题行可设置该季封面。自定义图片只在内存中转换，不改源图片。
5. 点击 **开始生成**，检查计划和目标目录，并完成写盘与媒体改名两次确认。
6. 生成后自动重扫。媒体库已有错误识别结果时，先移除旧条目或清除错误匹配，再完整复扫。

**刷新列表**只重建当前视图；**重新载入**才重扫磁盘，并尽量保留季划分、季内顺序和封面来源。

## 3. 标准结果与原名保护

```text
aa/
├── tvshow.nfo
├── poster.jpg
├── Season 1/
│   ├── season.nfo
│   ├── season01-poster.jpg
│   ├── aa.S01E01.第01话.mkv
│   ├── aa.S01E01.第01话.jpg
│   └── aa.S01E01.第01话.nfo
└── Season 2/
    ├── season.nfo
    └── season02-poster.jpg
```

新专辑使用 `Season 1`；已有 `Season 01` 会保留原目录样式。

| 原始视频名 | 当前季集 | 生成结果 |
| --- | --- | --- |
| `第01话.mkv` | S01E01 | `aa.S01E01.第01话.mkv` |
| `S01E01.第01话.mkv` | S01E01 | `aa.S01E01.第01话.mkv` |
| `S01E01.第01话.mkv` | S01E02 | `aa.S01E02.S01E01.第01话.mkv` |
| `aa.2024.S01E01.第01话.mkv`（旧版） | S01E01 | `aa.S01E01.第01话.mkv` |

原文件名中的季集号和其它文字不会删改。当前及旧版完整管理前缀可重复识别，连续整理不会叠加前缀，已有重复完整前缀可规范化为一个。无法可靠恢复原名的管理命名会阻止写盘。

**恢复原始文件名**只移除视频、配对封面和单集 NFO 的管理前缀，不改变季目录、根目录或 NFO 内容。恢复根目录旧名须撤销整次生成。

## 4. 扫描、图片与媒体信息

- 默认递归扫描，跳过隐藏目录；视频与图片按同目录、同主文件名配对，扩展名不区分大小写。
- 同名多视频阻止生成；多张同名封面按既定优先级选取并提示。缺少封面的视频仍可生成 NFO，孤立图片不处理。
- 根 `poster.jpg`、季 `seasonNN-poster.jpg` 和旧季 `poster.jpg` 不参与单集配对。
- 季封面只保留季目录内 `seasonNN-poster.jpg`；旧季 `poster.jpg` 和根目录旧季封面可作为迁移来源，成功生成目标后清理旧文件。
- JPEG、PNG、GIF 由 Go 标准库处理，WebP、BMP、TIFF 由 `golang.org/x/image` 处理。TBN 按文件内容识别。
- AVIF/HEIC/HEIF/ICO 等 Go 不支持解码的格式无法生成原生预览；配对媒体仍可整理，但封面转换、预览或指纹会明确提示失败，不静默伪造结果。
- 内置只读解析 MP4/MOV、Matroska/WebM、AVI 文件头；其它视频格式显示基础信息，不调用外部探测器。

## 5. NFO 与稳定 ID

没有现成 ID 时，以规范化专辑路径、剧名和排序后的原始视频名列表为种子，经 NFKC/大小写折叠与 SHA-256 派生 `100000000`～`1999999999` 的数值。写入根 NFO 后始终优先复用；完整复制 NFO 也会复制身份，独立新专辑应清除旧 NFO。

单集 ID 由剧集 ID 与原始视频名派生，避开剧集和已有单集编号；调序只更新季集字段，不改变单集 ID。已有真实 TMDB、TVDB、IMDb ID 优先保留，只有单一真实平台 ID 时不为另一平台复制冒用。

- 根 NFO：维护 `title/originaltitle/showtitle`、`namedseason`、共享 `id/tmdbid/tvdbid/uniqueid` 和 `episodeguide`；移除旧 `year` 与总季集数量。
- 季 NFO：`sorttitle=季 NN`，共享根剧集身份，保留已有简介和远程刮削字段。
- 单集 NFO：独立 `id/uniqueid`，保存 `showtitle/season/episode/original_filename` 和 `episode_groups/group=AIRED`；本地可确定的编码、宽高和时长写入 `fileinfo`。
- 已有演员、简介、评分、真实外部 ID、远程图片和未知 XML 字段合并保留；无效 XML 按本地信息重建。
- 本地单集封面由同名图片自动发现，不写相对 `<thumb>`，也不向根/季 NFO 添加相对 `art/poster`。

本地兼容编号不是真实 TMDB/TVDB 条目。使用时应关闭在线刮削并保持本地信息优先；程序不访问网络、不刮削在线元数据。

## 6. 自动并发与封面指纹

扫描、媒体探测、NFO 与媒体动作按本机 CPU 自动设置并发，最高 8 线程。主界面不提供后端、线程数或 GPU 检测设置，也不显示本机配置信息。

MyGo 使用 Direct3D 11 绘制原生界面，但封面指纹固定由 Go CPU 多线程完成：解码图片、缩放至 9×8 并计算 64 位 dHash。界面 GPU 绘制不会被显示为封面指纹加速，主要瓶颈仍是磁盘 I/O。无需安装 CUDA 版 Python 包。

## 7. 写盘、删除与撤销

执行顺序为：根目录改名 → 创建季目录 → 封面 → NFO → 移动媒体 → 清理旧 NFO。根目录改名失败会中止后续动作；同一单集前序失败会跳过该集后续处理。

- 唯一写盘出口是 `internal/core/guard.go`，所有路径必须在剧集根目录内并命中分类白名单。
- Windows 媒体搬移使用不替换目标的 `MoveFileEx`；未登记的改名对会被拒绝。
- 任一目标冲突会阻止生成/恢复的整批写盘，不覆盖、不合并目录。
- 勾选子视频行可删除所选单集 NFO；视频、封面、季封面和根 NFO 不受影响。
- 每次写盘是独立批次，只撤销最近一批。撤销逐项核验媒体路径、原始字节、权限和时间；先恢复目录内文件，最后恢复根目录。
- 未完成撤销记录保留供重试；关闭程序后全部失效。
- 不在专辑目录写配置、日志或缓存；原子写临时文件位于目标同目录并在成功/失败后清理。

## 8. 媒体中心设置

| 平台 | 建议设置 |
| --- | --- |
| 绿联影视中心 | 类型选剧集；NFO 本地优先；清除旧拆季错误结果后完整复扫 |
| Jellyfin | 类型选「节目 / 剧集」，每个专辑位于独立剧集目录 |
| Emby | 内容类型选 TV，启用 NFO 元数据读取器并置于前列 |
| Kodi | 视频源使用本地信息 / NFO，保留标准季集文件名 |

共享剧集身份是已确认的绿联归并要点；其它目录/NFO 组合未逐字段独立验证，实际媒体库完整复扫仍是最终验收。

## 9. 构建与交付

当前日常构建只需本地署名版，无需生成公开版；公开构建仅在明确需要发布时执行。

执行公开构建：

```bat
build_exe.bat --clean
```

公开产物：

```text
build/bin/video_posterwall-v2.0.0.exe
```

原生编译的中间产物位于 `build/native/windows-amd64/video_posterwall.exe`，构建脚本将其复制为上述版本化文件。`mygo.json` 与 `internal/core/models.go` 同步记录应用版本；`build/windows/info.json` 显式记录四位文件/产品版本和中性 `0000` 字符串键。构建脚本通过 `goversioninfo` 将版本、应用名称、版权、图标和 manifest 写入可执行文件，再调用 `go build` 编译 MyGo 原生程序。

本地署名版先在 `.local/author.txt` 写入 UTF-8 单行署名，也可保留空白，然后执行：

```bat
build_exe.bat --local --clean
```

本地交付产物：

```text
.local/dist/video_posterwall-v2.0.0/video_posterwall-v2.0.0.exe
```

本地署名规则与原版一致：文件缺失、非 UTF-8、非空多行或含控制字符时停止；空白继续构建且不显示署名。只有本地构建读取 `.local/author.txt`，署名通过 Go 构建标签和随包资源嵌入，主窗口与程序自有对话框右下角显示；系统文件选择器不修改。真实署名及包含署名的产物不得提交或公开上传。

MyGo 原生版是单 EXE 程序，不启动或依赖 WebView2，无需前端资源目录。公开和本地构建都使用 `mygo_nowebview` 标签，从 Windows 可执行文件中排除 WebView2 加载代码。`.local/`、`tmp/` 和构建产物均由 `.gitignore` 忽略。

开发检查：

```bat
go test ./...
go tool mygo vet
```

## 10. 项目结构

```text
app.go                     专辑状态、串行后台任务、进度、日志和撤销会话
main.go                    MyGo 窗口、生命周期和后台刷新
native_ui.go               主布局、设置、扫描和任务完成处理
native_table.go            虚拟化表格、详情、季封面和日志
native_actions.go          生成、恢复、删除、撤销和顺序调整
native_dialog.go           原生模态确认、关闭保护和系统文件选择器
native_image.go            后台封面解码与预览
internal/core/             扫描、命名、XML/NFO、媒体探测、计划、守卫与撤销
cmd/build/                 公开/本地构建入口
build_exe.bat              Windows 构建命令
mygo.json                  MyGo 应用、图标、版本与中间产物配置
```

## 11. 许可证

本项目采用 [Creative Commons 署名—非商业性使用—相同方式共享 4.0 国际（CC BY-NC-SA 4.0）](https://creativecommons.org/licenses/by-nc-sa/4.0/deed.zh-hans)，正式条款见 `LICENSE`。
