#!/bin/bash
# phone-run: --main
# phone-run: --no-launch
# 三介质 UI 采集探针脚本：在模拟器主屏采集截图、语义树 JSON、交互分镜流与短窗口动效视频。
# 环境变量：
#   ZETA_UI_CAPTURE_OUT   输出目录（默认 $OUT/ui-capture）
#   ZETA_UI_CAPTURE_SCOPE 采集范围：diff | settings | chat | previews | motions | full（默认 full）
#   ZETA_UI_CAPTURE_THEME 主题：light | dark（默认 light）
#   CAP_APPEND            设为 1 时追加写入 manifest.jsonl（settings/chat/previews/motions 默认 1）
# 用法示例：
#   ZETA_UI_CAPTURE_SCOPE=diff ZETA_PHONE_OWNER=ui-cap tools/phone-run tools/phone-probes/ui-capture.sh
#   ZETA_UI_CAPTURE_SCOPE=settings ZETA_UI_CAPTURE_OUT=/tmp/cap ZETA_PHONE_OWNER=ui-cap tools/phone-run --no-build tools/phone-probes/ui-capture.sh
set -euo pipefail
. "$ZETA_ROOT/tools/phone-probes/lib.sh"
CAP_MAIN=1
. "$ZETA_ROOT/tools/phone-probes/capture.sh"

CAPTURE_OUT=${ZETA_UI_CAPTURE_OUT:-$OUT/ui-capture}
CAPTURE_SCOPE=${ZETA_UI_CAPTURE_SCOPE:-full}
CAPTURE_THEME=${ZETA_UI_CAPTURE_THEME:-light}
COMPONENT=$PKG/com.dzshzx.zeta.ui.MainActivity

case $CAPTURE_SCOPE in
  diff | full) CAP_APPEND=${CAP_APPEND:-0} ;;
  settings | chat | previews | motions) CAP_APPEND=${CAP_APPEND:-1} ;;
  *)
    echo "ui-capture: 不支持的 ZETA_UI_CAPTURE_SCOPE=$CAPTURE_SCOPE（支持 diff|settings|chat|previews|motions|full）" >&2
    exit 2
    ;;
esac

case $CAPTURE_THEME in
  light | dark) ;;
  *)
    echo "ui-capture: 不支持的 ZETA_UI_CAPTURE_THEME=$CAPTURE_THEME（支持 light|dark）" >&2
    exit 2
    ;;
esac

cleanup_capture() {
  if [[ $CAPTURE_THEME == dark ]]; then
    android "cmd uimode night no >/dev/null 2>&1 || true" || true
    vd hub-prefs-set dark:b=false >/dev/null 2>&1 || true
  fi
  stop_remote_fixture
}
trap cleanup_capture EXIT

apply_capture_theme() {
  if [[ $CAPTURE_THEME == dark ]]; then
    android "cmd uimode night yes >/dev/null 2>&1 || true"
    vd hub-prefs-set dark:b=true >/dev/null
  else
    android "cmd uimode night no >/dev/null 2>&1 || true"
    vd hub-prefs-set dark:b=false >/dev/null
  fi
}

clean_drafts() {
  android "rm -rf /data/user/0/$PKG/files/hub/zeta_drafts.json /data/user/0/$PKG/files/hub/drafts"
}

launch_main_on_fixture() {
  if ! authorize_fixture_key 0; then
    vd launch --main >/dev/null
    authorize_fixture_key 20 || { echo "测试版没写出公钥 $TEST_PUB" >&2; return 1; }
    android "am force-stop $PKG"
  fi
  local before i
  before=$(grep -c 'Accepted publickey' "$PROBE_TMP/sshd.log" || true)
  vd launch --main >/dev/null
  for ((i = 0; i < 60; i++)); do
    if (($(grep -c 'Accepted publickey' "$PROBE_TMP/sshd.log" || true) > before)); then
      sleep 2.2
      dismiss_system_anr_main
      return 0
    fi
    sleep 0.5
  done
  echo "测试版 30 秒没连上临时 sshd" >&2
  cat "$PROBE_TMP/sshd.log" >&2
  return 1
}

wait_node_main() {
  local re=$1 max_s=${2:-15} i
  for ((i = 0; i < max_s * 2; i++)); do
    if [[ -n $(vd nodes --main "$re" 2>/dev/null || true) ]]; then
      return 0
    fi
    sleep 0.5
  done
  return 1
}

