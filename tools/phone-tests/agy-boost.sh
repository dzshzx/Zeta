#!/bin/bash
# Antigravity /boost 端到端模拟器验收：
#   1. 切到 Antigravity，输入 /boo 弹出 /boost <task> 补全并点选；
#   2. 发送 /boost fix calc，通过带子代理 UUID 前缀的权限请求，确认弹层展示嵌套 L0 worker 名称并允许；
#   3. 后台任务条实时展示 Boost 阶段与子代理工具进展；
#   4. 点进 DeepCoder 子代理查看页（含 SYSTEM_MESSAGE 提取的指令），继续下钻二级子代理 Layer 0 Coding Worker，
#      核对其任务指令、GENERIC.content 工具结果与 send_message 报告正文；
#   5. 放行任务完成：主对话收到最终答复、子代理前缀工具调用未污染主对话、后台任务条自动收口消失（不永久卡住）。
# 用法：ZETA_PHONE_OWNER=agy-boost tools/phone-run tools/phone-tests/agy-boost.sh
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

ROOT_ID=f3929e14-b14c-4169-9fca-fab9dc9dbd57
COORD_ID=4bf93756-f139-48fa-b936-80fe253561cf
L0_ID=926eee31-9974-428c-8c78-6583a58525ef
MARK_FILE=/tmp/zeta-boost-finish.mark
AGY_HOME=/home/$ZETA_LINUX_USER
AGY_DIR=$AGY_HOME/.gemini/antigravity-cli

# 用 vd fake 放好 zeta-enter.sh（仅用于 vd debian 命令，不影响 agy 进程），再把 fake agy 装进 Debian 的 ~/.local/bin/agy
cleanup_boost() {
  vd debian "
    rm -f '$MARK_FILE'
    rm -rf '$AGY_DIR/brain/$ROOT_ID' '$AGY_DIR/brain/$COORD_ID' '$AGY_DIR/brain/$L0_ID'
    rm -f '$AGY_DIR/annotations/$ROOT_ID.pbtxt' '$AGY_DIR/annotations/$COORD_ID.pbtxt' '$AGY_DIR/annotations/$L0_ID.pbtxt'
    rm -f '$AGY_DIR/conversations/$ROOT_ID'.* '$AGY_DIR/conversations/$COORD_ID'.* '$AGY_DIR/conversations/$L0_ID'.*
    if [ -e '$AGY_HOME/.local/bin/agy.zeta-boost-bak' ]; then
      mv -f '$AGY_HOME/.local/bin/agy.zeta-boost-bak' '$AGY_HOME/.local/bin/agy'
    else
      rm -f '$AGY_HOME/.local/bin/agy'
    fi
    rm -f '$AGY_HOME/.cache/zeta-dev/core/commands.json'
  " >/dev/null 2>&1 || true
}
trap cleanup_boost EXIT

# 备份原有 agy（如有）并写入模拟真实 agy 1.5.20 /boost ACP 协议的脚本
vd debian "
  mkdir -p '$AGY_HOME/.local/bin'
  if [ -e '$AGY_HOME/.local/bin/agy' ] && [ ! -e '$AGY_HOME/.local/bin/agy.zeta-boost-bak' ]; then
    mv '$AGY_HOME/.local/bin/agy' '$AGY_HOME/.local/bin/agy.zeta-boost-bak'
  fi
  rm -f '$MARK_FILE' '$AGY_HOME/.cache/zeta-dev/core/commands.json'
  rm -rf '$AGY_DIR/brain/$ROOT_ID' '$AGY_DIR/brain/$COORD_ID' '$AGY_DIR/brain/$L0_ID'
"

cat <<'EOF' | sed \
  -e "s|__ROOT_ID__|$ROOT_ID|g" \
  -e "s|__COORD_ID__|$COORD_ID|g" \
  -e "s|__L0_ID__|$L0_ID|g" \
  -e "s|__MARK_FILE__|$MARK_FILE|g" \
  | vd debian --stdin "cat > '$AGY_HOME/.local/bin/agy' && chmod 755 '$AGY_HOME/.local/bin/agy'"
#!/usr/bin/env bash
set -euo pipefail
if [[ "${1:-}" == "--version" ]]; then
  echo "1.5.20"
  exit 0
fi

ROOT_ID="__ROOT_ID__"
COORD_ID="__COORD_ID__"
L0_ID="__L0_ID__"
MARK_FILE="__MARK_FILE__"
AGY_DIR="${HOME}/.gemini/antigravity-cli"

