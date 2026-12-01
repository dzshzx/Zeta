#!/bin/bash
# Antigravity 会话产物页的模拟器走查（假 agy：答一轮并往会话目录里放四样产物）：
#   1. 切到 Antigravity 发一条，等答完；这一轮里 read_file 读了一张图（图落在会话的 logs/media 下，工具结果只带位置），
#      聊天里要经核心的 sessions.image 取回才画得出来。假 agy 照真实 agy 会有的先后：先发「工具完成」，图和记录行晚一点才落盘，
#      桥先发不带图的结果、配上图以后再发一遍，那一步里要补出这张图；
#   2. 聊天页「更多」菜单里出现「产物 (4)」，点进产物页：图片卡片、文档卡片、不能预览的文件都在；
#      卡片上的正文预览盖着一层挡点击的层，不在控件树里，这里只截图（03-artifacts-page.png），样子由截图测试 ArtifactsShots 管；
#   3. 点文档卡片，整篇打开（看得到预览里没有的末尾一行），返回；
#   4. 点图片卡片，全屏看大图，返回；再返回聊天页，输入栏还在。
# 用法：ZETA_PHONE_OWNER=agy-artifacts tools/phone-run tools/phone-tests/agy-artifacts.sh
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

ROOT_ID=7c1d4a52-3f0e-4b8a-9d61-2e5f8a7b9c10
AGY_HOME=/home/$ZETA_LINUX_USER
AGY_DIR=$AGY_HOME/.gemini/antigravity-cli
# 8×8 的纯色 PNG
PNG_B64=iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAYAAADED76LAAAAEklEQVR42mOwrf7+Hx9mGBkKABvwq4EqZlpvAAAAAElFTkSuQmCC

cleanup_artifacts() {
  vd debian "
    rm -rf '$AGY_DIR/brain/$ROOT_ID'
    rm -f '$AGY_DIR/annotations/$ROOT_ID.pbtxt' '$AGY_DIR/conversations/$ROOT_ID'.*
    if [ -e '$AGY_HOME/.local/bin/agy.zeta-artifacts-bak' ]; then
      mv -f '$AGY_HOME/.local/bin/agy.zeta-artifacts-bak' '$AGY_HOME/.local/bin/agy'
    else
      rm -f '$AGY_HOME/.local/bin/agy'
    fi
    rm -f '$AGY_HOME/.cache/zeta-dev/core/commands.json'
  " >/dev/null 2>&1 || true
}
trap cleanup_artifacts EXIT

# 备份原有 agy（如有），换上假的
vd debian "
  mkdir -p '$AGY_HOME/.local/bin'
  if [ -e '$AGY_HOME/.local/bin/agy' ] && [ ! -e '$AGY_HOME/.local/bin/agy.zeta-artifacts-bak' ]; then
    mv '$AGY_HOME/.local/bin/agy' '$AGY_HOME/.local/bin/agy.zeta-artifacts-bak'
  fi
  rm -f '$AGY_HOME/.cache/zeta-dev/core/commands.json'
  rm -rf '$AGY_DIR/brain/$ROOT_ID'
"

cat <<'EOF' | sed -e "s|__ROOT_ID__|$ROOT_ID|g" -e "s|__PNG_B64__|$PNG_B64|g" |
#!/usr/bin/env bash
set -euo pipefail
if [[ "${1:-}" == "--version" ]]; then
  echo "1.5.20"
  exit 0
fi

ROOT_ID="__ROOT_ID__"
BRAIN="${HOME}/.gemini/antigravity-cli/brain/$ROOT_ID"

