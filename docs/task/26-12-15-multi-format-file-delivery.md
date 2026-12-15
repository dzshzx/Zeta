# 对话多格式文件交付与跨端预览对齐

目标：统一承接 Codex、Claude Code 与 Antigravity 在对话与产物中对代码位置、图片/SVG/音视频、Mermaid 与轮播块、交互式小网页、以及 CSV/压缩包/二进制文件的原始输出约定，在 Android 与 Windows 两端提供一致的应用内直看、跳行与打开体验。

## 进度

- [ ] 代码与文件引用全场景可点，两端支持目标行范围跳转标亮并补齐 Android 行号列与语法高亮（见「代码与文件引用跳行」）
- [ ] 补齐 Windows 图片解码、聊天本地 SVG 与产物文档嵌入图片直出，并支持本地音视频应用内播放（见「图片、SVG 与音视频展示」）
- [ ] 对话与文档原生渲染 Mermaid 图表与 `carousel` 左右翻页轮播卡片（见「流程图与轮播卡片」）
- [ ] 识别内嵌交互小网页标记展示为预览卡片，并在沙盒网页预览放行常用公共前端库 CDN（见「交互式小网页卡片与沙盒网络」）
- [ ] 支持 CSV/TSV 固定表头表格预览、压缩包目录树浏览，以及二进制文件直接用外部默认应用打开（见「表格、压缩包与二进制打开」）

## 代码与文件引用跳行

- **现状**：`helper/sessionproto/filelinks.go` 在定稿改写本地链接时会剥离 `:行号` 与 `#L行号`，且流式输出期间、计划审批弹窗（`PromptSheet.kt` / `prompts.go`）、产物 Markdown 文档（`helper/agystore/artifacts.go`）未做本地链接改写导致两端点不开；Claude Code 常用的行内反引号 `` `path/to/file.go:12` `` 与正文带 `:行号` 的裸路径均为静态文本；打开代码后 Windows 端（`workspace_document.go`）仅移动光标未标亮目标行范围，Android 端（`ArtifactsScreen.kt`）无行号列、无语法高亮且停在首行。
- **做法**：
  - 核心与共享解析层统一保留并将 `:行号(:列号)`、`#L起始(-L结束)` 规整为 `file:///绝对路径#L起始(-L结束)`，覆盖流式/定稿回答、思考、子代理、计划弹窗与产物 Markdown；识别行内反引号中的有效文件路径/行号及正文中带 `:行号` 的裸路径转为可点击文件跳转（不误触普通英文词）。
  - Windows 与 Android 代码预览均解析起始行与结束行，打开后自动滚动使目标行居中可见并以主题柔和底色标亮目标行（或行范围）；Android `ArtifactPlainTextBody` 补齐左侧固定行号列与常用语言词法语法高亮（跟随深浅色主题）。
- **验收**：三家原始写法（`[a.go](/abs/a.go:12)`、`[a.go](file:///abs/a.go#L10-L20)`、`` `a.go:12` ``、正文 `a.go:12`）在流式、定稿、计划弹窗与产物文档中均可点击，Android 与 Windows 均自动定位并标亮目标行范围，Android 代码页显示行号与语法高亮，双端单测与截图测试通过。

## 图片、SVG 与音视频展示

- **现状**：Windows 端（`windows/internal/ui/chatview/images.go`）仅能解码 PNG/JPEG/GIF/SVG，核心拆出的 `.webp/.bmp` 等格式显示无法加载；`helper/sessionproto/image.go` 的 `ImageMimeByExt` 未纳入本地 `.svg` 导致聊天流不直出本地 SVG；产物 Markdown 文档（`ArtifactsScreen.kt` / `artifacts.go`）内嵌的本地路径图片未拆出渲染；本地音频与视频在聊天流和点击链接时均无播放器，只能弹另存对话框。
- **做法**：
  - Windows 端补齐 `golang.org/x/image/webp`、`bmp` 及系统解码回退，使核心拆出的光栅图格式在两端一致可看；核心将本地 `.svg` 纳入聊天图片提取，并对产物 Markdown 文档复用本地/产物目录图片解析与版本缓存。
  - 聊天正文中指向本地音频/视频的 `![说明](路径)` 拆为紧凑媒体卡片，且点击媒体卡片或本地音视频链接时直接进入应用内播放（Android 使用系统原生播放控件，Windows 复用沙盒 `zeta-preview://` 媒体播放页，均提供播放进度控制与另存按钮）。
