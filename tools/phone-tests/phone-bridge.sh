#!/bin/bash
# 手机工具的外部入口（phone/PhoneBridge.kt）：工作站上的 Claude Code 经 `sudo zeta-helper phone-mcp <包名>` 用手机工具。
# 以 root 跑这棵树编出的 zeta-helper，一次调用连一次（像工作站上那样）：打开应用、重连后读屏，读到的是后台屏幕上的那个应用；
# Debian 里的普通用户连，套接字按对方身份（peerCredentials）拒绝。
# 按客户端标识各给一份手机工具、后台屏幕满了腾哪块由单元测试覆盖（BridgeClientsTest、ScreenRoomTest）。
# 用法：ZETA_PHONE_OWNER=<任务名> [ZETA_DEVICE=phone] tools/phone-run tools/phone-tests/phone-bridge.sh
set -euo pipefail

fail=0
check() { # check <说明> <命令…>：命令成功算通过
  local what=$1
  shift
  if "$@"; then echo "通过：$what"; else
    echo "不对：$what"
    fail=1
  fi
}

. "$ZETA_ROOT/tools/phone-tests/lib.sh"
bridge_helper

start=$(date +%s)
bridge_talk bridge-test round1 '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' "$(bridge_call 3 open_app '{"app":"com.android.settings"}')"
echo "第一轮用了 $(($(date +%s) - start)) 秒，收到 $(wc -l <round1.jsonl) 行"
check "initialize 答的是 Zeta 的手机工具" test "$(bridge_reply round1.jsonl 1 | jq -r '.result.serverInfo.name // empty')" != ""
check "tools/list 里有读屏和点按" test "$(bridge_reply round1.jsonl 2 | jq '[.result.tools[].name] | (index("screen") != null) and (index("tap") != null)')" = true
check "在后台屏幕打开设置" bridge_ok round1.jsonl 3

# 断开再连、同一个标识：后台屏幕还是那块，设置还开着
bridge_talk bridge-test round2 "$(bridge_call 4 screen '{}')"
bridge_reply round2.jsonl 4 | jq -r '.result.content[0].text // .error.message' | head -4
check "重连后读屏读到的是后台屏幕上的设置" test "$(bridge_reply round2.jsonl 4 | jq -r '.result.content[0].text' | grep -c 'com.android.settings')" -gt 0

# Debian 里不带 sudo 的进程：入口不认，连上就断，什么也收不到
vd debian --stdin 'cat > /tmp/zeta-bridge-helper && chmod 755 /tmp/zeta-bridge-helper' <"$BRIDGE_HELPER"
denied=$(vd debian "(printf '%s\n' '{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/list\"}'; sleep 3) | timeout 30 /tmp/zeta-bridge-helper phone-mcp $PKG 2>/dev/null; true")
check "普通用户连上也收不到应答" test -z "$denied"

exit $fail