# read_file 读到的图：agy 把图写进 logs/media，再写指过去的记录行。这两样和「工具完成」的通知没有固定的先后（1.5.21 实测），
# 这里放在通知之后。
land_tool_image() {
  local logs="$BRAIN/.system_generated/logs"
  mkdir -p "$logs/media"
  printf '%s' "__PNG_B64__" | base64 -d >"$logs/media/step_2_media_0.png"
  cat >"$logs/transcript.jsonl" <<JSONL
{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-29T06:50:30Z","content":"<USER_REQUEST>\nmake artifacts\n</USER_REQUEST>"}
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:32Z","tool_calls":[{"name":"read_file","args":{"Path":"\"/w/shot.png\""}}]}
{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-29T06:50:33Z","content":"Showing binary file of type image/png","media":[{"mime_type":"image/png","uri":"file://$logs/media/step_2_media_0.png"}]}
{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:34Z","model":"gemini-4-neon-high","content":"Artifacts ready."}
JSONL
}

write_artifacts() {
  {
    printf '# Walkthrough plan\n\nFirst paragraph of the plan.\n\n'
    for i in $(seq 1 30); do printf -- '- step %s of the plan\n' "$i"; done
    printf '\nLast line marker ZETA-END\n'
  } >"$BRAIN/implementation_plan.md"
  for i in $(seq 1 40); do printf 'build log line %s\n' "$i"; done >"$BRAIN/build.log"
  printf '%s' "__PNG_B64__" | base64 -d >"$BRAIN/mockup.png"
  head -c 2048 /dev/urandom >"$BRAIN/trace.bin"
}

while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"agy","version":"1.5.20"}}}\n' "$id"
  elif [[ "$line" == *'"method":"session/new"'* ]]; then
    mkdir -p "$BRAIN/.system_generated/logs"
    printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"%s","configOptions":[{"id":"model","currentValue":"gemini-4-neon","options":[{"value":"gemini-4-neon","name":"Gemini 4 Neon"}]},{"id":"mode","currentValue":"default","options":[{"value":"default","name":"Default"},{"value":"auto","name":"Auto"}]}]}}\n' "$id" "$ROOT_ID"
  elif [[ "$line" == *'"method":"session/set_config_option"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"configOptions":[]}}\n' "$id"
  elif [[ "$line" == *'"method":"session/prompt"'* ]]; then
    write_artifacts
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"tool_call","toolCallId":"call-shot","name":"read_file","kind":"read","status":"in_progress","rawInput":{"Path":"/w/shot.png"}}}}\n' "$ROOT_ID"
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"tool_call_update","toolCallId":"call-shot","name":"read_file","kind":"read","status":"completed","rawInput":{"Path":"/w/shot.png"},"rawOutput":"Showing binary file of type image/png","content":[{"type":"content","content":{"type":"text","text":"Showing binary file of type image/png"}}]}}}\n' "$ROOT_ID"
    sleep 0.2
    land_tool_image
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"session_info_update","title":"Artifacts Walk"}}}\n' "$ROOT_ID"
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Artifacts ready."}}}}\n' "$ROOT_ID"
    printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$id"
  elif [[ "$line" == *'"method":"session/close"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{}}\n' "$id"
    exit 0
  fi
done
EOF
  vd debian --stdin "cat > '$AGY_HOME/.local/bin/agy' && chmod 755 '$AGY_HOME/.local/bin/agy'"

fail() {
  vd shot "$1" >/dev/null
  echo "$2"
  echo "当时屏上的控件："
  vd nodes | head -40
  exit 1
}

new_chat

# 1. 切到 Antigravity，发一条，等答完
tries=0
until vd nodes '^Antigravity$' | grep -q .; do
  ((++tries <= 5)) || fail 00-harness-menu-fail.png "没看到 Antigravity 选项"
  vd tap-text 'Claude ·' >/dev/null || true
  sleep 1.5
done
vd tap-text '^Antigravity$' >/dev/null
sleep 1.5
vd tap "$INPUT_X" "$INPUT_Y" >/dev/null
sleep 1
vd text "make artifacts" >/dev/null
sleep 0.5
vd tap "$SEND_X" "$SEND_Y" >/dev/null
wait_text 'Artifacts ready' 30 || fail 01-answer-timeout.png "没收到答复"
# 工具结果里的图收在步骤里：展开工作卡片，再展开读图的那一步
vd tap-text '已完成 1 个步骤' >/dev/null
wait_text 'shot\.png' 10 || fail 01-step-fail.png "展开卡片后没看到读图的那一步"
vd tap-text 'shot\.png' >/dev/null
wait_text '^图片$' 15 || fail 01-tool-image-fail.png "聊天里没画出 read_file 读到的图"
[[ -z $(vd nodes '图片无法显示') ]] || fail 01-tool-image-broken.png "read_file 读到的图显示为取不到"
vd shot 01-tool-image.png >/dev/null

# 2. 「更多」菜单里的产物入口，点进产物页
tries=0
until vd nodes '^产物 \(4\)$' | grep -q .; do
  ((++tries <= 10)) || fail 02-menu-entry-fail.png "「更多」菜单里没出现「产物 (4)」"
  vd nodes '^产物 \(' | grep -q . && { vd key 4 >/dev/null; sleep 1; } # 产物还没列全：收起菜单再开
  vd tap-text '^更多$' >/dev/null || true
  sleep 1.5
done
vd shot 02-menu-entry.png >/dev/null
vd tap-text '^产物 \(4\)$' >/dev/null
wait_text '^会话产物$' 10 || fail 03-page-fail.png "没打开产物页"
wait_text 'mockup\.png' 10 || fail 03-image-card-fail.png "产物页没有图片卡片"
wait_text 'implementation_plan\.md' 10 || fail 03-doc-card-fail.png "产物页没有文档卡片"
vd shot 03-artifacts-page.png >/dev/null
if [[ -z $(vd nodes 'trace\.bin') ]]; then
  vd swipe 540 1700 540 700 300 >/dev/null
  sleep 1
  wait_text 'trace\.bin' 10 || fail 03-other-fail.png "产物页没列出不能预览的文件"
  vd shot 03-artifacts-page-end.png >/dev/null
  vd swipe 540 700 540 1700 300 >/dev/null
  sleep 1
fi

# 3. 点文档卡片：整篇打开，返回
vd tap-text 'implementation_plan\.md' >/dev/null
wait_text 'Walkthrough plan' 15 || fail 04-doc-open-fail.png "文档没打开"
tries=0
until vd nodes 'ZETA-END' | grep -q .; do
  ((++tries <= 8)) || fail 04-doc-end-fail.png "文档页滚到底也没看到末尾一行"
  vd swipe 540 1700 540 500 250 >/dev/null
  sleep 0.8
done
vd shot 04-document.png >/dev/null
vd key 4 >/dev/null
wait_text '^会话产物$' 10 || fail 04-doc-back-fail.png "从文档页返回后不在产物页"

# 4. 点图片卡片：全屏看大图，返回产物页，再返回聊天页
vd tap-text 'mockup\.png' >/dev/null
sleep 1.5
[[ -z $(vd nodes '^会话产物$') ]] || fail 05-image-open-fail.png "点图片卡片没打开大图"
vd shot 05-image-viewer.png >/dev/null
vd key 4 >/dev/null
wait_text '^会话产物$' 10 || fail 05-image-back-fail.png "从大图返回后不在产物页"
vd key 4 >/dev/null
wait_text 'Artifacts ready' 10 || fail 06-chat-back-fail.png "从产物页返回后不在聊天页"
vd shot 06-chat.png >/dev/null
echo "Antigravity 会话产物页模拟器走查通过"