write_transcripts() {
  mkdir -p \
    "$AGY_DIR/brain/$ROOT_ID/.system_generated/logs" \
    "$AGY_DIR/brain/$COORD_ID/.system_generated/logs" \
    "$AGY_DIR/brain/$L0_ID/.system_generated/logs"

  cat >"$AGY_DIR/brain/$L0_ID/.system_generated/logs/transcript.jsonl" <<JSONL
{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-11-29T06:50:40Z","content":"The following is a <SYSTEM_MESSAGE>...\n<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:40Z sender=${COORD_ID} priority=MESSAGE_PRIORITY_HIGH content=<original_task>\n**Task**: Fix Add off-by-one bug in calc.go\n</original_task>\n</SYSTEM_MESSAGE>"}
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:45Z","model":"gemini-4-neon-high","input_tokens":1200,"output_tokens":80,"tool_calls":[{"name":"run_command","args":{"CommandLine":"\"go test ./...\"","toolSummary":"\"Run unit tests\""}}]}
{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-29T06:50:48Z","content":"Command exited with code 0.\nok calc 0.01s"}
{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:50Z","model":"gemini-4-neon-high","truncated_fields":["tool_calls"],"tool_calls":[{"name":"send_message","args":{"Recipient":"\"${COORD_ID}\"","Message":"\"Boost L0 truncated..."}}]}
{"step_index":4,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-29T06:50:51Z","content":"Message delivered"}
JSONL

  cat >"$AGY_DIR/brain/$L0_ID/.system_generated/logs/transcript_full.jsonl" <<JSONL
{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:50Z","model":"gemini-4-neon-high","tool_calls":[{"name":"send_message","args":{"Recipient":"\"${COORD_ID}\"","Message":"\"Boost L0 verification report passed\""}}]}
JSONL

  cat >"$AGY_DIR/brain/$COORD_ID/.system_generated/logs/transcript.jsonl" <<JSONL
{"step_index":0,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-11-29T06:50:35Z","content":"<SYSTEM_MESSAGE>\nThis is a periodic system reminder.\n</SYSTEM_MESSAGE>"}
{"step_index":1,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-11-29T06:50:36Z","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:36Z sender=${ROOT_ID} priority=MESSAGE_PRIORITY_HIGH content=**Task**: /boost fix calc\n</SYSTEM_MESSAGE>"}
{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:38Z","model":"gemini-4-neon-high","input_tokens":3000,"output_tokens":120,"tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoderWorkerL0\"","Role":"\"Layer 0 Coding Worker\"","Prompt":"\"Fix Add off-by-one bug in calc.go\""}}]}
{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-29T06:50:40Z","content":"Created the following subagent:\n{\n  \"conversationId\": \"${L0_ID}\"\n}"}
{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:41Z","model":"gemini-4-neon-high","content":"Waiting for Layer 0 worker."}
JSONL

  cat >"$AGY_DIR/brain/$ROOT_ID/.system_generated/logs/transcript.jsonl" <<JSONL
{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-29T06:50:30Z","content":"<USER_REQUEST>\n/boost fix calc\n</USER_REQUEST>"}
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:34Z","model":"gemini-4-neon-high","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoder\"","Role":"\"Zeta Boost Adapter\"","Prompt":"\"**Task**: /boost fix calc\""}}]}
{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-29T06:50:35Z","content":"Created the following subagent:\n{\n  \"conversationId\": \"${COORD_ID}\"\n}"}
JSONL
}

