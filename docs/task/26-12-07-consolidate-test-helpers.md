# 分批收敛重复测试辅助代码

目标：按类别分批合并 Go 与 Kotlin 测试中重复出现的等待条件、滞留进程清理、假中枢脚本与假 Caller 辅助代码，降低维护成本且不一次大改。

## 进度

- [ ] 分批合并各处重复的测试辅助代码（见「收敛重复测试辅助代码」）

## 收敛重复测试辅助代码

- **现状**：仓内多处测试辅助代码存在重复实现：
  - 「限时等条件成立」在 `helper/` 各包、`hub/`、`windows/` 中有十余份（`helper/helpers_test.go` 的 `waitFor`、`helper/tests/contract/harness` 的 `WaitUntil`、`helper/conv` 里四个不同名字、`hub/mobile` 的 `until`、`windows` 的 `uitest.Until`）。
  - 扫 `/proc` 清理滞留进程写了三份（`helper/serve_test.go`、`helper/core/server_test.go` 的 `endChildCores`/`childCores`、`helper/tests/contract/harness`）。
  - Kotlin 里 `sh` 写的假中枢模板在 `app/src/test/kotlin/com/dzshzx/zeta/core/hub/ZetaHubClientTest.kt` 中内联了 10 份 `*-hub.sh` 脚本。
  - `helper/coreapi` 一个包里有 4 个假 Caller。
- **做法**：按目录与类别分多次收敛，每次只合并一种辅助代码，不在单次改动里全量重构。
- **验收**：每批合并后对应模块测试全部通过，重复定义显著减少且不引入额外包循环依赖。
