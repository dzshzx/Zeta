#!/bin/bash
# shellcheck shell=bash disable=SC2034
# 通用三介质采样辅助库（截图 PNG + 语义树 JSON + 交互分镜 trace.jsonl + 短窗口动效视频 MP4 与 gfxinfo）。
# 调用方在 source tools/phone-probes/lib.sh 后再 source 本文件：
#   . "$ZETA_ROOT/tools/phone-probes/capture.sh"
# 默认采样后台虚拟屏；若脚本在主屏运行（# phone-run: --main），可先设 CAP_MAIN=1。

CAP_OUT_DIR=${CAP_OUT_DIR:-}
CAP_MAIN=${CAP_MAIN:-0}
CAP_FLOW_ID=''
CAP_FLOW_EXPECTED=0
CAP_FLOW_STEPS=0

_cap_main_args() {
  if [[ ${CAP_MAIN:-0} == 1 ]]; then
    printf '%s\n' --main
  fi
}

_cap_adb() {
  if declare -F probe_adb >/dev/null 2>&1; then
    probe_adb "$@"
  else
    local serial=${ZETA_TARGET_SERIAL:-emulator-5554}
    "${ADB:-adb}" -s "$serial" "$@"
  fi
}

cap_tap() {
  local x=$1 y=$2
  if [[ ${CAP_MAIN:-0} == 1 ]]; then
    android "input tap $x $y" >/dev/null
  else
    vd tap "$x" "$y" >/dev/null
  fi
}

cap_swipe() {
  local x1=$1 y1=$2 x2=$3 y2=$4 ms=${5:-300}
  if [[ ${CAP_MAIN:-0} == 1 ]]; then
    android "input swipe $x1 $y1 $x2 $y2 $ms" >/dev/null
  else
    vd swipe "$x1" "$y1" "$x2" "$y2" "$ms" >/dev/null
  fi
}

cap_key() {
  local code=$1
  if [[ ${CAP_MAIN:-0} == 1 ]]; then
    android "input keyevent $code" >/dev/null
  else
    vd key "$code" >/dev/null
  fi
}

cap_shot_to() {
  local dest=$1
  if [[ ${CAP_MAIN:-0} == 1 ]]; then
    vd shot --main "$dest" >/dev/null
  else
    vd shot "$dest" >/dev/null
  fi
}

cap_nodes_to() {
  local dest=$1
  if [[ ${CAP_MAIN:-0} == 1 ]]; then
    vd nodes --main --json >"$dest"
  else
    vd nodes --json >"$dest"
  fi
}

