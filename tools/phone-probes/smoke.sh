#!/bin/bash
# 冒烟测试：测试版（默认已同正式版开启 R8 裁剪优化并关闭 debuggable）装上后能冷启动、进程还在（画面看 phone-run 收尾截的 final.png）。
# 改了 R8 规则、加了按类名找的入口或升级依赖时跑 tools/phone-run tools/phone-probes/smoke.sh（见 AGENTS.md「构建、检查与测试」的「正式版与 R8」）。也是设备脚本的样例：vd、android、$PKG 由 phone-run 提供，当前目录就是产物目录。
set -euo pipefail
android "pidof $PKG" >/dev/null || { echo "$PKG 冷启动后没在跑"; exit 1; }
