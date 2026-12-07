# 发版产物校验与 CI 托管 runner 评估

目标：在发版工作流中强校验 APK 与 MSI 内嵌的 `zeta-helper` 逐字节一致，并评估将每日上游 `claude` 契约测试迁至 GitHub 托管 runner 的可行性与耗时。

## 进度

- [ ] 发版时校验 APK 与 MSI 内嵌的 `zeta-helper` 为同一份构建产物（见「发版校验双端内嵌 zeta-helper 一致」）
- [ ] 核实 `ci.yml` 中安装上游 `claude` 的每日契约测试是否迁至 GitHub 托管 runner（见「每日上游 claude 契约测试托管评估」）

## 发版校验双端内嵌 zeta-helper 一致

- **现状**：主机自行下载的 `zeta-helper-linux-<架构>.gz` 来自 APK 内嵌版本（`tools/release/helper.go` 的 `writeHelpers`），而桌面版 `Zeta.exe` 内嵌版本在 `.github/workflows/release.yml` 的 `desktop` 任务里单独编译。客户端会按自己内嵌版本的哈希校验下载结果，一旦两份不是逐字节一致，桌面版每次下载都会校验失败并回退为客户端直接上传，且仅在运行日志里留一行记录。目前仅靠两边依据仓根 `go.mod` 使用相同 Go 版本和编译参数维持一致。
- **做法**：让 `desktop` 任务将编出的两份 `zeta-helper` 的 SHA-256 传给 `sign` 任务的打包步骤，不一致立即失败；或让 `desktop` 任务直接复用 `build` 任务编好的产物。
- **验收**：修改 `.github/workflows/release.yml` 后经一次实际发版流程验证，校验通过且哈希不一致时会阻断发版。

## 每日上游 claude 契约测试托管评估

- **现状**：`.github/workflows/ci.yml` 刻意每日安装 `latest` 版 Claude Code 以捕捉上游协议变化，目前在自托管 runner 上直接执行未校验哈希的 `https://claude.ai/install.sh`。
- **做法**：核实拆出独立 `ubuntu-latest` 托管 job（或整体迁至托管 runner）跑每日契约测试的可行性、鉴权/网络条件与耗时，向维护者汇报结果后由其决定是否迁移及具体改法。
- **验收**：形成可行性与耗时评估结论；若决定迁移，CI 定时任务在托管 runner 上正常通过。