tap_main_re() {
  local re=$1 max_scroll=${2:-0} max_x=${3:-9999} i tmp_nodes="$PROBE_TMP/tap_re_nodes.json" center
  for ((i = 0; i <= max_scroll; i++)); do
    cap_nodes_to "$tmp_nodes"
    center=$(jq -r --arg re "$re" --argjson mx "$max_x" '
      (.nodes // [])
      | map(select((.bounds[0] < $mx) and (((.tag // "") | test($re)) or ((.text // "") | test($re)) or ((.desc // "") | test($re)))))
      | .[0] // empty
      | "\(((.bounds[0] + .bounds[2]) / 2) | floor) \(((.bounds[1] + .bounds[3]) / 2) | floor)"
    ' "$tmp_nodes")
    rm -f "$tmp_nodes"
    if [[ -n $center ]]; then
      cap_tap "${center%% *}" "${center#* }"
      sleep 0.85
      return 0
    fi
    if ((i < max_scroll)); then
      cap_swipe 610 2150 610 750 280
      sleep 0.75
    fi
  done
  return 1
}

has_node_main() {
  local re=$1 tmp_nodes="$PROBE_TMP/has_nodes.json"
  cap_nodes_to "$tmp_nodes"
  if jq -e --arg re "$re" '
    (.nodes // [])
    | any(((.tag // "") | test($re)) or ((.text // "") | test($re)) or ((.desc // "") | test($re)))
  ' "$tmp_nodes" >/dev/null 2>&1; then
    rm -f "$tmp_nodes"
    return 0
  fi
  rm -f "$tmp_nodes"
  return 1
}

dismiss_system_anr_main() {
  if has_node_main "^aerr_wait$"; then
    tap_main_re "^aerr_wait$" 0 || true
    sleep 0.6
  fi
}

ensure_app_foreground_main() {
  dismiss_system_anr_main
  if has_node_main "^search_container_all_apps$|^apps_list_view$"; then
    android "am start --activity-single-top -n $COMPONENT >/dev/null"
    sleep 1.0
  fi
}

back_until_node_main() {
  local target_re=$1 max_back=${2:-2} i
  for ((i = 0; i < max_back; i++)); do
    ensure_app_foreground_main
    if has_node_main "$target_re"; then
      return 0
    fi
    cap_key 4
    sleep 0.75
  done
  ensure_app_foreground_main
}

tap_composer_main() {
  if ! tap_main_re "^告诉 " 0; then
    cap_tap 610 2315
    sleep 0.5
  fi
}

tap_main_tag() {
  local re=$1 tmp_nodes="$PROBE_TMP/tmp_nodes.json"
  cap_nodes_to "$tmp_nodes"
  local center
  center=$(cap_find_center "$tmp_nodes" "$re")
  rm -f "$tmp_nodes"
  [[ -n $center ]] || { echo "ui-capture: 找不到节点正则：$re" >&2; return 1; }
  cap_tap "${center%% *}" "${center#* }"
}

new_chat_main() {
  android "am start --activity-single-top -n $COMPONENT --ez com.dzshzx.zeta.extra.NEW_CHAT true >/dev/null"
  sleep 1.1
}

share_text_main() {
  android "am start --activity-single-top -n $COMPONENT -a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT '$1' >/dev/null"
  sleep 1.1
}

send_main() {
  local text=$1
  share_text_main "$text"
  if has_node_main "^选择目标对话$"; then
    tap_main_re "^新对话$" 0 || true
    sleep 0.8
  fi
  if ! tap_main_re "^发送$" 0; then
    cap_tap "$SEND_X" "$SEND_Y"
    sleep 0.8
  fi
}

open_settings_page_main() {
  local link=$1
  android "am start --activity-single-top -n $COMPONENT --es com.dzshzx.zeta.extra.SETTINGS_PAGE '$link' >/dev/null"
  sleep 1.1
}

open_host_settings_main() {
  local host=$1
  android "am start --activity-single-top -n $COMPONENT --es com.dzshzx.zeta.extra.SETTINGS_HOST '$host' >/dev/null"
  sleep 1.3
}

# 生成 64x64 合法纯色 RGB PNG（零外部运行时依赖）。
write_sample_png() {
  local out=$1 idx=$2 b64
  case $(( (idx - 1) % 5 + 1 )) in
    1) b64='iVBORw0KGgoAAAANSUhEUgAAAEAAAABACAIAAAAlC+aJAAAATklEQVR42u3PQQkAAAgEsAtlQotrBN/CYAWW6nktAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgKXBR18UZZ1lneNAAAAAElFTkSuQmCC' ;;
    2) b64='iVBORw0KGgoAAAANSUhEUgAAAEAAAABACAIAAAAlC+aJAAAAT0lEQVR42u3PQQkAAAgEsAtlE0sa0wi+hcEKLDX9WgQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQELgsGufEPtPoE6QAAAABJRU5ErkJggg==' ;;
    3) b64='iVBORw0KGgoAAAANSUhEUgAAAEAAAABACAIAAAAlC+aJAAAAT0lEQVR42u3PQQkAAAgEsMtiUOOawwi+hcEKLNP1WgQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQELgvnpmFpdzF9dAAAAABJRU5ErkJggg==' ;;
    4) b64='iVBORw0KGgoAAAANSUhEUgAAAEAAAABACAIAAAAlC+aJAAAAT0lEQVR42u3PQQkAAAgEsAtqJOv6N4JvYbACS9e8FgEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQGBywLGs9G0WTw5UwAAAABJRU5ErkJggg==' ;;
    *) b64='iVBORw0KGgoAAAANSUhEUgAAAEAAAABACAIAAAAlC+aJAAAAUElEQVR42u3PQQkAAAgEsCvlw/5Z7GEE38JgBZbpei0CAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICApcFJeExPOuMXn0AAAAASUVORK5CYII=' ;;
  esac
  printf '%s' "$b64" | base64 -d >"$out"
}

# 构造 Diff 2-way 组合边界剧本（Turn A：1×1；Turn B：1×4；Turn C：3 文件含多 hunk、长行软折行与 40 行新文件）。
build_diff_scenario() {
  local home=$1 out_jsonl=$2

  local route_old route_new i
  route_old=$(printf 'package demo\n\nfunc Route(conf float64) string {\n\treturn "manual"\n}\n')
  route_new="package demo"$'\n\n'"func Route(conf float64) string {"$'\n'
  for ((i = 1; i <= 26; i++)); do
    route_new+=$'\t'"if conf >= 0.$((70 + i)) { return \"tier-${i}\" }"$'\n'
  done
  route_new+=$'\t'"return \"escalate-to-model\""$'\n'"}"$'\n'

  local cfg_old='' cfg_new='' i
  for ((i = 1; i <= 52; i++)); do
    case $i in
      4)  cfg_old+="const TimeoutMs = 1500"$'\n'; cfg_new+="const TimeoutMs = 3000"$'\n' ;;
      18) cfg_old+="const RetryCount = 1"$'\n'; cfg_new+="const RetryCount = 3"$'\n' ;;
      33) cfg_old+="const MaxBatch = 16"$'\n'; cfg_new+="const MaxBatch = 32"$'\n' ;;
      47) cfg_old+="const StrictMode = false"$'\n'; cfg_new+="const StrictMode = true"$'\n' ;;
      *)  cfg_old+="var cfgLine${i} = ${i}"$'\n'; cfg_new+="var cfgLine${i} = ${i}"$'\n' ;;
    esac
  done

  local types_old='' types_new=''
  for ((i = 1; i <= 56; i++)); do
    case $i in
      3)  types_old+="type Mode string"$'\n'; types_new+="type Mode string // 运行模式枚举"$'\n' ;;
      19) types_old+="const ModeFast Mode = \"fast\""$'\n'; types_new+="const ModeFast Mode = \"fast-v2\""$'\n' ;;
      35) types_old+="type Option struct { Name string }"$'\n'; types_new+="type Option struct { Name string; Enabled bool }"$'\n' ;;
      51) types_old+="var DefaultTimeout = 10"$'\n'; types_new+="var DefaultTimeout = 25"$'\n' ;;
      *)  types_old+="var typesPad${i} = ${i}"$'\n'; types_new+="var typesPad${i} = ${i}"$'\n' ;;
    esac
  done

  local long_old='const LongRuleExpr = "primary_threshold_check && secondary_latency_guard && fallback_policy_disabled && audit_logging_enabled_for_stage_zero"'
  local long_new='const LongRuleExpr = "primary_threshold_check && secondary_latency_guard && tertiary_contrast_oracle && fallback_policy_enabled && structured_diff_audit_logging_enabled_for_stage_zero_verification"'
  local reflect_old='' reflect_new=''
  for ((i = 1; i <= 72; i++)); do
    case $i in
      4)  reflect_old+="$long_old"$'\n'; reflect_new+="$long_new"$'\n' ;;
      20) reflect_old+="func CheckAlpha(v int) bool { return v > 0 }"$'\n'; reflect_new+="func CheckAlpha(v int) bool { return v >= 1 }"$'\n' ;;
      36) reflect_old+="func CheckBeta(v int) bool { return v < 10 }"$'\n'; reflect_new+="func CheckBeta(v int) bool { return v <= 12 }"$'\n' ;;
      52) reflect_old+="func CheckGamma(s string) bool { return s != \"\" }"$'\n'; reflect_new+="func CheckGamma(s string) bool { return len(s) >= 2 }"$'\n' ;;
      68) reflect_old+="const ReflectVersion = \"1.0\""$'\n'; reflect_new+="const ReflectVersion = \"1.1\""$'\n' ;;
      *)  reflect_old+="var reflectPad${i} = ${i}"$'\n'; reflect_new+="var reflectPad${i} = ${i}"$'\n' ;;
    esac
  done

  local stage0_new="package demo"$'\n\n'"// stage0 新建文件用于检查多文件 Diff 切到新文件时的按钮与滚动位置"$'\n'
  for ((i = 4; i <= 40; i++)); do
    stage0_new+="func Stage0Check${i}(value int) bool { return value >= ${i} }"$'\n'
  done

  {
    jq -cn \
      --arg path "$home/demo/route.go" \
      --arg old "$route_old" \
      --arg new "$route_new" \
      '{title:"单文件单处改动",steps:[
        {tool:{name:"edit_file",title:"更新 route.go 阈值分流",kind:"edit",status:"completed",
          locations:[{path:$path,line:8}],
          content:[{type:"diff",path:$path,oldText:$old,newText:$new}]}},
        {text:"已完成 route.go 单处分流逻辑修改。"}
      ]}'

    jq -cn \
      --arg path "$home/demo/config.go" \
      --arg old "$cfg_old" \
      --arg new "$cfg_new" \
      '{title:"单文件四处改动",steps:[
        {tool:{name:"edit_file",title:"更新 config.go 四处参数",kind:"edit",status:"completed",
          locations:[{path:$path,line:4},{path:$path,line:18},{path:$path,line:33},{path:$path,line:47}],
          content:[{type:"diff",path:$path,oldText:$old,newText:$new}]}},
        {text:"已完成 config.go 四处参数更新。"}
      ]}'

    jq -cn \
      --arg p0 "$home/demo/README.md" \
      --arg p1 "$home/demo/types.go" --arg o1 "$types_old" --arg n1 "$types_new" \
      --arg p2 "$home/demo/reflect.go" --arg o2 "$reflect_old" --arg n2 "$reflect_new" \
      --arg p3 "$home/demo/stage0.go" --arg n3 "$stage0_new" \
      '{title:"多文件组合改动",steps:[
        {thinking:"先核对现有类型定义，再一次性更新 types.go、reflect.go 与 stage0.go。"},
        {tool:{name:"read_file",title:"读取 README.md",kind:"read",status:"completed",
          locations:[{path:$p0,line:1}]}},
        {tool:{name:"edit_file",title:"修改 3 个文件",kind:"edit",status:"completed",
          locations:[{path:$p1,line:3},{path:$p2,line:4},{path:$p3,line:1}],
          content:[
            {type:"diff",path:$p1,oldText:$o1,newText:$n1},
            {type:"diff",path:$p2,oldText:$o2,newText:$n2},
            {type:"diff",path:$p3,oldText:null,newText:$n3}
          ]}},
        {tool:{name:"read_file",title:"读取 types.go",kind:"read",status:"completed",
          locations:[{path:$p1,line:1}]}},
        {text:"已完成 types.go、reflect.go 与新文件 stage0.go 的组合修改。"}
      ]}'
  } >"$out_jsonl"
}

