# 清理 Windows 桌面端自动压缩设置绕路

目标：移除 Windows 桌面端 `compactRows` 绕过 `cfg.SetLocal` 的 UI 线程写本机路径，统一走文件锁原子写入。

## 进度

- [ ] 移除桌面端 `compactRows` 的 UI 线程写本机绕路及专属测试（见「清理桌面端 compactRows 绕路」）

## 清理桌面端 compactRows 绕路

- **现状**：`hub/settings/store.go` 已将设备本机设置的读改写收进文件锁内原子完成，但 `windows/internal/ui/claudecfg/device.go` 的 `compactRows` 仍保留着为规避并发丢项而在后台写远端、主线程写本机的绕行代码，并带有专门测试 `TestAutoCompactWritesLocalOnTheUIThread`（`windows/internal/ui/claudecfg/failures_test.go`）。
- **做法**：恢复在 `p.async` 中直接调用 `cfg.SetLocal`，并移除仅验证该绕行路径的 `TestAutoCompactWritesLocalOnTheUIThread`。
- **验收**：`windows/internal/ui/claudecfg` 全部单元测试通过，保存本机设置走统一路径且无并发丢项。
