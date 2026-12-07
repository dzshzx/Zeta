# 模拟器重启后 SukiSU root 授权名单清空排查

目标：排查模拟器冷开机重启后 SukiSU root 授权名单被清空的原因，并在 `tools/emu start` 增加授权预检。

## 进度

- [x] 排查模拟器重启后 SukiSU root 授权名单被清空并在 `tools/emu start` 增加授权预检（见「模拟器重启 SukiSU 授权清空」）

## 模拟器重启 SukiSU 授权清空

- **结论**：对照 SukiSU-Nova（`com.sukisu.nova` `v3.0.0-r1`）源码（`kernel/policy/allowlist.c`、`kernel/manager/throne_tracker.c`、`kernel/manager/pkg_observer.c`），8 字节空名单对应 `do_persistent_allow_list()` 在内存名单为空时写出的文件头（4 字节 magic + 4 字节 version）；`/data/system/packages.list` 变动由 `pkg_observer.c` 触发 `track_throne()` → `ksu_prune_allowlist()`，若此时 `packages.list` 读空或解析中断且已过 `boot_completed`，`ksu_prune_allowlist()` 无空表保护会直接清空并写回。当前 `v3.0.0-r1` 在 `on_boot_completed` 前带有 `!ksu_boot_completed` 跳过保护，实测 `adb reboot` 冷开机时日志打印 `boot not completed, skip prune`，`.allowlist`（792 字节）与 `com.dzshzx.zeta.dev` root 授权保持完好。
- **改动**：在 `tools/emu` 新增 `check_zeta_root()`，开机切 root 后当模拟器已安装 `com.dzshzx.zeta.dev` 时按其 uid 实测 `su -c "id -u"`；缺失授权时报错并打印 SukiSU 管理器恢复指引（不带命令的 `tools/emu hold` 仅告警不阻断，便于开窗恢复授权），并同步更新 `docs/testing.md`。
- **验收**：`tools/emu start` 正常态通过；以未授权包抽测预检返回非零并打印恢复指引；`tools/acceptance` 全项通过。