run_diff_capture() {
  build_diff_scenario "$PROBE_HOME" "$PROBE_TMP/diff_2way.jsonl"
  install_fake_agy "$PROBE_TMP/diff_2way.jsonl"
  launch_main_on_fixture

  # Turn A：1 文件 × 1 处小改动 route.go
  new_chat_main
  send_main "diff-turn-a-single-1hunk"
  wait_node_main "已完成 route\.go 单处分流逻辑修改" 25
  sleep 1.0
  tap_main_re "更新 route\.go|route\.go|查看完整 Diff" 1 || true
  if ! tap_main_re "查看完整 Diff" 1; then
    tap_main_re "route\.go" 1 || true
  fi
  sleep 1.0
  cap_screen "65a_diff_single_1hunk" "previews" "diff_single_page"
  cap_key 4
  sleep 0.8

  # Turn B：1 文件 × 4 处改动 config.go
  new_chat_main
  send_main "diff-turn-b-single-4hunks"
  wait_node_main "已完成 config\.go 四处参数更新" 25
  sleep 1.0
  tap_main_re "更新 config\.go|config\.go|查看完整 Diff" 1 || true
  if ! tap_main_re "查看完整 Diff" 1; then
    tap_main_re "config\.go" 1 || true
  fi
  sleep 1.0
  cap_screen "65b_diff_single_4hunks" "previews" "diff_single_page" "diff_jump_bar"
  cap_key 4
  sleep 0.8

  # Turn C：3 文件组合改动（types.go 4 hunks + reflect.go 5 hunks 含长行 + stage0.go 新文件 40 行）
  new_chat_main
  send_main "diff-turn-c-multi-3files"
  wait_node_main "已完成 types\.go、reflect\.go 与新文件 stage0\.go" 25
  sleep 1.0
  tap_main_re "思考|调用.*工具|修改 3 个文件" 1 || true
  sleep 0.9
  cap_screen "62_chat_work_timeline_multidiff" "core" "diff_multi_summary"

  # 点进多文件 Diff 页
  tap_main_tag "^diff_multi_summary$"
  sleep 1.1
  cap_screen "65c_diff_multi_1_types" "previews" "diff_multi_page" "diff_file_tabs" "diff_jump_bar"

  # 6 步状态转移分镜流 flow_01_multidiff_roundtrip（顶部标签切文件 + 底部固定三槽位跳改动处）
  cap_flow_begin "flow_01_multidiff_roundtrip" 6
  cap_flow_tap_tag_or_text "flow_01_multidiff_roundtrip" 1 "tap_tab_reflect" 0 "^diff_file_tab_1$" 0.9
  cap_screen "65d_diff_multi_2_reflect" "previews" "diff_multi_page" "diff_jump_bar"

  cap_flow_tap_tag_or_text "flow_01_multidiff_roundtrip" 2 "tap_next_hunk_to_2" 0 "^diff_next_hunk$" 0.8
  cap_flow_tap_tag_or_text "flow_01_multidiff_roundtrip" 3 "tap_next_hunk_twice_to_4" 0 "^diff_next_hunk$" 0.8 2
  cap_flow_tap_tag_or_text "flow_01_multidiff_roundtrip" 4 "tap_tab_stage0" 0 "^diff_file_tab_2$" 0.9
  cap_screen "65e_diff_multi_3_stage0_new" "previews" "diff_multi_page" "diff_jump_bar"

  cap_flow_tap_tag_or_text "flow_01_multidiff_roundtrip" 5 "tap_tab_back_to_reflect" 4 "^diff_file_tab_1$" 0.9
  cap_flow_tap_tag_or_text "flow_01_multidiff_roundtrip" 6 "tap_tab_back_to_types" 0 "^diff_file_tab_0$" 0.9
  cap_flow_end "flow_01_multidiff_roundtrip"

  # 短窗口动效 motion_07_multidiff_switch
  _motion_07_actions() {
    local tmp="$PROBE_TMP/motion_nodes.json" re c
    for re in "^diff_file_tab_1$" "^diff_next_hunk$" "^diff_file_tab_0$"; do
      cap_nodes_to "$tmp"
      c=$(cap_find_center "$tmp" "$re")
      [[ -n $c ]] && cap_tap "${c%% *}" "${c#* }"
      sleep 0.65
    done
    rm -f "$tmp"
  }
  cap_motion "motion_07_multidiff_switch" 5 _motion_07_actions
  cap_key 4
  sleep 0.8
}