while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"agy","version":"1.5.20"}}}\n' "$id"
  elif [[ "$line" == *'"method":"session/new"'* ]]; then
    mkdir -p "$AGY_DIR/brain/$ROOT_ID/.system_generated/logs"
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"boost","description":"Invoke the Boost multi-agent orchestrator for complex tasks."},{"name":"plan","description":"Plan carefully before executing a task."}]}}}\n' "$ROOT_ID"
    printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"%s","configOptions":[{"id":"model","currentValue":"gemini-4-neon","options":[{"value":"gemini-4-neon","name":"Gemini 4 Neon"}]},{"id":"mode","currentValue":"default","options":[{"value":"default","name":"Default"},{"value":"auto","name":"Auto"}]}]}}\n' "$id" "$ROOT_ID"
  elif [[ "$line" == *'"method":"session/set_config_option"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"configOptions":[]}}\n' "$id"
  elif [[ "$line" == *'"method":"session/prompt"'* ]]; then
    write_transcripts
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"session_info_update","title":"Boost Calc Fix"}}}\n' "$ROOT_ID"
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Executing Delegation Routine (DeepCoder)."}}}}\n' "$ROOT_ID"
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"tool_call","toolCallId":"call_boost_1","name":"invoke_subagent","status":"in_progress","kind":"other","rawInput":{"Role":"Zeta Boost Adapter","TypeName":"DeepCoder","Prompt":"**Task**: /boost fix calc"}}}}\n' "$ROOT_ID"
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_boost_1","name":"invoke_subagent","status":"completed","kind":"other","rawInput":{"Role":"Zeta Boost Adapter","TypeName":"DeepCoder","Prompt":"**Task**: /boost fix calc"},"content":[{"type":"content","content":{"type":"text","text":"Created the following subagent:\\n{\\"conversationId\\":\\"%s\\"}"}}]}}}\n' "$ROOT_ID" "$COORD_ID"
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"tool_call","toolCallId":"%s:call_cmd_1","name":"run_command","status":"pending","kind":"execute","title":"go test ./...","rawInput":{"CommandLine":"go test ./...","toolSummary":"Run unit tests"}}}}\n' "$ROOT_ID" "$L0_ID"
    printf '{"jsonrpc":"2.0","id":77,"method":"session/request_permission","params":{"sessionId":"%s","toolCall":{"toolCallId":"%s:call_cmd_1","name":"run_command","kind":"execute","title":"go test ./...","rawInput":{"CommandLine":"go test ./...","toolSummary":"Run unit tests"}},"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"},{"optionId":"opt-deny","name":"Deny","kind":"reject_once"}]}}\n' "$ROOT_ID" "$L0_ID"
    IFS= read -r perm_reply || exit 0
    if [[ "$perm_reply" != *'"opt-allow"'* ]]; then
      printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"cancelled"}}\n' "$id"
      continue
    fi
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"tool_call_update","toolCallId":"%s:call_cmd_1","name":"run_command","status":"completed","kind":"execute","rawOutput":{"output":"ok calc 0.01s"}}}}\n' "$ROOT_ID" "$L0_ID"
    for _ in $(seq 120); do
      [ -f "$MARK_FILE" ] && break
      sleep 0.5
    done
    printf '{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:51:00Z","model":"gemini-4-neon-high","content":"All workers verified."}\n' >>"$AGY_DIR/brain/$COORD_ID/.system_generated/logs/transcript.jsonl"
    printf '{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:55Z","model":"gemini-4-neon-high","content":"Worker complete."}\n' >>"$AGY_DIR/brain/$L0_ID/.system_generated/logs/transcript.jsonl"
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"\\n\\nBoost task completed successfully."}}}}\n' "$ROOT_ID"
    printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$id"
  elif [[ "$line" == *'"method":"session/close"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{}}\n' "$id"
    exit 0
  fi
done
EOF

new_chat

# 1. 切换到 Antigravity 工具并显式切到逐项确认模式（避免环境默认 bypassPermissions 自动放行权限请求）
tries=0
until vd nodes '^Antigravity$' | grep -q .; do
  ((++tries <= 5)) || { vd shot 00-harness-menu-fail.png >/dev/null; echo "没看到 Antigravity 选项"; exit 1; }
  vd tap-text 'Claude ·' >/dev/null || true
  sleep 1.5
done
vd tap-text '^Antigravity$' >/dev/null
sleep 1.5
vd tap-text '权限模式' >/dev/null
wait_text '^逐项确认$' 10 || { vd shot 00-mode-menu-fail.png >/dev/null; echo "没打开权限模式菜单"; exit 1; }
vd tap-text '^逐项确认$' >/dev/null
wait_text '权限模式：逐项确认' 10 || { vd shot 00-mode-switch-fail.png >/dev/null; echo "未能切到逐项确认模式"; exit 1; }

# 2. 输入 /boo 验证 /boost <task> 斜杠补全
vd tap "$INPUT_X" "$INPUT_Y" >/dev/null
sleep 1
vd text "/boo" >/dev/null
wait_text '^/boost$' 15 || { vd shot 01-slash-timeout.png >/dev/null; echo "斜杠提示没出现 /boost"; exit 1; }
wait_text '<task>' 10 || { vd shot 01-hint-missing.png >/dev/null; echo "/boost 缺少 <task> 参数提示"; exit 1; }
vd shot 01-slash-boost.png >/dev/null

# 点选 /boost 补全并发送任务
vd tap-text '^/boost$' >/dev/null
sleep 0.8
vd text "fix calc" >/dev/null
sleep 0.5
vd tap "$SEND_X" "$SEND_Y" >/dev/null

# 3. 验证嵌套 L0 worker 权限确认弹层展示真实子代理名并允许
wait_text '^允许这次操作？$' 25 || { vd shot 02-perm-timeout.png >/dev/null; echo "未弹出权限确认弹层"; exit 1; }
wait_text '来自子代理：Layer 0 Coding Worker' 10 || { vd shot 02-perm-agent-missing.png >/dev/null; echo "权限弹层未展示嵌套 L0 worker 名称"; exit 1; }
vd shot 02-permission-l0.png >/dev/null
vd tap-text '^允许$' >/dev/null

# 4. 验证后台任务条实时显示 Boost 子代理及进展
wait_text '后台任务 · 1 个运行中' 15 || { vd shot 03-strip-timeout.png >/dev/null; echo "没看到后台任务条"; exit 1; }
wait_text 'Zeta Boost Adapter · Layer 0 Coding Worker' 10 || { vd shot 03-progress-missing.png >/dev/null; echo "后台任务条未显示实时进展"; exit 1; }
vd shot 03-task-strip.png >/dev/null

# 5. 点进后台任务条 → DeepCoder 子代理查看页 → 二级嵌套 L0 Worker 查看页
vd tap-text '后台任务 · 1 个运行中' >/dev/null
wait_text 'Zeta Boost Adapter' 10 || { vd shot 04-tasks-list-fail.png >/dev/null; echo "任务列表没看到 Zeta Boost Adapter"; exit 1; }
vd tap-text 'Zeta Boost Adapter' >/dev/null
wait_text 'DeepCoder' 15 || { vd shot 04-subagent-l1-fail.png >/dev/null; echo "一级子代理页未加载 DeepCoder"; exit 1; }
wait_text '^运行中$' 10 || { vd shot 04-subagent-l1-status-fail.png >/dev/null; echo "一级子代理在二级 L0 运行期间状态不应显示已完成"; exit 1; }
wait_text '子代理：Layer 0 Coding Worker' 15 || { vd shot 04-subagent-l1-steps-fail.png >/dev/null; echo "一级子代理页缺少二级 L0 调用步骤"; exit 1; }
vd shot 04-subagent-l1.png >/dev/null

# 下钻二级子代理 Layer 0 Coding Worker
vd tap-text '子代理：Layer 0 Coding Worker' >/dev/null
wait_text 'DeepCoderWorkerL0' 15 || { vd shot 05-subagent-l2-fail.png >/dev/null; echo "二级子代理页未加载 DeepCoderWorkerL0"; exit 1; }
wait_text 'Fix Add off-by-one bug in calc\.go' 10 || { vd shot 05-subagent-l2-prompt-fail.png >/dev/null; echo "二级子代理页未提取 SYSTEM_MESSAGE 任务指令"; exit 1; }
wait_text 'Run unit tests' 10 || { vd shot 05-subagent-l2-steps-fail.png >/dev/null; echo "二级子代理页缺少工具步骤"; exit 1; }
vd shot 05-subagent-l2.png >/dev/null

# 展开 send_message 核对可读正文
vd tap-text '发送代理消息' >/dev/null
wait_text 'Boost L0 verification report passed' 10 || { vd shot 05-send-message-fail.png >/dev/null; echo "send_message 展开未显示可读报告正文"; exit 1; }
vd shot 05-subagent-l2-send-message.png >/dev/null

# 6. 返回聊天页，放行 Boost 完成，核对后台任务条收口消失且无工具泄漏
vd key 4 >/dev/null; sleep 0.6
vd key 4 >/dev/null; sleep 0.6
vd key 4 >/dev/null; sleep 0.8
vd debian "touch '$MARK_FILE'" >/dev/null

wait_text 'Boost task completed successfully' 25 || { vd shot 06-done-timeout.png >/dev/null; echo "没收到 Boost 最终答复"; exit 1; }
sleep 1.5
if [[ -n $(vd nodes '后台任务 · 1 个运行中') ]]; then
  vd shot 06-strip-stuck.png >/dev/null
  echo "Boost 完成后后台任务条仍然卡在运行中"
  exit 1
fi
if [[ -n $(vd nodes 'Run unit tests') ]]; then
  vd shot 06-leaked-tool.png >/dev/null
  echo "子代理前缀工具调用泄漏进了主对话列表"
  exit 1
fi
vd shot 06-boost-done.png >/dev/null
echo "Antigravity /boost 模拟器全流程验收通过"
