# 模拟器重启后 SukiSU root 授权名单清空排查

目标：排查模拟器冷开机重启后 SukiSU root 授权名单被清空的原因，并在 `tools/emu start` 增加授权预检。

## 进度

- [ ] 排查模拟器重启后 SukiSU root 授权名单被清空并在 `tools/emu start` 增加授权预检（见「模拟器重启 SukiSU 授权清空」）

## 模拟器重启 SukiSU 授权清空

- **现状**：冷开机重启模拟器后，`/data/adb/ksu/.allowlist` 曾变成仅 8 字节的空名单，管理器里应用全为未授权，导致需要 root 的仪器测试停在「需要 root 权限」（可在 SukiSU 管理器里为「Zeta 测试」重新打开超级用户授权恢复）。开机日志 `/data/adb/ksu/log/dmesg.log` 早期仍读到了 `com.dzshzx.zeta.dev` 的授权，之后才被清空写回。
- **做法**：复现时检查同次开机的 `logcat` 定位是谁改写了名单（排查是否因 `packages.list` 尚未就绪触发 KernelSU 按包清理）；同时在 `tools/emu start` 开机后核对测试版的 root 授权，丢失时立即报错并提示恢复办法，避免整批测试白跑。
- **验收**：明确名单被清空原因（或规避方式），`tools/emu start` 具备 root 授权预检并在缺失时给出清晰恢复提示。
