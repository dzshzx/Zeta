#!/usr/bin/env bash
# Zeta 的检查，也是合入前 wt check 跑的检查。工作站和手机 Debian 里都能跑：bash scripts/check.sh
# 核对仓里没有 Python；Kotlin 按 ktfmt 排版、函数认知复杂度不超过上限、文件不超过行数上限
# （scripts/format.sh）；界面端和 hub/ 里按工具名判断的行数不超过基线（scripts/harness-count.sh）；检查仓根 Go 模块，
# 覆盖 helper/ 的 zeta-helper、tools/release 的发版工具、
# tools/vdisplay 的虚拟屏驱动 tools/vd、client/、hub/ 的客户端共用代码和 windows/ 的 Go 桌面版（版本、格式、
# vet、staticcheck、测试、认知复杂度、第三方模块与本仓目录依赖方向只许各自清单里的）；
# 再构建 debug 包（Kotlin 编译、资源、dex，含编 zeta-helper），跑单元测试；跑完后已跟踪文件须与开始时一致。
# 合入前检查（wt check）单元测试仅跑纯 JVM 测试，通过 JUnit 4 分类排除 Robolectric 与截图测试（依据见 app/build.gradle.kts 的测试任务）。
# 构建和单元测试在改动全落在它们读不到的路径里时整个跳过（见下面的 gradle_blind）。别的检查每次都跑。
# ZETA_GATE_FULL=1 是全量：构建照跑，单元测试一个不落，Go 的测试带 -count=1 且对 helper/client/hub 开 -race，不跳过端到端与契约测试。每晚的 CI 和发版前跑的是它。
# 默认合入前检查对 Go 测试带 -short 且不开 -race，保留持久化测试缓存，跳过起真实 SSH、假 Claude 与上游 CLI 的端到端测试。
# 装到手机和真机上的体验不在此列，见 AGENTS.md「构建、检查与测试」。
set -euo pipefail
cd "$(dirname "$0")/.."

tracked_state() { git status --porcelain --untracked-files=no && git diff HEAD | git hash-object --stdin; }
before=$(tracked_state)

# changed_files：这次要合入的改动涉及的文件，一行一个；outside_app：进不了测试版的路径
# （设备上的成套验收 tools/acceptance 也用这两个挑项）
# shellcheck source=scripts/changed-files.sh
source scripts/changed-files.sh

