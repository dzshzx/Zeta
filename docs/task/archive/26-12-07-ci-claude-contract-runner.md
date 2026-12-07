# 上游 CLI 每日契约与握手测试托管 runner 迁移

目标：将 `.github/workflows/ci.yml` 中安装最新上游 CLI 并运行契约与握手测试的流程迁至 GitHub 托管 `ubuntu-latest` runner，使本机 runner 不再下载执行外部安装脚本。

## 进度

- [x] 评估并拆出上游 CLI 契约与握手测试至 GitHub 托管 `ubuntu-latest` runner（见「上游 CLI 每日契约测试托管迁移」）

## 上游 CLI 每日契约测试托管迁移

- **结论**：仓内只有 `helper/tests/contract/...`（9 个契约包，针对本地假接口运行 `claude`、无需登录）、`helper/codexbridge/TestLiveCodexAppServerHandshake`（临时 `HOME` 只读握手与 `model/list`）与 `helper/agybridge/TestLiveAgyACPHandshake`（空白隔离 `HOME` 免登录 `initialize` 握手）依赖真实上游 CLI，工作区其他 Go 与 Android 单元测试均不调用；在公开仓上将这组检查拆至 `ubuntu-latest` 独立 job 运行耗时短、无分钟数费用且隔离外部安装脚本。
- **改动**：
  - 在 `.github/workflows/ci.yml` 的 `check` job 中移除外部安装脚本步骤，新增并行托管 job `cli-contracts`（`runs-on: ubuntu-latest`），统一使用三家非 npm 官方通道安装（`https://claude.ai/install.sh`、`openai/codex` GitHub Releases 独立压缩包、带 3 次重试与清理前残留的 `https://antigravity.google/cli/install.sh`），并以 `ZETA_REQUIRE_LIVE_CLI=1` 校验 `--- SKIP:` / `[no tests to run]` 不允许出现。
  - 在 `helper/tests/contract/harness/harness.go`（`RequireLiveCLIEnv`）及 `helper/codexbridge/bridge_test.go`（`findLiveCLI`、`TestLiveCodexAppServerHandshake`）补齐强制检查开关、`ZETA_CODEX_VERSION` 缓存键与 `$HOME/.local/bin` 查找；在 `helper/agybridge/acp_test.go` 新增免登录 `TestLiveAgyACPHandshake`（隔离 `XDG_*`、清空 `DBUS_SESSION_BUS_ADDRESS` 并读取 `ZETA_AGY_VERSION`）。
  - 在 `scripts/check.sh` 同步导出 `ZETA_CLAUDE_VERSION`、`ZETA_CODEX_VERSION`、`ZETA_AGY_VERSION` 以使 Go 测试缓存随三家 CLI 升级失效。
- **验收**：本地以 `ZETA_REQUIRE_LIVE_CLI=1` 跑通 `TestLiveCodexAppServerHandshake`、`TestLiveAgyACPHandshake` 与 `harness`，并以无 CLI 隔离环境反向验证 `CI=1 ZETA_REQUIRE_LIVE_CLI=1` 必失败、未设该开关的 `CI=1` 才跳过，随 `wt land` 合入前检查落地。
