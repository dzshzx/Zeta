# Zeta 开发约束

## 架构与产品红线
- 跨端逻辑进 `helper/`、`client/`、`hub/`；`app/`、`windows/` 只写界面与平台能力。
- Apache-2.0；复用外部实现优先拷入宽松许可证代码（记 `ThirdParty.kt` `BUNDLED`）；非宽松许可证代码禁拷/直译，须净室移植。
- 按 `harness` 读写 `~/.gemini`、`~/.codex`、`AGENTS.md`。

## 本机配置
- 配置表见 `docs/testing.md#本机配置`（实现 `tools/config.sh`）。
- 维护者本机信息放主工作区未跟踪 `AGENTS.local.md`（worktree 定位见同节）。

## 构建、检查与测试
- **检查**：日常不开 `ZETA_GATE_FULL=1`；补测范围与无 PTY 前缀见 `docs/testing.md`。
- **内嵌资源**：改 `hub/` 或 `windows/` 前先跑 `hub/scripts/assets.sh`。
- **Go 缓存**：子进程读本仓文件时，测试内须主动读一次（如 `client/testinput`）。
- **设备锁**：`ZETA_PHONE_OWNER` 经 `tools/devicetest`/`phone-run`；真机应要求加 `ZETA_DEVICE=phone`。
- **设备验收**：改设备行为跑 `tools/acceptance` 并汇报命中验项（见 `docs/testing.md`）。
- **正式版与 R8**：测试版（`debug`）默认同正式版开启 R8 裁剪优化并关闭 `debuggable`（仅显式设 `ZETA_DEBUGGABLE=1` 时保留未裁剪可调试包）；改混淆/反射/升依赖后可跑 `tools/phone-run tools/phone-probes/smoke.sh` 验真机/模拟器冷启动。
- **禁对正式版 `am force-stop`**：会清除系统无障碍启用状态。
- **签名红线**：不匹配禁卸载重装（清空设置）；发版与签名见 `docs/release.md`。

## 高危操作与避坑
- 改 `enabled_accessibility_services` 先读旧列表，仅末尾追加 Zeta，保留他项。
- 手机测试优先后台虚拟屏，占主屏前台须用户同意。
- 验证 CLI 行为一律使用临时 `HOME`，不碰真实配置。
- 系统服务优先 `cmd`/`dumpsys`；`service call` 先核交易号（防 `notification 1` 清通知）。
- 无法直向 `su` 子进程发信号，须经 `RootExec.kill` 结束。
- Compose 退后台仍重组，流式高频状态须经 `whileStarted`（`Remembered.kt`）订阅。

## 文档路由
- 核心 `docs/core.md`；桌面 `docs/desktop.md`；界面 `docs/ui.md`；HyperOS `docs/hyperos.md`。
- 多语言 `docs/i18n.md`；清单 `docs/manual-checks.md`；待办 `TODO.md`。
