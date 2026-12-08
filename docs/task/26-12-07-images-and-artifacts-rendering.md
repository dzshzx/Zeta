# 图片产物、MCP 返回图与缩略图清晰度

目标：支持产物 Markdown 文档内嵌图片与 Antigravity MCP 工具返回图片的展示，并在真机核实后修正产物页长条缩略图的清晰度问题。

> 顺序与错开约束：本任务全部条目均涉及核心取图协议（`sessions.image` / `images.file`）、`ArtifactsScreen.kt` 与三端图片缓存，请按以下顺序依次实施，不要并行修改。

## 进度

- [ ] 正常渲染产物文档中嵌入的图片（见「产物文档嵌入图片渲染」）
- [ ] 聊天中显示 MCP 工具返回结果里的图片（见「MCP 工具返回图片显示」）
- [x] 核实并优化产物页裁切铺满缩略图的长条图片清晰度（见「产物页长条缩略图清晰度」）

## 产物文档嵌入图片渲染

- **现状**：产物页打开的 Markdown 文档（`ArtifactsScreen.kt` 列表预览使用 `StaticMarkdown`，正文页使用 `LazyStaticMarkdown`）中，以主机绝对路径嵌入的图片（如 `![说明](/home/…/brain/<会话>/square.png)`）目前只显示替代文字，而 Antigravity 的执行记录（`walkthrough.md`）经常以此方式嵌入截图。
- **做法**：复用远端核心的 Markdown 图片解析器；文档中指向本会话产物目录的图片按图片产物读取（使用带版本的 `agy-artifact:` 标识），指向其他本地路径的图片复用带文件版本的本地图片读取方式；核心与三端同步修改。
- **验收**：产物列表预览与正文页均可正常加载并渲染本会话产物目录及其他主机本地路径的嵌入图片，单元测试覆盖两类路径解析与版本缓存。

## MCP 工具返回图片显示

- **现状**：agy 1.5.21 实测：经 MCP 调用的工具（如截图）返回图片时，图片保存在会话目录的 `.system_generated/steps/<步骤号>/media_<序号>.png`，同目录还有 `output.txt`；但会话记录该步骤没有 `media` 字段，ACP 完成通知里也没有图片块，导致对话进行中和读取历史时这一步都只有文字。
- **做法**：读取历史记录时在 `helper/agystore/transcript.go` 的 `applyGeneric` 中按步骤号直接关联图片文件；对话进行中先确定本次调用对应记录里的第几步再关联；图片引用格式与 `sessions.image` 取图方式参考 `agy-media:` 实现新增一种类型。
- **验收**：MCP 工具返回图片在对话进行中与重开历史会话后均可正常展示，单元测试覆盖历史关联、实时关联与 `sessions.image` 取图。

## 产物页长条缩略图清晰度

- **现状**：已核实并优化。真机（小米 17 虚拟屏）实测：优化前仅传 `max_edge` 时，三图横滑中的 `3840×1760` 宽图缩略图被缩至 `1131×518` JPEG（57.3 KB）并被纵拉 1.46×，文字明显发糊；`1220×5000` 超长竖图被缩至 `276×1131` JPEG（58.0 KB）并横拉 1.69×，小字严重糊掉；此外 Android `ImageStore.decode` 原本固定 `MAX_EDGE = 2048` 还会把回退为原图的高竖图再截断（`1220×2656` 缩为 `940×2048`）。桌面端（`TileEdge = 1024`）在高缩放下同样会把 `1220×2656` 压成 `470×1024`、`3840×1760` 压成 `1024×469`、`1220×5000` 压成 `250×1024`。iOS 端 `ArtifactsView.swift` 采用高度 `232` 横排滚动，宽图同样受 `max_edge` 限制导致高度偏糊。
- **做法**：`sessions.image`、核心 `files.ThumbnailSized`、`hub/chat/items` 与三端（Android / Windows / iOS）统一增加短边下限 `min_edge` 与长边安全上限 `max_edge = 3 × min_edge`（不放大）：Android `ArtifactsScreen` 单图按卡片宽与高较大值设 `min_edge`、多图按卡片高设 `min_edge`，且 `ImageStore.decode` 对带 `min_edge` 的缩略图放开至 `MAX_DECODE_EDGE = 4096`；Windows `chatview.TileThumbnail` 使用 `TileMinEdge = 600`、`TileMaxEdge = 1800` 并与 `Aspect` 共用缓存键；iOS `ArtifactsView` 使用 `232 * displayScale` 作 `min_edge`。
- **验收**：`helper`/`hub`/`windows` Go 单元测试、`SwiftLint`、`SessionImageThumbnailTest`/`ArtifactGroupsTest`/`ArtifactsFlowTest`/`ArtifactsShots` 均通过；样本实测优化后手机 `3840×1760` 为 `1645×754` JPEG（111.0 KB）、桌面 `1309×600` JPEG（73.5 KB），桌面 `1220×5000` 为 `439×1800` JPEG（131.3 KB），真机单图与三图横滑对照截图文字与细线边缘均清晰锐利。
