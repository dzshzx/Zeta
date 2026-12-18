# MCP 返回图与产物缩略图清晰度

目标：支持 Antigravity MCP 工具返回图片的展示，并在真机核实后修正产物页长条缩略图的清晰度问题（产物 Markdown 文档内嵌图片已并入 [26-12-15-multi-format-file-delivery.md](26-12-15-multi-format-file-delivery.md)）。

## 进度

- [ ] 聊天中显示 MCP 工具返回结果里的图片（见「MCP 工具返回图片显示」）
- [x] 核实并优化产物页裁切铺满缩略图的长条图片清晰度（见「产物页长条缩略图清晰度」）

## MCP 工具返回图片显示

- **现状**：agy 1.5.21 实测（当前 Zeta 最低要求已升至 1.5.32，开工前按 1.5.32+ 复核）：经 MCP 调用的工具（如截图）返回图片时，图片保存在会话目录的 `.system_generated/steps/<步骤号>/media_<序号>.png`，同目录还有 `output.txt`；但会话记录该步骤没有 `media` 字段，ACP 完成通知里也没有图片块，导致对话进行中和读取历史时这一步都只有文字。
- **做法**：读取历史记录时在 `helper/agystore/transcript.go` 的 `applyGeneric` 中按步骤号直接关联图片文件；对话进行中先确定本次调用对应记录里的第几步再关联；图片引用格式与 `sessions.image` 取图方式参考 `agy-media:` 实现新增一种类型。
- **验收**：MCP 工具返回图片在对话进行中与重开历史会话后均可正常展示，单元测试覆盖历史关联、实时关联与 `sessions.image` 取图。

## 产物页长条缩略图清晰度

- **现状**：已核实并优化。真机（小米 17 虚拟屏）实测：优化前仅传 `max_edge` 时，三图横滑中的 `3840×1760` 宽图缩略图被缩至 `1131×518` JPEG（57.3 KB）并被纵拉 1.46×，文字明显发糊；`1220×5000` 超长竖图被缩至 `276×1131` JPEG（58.0 KB）并横拉 1.69×，小字严重糊掉；此外 Android `ImageStore.decode` 原本固定 `MAX_EDGE = 2048` 还会把回退为原图的高竖图再截断（`1220×2656` 缩为 `940×2048`）。桌面端（`TileEdge = 1024`）在高缩放下同样会把 `1220×2656` 压成 `470×1024`、`3840×1760` 压成 `1024×469`、`1220×5000` 压成 `250×1024`。
- **做法**：`sessions.image`、核心 `files.ThumbnailSized`、`hub/chat/items` 与两端（Android / Windows）统一增加短边下限 `min_edge` 与长边安全上限 `max_edge = 3 × min_edge`（不放大）：Android `ArtifactsScreen` 单图按卡片宽与高较大值设 `min_edge`、多图按卡片高设 `min_edge`，且 `ImageStore.decode` 对带 `min_edge` 的缩略图放开至 `MAX_DECODE_EDGE = 4096`；Windows `chatview.TileThumbnail` 使用 `TileMinEdge = 600`、`TileMaxEdge = 1800` 并与 `Aspect` 共用缓存键。
- **验收**：`helper`/`hub`/`windows` Go 单元测试、`SessionImageThumbnailTest`/`ArtifactGroupsTest`/`ArtifactsFlowTest`/`ArtifactsShots` 均通过；样本实测优化后手机 `3840×1760` 为 `1645×754` JPEG（111.0 KB）、桌面 `1309×600` JPEG（73.5 KB），桌面 `1220×5000` 为 `439×1800` JPEG（131.3 KB），真机单图与三图横滑对照截图文字与细线边缘均清晰锐利。
