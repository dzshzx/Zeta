#!/usr/bin/env bash
# Zeta 的检查，也是 wt land 合入前跑的检查：bash scripts/check.sh
# 核对仓里没有 Python；Kotlin 按 ktfmt 排版、Go 按 gofmt 排版；界面端和 hub/ 里按工具名判断的行数只许降不许升
# （scripts/harness-count.sh）；检查仓根 Go 模块，覆盖 helper/ 的 zeta-helper、tools/release 的发版工具、
# tools/vdisplay 的虚拟屏驱动 tools/vd、client/、hub/ 的客户端共用代码和 windows/ 的 Go 桌面版（版本、
# vet、staticcheck、测试、第三方模块与本仓目录依赖方向只许各自清单里的）；
# 再构建 debug 包（Kotlin 编译、资源、dex，含编 zeta-helper），跑单元测试；跑完后已跟踪文件须与开始时一致。
# 快速档使用固定占位版本号避免每提交失效配置缓存，未改动 *.kt/*.kts/scripts/check.sh/scripts/changed-files.sh 时跳过 ktfmt，
# 改动仅含 Kotlin 文件时 ktfmt 只校验改动文件；纯 Android/Gradle/文档改动（不含 *.go）时跳过纯 Go 静态检查，保留全部 Go 测试与跨语言门禁。
# 构建和单元测试在改动全落在它们读不到的路径里时整个跳过（见下面的 gradle_blind）；其余静态检查、依赖与 Go 测试照跑。
# 装到手机和真机上的体验不在此列，见 docs/testing.md 与 docs/manual-checks.md。
set -euo pipefail
self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")
# shellcheck source=scripts/load-gate.sh
source "${self%/*}/../scripts/load-gate.sh"
zeta_load_gate check _ZETA_CHECK_GATED "$self" "$@"
cd "$(dirname "$0")/.."

STATICCHECK="honnef.co/go/tools/cmd/staticcheck@v0.8.2"
KTFMT_VERSION=0.65
KTFMT_JAR_SHA256=aba9753b6ab387926179ab7318ba8e0c33dad483ebc72f633e79522265b15214
TEST_TMPFS=/run/gotest

tracked_state() { git status --porcelain --untracked-files=no && git diff HEAD | git hash-object --stdin; }
before=$(tracked_state)

# shellcheck source=scripts/changed-files.sh
source scripts/changed-files.sh