# Gradle 构建（含编进 assets 与 jniLibs 的 Go 程序）和单元测试都读不到的路径：outside_app 的那些，加上只有设备流程用的。
# 构建读 app/、helper/、client/（zeta-hub 链接它）、hub/（zeta-hub 编进 APK）、gradle/、gradlew、根目录的 *.gradle.kts 与 gradle.properties、LICENSE、release/，
# 经 tools/gradle、tools/java-home、tools/own-scope.sh 启动，版本号由 tools/version.sh 算；单元测试另读 tools/fake-claude/、THIRD_PARTY.md。
# 各仓共用的 scripts/gatelib.sh、scripts/format.sh 也读不到：它们的函数只用在上面的排版、lint 和 Go 模块检查里（那些
# 每次都跑），下面起 Gradle 的那一段只经 tools/gradle。本文件不算：它决定 Gradle 怎么起。
# 这些和拿不准的路径都不往这里加：不在这里的一律当作会影响构建。
gradle_blind() {
  outside_app "$1" && return 0
  case $1 in
    scripts/gatelib.sh | scripts/format.sh) ;;
    tools/phone-probes/* | tools/emu | tools/phone-lock | tools/phone-run | tools/devicetest | tools/device-queue.sh | tools/acceptance | tools/nightly-acceptance | tools/install.sh | tools/config.sh) ;;
    tools/vd | tools/vdisplay/*) ;;
    *) return 1 ;;
  esac
}

# 要跑 Gradle 时输出为空；可以跳过时输出这次改动的文件（以顿号分隔）。改动为空或算不出时都要跑。
gradle_skip_reason() {
  local files f
  [[ ${ZETA_GATE_FULL:-} == 1 ]] && return 0
  files=$(changed_files) || return 0
  [[ -n $files ]] || return 0
  while IFS= read -r f; do
    gradle_blind "$f" || return 0
  done <<<"$files"
  sort -u <<<"$files" | paste -sd '、'
}
skip_gradle=$(gradle_skip_reason)

# shellcheck source=scripts/gatelib.sh
source scripts/gatelib.sh
gate_python_allowlist # 没有清单文件：仓里不许有 .py

# 单元测试的临时目录统一由 TestDirs.kt（TestDir Rule 或 withTestDir）建和删，
# 保证收尾前先结束用着目录的进程，不许直接调 createTempDirectory。
direct_tmp=$(grep -rn 'createTempDirectory' app/src/test | grep -v '^app/src/test/kotlin/com/dzshzx/zeta/core/TestDirs\.kt:' || true)
if [[ -n $direct_tmp ]]; then
  printf 'gate: app/src/test 里不能直接调 createTempDirectory，改用 TestDir Rule 或 withTestDir（TestDirs.kt）：\n%s\n' "$direct_tmp" >&2
  exit 1
fi

# iOS 连续曲率守门（不依赖 Gradle，仅改 ios/ 时同样生效）：与 ShapeSourcesTest 规则一致。
raw_ios_corners=$(grep -rnE '\b(RoundedRectangle\(|UnevenRoundedRectangle\b|Capsule\()|\.rect\(cornerRadius:|\.capsule\b|\.circular\b' ios/Zeta --include='*.swift' --exclude='ZetaCorner.swift' || true)
if [[ -n $raw_ios_corners ]]; then
  printf 'gate: iOS 视图统一使用 ZetaCorner 与 .zetaRect(...) / .zetaCapsule：\n%s\n' "$raw_ios_corners" >&2
  exit 1
fi

# 轻量并行：把不写同一文件、内存开销可控的检查分批并发跑，各自输出落独立临时文件后按登记顺序回放，
# 避免日志交错；任一项失败都会等完同批并打印全部输出再退出。Gradle 阶段单独留在后面串行，避免叠加内存峰值。
par_dir=$(mktemp -d)
trap 'rm -rf "$par_dir"' EXIT
par_pids=()
par_logs=()

par_start() {
  local log="$par_dir/${#par_pids[@]}.log"
  "$@" >"$log" 2>&1 &
  par_pids+=("$!")
  par_logs+=("$log")
}

par_wait() {
  local i fail=0
  for ((i = 0; i < ${#par_pids[@]}; i++)); do
    if wait "${par_pids[$i]}"; then
      cat "${par_logs[$i]}"
    else
      fail=1
      cat "${par_logs[$i]}" >&2
    fi
    rm -f "${par_logs[$i]}"
  done
  par_pids=()
  par_logs=()
  return "$fail"
}

# Go 模块的版本只由仓根 go.mod 的 go 行定；之后用这份工具链的绝对路径。
# go test 用测试缓存，没变的包取上次的结果：缓存认测试进程读过的模块内文件和环境变量，测试经子进程用到的本仓文件
# 由测试自己先读一遍（见 client/testinput）。默认快速模式带 -short、不开 -race；
# 全量（ZETA_GATE_FULL=1）不用缓存（-count=1），跑全部端到端与契约测试并对核心/连接/中枢开 -race。
go_test_flags=(-short)
go_race_flags=()
if [[ ${ZETA_GATE_FULL:-} == 1 ]]; then
  go_test_flags=(-count=1)
  go_race_flags=(-race)
fi

# 1. 独立只读检查与 hub 内嵌资源生成并行：
# Kotlin 的工具（ktfmt、detekt）要的 JDK 由 scripts/format.conf 找；
# 三个界面端和 hub/ 里按工具名判断的行数只许降不许升（scripts/harness-count.sh）；
# hub/scripts/assets.sh 放好中枢要嵌进程序的 zeta-helper 和脚本，供后面的主模块检查使用。
par_start scripts/format.sh --check
par_start scripts/format.sh --lint
par_start scripts/harness-count.sh --check
par_start hub/scripts/assets.sh
par_wait

# 2. 仓根主模块（helper、tools/release、tools/vdisplay、client、hub、windows）：
# 静态检查、分目录依赖核对与两组测试互不写同一文件，并行执行。
gate_go_version .
go_root=$(go env GOROOT)
main_mod=$(go list -m)
main_dirs=(helper tools/release tools/vdisplay client hub windows)
main_pkgs=(./helper/... ./tools/release/... ./tools/vdisplay/... ./client/... ./hub/... ./windows/...)
unformatted=$("$go_root/bin/gofmt" -l "${main_dirs[@]}")
if [[ -n $unformatted ]]; then
  printf 'gate: 这些 Go 文件没按 gofmt 排版：\n%s\n' "$unformatted" >&2
  exit 1
fi
gate_no_marker 'gocognit:ignore' "${main_dirs[@]/%//*.go}"

# check_main_deps <目录> <系统> <允许链接的本仓目录...>：
# 核对每个目录链接的第三方模块与各自白名单一致，同时核对主模块内各目录（含测试）链接到的本仓目录逐项匹配期望。
check_main_deps() {
  local dir=$1 goos=$2 want got
  shift 2
  gate_go_deps -goos "$goos" "$dir/go-deps-allowlist.txt" "./$dir/..."
  want=$(printf '%s\n' "$@" | LC_ALL=C sort -u)
  got=$(GOOS=$goos GOARCH=amd64 CGO_ENABLED=0 "$go_root/bin/go" list -deps -test \
    -f '{{with .Module}}{{if .Main}}{{$.ImportPath}}{{end}}{{end}}' "./$dir/..." |
    sed -e 's/ \[.*\]$//' -e 's/\.test$//' -e 's/_test$//' |
    awk -v prefix="$main_mod/" '
      index($0, prefix) == 1 {
        rest = substr($0, length(prefix) + 1)
        n = split(rest, p, "/")
        if (p[1] == "tools" && n >= 2) print p[1] "/" p[2]
        else if (n >= 1) print p[1]
      }
    ' | LC_ALL=C sort -u)
  if [[ $got != "$want" ]]; then
    printf 'gate: %s（GOOS=%s）链接的本仓目录与预期不符：\n期望：\n%s\n实际：\n%s\n' "$dir" "$goos" "$want" "$got" >&2
    exit 1
  fi
}

par_start "$go_root/bin/go" vet "${main_pkgs[@]}"
par_start gate_go_run "$STATICCHECK" "${main_pkgs[@]}"
# linux 以外的平台按目标系统再跑一遍 vet 与 staticcheck
par_start gate_go_goos windows ./client/... ./hub/... ./windows/...
# 全量模式对 helper、client、hub 开 -race（核心、连接和中枢的并发代码都在这三个目录里），快速模式带 -short 且不开 -race。
# -timeout=3m：测试卡住时尽快失败并打出各 goroutine 的栈，不白等默认的 10 分钟。
par_start gate_test_tmpdir "$go_root/bin/go" test "${go_race_flags[@]}" "${go_test_flags[@]}" -timeout=3m -vet=off ./helper/... ./client/... ./hub/...
par_start gate_test_tmpdir "$go_root/bin/go" test "${go_test_flags[@]}" -timeout=3m -vet=off ./tools/release/... ./tools/vdisplay/... ./windows/...
par_start gate_go_run "$GOCOGNIT" -over "$MAX_COGNITIVE" "${main_dirs[@]}"
par_start check_main_deps helper linux helper
par_start check_main_deps tools/release linux tools/release
par_start check_main_deps tools/vdisplay linux tools/vdisplay
par_start check_main_deps client linux client
par_start check_main_deps client windows client
par_start check_main_deps hub linux hub client helper
par_start check_main_deps hub windows hub client helper
par_start check_main_deps windows windows windows hub client helper
par_wait

# 文字表（docs/i18n.md）：mygo 的核对只把解析不了、占位对不上算错，英文缺了某句只警告、界面显示中文，这里警告也算失败；
# 再重新生成取字代码，和文字表对不上时最后的「已跟踪文件不变」会报出来。
# check_catalogs <目录> [go]：目录里的 mygo.json 指着文字表；带 go 时再用 mygo 重新生成 Go 的取字代码。
check_catalogs() {
  local out
  if ! out=$(go tool mygo i18n check "$1" 2>&1) || grep -q 'warning:' <<<"$out"; then
    printf 'gate: %s 的文字表没过核对：\n%s\n' "$1" "$out" >&2
    exit 1
  fi
  [[ ${2:-} == go ]] || return 0
  if ! out=$(go tool mygo generate "$1" 2>&1); then
    printf 'gate: %s 的取字代码生成失败：\n%s\n' "$1" "$out" >&2
    exit 1
  fi
}
check_ktlocales() {
  local out
  # 手机版的 Kotlin 取字代码（核心的和手机版自己的文字表各一份，生成到 app 的 com.dzshzx.zeta.i18n）
  if ! out=$(go run ./helper/cmd/ktlocales 2>&1); then
    printf 'gate: 手机版的取字代码生成失败：\n%s\n' "$out" >&2
    exit 1
  fi
}
par_start check_catalogs windows go
par_start check_catalogs hub go
par_start check_catalogs helper go
par_start check_catalogs app
par_start check_ktlocales
par_wait

results=app/build/test-results/testDebugUnitTest
if [[ -n $skip_gradle ]]; then
  echo "gate: 跳过 Gradle 构建与单元测试（ZETA_GATE_FULL=1 时照跑）：改动只涉及构建和测试读不到的文件：$skip_gradle"
elif [[ ${ZETA_GATE_FULL:-} == 1 ]]; then
  rm -f "$results"/TEST-*.xml
  tools/gradle --console=plain :app:assembleDebug :devicetest:assembleDebug :app:testDebugUnitTest
else
  echo "gate: 合入前检查仅跑纯 JVM 单元测试，Robolectric 与截图测试在 ZETA_GATE_FULL=1 时全跑"
  tools/gradle --console=plain :app:assembleDebug :devicetest:assembleDebug :app:testDebugUnitTest -Pzeta.gate=fast
fi
if [[ -z $skip_gradle ]]; then
  # 单元测试里一个用例超过 60 秒就失败：超过的多半在白等一个不会来的事件。
  # 一个结果都没读到也失败；全量模式下同时核对目标守门套件确实跑到且 0 跳过。
  awk -v dir="$results" -v full="${ZETA_GATE_FULL:-}" '
    FNR == 1 {
      kind = ""
      if (FILENAME ~ /TEST-com\.dzshzx\.zeta\.shots\.[^\/]*Shots\.xml$/) kind = "shots"
      else if (FILENAME ~ /TEST-com\.dzshzx\.zeta\.ui\.AppPagesTest\.xml$/) kind = "app_pages"
      else if (FILENAME ~ /TEST-com\.dzshzx\.zeta\.core\.hub\.HubConversationBridgeTest\.xml$/) kind = "conv_bridge"
    }
    match($0, /<testcase name="[^"]*" classname="[^"]*" time="[0-9.]+"/) {
      n++
      if (kind == "shots") shots_ran++
      else if (kind == "app_pages") app_pages_ran++
      else if (kind == "conv_bridge") conv_bridge_ran++
      split(substr($0, RSTART, RLENGTH), f, "\"")
      if (f[6] + 0 > 60) slow = slow sprintf("  %s.%s：%s 秒\n", f[4], f[2], f[6])
    }
    kind != "" && $0 ~ /^[[:space:]]*<skipped([[:space:]]|\/|>|$)/ {
      guard_skipped++
    }
    END {
      if (n == 0) {
        printf "gate: 没读到单元测试的结果（%s），核对不了各用例的用时\n", dir > "/dev/stderr"
        exit 1
      }
      if (slow != "") {
        printf "gate: 这些单元测试用例超过 60 秒（先查是不是在白等，见 app/build.gradle.kts 的测试任务）：\n%s", slow > "/dev/stderr"
        exit 1
      }
      if (full == "1" && (shots_ran == 0 || app_pages_ran == 0 || conv_bridge_ran == 0 || guard_skipped > 0)) {
        printf "gate: 全量检查里的目标守门套件没有完整跑到：Shots=%d，AppPagesTest=%d，HubConversationBridgeTest=%d，跳过=%d\n", shots_ran + 0, app_pages_ran + 0, conv_bridge_ran + 0, guard_skipped + 0 > "/dev/stderr"
        exit 1
      }
    }' "$results"/TEST-*.xml
fi

if [[ "$(tracked_state)" != "$before" ]]; then
  echo "检查改动了已跟踪文件：" >&2
  git status --porcelain --untracked-files=no >&2
  exit 1
fi