# cap_find_center <nodes_json_path> <regex>：输出第一个命中 tag/text/desc 的节点中心 "x y"；未命中返回 1。
cap_find_center() {
  local nodes_file=$1 re=$2
  jq -r --arg re "$re" '
    (.nodes // [])
    | map(select(((.tag // "") | test($re)) or ((.text // "") | test($re)) or ((.desc // "") | test($re))))
    | .[0] // empty
    | "\(((.bounds[0] + .bounds[2]) / 2) | floor) \(((.bounds[1] + .bounds[3]) / 2) | floor)"
  ' "$nodes_file"
}

cap_assert_nonempty_nodes() {
  local shot_file=$1 nodes_file=$2 label=$3
  if [[ ! -s $shot_file ]]; then
    echo "capture: [$label] 截图为空或不存在：$shot_file" >&2
    return 1
  fi
  if [[ ! -s $nodes_file ]]; then
    echo "capture: [$label] 语义树 JSON 为空或不存在：$nodes_file" >&2
    return 1
  fi
  if ! jq -e '(.nodes | type) == "array"' "$nodes_file" >/dev/null 2>&1; then
    echo "capture: [$label] 语义树 JSON 结构异常：$nodes_file" >&2
    return 1
  fi
}

cap_assert_must_match() {
  local nodes_file=$1 label=$2
  shift 2
  local re
  for re in "$@"; do
    if ! jq -e --arg re "$re" '
      (.nodes // [])
      | any(((.tag // "") | test($re)) or ((.text // "") | test($re)) or ((.desc // "") | test($re)))
    ' "$nodes_file" >/dev/null; then
      echo "capture: [$label] 未找到必需节点正则：$re" >&2
      echo "capture: [$label] 当前前 20 个节点：" >&2
      jq -r '(.nodes // [])[:20][] | "  tag=\(.tag) text=\(.text) desc=\(.desc) bounds=\(.bounds)"' "$nodes_file" >&2 || true
      return 1
    fi
  done
}

# cap_init <out_dir>：准备输出目录；设 CAP_APPEND=1 时保留已有 manifest.jsonl 以支持分段追加。
cap_init() {
  local out_dir=$1
  [[ -n $out_dir ]] || { echo "capture: cap_init 缺少输出目录" >&2; return 2; }
  CAP_OUT_DIR=$out_dir
  mkdir -p "$CAP_OUT_DIR/shots" "$CAP_OUT_DIR/nodes" "$CAP_OUT_DIR/flows" "$CAP_OUT_DIR/videos" "$CAP_OUT_DIR/gfx"
  if [[ ${CAP_APPEND:-0} == 1 ]]; then
    touch "$CAP_OUT_DIR/manifest.jsonl"
  else
    : >"$CAP_OUT_DIR/manifest.jsonl"
  fi
}

# _cap_manifest_upsert <kind> <id> <json_line>：按 kind+id 去重替换，方便单阶段重跑。
_cap_manifest_upsert() {
  local kind=$1 id=$2 line=$3
  local manifest="$CAP_OUT_DIR/manifest.jsonl"
  if [[ -s $manifest ]]; then
    local tmp="$manifest.tmp.$$"
    jq -c --arg k "$kind" --arg i "$id" 'select(.kind != $k or .id != $i)' "$manifest" >"$tmp"
    printf '%s\n' "$line" >>"$tmp"
    mv "$tmp" "$manifest"
  else
    printf '%s\n' "$line" >"$manifest"
  fi
}

# cap_screen <id> <group> [must_match_regex...]：抓拍截图与语义树并执行可达性检查。
cap_screen() {
  local id=$1 group=$2
  shift 2
  [[ -n $CAP_OUT_DIR ]] || { echo "capture: 尚未调用 cap_init" >&2; return 2; }
  local shot_rel="shots/$id.png"
  local nodes_rel="nodes/$id.json"
  local shot_abs="$CAP_OUT_DIR/$shot_rel"
  local nodes_abs="$CAP_OUT_DIR/$nodes_rel"

  cap_shot_to "$shot_abs"
  cap_nodes_to "$nodes_abs"
  cap_assert_nonempty_nodes "$shot_abs" "$nodes_abs" "screen:$id"
  if (($# > 0)); then
    cap_assert_must_match "$nodes_abs" "screen:$id" "$@"
  fi

  local must_json='[]'
  if (($# > 0)); then
    must_json=$(printf '%s\n' "$@" | jq -R . | jq -s .)
  fi
  local line
  line=$(jq -cn \
    --arg id "$id" \
    --arg group "$group" \
    --arg shot "$shot_rel" \
    --arg nodes "$nodes_rel" \
    --argjson must_match "$must_json" \
    '{kind:"screen",id:$id,group:$group,shot:$shot,nodes:$nodes,must_match:$must_match}')
  _cap_manifest_upsert "screen" "$id" "$line"
  echo "CAP_SCREEN: $id ($group)"
}

# cap_flow_begin <flow_id> <expected_steps>：开始记录一条状态转移分镜流。
cap_flow_begin() {
  local flow_id=$1 expected_steps=$2
  [[ -n $CAP_OUT_DIR ]] || { echo "capture: 尚未调用 cap_init" >&2; return 2; }
  CAP_FLOW_ID=$flow_id
  CAP_FLOW_EXPECTED=$expected_steps
  CAP_FLOW_STEPS=0
  mkdir -p "$CAP_OUT_DIR/flows/$flow_id"
  : >"$CAP_OUT_DIR/flows/$flow_id/trace.jsonl"
}

_cap_write_flow_step() {
  local flow_id=$1 step_num=$2 action=$3 inverse_of=$4 tap_x=$5 tap_y=$6
  local pre_shot_rel=$7 pre_nodes_rel=$8 post_shot_rel=$9 post_nodes_rel=${10}
  jq -cn \
    --arg flow_id "$flow_id" \
    --argjson step "$step_num" \
    --arg action "$action" \
    --argjson inverse_of "$inverse_of" \
    --argjson tap_x "$tap_x" \
    --argjson tap_y "$tap_y" \
    --arg pre_shot "$pre_shot_rel" \
    --arg pre_nodes "$pre_nodes_rel" \
    --arg post_shot "$post_shot_rel" \
    --arg post_nodes "$post_nodes_rel" \
    '{flow_id:$flow_id,step:$step,action:$action,inverse_of:$inverse_of,tap_x:$tap_x,tap_y:$tap_y,pre_shot:$pre_shot,pre_nodes:$pre_nodes,post_shot:$post_shot,post_nodes:$post_nodes}' \
    >>"$CAP_OUT_DIR/flows/$flow_id/trace.jsonl"
  CAP_FLOW_STEPS=$((CAP_FLOW_STEPS + 1))
  echo "CAP_FLOW_STEP: $flow_id #$step_num $action"
}

# cap_flow_step <flow_id> <step_num> <action_name> <inverse_of_step> <tap_x> <tap_y> <settle_sec> <cmd...>
cap_flow_step() {
  local flow_id=$1 step_num=$2 action=$3 inverse_of=$4 tap_x=$5 tap_y=$6 settle_sec=$7
  shift 7
  [[ $flow_id == "$CAP_FLOW_ID" ]] || { echo "capture: flow_id 不匹配：期望 $CAP_FLOW_ID 实际 $flow_id" >&2; return 2; }
  local prefix
  printf -v prefix '%02d' "$step_num"
  local pre_shot_rel="flows/$flow_id/${prefix}_pre.png"
  local pre_nodes_rel="flows/$flow_id/${prefix}_pre.nodes.json"
  local post_shot_rel="flows/$flow_id/${prefix}_post.png"
  local post_nodes_rel="flows/$flow_id/${prefix}_post.nodes.json"

  cap_shot_to "$CAP_OUT_DIR/$pre_shot_rel"
  cap_nodes_to "$CAP_OUT_DIR/$pre_nodes_rel"
  cap_assert_nonempty_nodes "$CAP_OUT_DIR/$pre_shot_rel" "$CAP_OUT_DIR/$pre_nodes_rel" "flow:$flow_id:$step_num:pre"

  "$@"
  sleep "$settle_sec"

  cap_shot_to "$CAP_OUT_DIR/$post_shot_rel"
  cap_nodes_to "$CAP_OUT_DIR/$post_nodes_rel"
  cap_assert_nonempty_nodes "$CAP_OUT_DIR/$post_shot_rel" "$CAP_OUT_DIR/$post_nodes_rel" "flow:$flow_id:$step_num:post"

  _cap_write_flow_step "$flow_id" "$step_num" "$action" "$inverse_of" "$tap_x" "$tap_y" \
    "$pre_shot_rel" "$pre_nodes_rel" "$post_shot_rel" "$post_nodes_rel"
}

# cap_flow_tap_tag_or_text <flow_id> <step_num> <action_name> <inverse_of_step> <regex> <settle_sec> [repeat]
# 从 pre_nodes 按 regex 找第一个命中 tag/text/desc 的节点并点其中心，找不到立即报错退出。
cap_flow_tap_tag_or_text() {
  local flow_id=$1 step_num=$2 action=$3 inverse_of=$4 re=$5 settle_sec=$6 repeat=${7:-1}
  [[ $flow_id == "$CAP_FLOW_ID" ]] || { echo "capture: flow_id 不匹配：期望 $CAP_FLOW_ID 实际 $flow_id" >&2; return 2; }
  local prefix
  printf -v prefix '%02d' "$step_num"
  local pre_shot_rel="flows/$flow_id/${prefix}_pre.png"
  local pre_nodes_rel="flows/$flow_id/${prefix}_pre.nodes.json"
  local post_shot_rel="flows/$flow_id/${prefix}_post.png"
  local post_nodes_rel="flows/$flow_id/${prefix}_post.nodes.json"

  cap_shot_to "$CAP_OUT_DIR/$pre_shot_rel"
  cap_nodes_to "$CAP_OUT_DIR/$pre_nodes_rel"
  cap_assert_nonempty_nodes "$CAP_OUT_DIR/$pre_shot_rel" "$CAP_OUT_DIR/$pre_nodes_rel" "flow:$flow_id:$step_num:pre"

  local center
  center=$(cap_find_center "$CAP_OUT_DIR/$pre_nodes_rel" "$re")
  if [[ -z $center ]]; then
    echo "capture: [flow:$flow_id:$step_num] pre_nodes 中找不到匹配正则的控件：$re" >&2
    return 1
  fi
  local tap_x=${center%% *}
  local tap_y=${center#* }
  local i
  for ((i = 1; i <= repeat; i++)); do
    if ((i > 1)); then
      local tmp_nodes="$CAP_OUT_DIR/flows/$flow_id/${prefix}_mid_${i}.nodes.json"
      cap_nodes_to "$tmp_nodes"
      local next_center
      next_center=$(cap_find_center "$tmp_nodes" "$re")
      rm -f "$tmp_nodes"
      if [[ -z $next_center ]]; then
        echo "capture: [flow:$flow_id:$step_num] 第 $i 次点按前找不到控件：$re" >&2
        return 1
      fi
      tap_x=${next_center%% *}
      tap_y=${next_center#* }
    fi
    cap_tap "$tap_x" "$tap_y"
    if ((i < repeat)); then
      sleep 0.35
    fi
  done
  sleep "$settle_sec"

  cap_shot_to "$CAP_OUT_DIR/$post_shot_rel"
  cap_nodes_to "$CAP_OUT_DIR/$post_nodes_rel"
  cap_assert_nonempty_nodes "$CAP_OUT_DIR/$post_shot_rel" "$CAP_OUT_DIR/$post_nodes_rel" "flow:$flow_id:$step_num:post"

  _cap_write_flow_step "$flow_id" "$step_num" "$action" "$inverse_of" "$tap_x" "$tap_y" \
    "$pre_shot_rel" "$pre_nodes_rel" "$post_shot_rel" "$post_nodes_rel"
}

# cap_flow_end <flow_id>：校验实际记录步数与预期一致并登记 manifest.jsonl。
cap_flow_end() {
  local flow_id=$1
  [[ $flow_id == "$CAP_FLOW_ID" ]] || { echo "capture: flow_id 不匹配：期望 $CAP_FLOW_ID 实际 $flow_id" >&2; return 2; }
  if ((CAP_FLOW_STEPS != CAP_FLOW_EXPECTED)); then
    echo "capture: [flow:$flow_id] 步数不符：预期 $CAP_FLOW_EXPECTED，实际 $CAP_FLOW_STEPS" >&2
    return 1
  fi
  local line
  line=$(jq -cn \
    --arg id "$flow_id" \
    --arg trace "flows/$flow_id/trace.jsonl" \
    --argjson expected_steps "$CAP_FLOW_EXPECTED" \
    '{kind:"flow",id:$id,trace:$trace,expected_steps:$expected_steps}')
  _cap_manifest_upsert "flow" "$flow_id" "$line"
  echo "CAP_FLOW_END: $flow_id ($CAP_FLOW_STEPS steps)"
  CAP_FLOW_ID=''
  CAP_FLOW_EXPECTED=0
  CAP_FLOW_STEPS=0
}

# cap_motion <motion_id> <limit_sec> <cmd...>：重置 gfxinfo、录屏、执行动作、拉回 MP4 与 gfxinfo 文本并登记 manifest.jsonl。
cap_motion() {
  local motion_id=$1 limit_sec=$2
  shift 2
  [[ -n $CAP_OUT_DIR ]] || { echo "capture: 尚未调用 cap_init" >&2; return 2; }
  local video_rel="videos/$motion_id.mp4"
  local gfx_rel="gfx/$motion_id.txt"
  local video_abs="$CAP_OUT_DIR/$video_rel"
  local gfx_abs="$CAP_OUT_DIR/$gfx_rel"
  local remote_mp4="/data/local/tmp/zeta_cap_${motion_id}.mp4"
  local remote_pid="/data/local/tmp/zeta_cap_${motion_id}.pid"
  local display_arg=''
  if [[ ${CAP_MAIN:-0} != 1 && -n ${DISPLAY_ID:-} ]]; then
    display_arg="--display-id $DISPLAY_ID"
  fi

  android "dumpsys gfxinfo $PKG reset" >/dev/null
  android "rm -f $remote_mp4 $remote_pid" >/dev/null
  _cap_adb shell "screenrecord $display_arg --size 1080x2352 --bit-rate 8000000 --time-limit $limit_sec $remote_mp4 & echo \$! > $remote_pid; wait" >/dev/null 2>&1 &
  local rec_pid=$!
  sleep 0.45

  local cmd_rc=0
  "$@" || cmd_rc=$?

  android "if [ -f $remote_pid ]; then kill -INT \$(cat $remote_pid) 2>/dev/null || true; rm -f $remote_pid; fi" >/dev/null || true
  wait "$rec_pid" 2>/dev/null || true
  sleep 0.5
  _cap_adb pull "$remote_mp4" "$video_abs" >/dev/null
  android "rm -f $remote_mp4" >/dev/null || true
  android "dumpsys gfxinfo $PKG" >"$gfx_abs"

  if ((cmd_rc != 0)); then
    echo "capture: [motion:$motion_id] 动作命令失败（退出码 $cmd_rc）" >&2
    return "$cmd_rc"
  fi
  if [[ ! -s $video_abs ]]; then
    echo "capture: [motion:$motion_id] 录制视频为空或不存在：$video_abs" >&2
    return 1
  fi

  local line
  line=$(jq -cn \
    --arg id "$motion_id" \
    --arg video "$video_rel" \
    --arg gfx "$gfx_rel" \
    '{kind:"motion",id:$id,video:$video,gfx:$gfx}')
  _cap_manifest_upsert "motion" "$motion_id" "$line"
  echo "CAP_MOTION: $motion_id ($(stat -c%s "$video_abs") bytes)"
}
