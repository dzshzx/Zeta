# 发版校验双端内嵌 zeta-helper 一致性

目标：在发版工作流中强校验 APK 与 MSI 内嵌的 `zeta-helper` 为同一份逐字节一致的构建产物。

## 进度

- [ ] 在 `release.yml` 增加双端内嵌 `zeta-helper` 一致性校验（见「发版校验双端内嵌 zeta-helper 一致」）

## 发版校验双端内嵌 zeta-helper 一致

- **现状**：主机自行下载的 `zeta-helper-linux-<架构>.gz` 来自 APK 内嵌版本（`tools/release/helper.go` 的 `writeHelpers`），而桌面版 `Zeta.exe` 内嵌版本在 `.github/workflows/release.yml` 的 `desktop` 任务里单独编译。客户端会按自己内嵌版本的哈希校验下载结果，一旦两份不是逐字节一致，桌面版每次下载都会校验失败并回退为客户端直接上传，且仅在运行日志里留一行记录。目前仅靠两边依据仓根 `go.mod` 使用相同 Go 版本和编译参数维持一致。
- **做法**：让 `desktop` 任务将编出的两份 `zeta-helper` 的 SHA-256 传给 `sign` 任务的打包步骤，不一致立即失败；或让 `desktop` 任务直接复用 `build` 任务编好的产物。
- **验收**：修改 `.github/workflows/release.yml` 后经一次实际发版流程验证，校验通过且哈希不一致时会阻断发版。