prepare_preview_files() {
  mkdir -p "$PROBE_HOME/demo"
  cat >"$PROBE_HOME/demo/sales.csv" <<'EOF'
门店,区域,手机销量,IoT占比,综合得分,环比变化
合肥之心城,皖中,428,38.4%,94.2,+6.5%
合肥万象城,皖中,392,41.1%,92.8,+4.2%
芜湖苏宁广场,皖南,276,34.8%,88.5,-1.8%
蚌埠银泰城,皖北,241,31.2%,85.0,+2.1%
安庆吾悦广场,皖西南,198,29.6%,82.4,-0.7%
EOF

  cat >"$PROBE_HOME/demo/report.html" <<'EOF'
<!doctype html>
<html lang="zh-CN">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>季度页面摘要</title>
<style>body{font-family:sans-serif;padding:20px;background:#f7f7f7;color:#181c22}
.card{background:#fff;border-radius:16px;padding:16px;margin-bottom:12px;border:1px solid #e3e6ea}</style>
</head><body>
<h1>HTML 预览页</h1>
<div class="card"><p>本地静态 HTML 预览页用于检查报表排版。</p></div>
</body></html>
EOF

  local pdf_file="$PROBE_HOME/demo/brief.pdf"
  local pdf_stream="BT /F1 20 Tf 72 700 Td (Zeta PDF Preview) Tj 0 -32 Td /F1 13 Tf (Single-page PDF sample for light theme check.) Tj ET"
  local o1 o2 o3 o4 o5 head off1 off2 off3 off4 off5 xref_off
  head=$'%PDF-1.4\n'
  o1=$'1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n'
  o2=$'2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n'
  o3=$'3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>\nendobj\n'
  o4="4 0 obj"$'\n'"<< /Length ${#pdf_stream} >>"$'\n'"stream"$'\n'"${pdf_stream}"$'\n'"endstream"$'\n'"endobj"$'\n'
  o5=$'5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n'
  off1=${#head}
  off2=$((off1 + ${#o1}))
  off3=$((off2 + ${#o2}))
  off4=$((off3 + ${#o3}))
  off5=$((off4 + ${#o4}))
  xref_off=$((off5 + ${#o5}))
  {
    printf '%s%s%s%s%s%s' "$head" "$o1" "$o2" "$o3" "$o4" "$o5"
    printf 'xref\n0 6\n0000000000 65535 f \n'
    printf '%010d 00000 n \n' "$off1" "$off2" "$off3" "$off4" "$off5"
    printf 'trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n' "$xref_off"
  } >"$pdf_file"

  if command -v zip >/dev/null 2>&1; then
    (cd "$PROBE_HOME/demo" && zip -q -o bundle.zip sales.csv report.html)
  else
    # 最小合法空 ZIP 占位（无 zip 工具时兜底，避免依赖 python3）
    printf '%s' 'UEsFBgAAAAAAAAAAAAAAAAAAAAAAAA==' | base64 -d >"$PROBE_HOME/demo/bundle.zip"
  fi
}

build_full_scenario() {
  local home=$1 out_jsonl=$2
  local md
  md=$(cat <<EOF
## 一、渲染与排版检查

这里包含正常正文、**加粗重点**、\`行内代码\` 以及引用块：

> 浅色主题下主背景与陶瓷卡片保持清晰对比。

\`\`\`go
func Route(conf float64) string {
    if conf >= 0.85 {
        return "auto-pass"
    }
    return "escalate-to-model"
}
\`\`\`

| 指标 | 浅色规范值 | 深色规范值 | 实测状态 | 容差范围 | 详细实现说明 |
| --- | --- | --- | --- | --- | --- |
| 主画布背景 | \`#F7F7F7\` | \`#000000\` | 正常 | 零偏差 | 双端统一陶瓷画布底色与纯黑深色阶梯 |
| 操作圆钮尺寸 | \`36dp\` | \`36dp\` | 正常 | \`±0dp\` | 输入栏与浮层主轴严格居中排布 |
| 分割线粗细 | \`0.5dp\` | \`0.5dp\` | 正常 | \`±0dp\` | 统一走发丝线封装避免回退默认宽度 |

行内公式 \$E = mc^2\$，块公式如下：

\$\$
\\int_{0}^{\\infty} e^{-x^2} dx = \\frac{\\sqrt{\\pi}}{2}
\$\$

\`\`\`mermaid
flowchart LR
  A["截图采集"] --> B{"初筛"}
  B -->|清晰| C["通过"]
  B -->|存疑| D["复核"]
\`\`\`

### 预览文件直链

- [查看 CSV 表格](file://${home}/demo/sales.csv)
- [查看 HTML 页面](file://${home}/demo/report.html)
- [查看 PDF 文档](file://${home}/demo/brief.pdf)
- [查看 ZIP 压缩包](file://${home}/demo/bundle.zip)
EOF
)
  local term_out="" ti
  for ((ti = 1; ti <= 24; ti++)); do
    term_out+="=== RUN   TestRouteCase${ti}"$'\n'"--- PASS: TestRouteCase${ti} (0.00s)"$'\n'
  done
  term_out+="PASS"$'\n'"ok  demo/router 0.024s"

  : >"$out_jsonl"
  jq -cn \
    --arg path "$home/demo/route.go" \
    --arg cwd "$home/demo" \
    --arg md "$md" \
    --arg term_out "$term_out" \
    '{title:"全要素渲染检查",steps:[
      {commands:[
        {name:"compact",description:"压缩上下文释放窗口"},
        {name:"clear",description:"清空当前对话重开"},
        {name:"review",description:"审查当前分支代码改动"},
        {name:"cost",description:"查看本轮 token 消耗详情"}
      ]},
      {usage:{used:28400,size:200000,turnUsage:{inputTokens:18200,outputTokens:1420,cachedReadTokens:8780,thoughtTokens:640}}},
      {thinking:"核对思考详情、终端输出与表格、公式、Mermaid 图表渲染效果。"},
      {tool:{name:"run_command",title:"运行单元测试",kind:"execute",status:"completed",
        content:[{type:"terminal",command:"go test -v ./demo/...",cwd:$cwd,output:$term_out,exitCode:0}]}},
      {text:$md,chunk:40,delayMs:5}
    ]}' >>"$out_jsonl"
  jq -cn '{title:"第二条对话",steps:[{text:"用于撑起侧栏多会话列表的第二条对话。"}]}' >>"$out_jsonl"
}

ensure_full_fixture_ready() {
  prepare_preview_files
  build_full_scenario "$PROBE_HOME" "$PROBE_TMP/full.jsonl"
  install_fake_agy "$PROBE_TMP/full.jsonl"
  launch_main_on_fixture
}

run_settings_capture() {
  # 设置首页 + 12 个设备设置子页 + flow_02_settings_subpage_roundtrip + 主机/引擎设置家族
  open_settings_page_main Appearance
  cap_screen "03_settings_appearance" "settings"
  cap_key 4; sleep 0.8
  cap_screen "01_settings_home_top" "settings"

  cap_flow_begin "flow_02_settings_subpage_roundtrip" 3
  cap_flow_step "flow_02_settings_subpage_roundtrip" 1 "scroll_settings_to_bottom" 0 610 1450 0.7 cap_swipe 610 2150 610 750 280
  cap_screen "02_settings_home_bottom" "settings"
  cap_flow_tap_tag_or_text "flow_02_settings_subpage_roundtrip" 2 "open_settings_version_subpage" 0 "^版本$|^诊断与日志$" 0.9
  cap_flow_step "flow_02_settings_subpage_roundtrip" 3 "back_to_settings_home" 2 100 100 0.9 cap_key 4
  cap_flow_end "flow_02_settings_subpage_roundtrip"

  for pair in \
    "Permissions:04_settings_permissions" \
    "Phone:05_settings_phone" \
    "Diagnostics:06_settings_diagnostics" \
    "Storage:07_settings_storage" \
    "Backup:08_settings_backup" \
    "RemoteHosts:09_settings_remote_hosts" \
    "SshKeys:10_settings_ssh_keys" \
    "License:11_settings_license" \
    "OpenSource:12_settings_open_source" \
    "Credits:13_settings_credits" \
    "Update:14_settings_update"
  do
    open_settings_page_main "${pair%%:*}"
    cap_screen "${pair#*:}" "settings"
    cap_key 4; sleep 0.6
  done

  open_host_settings_main r-probe
  cap_screen "15_host_settings_top" "setup_harness"
  cap_swipe 610 2150 610 750 280; sleep 0.7
  cap_screen "16_host_settings_bottom" "setup_harness"
  cap_swipe 610 750 610 2150 280; sleep 0.7

  for pair in \
    "思维链翻译:17_host_thinking_translate" \
    "手机工具（zeta-phone-use）:18_host_phone_mcp" \
    "手机快速操作（FastGUI）:19_host_fast_gui" \
    "跨对话互通（zeta-peers）:20_host_peer_mcp" \
    "定时任务:21_host_schedules" \
    "通知触发:23_host_notify_triggers"
  do
    if tap_main_re "${pair%%:*}" 3; then
      cap_screen "${pair#*:}" "setup_harness"
      if [[ ${pair#*:} == 21_host_schedules ]] && tap_main_re "新建|添加" 0; then
        cap_screen "22_host_schedule_editor" "setup_harness"
        cap_key 4; sleep 0.7
      fi
      cap_key 4; sleep 0.7
    fi
  done

  open_host_settings_main r-probe
  if tap_main_re "^Antigravity$" 3 500; then
    cap_screen "24_harness_agy_top" "setup_harness"
    cap_swipe 610 2150 610 750 280; sleep 0.7
    cap_screen "25_harness_agy_bottom" "setup_harness"
    cap_swipe 610 750 610 2150 280; sleep 0.6
    for pair in \
      "账号:26_harness_accounts" \
      "规则与指令:27_harness_rules" \
      "^Skills$:28_harness_skills" \
      "MCP 服务器:29_harness_mcp" \
      "子代理:30_harness_agents" \
      "工具权限:31_harness_tool_permissions" \
      "Antigravity 高级设置|高级设置:32_harness_agy_settings" \
      "^插件$:33_harness_agy_plugins" \
      "^Hook$:34_harness_agy_hooks" \
      "Sidecar 服务|Sidecar:35_harness_agy_sidecars"
    do
      if tap_main_re "${pair%%:*}" 3; then
        cap_screen "${pair#*:}" "setup_harness"
        cap_key 4; sleep 0.7
      fi
      cap_swipe 610 750 610 2150 240; sleep 0.4
    done
    cap_key 4; sleep 0.7
  fi

  open_host_settings_main r-probe
  if tap_main_re "^Codex$" 3 500; then
    cap_screen "36_harness_codex" "setup_harness"
    cap_key 4; sleep 0.6
  fi
}

run_chat_capture() {
  new_chat_main
  cap_screen "40_chat_empty" "core"

  if tap_main_re "^更多$|^更多操作$" 0; then
    if tap_main_re "^启动项$" 0; then
      cap_screen "47b_chat_launch_options" "popups_sheets"
      back_until_node_main "^历史对话$" 2
    else
      cap_tap 610 900; sleep 0.5
    fi
  fi

  if tap_main_re "探针主机|home$" 0; then
    cap_screen "59_remote_dir_picker" "popups_sheets"
    cap_key 4; sleep 0.6
  fi

  if tap_main_re "^添加附件$" 0; then
    cap_screen "42_chat_attach_menu" "popups_sheets"
    if tap_main_re "^输入路径$" 0; then
      cap_screen "43_chat_attach_path_dialog" "popups_sheets"
      cap_key 4; sleep 0.6
    else
      cap_key 4; sleep 0.5
    fi
  fi

  if tap_main_re "^添加附件$" 0 && tap_main_re "^常用指令$" 0; then
    cap_screen "44_chat_saved_prompts" "popups_sheets"
    cap_key 4; sleep 0.7
  fi

  if tap_main_re "^模型：|Gemini|Pro Fake|默认模型" 0; then
    cap_screen "41_chat_model_menu" "popups_sheets"
    cap_tap 610 900; sleep 0.6
  fi

  tap_composer_main
  android "input text /" >/dev/null; sleep 0.8
  cap_screen "45_chat_slash_menu" "popups_sheets"
  if tap_main_re "全屏编辑|展开输入框|放大编辑" 0; then
    cap_screen "46_chat_fullscreen_editor" "core"
    cap_key 4; sleep 0.6
  fi
  cap_key 67; sleep 0.4
  cap_key 4; sleep 0.5
  ensure_app_foreground_main

  local app_uid i
  app_uid=$(android "stat -c %u /data/user/0/$PKG" | tr -d '\r')
  android "mkdir -p /data/user/0/$PKG/cache/capture_imgs"
  for i in 1 2 3 4 5; do
    write_sample_png "$PROBE_TMP/cap_img_$i.png" "$i"
    probe_adb push "$PROBE_TMP/cap_img_$i.png" "/data/local/tmp/cap_img_$i.png" >/dev/null
    android "cp /data/local/tmp/cap_img_$i.png /data/user/0/$PKG/cache/capture_imgs/sample_$i.png && chown $app_uid:$app_uid /data/user/0/$PKG/cache/capture_imgs/sample_$i.png && chmod 600 /data/user/0/$PKG/cache/capture_imgs/sample_$i.png && rm -f /data/local/tmp/cap_img_$i.png"
    android "am start --activity-single-top -n $COMPONENT -a android.intent.action.SEND -t 'image/png' --eu android.intent.extra.STREAM 'file:///data/user/0/$PKG/cache/capture_imgs/sample_$i.png' >/dev/null"
    sleep 1.0
  done
  sleep 1.5
  cap_screen "50_chat_multi_image_draft" "core"
  if tap_main_re "sample_2" 0; then
    cap_screen "51_image_viewer_draft" "media_viewer"
    cap_key 4; sleep 0.7
  fi

  tap_composer_main
  android "input text check_five_images" >/dev/null; sleep 0.5
  if ! tap_main_re "^发送$" 0; then
    cap_tap 1083 2454
  fi
  wait_node_main "全要素渲染检查|查看 ZIP 压缩包|已收到" 25 || true
  sleep 1.5
  cap_key 4; sleep 0.5
  ensure_app_foreground_main
  cap_swipe 610 750 610 2150 280; sleep 0.6
  cap_swipe 610 750 610 2150 280; sleep 0.7
  cap_screen "52_chat_sent_user_4thumbs" "core"
  if tap_main_re "sample_|^图片$|\\+[0-9]" 0; then
    cap_screen "53_image_viewer_sent_bubble" "media_viewer"
    back_until_node_main "^历史对话$" 2
  fi

  if tap_main_re "^上下文用量" 0; then
    cap_screen "48_chat_usage_dialog" "popups_sheets"
    cap_tap 610 500; sleep 0.6
  fi

  if tap_main_re "^更多$|^更多操作$" 0; then
    cap_screen "47_chat_more_menu" "popups_sheets"
    if tap_main_re "^在对话中查找$|^查找$" 0; then
      cap_screen "49_chat_find_bar" "popups_sheets"
      android "input text Route" >/dev/null; sleep 0.6
      cap_screen "49b_chat_find_active" "popups_sheets"
      if ! tap_main_re "^关闭查找$|^关闭$|^取消$" 0; then
        back_until_node_main "^历史对话$" 2
      fi
    else
      cap_tap 610 900; sleep 0.5
    fi
  fi
  # 故意在展开「更多」菜单时发送外部分享文本，验证 IntakeChooser 弹出后自动收起残留锚点菜单。
  tap_main_re "^更多$|^更多操作$" 0 || true
  share_text_main "分享触发目标选择框"
  if wait_node_main "选择目标对话|继续当前对话" 5; then
    sleep 0.4
    cap_screen "58_intake_chooser" "popups_sheets"
    cap_tap 610 600; sleep 0.6
  fi

  if tap_main_re "^历史对话$" 0; then
    sleep 0.4
    cap_screen "54_session_pane" "core"
    if tap_main_re "探针主机|全部设备" 0 900; then
      cap_screen "55_session_pane_host_switcher" "popups_sheets"
      cap_tap 500 1200; sleep 0.6
    fi
    if tap_main_re "搜索对话|^搜索$" 0 950; then
      cap_screen "56_session_pane_search" "core"
      cap_key 4; sleep 0.5
      if ! has_node_main "第二条对话|全要素渲染检查"; then
        tap_main_re "^历史对话$" 0 || true
      fi
    fi
    if tap_main_re "后台任务|^任务$" 0 950; then
      cap_screen "57_background_tasks" "core"
      back_until_node_main "^历史对话$|搜索对话" 2
    fi
    cap_tap 1140 1200; sleep 0.6
  fi

  android "rm -rf /data/user/0/$PKG/cache/capture_imgs" >/dev/null || true
}

run_previews_capture() {
  new_chat_main
  send_main "previews-rich-audit-turn"
  wait_node_main "查看 ZIP 压缩包" 25
  sleep 1.5
  local sw
  for ((sw = 0; sw < 4; sw++)); do
    if has_node_main "思考 1 次|调用 1 个工具"; then
      break
    fi
    cap_swipe 610 750 610 2200 240
    sleep 0.65
  done
  cap_screen "60_chat_rich_top" "core"

  cap_flow_begin "flow_03_work_timeline_fold" 2
  cap_flow_tap_tag_or_text "flow_03_work_timeline_fold" 1 "expand_work_timeline" 0 "思考 1 次|调用 1 个工具" 0.8
  cap_screen "62_chat_work_timeline_expanded" "core"
  cap_flow_tap_tag_or_text "flow_03_work_timeline_fold" 2 "collapse_work_timeline" 1 "思考 1 次|调用 1 个工具" 0.8
  cap_flow_end "flow_03_work_timeline_fold"

  tap_main_re "思考 1 次|调用 1 个工具" 0 || true
  sleep 0.7
  if tap_main_re "思考已完成|思考过程" 0; then
    cap_screen "63_thinking_detail" "core"
    if ! has_node_main "全要素渲染检查"; then
      back_until_node_main "全要素渲染检查" 2
    else
      tap_main_re "思考已完成" 0 || true
    fi
  fi
  if tap_main_re "^执行命令$|运行单元测试" 1; then
    sleep 0.6
    if tap_main_re "全屏查看终端|全屏" 0; then
      cap_screen "64_terminal_fullscreen" "previews"
      back_until_node_main "全要素渲染检查" 2
    else
      cap_screen "64_terminal_fullscreen" "previews"
      if ! has_node_main "全要素渲染检查"; then
        back_until_node_main "全要素渲染检查" 2
      else
        tap_main_re "^执行命令$" 0 || true
      fi
    fi
  fi
  ensure_app_foreground_main

  cap_swipe 610 2150 610 750 280; sleep 0.8
  cap_screen "61_chat_rich_table_math" "core"
  if tap_main_re "^全屏$|全屏查看表格" 0; then
    cap_screen "66_table_fullscreen" "previews"
    back_until_node_main "全要素渲染检查" 2
  fi
  cap_swipe 610 2150 610 750 280; sleep 1.0
  cap_screen "61b_chat_rich_math_mermaid" "core"
  if tap_main_re "全屏查看公式" 0; then
    cap_screen "67_math_fullscreen" "previews"
    back_until_node_main "全要素渲染检查" 2
  fi

  cap_swipe 610 2150 610 750 280; sleep 0.8
  for pair in \
    "^查看 CSV 表格$:68_csv_preview" \
    "^查看 HTML 页面$:69_html_preview" \
    "^查看 PDF 文档$:70_pdf_preview" \
    "^查看 ZIP 压缩包$:71_archive_preview"
  do
    if tap_main_re "${pair%%:*}" 2; then
      sleep 1.3
      cap_screen "${pair#*:}" "previews"
      back_until_node_main "全要素渲染检查" 2
    fi
  done

  rm -f "$PROBE_HOME/.config/zeta-dev/fake-agy/scenario.jsonl" "$PROBE_HOME/.config/zeta-dev/fake-agy/scenario.jsonl.turn"

  new_chat_main
  send_main "@scenario:permission"
  if wait_node_main "允许这次操作|Allow once" 15; then
    cap_screen "73_prompt_sheet_permission" "popups_sheets"
    tap_main_re "^Allow once$|^本次允许$" 0 || true
    sleep 1.0
  fi

  new_chat_main
  send_main "@scenario:elicitation_question"
  if wait_node_main "Choose strategy|Please answer|Fast|提交|跳过" 15; then
    cap_screen "74_prompt_sheet_question" "popups_sheets"
    if ! tap_main_re "^Fast$" 0; then
      cap_tap 610 350; sleep 0.6
    else
      tap_main_re "^提交$|^确认$|^发送$" 0 || cap_tap 610 350
    fi
    sleep 0.9
  fi

  new_chat_main
  send_main "@scenario:elicitation_form"
  if wait_node_main "Select target environment|Environment|Dry run|deploy-mcp" 15; then
    cap_screen "75_elicitation_form_sheet" "popups_sheets"
    if ! tap_main_re "^取消$|^关闭$" 0; then
      cap_tap 610 350
    fi
    sleep 0.8
  fi

  new_chat_main
  send_main "@scenario:subagent"
  wait_node_main "subagent work done|Launch explore subagent|explorer|子代理" 15 || sleep 2.0
  sleep 0.8
  tap_main_re "思考|步骤|个工具|工具" 0 || true
  sleep 0.7
  cap_screen "76_chat_subagent_step" "rich_external"
  if tap_main_re "Launch explore subagent|explorer|explore|子代理" 1; then
    sleep 0.9
    if ! has_node_main "^@scenario:subagent$"; then
      cap_screen "77_subagent_screen" "rich_external"
      back_until_node_main "^历史对话$" 2
    fi
  fi

  android "am start -n $PKG/com.dzshzx.zeta.ui.browser.BrowserActivity -d 'https://example.com' >/dev/null 2>&1 || true"
  sleep 1.8
  cap_screen "78_browser_activity" "rich_external"
  back_until_node_main "^历史对话$" 2
}

run_motions_capture() {
  # 补齐其余 6 段短窗口动效（motion_07_multidiff_switch 已在 diff 阶段录制）
  new_chat_main
  send_main "motions-rich-scroll-turn"
  wait_node_main "查看 ZIP 压缩包" 25 || true
  sleep 1.0

  _motion_01_actions() {
    cap_swipe 30 1200 950 1200 220; sleep 1.2
    cap_swipe 950 1200 80 1200 220; sleep 1.0
  }
  _motion_02_actions() {
    open_settings_page_main Appearance
    sleep 0.2; cap_key 4; sleep 1.1; cap_key 4; sleep 0.8
  }
  _motion_03_actions() {
    tap_main_re "^添加附件$" 0 || true; sleep 0.3; cap_tap 610 900; sleep 0.7
    tap_main_re "^更多操作$" 0 || true; sleep 0.3; cap_tap 610 900; sleep 0.7
  }
  _motion_04_actions() {
    cap_tap "$INPUT_X" "$INPUT_Y"; sleep 1.4
    cap_swipe 610 1100 610 2150 260; sleep 1.1; cap_key 4; sleep 0.8
  }
  _motion_05_actions() {
    cap_swipe 610 950 610 2150 280; sleep 0.9
    cap_swipe 610 950 610 2150 280; sleep 0.9
    cap_swipe 610 2050 610 750 280; sleep 1.0
  }
  _motion_06_actions() {
    tap_main_re "思考|步骤|次工具" 0 || true; sleep 0.4
    tap_main_re "思考|步骤|次工具" 0 || true; sleep 0.4
    share_text_main "@scenario:permission"
    cap_tap "$SEND_X" "$SEND_Y"; sleep 1.8; cap_key 4; sleep 0.8
  }
  cap_motion "motion_01_drawer_open_close" 7 _motion_01_actions
  cap_motion "motion_02_settings_slide_transition" 8 _motion_02_actions
  cap_motion "motion_03_anchored_menus" 8 _motion_03_actions
  cap_motion "motion_04_ime_keyboard_composer" 8 _motion_04_actions
  cap_motion "motion_05_stream_and_scroll_scrim" 10 _motion_05_actions
  cap_motion "motion_06_timeline_and_sheet" 9 _motion_06_actions
}

clean_drafts
start_remote_fixture --no-launch
apply_capture_theme
cap_init "$CAPTURE_OUT"

case $CAPTURE_SCOPE in
  diff)
    run_diff_capture
    ;;
  settings)
    ensure_full_fixture_ready
    run_settings_capture
    ;;
  chat)
    ensure_full_fixture_ready
    run_chat_capture
    ;;
  previews)
    ensure_full_fixture_ready
    run_previews_capture
    ;;
  motions)
    ensure_full_fixture_ready
    run_motions_capture
    ;;
  full)
    run_diff_capture
    ensure_full_fixture_ready
    run_settings_capture
    run_chat_capture
    run_previews_capture
    run_motions_capture
    ;;
esac

echo "UI_CAPTURE_DONE: $CAPTURE_OUT (scope=$CAPTURE_SCOPE append=$CAP_APPEND)"