- **验收**：Windows 正常渲染 `.webp/.bmp` 图片；聊天流与产物 `.md` 列表/正文均直接显示本地光栅图与 `.svg`；本地 `.mp3/.wav/.m4a/.mp4/.webm` 在两端均可从媒体卡片或文件链接直接应用内播放并支持另存。

## 流程图与轮播卡片

- **现状**：Android（`MarkdownCode.kt`）与 Windows（`chatview/markdown.go`）将 `mermaid` 代码块按普通源码框展示，也未解析 Antigravity 的 4 反引号 `carousel`（`<!-- slide -->`）轮播块。
- **做法**：
  - 内置离线 MIT 许可的 Mermaid 渲染资源，在聊天消息与 Markdown 文档中跟随当前深浅色主题直接将已闭合的 `mermaid` 代码块渲染为图表，右上角提供切换源码与复制按钮，点击图表可全屏缩放查看并保存图片；流式未闭合或语法错误时自动回退显示源码框。
  - Markdown 块解析器识别 ````carousel` 与 `<!-- slide -->` 分隔符，在 Android 与 Windows 渲染为原生可左右翻页（带页码指示与上一页/下一页）的轮播卡片，单页内支持嵌套代码块与内联图片。
- **验收**：常见流程图、时序图、状态图等 Mermaid 块在两端深浅色下直接成图，可切源码、全屏缩放与导出，非法 Mermaid 语法优雅退回源码；`carousel` 块可左右翻页浏览内嵌图片与代码。

## 交互式小网页卡片与沙盒网络

- **现状**：Codex 输出的 `visualize{"path":"..."}`（无 `<html>` 外壳片段）与 Antigravity 输出的 `<agent-embed src="file:///...html"></agent-embed>` 在聊天正文中会裸露原始标记；沙盒 HTML 预览默认拦截全部外部请求，引用官方常用公共图表/样式 CDN 时需每次手动开启外部资源开关。
- **做法**：
  - 核心与两端 Markdown 渲染识别 `visualize...` 与 `<agent-embed>`，隐藏原始标记并在聊天流渲染为干净的「交互图表卡片」，点击后在 Windows 右侧工作区（窄窗入栈）或 Android 全屏沙盒 `HtmlPreviewPage` 打开；对无 `<html>` 外壳的 Codex 可视化片段自动包裹跟随深浅色主题的标准 HTML 外壳。
  - 沙盒网页预览（`HtmlPreviewPage.kt` / `previewprotocol.go`）在默认状态下仅白名单放行三家常用的只读公共前端库与字体 CDN（`cdn.jsdelivr.net`、`cdnjs.cloudflare.com`、`unpkg.com`、`www.gstatic.com`、`fonts.googleapis.com`、`fonts.gstatic.com`），其余未知外站保持默认拦截，并保留右上角「加载外部资源」手动开关按页放行。
- **验收**：两类内嵌标记在聊天流中均显示为预览卡片无原始标记残留，Codex 片段与完整 HTML 挂件点击后在沙盒页正常交互；白名单 CDN 图表默认直接渲染，非白名单外站默认被拦截且手动开启开关后可加载。

## 表格、压缩包与二进制打开

- **现状**：`.csv/.tsv` 被归为普通 `text` 仅显示逗号/制表符原始文本；`.zip/.tar.gz` 被归为 `binary` 点击直接弹整包下载确认框；`.xlsx/.docx/.pptx` 等二进制文件仅提供另存到文件夹，保存后需用户手动去系统文件管理器打开。
- **做法**：
  - `files.stat` / 预览分流识别 `.csv/.tsv`：默认在两端渲染为固定表头、列宽对齐、可双向滚动的原生表格视图，右上角一键切换纯文本源码视图。
  - 新增核心压缩包目录读取接口（纯 Go `archive/zip` 与 `archive/tar` + `compress/gzip` 流式读取目录头），点开 `.zip/.tar.gz/.tgz` 先在应用内展示包内文件树与大小，点击包内文本/图片/PDF 条目可按需流式解压预览，顶部保留「下载整个压缩包」按钮。
  - 点开 Office 文档等 `binary` 文件时，弹窗同时提供「直接打开」（自动下载至受管临时缓存目录后调用 Windows 默认关联程序或 Android `ACTION_VIEW` Chooser，`.apk` 除外以防误触发安装）与「另存为」。
- **验收**：CSV/TSV 默认以固定表头表格展示并可切源码；`.zip` 与 `.tar.gz` 可直接浏览目录树、点看内部文件并支持整包下载；Office 等二进制文件可一键唤起系统默认/其他应用打开或另存。