# Gradle 构建（含编进 assets 与 jniLibs 的 Go 程序）和单元测试都读不到的路径：outside_app 的那些，加上只有设备流程用的。
# 构建读 app/、helper/、client/（zeta-hub 链接它）、hub/（zeta-hub 编进 APK）、gradle/、gradlew、根目录的 *.gradle.kts 与 gradle.properties、LICENSE、release/，
# 经 tools/gradle、tools/java-home、tools/own-scope.sh 启动，版本号由 tools/version.sh 算；单元测试另读 tools/fake-agy/、THIRD_PARTY.md。
# scripts/source-rules.sh 只搜源码文字，每次都跑。本文件不算：它决定 Gradle 怎么起。
# 这些和拿不准的路径都不往这里加：不在这里的一律当作会影响构建。
gradle_blind() {
  outside_app "$1" && return 0
  case $1 in
    scripts/source-rules.sh) ;;
    tools/phone-probes/* | tools/emu | tools/phone-lock | tools/phone-run | tools/devicetest | tools/device-queue.sh | tools/acceptance | tools/install.sh | tools/config.sh | tools/ssh-fixture.sh) ;;
    tools/vd | tools/vdisplay/* | tools/todogate/* | tools/uidlint/* | tools/designsync/* | scripts/uidlint-budget.txt) ;;
    *) return 1 ;;
  esac
}

changed_list=
if [[ ${ZETA_GATE_FULL:-} != 1 ]]; then
  changed_list=$(changed_files) || changed_list=
fi

# 要跑 Gradle 时输出为空；可以跳过时输出这次改动的文件（以顿号分隔）。改动为空或算不出时都要跑。
gradle_skip_reason() {
  local f
  [[ -n $changed_list ]] || return 0
  while IFS= read -r f; do
    gradle_blind "$f" || return 0
  done <<<"$changed_list"
  sort -u <<<"$changed_list" | paste -sd '、'
}
skip_gradle=$(gradle_skip_reason)

# 未改动 Kotlin 文件与检查筛选脚本时，快速档跳过全仓 ktfmt 扫描。
ktfmt_mode() {
  local f saw_kt=0
  [[ -n $changed_list ]] || { printf 'all'; return 0; }
  while IFS= read -r f; do
    case $f in
      scripts/check.sh | scripts/changed-files.sh) printf 'all'; return 0 ;;
      *.kt | *.kts) saw_kt=1 ;;
    esac
  done <<<"$changed_list"
  if ((saw_kt)); then
    printf 'changed'
  else
    printf 'skip'
  fi
}
ktfmt_scope=$(ktfmt_mode)

# 纯 Android/Gradle/文档改动（且不含 *.go）时，快速档跳过纯 Go 静态检查（gofmt/vet/staticcheck/依赖图），
# 仍保留全部 Go 测试、todogate 与 uidlint，兜住跨语言契约与 UI 预算门禁。
go_static_blind() {
  case $1 in
    *.go) return 1 ;;
    app/* | devicetest/* | gradle/* | build.gradle.kts | settings.gradle.kts | gradle.properties | docs/* | *.md) return 0 ;;
    *) return 1 ;;
  esac
}
go_static_skip_reason() {
  local f
  [[ -n $changed_list ]] || return 0
  while IFS= read -r f; do
    go_static_blind "$f" || return 0
  done <<<"$changed_list"
  printf 'skip'
}
skip_go_static=$(go_static_skip_reason)

check_no_python() {
  local py
  py=$(git -c core.quotepath=false ls-files --cached --others --exclude-standard -- '*.py' '*.pyi' '*.pyw')
  if [[ -n $py ]]; then
    printf 'check: 仓里不许有 Python 文件，改用 Go：\n%s\n' "$py" >&2
    return 1
  fi
}
check_no_python

scripts/source-rules.sh

# 轻量并行：把不写同一文件、内存开销可控的检查分批并发跑，并用信号量将同批活跃子进程数限制在 par_max（默认 4），
# 避免单次 check.sh 同时起 15 路 Go 工具链压满 CPU 与 L3 缓存；各自输出落独立临时文件后按登记顺序回放，
# 任一项失败都会等完同批并打印全部输出再退出。Gradle 阶段单独留在后面串行，避免叠加内存峰值。
par_dir=$(mktemp -d)
par_max=${ZETA_CHECK_PAR_MAX:-4}
((par_max < 1)) && par_max=1
mkfifo "$par_dir/sem"
exec 9<>"$par_dir/sem"
for ((_par_i = 0; _par_i < par_max; _par_i++)); do printf '\n' >&9; done
trap 'exec 9>&- 2>/dev/null || true; rm -rf "$par_dir"' EXIT
par_pids=()
par_logs=()

par_start() {
  local log="$par_dir/${#par_pids[@]}.log"
  (
    IFS= read -r -u 9
    trap 'printf "\n" >&9 2>/dev/null || true' EXIT
    ( exec 9>&-; "$@" )
  ) >"$log" 2>&1 &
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

check_go_version() {
  local want have
  if grep -q '^toolchain' "$1/go.mod"; then
    echo "check: $1/go.mod 不应有 toolchain 行，版本只由 go 行固定" >&2
    return 1
  fi
  want=go$(sed -n 's/^go \([0-9][0-9.]*\)$/\1/p' "$1/go.mod")
  have=$(cd "$1" && go env GOVERSION 2>/dev/null || true)
  if [ "$have" != "$want" ]; then
    echo "check: $1 的 Go 工具链是 ${have:-（没有 go）}，与 $1/go.mod 的 $want 不符" >&2
    return 1
  fi
}

check_ktfmt() {
  local java_home jar dir tmp status=1 f
  local kts=()
  if [[ $ktfmt_scope == changed ]]; then
    while IFS= read -r f; do
      case $f in
        *.gen.kt) continue ;;
        *.kt | *.kts)
          if [ -f "$f" ] && [ ! -L "$f" ]; then
            kts+=("$f")
          fi
          ;;
      esac
    done <<<"$changed_list"
  else
    while IFS= read -r -d '' f; do
      if [ -f "$f" ] && [ ! -L "$f" ]; then
        kts+=("$f")
      fi
    done < <(git ls-files -z --cached --others --exclude-standard -- '*.kt' '*.kts' ':(exclude,glob)**/*.gen.kt')
  fi
  [ ${#kts[@]} -gt 0 ] || return 0

  java_home=$(tools/java-home)
  jar="${XDG_CACHE_HOME:-$HOME/.cache}/gate-tools/ktfmt-$KTFMT_VERSION.jar"
  if [ ! -f "$jar" ]; then
    dir=${jar%/*}
    mkdir -p "$dir"
    tmp=$(mktemp "$dir/download.XXXXXX")
    if curl -fsSL --retry 3 -o "$tmp" \
      "https://github.com/facebook/ktfmt/releases/download/v$KTFMT_VERSION/ktfmt-$KTFMT_VERSION-with-dependencies.jar" &&
      echo "$KTFMT_JAR_SHA256  $tmp" | sha256sum -c --quiet - >&2; then
      mv "$tmp" "$jar"
      status=0
    fi
    rm -f "$tmp"
    [ "$status" -eq 0 ] || {
      echo "check: 下载或校验 ktfmt 失败" >&2
      return 1
    }
  fi
  local java_cmd=("$java_home/bin/java")
  if "$java_home/bin/java" --sun-misc-unsafe-memory-access=allow -version >/dev/null 2>&1; then
    java_cmd+=(--sun-misc-unsafe-memory-access=allow)
  fi
  local bad rc=0
  bad=$("${java_cmd[@]}" -jar "$jar" --kotlinlang-style --dry-run --set-exit-if-changed "${kts[@]}") || rc=$?
  if [ -n "$bad" ]; then printf 'ktfmt: 需要重排：\n%s\n' "$bad" >&2; fi
  if [ -n "$bad" ] || [ "$rc" -ne 0 ]; then return 1; fi
}

check_gofmt() {
  local gofmt_bin=$1 f bad rc=0
  local gos=()
  while IFS= read -r -d '' f; do
    if [ -f "$f" ] && [ ! -L "$f" ]; then
      gos+=("$f")
    fi
  done < <(git ls-files -z --cached --others --exclude-standard -- '*.go')
  [ ${#gos[@]} -gt 0 ] || return 0
  bad=$("$gofmt_bin" -l -- "${gos[@]}") || rc=$?
  if [ -n "$bad" ]; then printf 'gofmt: 需要重排：\n%s\n' "$bad" >&2; fi
  if [ -n "$bad" ] || [ "$rc" -ne 0 ]; then return 1; fi
}

check_sh_syntax() {
  local f
  while IFS= read -r -d '' f; do
    if [ -f "$f" ] && [ ! -L "$f" ]; then
      bash -n "$f"
    fi
  done < <(git ls-files -z --cached --others --exclude-standard -- '*.sh' '*.bash')
}

run_go_test_tmpdir() {
  local uid dir
  uid=$(id -u)
  dir="$TEST_TMPFS/$uid"
  local env_args=()
  if [ -d "$TEST_TMPFS" ] && [ ! -L "$dir" ] && { [ -d "$dir" ] || mkdir -m 700 "$dir" 2>/dev/null; } && [ -O "$dir" ]; then
    env_args+=(TMPDIR="$dir")
  fi
  if [ "${GITHUB_ACTIONS:-}" = true ]; then
    env_args+=(GOFLAGS="$(go env GOFLAGS) -count=1")
  fi
  env "${env_args[@]}" "$@"
}

# Go 模块的版本只由仓根 go.mod 的 go 行定；之后用这份工具链的绝对路径。
check_go_version .
go_root=$(go env GOROOT)
if [[ -z $skip_go_static ]]; then
  staticcheck_goproxy="file://$("$go_root/bin/go" env GOMODCACHE)/cache/download,$("$go_root/bin/go" env GOPROXY)"
  main_mod=$(go list -m)
  main_pkgs=(./internal/... ./helper/... ./tools/release/... ./tools/vdisplay/... ./tools/todogate/... ./tools/uidlint/... ./tools/designsync/... ./client/... ./hub/... ./windows/...)
fi

go_test_flags=()
go_test_timeout=5m
if [[ ${ZETA_GATE_FULL:-} == 1 ]]; then
  go_test_flags=(-count=1)
fi

check_version_script() {
  local out count label is_tag extra
  if ! out=$(bash tools/version.sh 2>&1); then
    printf 'check: tools/version.sh 执行失败：\n%s\n' "$out" >&2
    return 1
  fi
  read -r count label is_tag extra <<<"$out"
  if [[ -n $extra || ! $count =~ ^[1-9][0-9]*$ || -z $label || ! $is_tag =~ ^[01]$ ]]; then
    printf 'check: tools/version.sh 输出格式异常：%s\n' "$out" >&2
    return 1
  fi
}

check_catalogs() {
  local out args=(i18n check)
  if [[ ${2:-} == go ]]; then
    args+=(-generated)
  fi
  if ! out=$(go tool mygo "${args[@]}" "$1" 2>&1) || grep -q 'warning:' <<<"$out"; then
    printf 'check: %s 的文字表或取字代码没过核对：\n%s\n' "$1" "$out" >&2
    return 1
  fi
}
check_ktlocales() {
  local out
  if ! out=$(go run ./helper/cmd/ktlocales 2>&1); then
    printf 'check: 手机版的取字代码生成失败：\n%s\n' "$out" >&2
    return 1
  fi
}

# 先并行准备内嵌资产、只读文字表核对及不依赖它们的独立检查，避免空转等待与并发写盘竞争。
par_start tools/assets.sh
if [[ $ktfmt_scope != skip ]]; then
  par_start check_ktfmt
fi
par_start check_catalogs windows go
par_start check_catalogs hub go
par_start check_catalogs helper go
par_start check_catalogs app
par_start check_ktlocales
par_start check_sh_syntax
par_start check_version_script
par_start run_go_test_tmpdir "$go_root/bin/go" test -count=1 -vet=off ./tools/todogate/...
par_start run_go_test_tmpdir "$go_root/bin/go" test -count=1 -vet=off ./tools/uidlint/...
par_start run_go_test_tmpdir "$go_root/bin/go" test -count=1 -vet=off ./tools/designsync/...
par_wait

# 共享测试输入助手 internal/testinput 只许依赖 Go 标准库，零外部模块、零本仓其他目录依赖。
check_testinput_stdlib() {
  local goos got
  for goos in linux windows; do
    got=$(GOOS=$goos GOARCH=amd64 CGO_ENABLED=0 "$go_root/bin/go" list -deps \
      -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./internal/testinput/... |
      sed '/^$/d' | LC_ALL=C sort -u) || return 1
    if [[ $got != "$main_mod/internal/testinput" ]]; then
      printf 'check: internal/testinput（GOOS=%s）只允许依赖 Go 标准库，实际发现非标准库依赖：\n%s\n' "$goos" "$got" >&2
      return 1
    fi
  done
}

check_main_deps() {
  local dir=$1 goos=$2 want got got_prod prod_out list want_deps got_deps status=0
  shift 2
  list="$dir/go-deps-allowlist.txt"
  want_deps=$(mktemp)
  got_deps=$(mktemp)
  if [ -f "$list" ]; then
    grep -E -v '^[[:space:]]*(#|$)' "$list" >"$want_deps" || [ $? -eq 1 ] || status=1
    if [ "$status" -eq 0 ] && ! LC_ALL=C sort -u -c "$want_deps" 2>/dev/null; then
      echo "check: $list 须按字典序排列且不重复" >&2
      status=1
    fi
  fi
  if [ "$status" -eq 0 ] && ! GOOS="$goos" GOARCH=amd64 CGO_ENABLED=0 "$go_root/bin/go" list -deps \
    -f '{{if not .Standard}}{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}{{end}}' "./$dir/..." >"$got_deps"; then
    status=1
  fi
  if [ "$status" -eq 0 ]; then
    sed '/^$/d' "$got_deps" | LC_ALL=C sort -u >"$got_deps.sorted"
    if ! cmp -s "$want_deps" "$got_deps.sorted"; then
      if [ -f "$list" ]; then
        echo "check: 链接的第三方模块与 $list 不符（< 清单，> 实际）：" >&2
        diff "$want_deps" "$got_deps.sorted" >&2 || true
      else
        echo "check: $dir 未设 $list，不应链接第三方模块，实际链接：" >&2
        cat "$got_deps.sorted" >&2
      fi
      status=1
    fi
    rm -f "$got_deps.sorted"
  fi
  rm -f "$want_deps" "$got_deps"
  [ "$status" -eq 0 ] || return 1

  local main_mod_re test_helper_re
  main_mod_re=$(printf '%s' "$main_mod" | sed 's/[][\.|$(){}?+*^]/\\&/g')
  # 仅测试辅助包（非生产构建）允许在非 *_test.go 中直接或间接依赖纯标准库测试包 internal/testinput。
  test_helper_re="^${main_mod_re}/(hub/hubtest|hub/harnesscfg/cfgtest|windows/internal/ui/uitest)(/|$)"

  want=$(printf '%s\n' "$@" | LC_ALL=C sort -u)
  prod_out=$(GOOS=$goos GOARCH=amd64 CGO_ENABLED=0 "$go_root/bin/go" list \
    -f '{{$p := .ImportPath}}{{$p}} {{$p}}{{"\n"}}{{range .Deps}}{{$p}} {{.}}{{"\n"}}{{end}}' "./$dir/...") || return 1
  got_prod=$(TEST_HELPER_RE="$test_helper_re" awk -v prefix="$main_mod/" '
    $1 !~ ENVIRON["TEST_HELPER_RE"] && index($2, prefix) == 1 {
      rest = substr($2, length(prefix) + 1)
      n = split(rest, p, "/")
      if ((p[1] == "tools" || p[1] == "internal") && n >= 2) print p[1] "/" p[2]
      else if (n >= 1) print p[1]
    }
  ' <<<"$prod_out" | LC_ALL=C sort -u)
  if [[ $got_prod != "$want" ]]; then
    printf 'check: %s（非测试生产包，GOOS=%s）链接的本仓目录与预期不符：\n期望：\n%s\n实际：\n%s\n' "$dir" "$goos" "$want" "$got_prod" >&2
    return 1
  fi

  got=$(GOOS=$goos GOARCH=amd64 CGO_ENABLED=0 "$go_root/bin/go" list -deps -test \
    -f '{{with .Module}}{{if .Main}}{{$.ImportPath}}{{end}}{{end}}' "./$dir/..." |
    sed -e 's/ \[.*\]$//' -e 's/\.test$//' -e 's/_test$//' |
    awk -v prefix="$main_mod/" '
      index($0, prefix) == 1 {
        rest = substr($0, length(prefix) + 1)
        if (rest == "internal/testinput") next
        n = split(rest, p, "/")
        if ((p[1] == "tools" || p[1] == "internal") && n >= 2) print p[1] "/" p[2]
        else if (n >= 1) print p[1]
      }
    ' | LC_ALL=C sort -u)
  if [[ $got != "$want" ]]; then
    printf 'check: %s（含测试，GOOS=%s）链接的本仓目录与预期不符：\n期望：\n%s\n实际：\n%s\n' "$dir" "$goos" "$want" "$got" >&2
    return 1
  fi
}

# 界面端（windows/ 含测试）与中枢（hub/ 非测试，不含测试辅助包 hub/hubtest）都不直接导入总线协议 helper/bridgeproto，
# 且传递依赖层面绝不链接 CLI 协议桥接、引擎实现、对话托管、引擎存储、账号与迁移包。
# （共享纯数据结构包 helper/{transcript,prompt,usage} 允许在内部解析 bridgeproto 帧，不视为界面端/中枢违规。）
check_desktop_no_cli_protocol() {
  local main_mod_re
  main_mod_re=$(printf '%s' "$main_mod" | sed 's/[][\.|$(){}?+*^]/\\&/g')
  local forbidden_deps="^${main_mod_re}/helper/(bridgekit|agybridge|codexbridge|conv|host|agystore|codexstore|sessionstore|accounts)(/|$)"
  local forbidden_direct="^${main_mod_re}/helper/bridgeproto(/|$)"
  local out hit fail=0

  out=$(GOOS=windows GOARCH=amd64 CGO_ENABLED=0 "$go_root/bin/go" list -test \
    -f '{{range .Deps}}D {{.}}{{"\n"}}{{end}}{{range .Imports}}I {{.}}{{"\n"}}{{end}}{{range .TestImports}}I {{.}}{{"\n"}}{{end}}{{range .XTestImports}}I {{.}}{{"\n"}}{{end}}' \
    ./windows/...) || return 1
  hit=$(sed -n 's/^D //p' <<<"$out" | sed 's/ \[.*\]$//' | grep -E "$forbidden_deps" | LC_ALL=C sort -u || true)
  if [[ -n $hit ]]; then
    printf 'check: windows/ 不得链接 CLI 协议桥、引擎实现、存储、账号或迁移包（docs/desktop.md）：\n%s\n' "$hit" >&2
    fail=1
  fi
  hit=$(sed -n 's/^I //p' <<<"$out" | grep -E "$forbidden_direct" | LC_ALL=C sort -u || true)
  if [[ -n $hit ]]; then
    printf 'check: windows/ 不得直接导入内部总线包 helper/bridgeproto：\n%s\n' "$hit" >&2
    fail=1
  fi

  local goos hub_exempt="^${main_mod_re}/hub/hubtest(/|$)"
  for goos in linux windows; do
    out=$(GOOS=$goos GOARCH=amd64 CGO_ENABLED=0 "$go_root/bin/go" list \
      -f '{{$p := .ImportPath}}P {{$p}}{{"\n"}}{{range .Deps}}D {{$p}} {{.}}{{"\n"}}{{end}}{{range .Imports}}I {{$p}} {{.}}{{"\n"}}{{end}}' \
      ./hub/...) || return 1
    if ! HUB_EXEMPT_RE="$hub_exempt" awk '$1 == "P" && $2 !~ ENVIRON["HUB_EXEMPT_RE"] { found = 1; exit } END { exit !found }' <<<"$out"; then
      echo "check: hub/（GOOS=$goos）未找到任何非测试包" >&2
      return 1
    fi
    hit=$(HUB_EXEMPT_RE="$hub_exempt" awk '$1 == "D" && $2 !~ ENVIRON["HUB_EXEMPT_RE"] { print $3 }' <<<"$out" | sed 's/ \[.*\]$//' | grep -E "$forbidden_deps" | LC_ALL=C sort -u || true)
    if [[ -n $hit ]]; then
      printf 'check: hub/（非测试，GOOS=%s）不得链接 CLI 协议桥、引擎实现、存储、账号或迁移包：\n%s\n' "$goos" "$hit" >&2
      fail=1
    fi
    hit=$(HUB_EXEMPT_RE="$hub_exempt" awk '$1 == "I" && $2 !~ ENVIRON["HUB_EXEMPT_RE"] { print $3 }' <<<"$out" | grep -E "$forbidden_direct" | LC_ALL=C sort -u || true)
    if [[ -n $hit ]]; then
      printf 'check: hub/（非测试，GOOS=%s）不得直接导入内部总线包 helper/bridgeproto：\n%s\n' "$goos" "$hit" >&2
      fail=1
    fi
  done

  return "$fail"
}

# 重任务先入队以尽快占满并发槽，其余依赖资产与生成文件的检查合并到同一批并行完成。
par_start run_go_test_tmpdir "$go_root/bin/go" test -race ${go_test_flags[@]+"${go_test_flags[@]}"} -timeout="$go_test_timeout" -vet=off ./internal/... ./helper/... ./client/... ./hub/...
par_start run_go_test_tmpdir "$go_root/bin/go" test -race ${go_test_flags[@]+"${go_test_flags[@]}"} -timeout="$go_test_timeout" -vet=off ./tools/release/... ./tools/vdisplay/... ./windows/...
par_start scripts/harness-count.sh --check
if [[ -z $skip_go_static ]]; then
  par_start env GOPROXY="$staticcheck_goproxy" "$go_root/bin/go" run "$STATICCHECK" "${main_pkgs[@]}"
  par_start env GOPROXY="$staticcheck_goproxy" "$go_root/bin/go" run -exec "env GOOS=windows GOARCH=amd64" "$STATICCHECK" ./internal/... ./client/... ./hub/... ./windows/...
  par_start "$go_root/bin/go" vet "${main_pkgs[@]}"
  par_start env GOOS=windows GOARCH=amd64 "$go_root/bin/go" vet ./internal/... ./client/... ./hub/... ./windows/...
  par_start check_gofmt "$go_root/bin/gofmt"
  par_start check_testinput_stdlib
  par_start check_main_deps helper linux helper
  par_start check_main_deps tools/release linux tools/release
  par_start check_main_deps tools/vdisplay linux tools/vdisplay
  par_start check_main_deps client linux client
  par_start check_main_deps client windows client
  par_start check_main_deps hub linux hub client helper
  par_start check_main_deps hub windows hub client helper
  par_start check_main_deps windows windows windows hub client helper
  par_start check_desktop_no_cli_protocol
fi
par_wait

results=app/build/test-results/testDebugUnitTest
if [[ -n $skip_gradle ]]; then
  echo "check: 跳过 Gradle 构建与单元测试（ZETA_GATE_FULL=1 时照跑）：改动只涉及构建和测试读不到的文件：$skip_gradle"
elif [[ ${ZETA_GATE_FULL:-} == 1 ]]; then
  rm -f "$results"/TEST-*.xml
  tools/gradle --console=plain :app:assembleDebug :devicetest:assembleDebug :app:testDebugUnitTest
else
  tools/gradle --console=plain :app:assembleDebug :devicetest:assembleDebug :app:testDebugUnitTest -Pzeta.placeholderVersion=1
fi
if [[ -z $skip_gradle ]]; then
  awk -v dir="$results" '
    FNR == 1 {
      kind = ""
      if (FILENAME ~ /TEST-com\.dzshzx\.zeta\.ui\.AppPagesTest\.xml$/) kind = "app_pages"
      else if (FILENAME ~ /TEST-com\.dzshzx\.zeta\.core\.hub\.HubConversationBridgeTest\.xml$/) kind = "conv_bridge"
    }
    match($0, /<testcase name="[^"]*" classname="[^"]*" time="[0-9.]+"/) {
      n++
      if (kind == "app_pages") app_pages_ran++
      else if (kind == "conv_bridge") conv_bridge_ran++
      split(substr($0, RSTART, RLENGTH), f, "\"")
      if (f[6] + 0 > 30) slow = slow sprintf("  %s.%s：%s 秒\n", f[4], f[2], f[6])
    }
    kind != "" && $0 ~ /^[[:space:]]*<skipped([[:space:]]|\/|>|$)/ {
      guard_skipped++
    }
    END {
      if (n == 0) {
        printf "check: 没读到单元测试的结果（%s），核对不了各用例的用时\n", dir > "/dev/stderr"
        exit 1
      }
      if (slow != "") {
        printf "check: 这些单元测试用例超过 30 秒（先查是不是在白等，见 app/build.gradle.kts 的测试任务）：\n%s", slow > "/dev/stderr"
        exit 1
      }
      if (app_pages_ran == 0 || conv_bridge_ran == 0 || guard_skipped > 0) {
        printf "check: 单元测试里的目标守门套件没有完整跑到：AppPagesTest=%d，HubConversationBridgeTest=%d，跳过=%d\n", app_pages_ran + 0, conv_bridge_ran + 0, guard_skipped + 0 > "/dev/stderr"
        exit 1
      }
    }' "$results"/TEST-*.xml
fi

if [[ "$(tracked_state)" != "$before" ]]; then
  echo "检查改动了已跟踪文件：" >&2
  git status --porcelain --untracked-files=no >&2
  exit 1
fi

echo "check: ok"
