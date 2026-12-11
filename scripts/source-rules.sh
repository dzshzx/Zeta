#!/usr/bin/env bash
# 按源码文字查的禁用写法与命名规定，由 scripts/check.sh 调用，也可单独跑：scripts/source-rules.sh
# 查受跟踪的文件和未被忽略的新文件；每条规则有命中就打印规则的说明与前几处命中，全部查完后非零退出。
set -euo pipefail
cd "$(dirname "$0")/.."

fail=0
# report <说明> <命中>：命中非空时记一次失败。说明写违反了什么、该怎么改。
report() {
  [[ -n $2 ]] || return 0
  printf 'gate: %s\n%s\n' "$1" "$(head -5 <<<"$2")" >&2
  fail=1
}
# search <正则> <pathspec...>：命中的「文件:行号:内容」
search() {
  local re=$1
  shift
  git grep -nE --untracked -e "$re" -- "$@" || true
}
# 去掉注释（//、/*、KDoc 的 *）和 package、import 行
code_lines() { grep -vE '^[^:]+:[0-9]+:[[:space:]]*(//|/?\*|package |import )' || true; }
# 只去掉注释和 package 行，保留 import 行（防 import ... as Alias 绕过禁用 API 检查）
non_comment_lines() { grep -vE '^[^:]+:[0-9]+:[[:space:]]*(//|/?\*|package )' || true; }
ban_code() {
  local msg=$1 re=$2
  shift 2
  report "$msg" "$(search "$re" "$@" | code_lines)"
}
ban_api() {
  local msg=$1 re=$2
  shift 2
  report "$msg" "$(search "$re" "$@" | non_comment_lines)"
}
files() { git ls-files --cached --others --exclude-standard -- "$@"; }

# 单元测试的临时目录统一由 TestDirs.kt（TestDir Rule 或 withTestDir）建和删，保证收尾前先结束用着目录的进程。
ban_api '单元测试别直接调 createTempDirectory，改用 TestDirs.kt 的 TestDir Rule 或 withTestDir' \
  'createTempDirectory' app/src/test ':!app/src/test/kotlin/com/dzshzx/zeta/core/TestDirs.kt'

# Android 上 Process.waitFor(超时) 每 100 ms 才看一次进程结束没有。
ban_code 'Android 上别用 Process.waitFor(超时)（每 100 ms 轮询），改用 Process.exitsWithin（core/ProcessWait.kt）' \
  '\.waitFor\([^)]*,' app/src/main devicetest/src

# 正式版和测试版装在同一台手机上，按包名分开的东西（组件名、数据目录、Linux 里的目录）从运行中的包推出来。
ban_code '包名和按包分开的目录别写死，从 AppVariant 取（packageName、linuxName 等）' \
  'com\.dzshzx\.zeta(\.dev)?(["/$]|$)|\.(cache|config)/zeta' app/src/main/kotlin \
  ':!app/src/main/kotlin/com/dzshzx/zeta/core/AppVariant.kt'

# 设备测试等事件不等秒数；kit/Device.kt 的 waitFor 自己按间隔轮询，是唯一可以 sleep 的地方。
ban_code '设备测试别写 Thread.sleep、SystemClock.sleep，改用 waitUntil 或 within 等事件（kit/Device.kt）' \
  '(Thread|SystemClock)\.sleep\(' devicetest/src \
  ':!devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/kit/Device.kt'

# 设备测试的类：一个文件一个测试类，类名以 Test 结尾（tools/acceptance 按类名挑项），都挂 ZetaRule（干净状态与失败现场）。
devicetest_dir=devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest
bad=
while IFS= read -r f; do
  [[ $f == "$devicetest_dir"/*/* ]] && continue
  if [[ $f != *Test.kt ]]; then
    bad+="$f：文件名不以 Test.kt 结尾"$'\n'
  elif ! grep -q '@get:Rule val zeta = ZetaRule(' "$f"; then
    bad+="$f：没挂 ZetaRule"$'\n'
  fi
done < <(files "$devicetest_dir/*.kt")
report '设备测试类放 devicetest/ 下、类名以 Test 结尾，并挂 @get:Rule val zeta = ZetaRule()' "${bad%$'\n'}"

# 任务文档（docs/task/README.md）按日期起名，看板和归档按文件名排序。
bad=$(files 'docs/task/*.md' | grep -vxE 'docs/task/README\.md|docs/task/(archive/)?[0-9]{2}-[0-9]{2}-[0-9]{2}-[^/]+\.md' || true)
report '任务文档命名为 docs/task/YY-MM-DD-<简短主题>.md（归档在 archive/ 下同名）' "$bad"

# Android 界面字符串走 Zeta 文字表（Strings / CoreStrings），不用 Compose stringResource。
ban_api 'Android 界面字符串走 Zeta 文字表（Strings / CoreStrings），别用 stringResource' \
  '(^[[:space:]]*import[[:space:]]+androidx\.compose\.ui\.res\.(stringResource|\*)([[:space:]]+as[[:space:]]+[[:alnum:]_]+)?([[:space:]]*(;|//|/\*|$))|(^|[^[:alnum:]_])stringResource([^[:alnum:]_]|$))' app/src/main/kotlin

# 业务 UI 文件不写死 Color(0x...)，扩展颜色槽放 ZetaColors.kt / StatusTone.kt / ClearGlass.kt。
ban_code '业务 UI 文件别写死 Color(0x...)，改用 Miuix 配色或 ui/components/ZetaColors.kt 扩展槽' \
  'Color\(0x' app/src/main/kotlin/com/dzshzx/zeta/ui \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaColors.kt' \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/StatusTone.kt' \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/ClearGlass.kt'

# 按钮用 ButtonBar / ActionPill / LinkText，不直接用 Miuix TextButton。
ban_api '别直接用 Miuix TextButton，改用 ButtonBar / ActionPill / LinkText' \
  '(^[[:space:]]*import[[:space:]]+top\.yukonga\.miuix\.kmp\.basic\.(TextButton|\*)([[:space:]]+as[[:space:]]+[[:alnum:]_]+)?([[:space:]]*(;|//|/\*|$))|(^|[^[:alnum:]_])TextButton([^[:alnum:]_]|$))' app/src/main/kotlin

# 业务对话框用 ConfirmDialog / NoticeDialog / TextInputDialog，不直接裸调 PageDialog。
ban_code '业务对话框改用 ConfirmDialog / NoticeDialog / TextInputDialog，别直接裸调 PageDialog' \
  '(^|[^[:alnum:]_])PageDialog([^[:alnum:]_]|$)' app/src/main/kotlin/com/dzshzx/zeta/ui \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/'

# 换主题时 Miuix 就地修改同一个 colorScheme 对象，remember(colorScheme) 会拿到旧颜色。
ban_code '别用 remember(colorScheme)（换主题就地修改同一对象会缓存旧色），按具体颜色值做键' \
  'remember\([^)]*[^[:alnum:]_]colorScheme([[:space:]]*[,)]|$)|remember\(colorScheme([[:space:]]*[,)]|$)' app/src/main/kotlin

# 启用 Android 16 promoted ongoing 会导致 HyperOS 前台通知栏空白并覆盖焦点参数。
ban_code '别调 setRequestPromotedOngoing（HyperOS 前台通知栏会空白并覆盖 miui.focus.* 参数）' \
  'setRequestPromotedOngoing' app/src/main/kotlin

# Claude Code 隐藏参数 --resume-session-at 不写裁剪标记，回退统一用 rewind_conversation。
ban_code '别用 --resume-session-at（不写裁剪标记），回退对话统一走 rewind_conversation' \
  '--resume-session-at' helper

# Windows 端界面测试在 Linux 上的排版与机器无关：建 ui.Tester 的测试包都先固定字体。没固定时本机读用户字体配置、
# 每晚 CI 用空 HOME 读系统默认，行高不同，TestComposerDockTrayFullLoadGeometry 曾因此只在 CI 上失败。
unpinned=$(git grep -lE --untracked 'ui\.NewTester(With)?\(' -- 'windows/*_test.go' | xargs -r -n1 dirname | sort -u |
  while read -r dir; do grep -qs 'uifonts\.Pin()' "$dir"/*_test.go || echo "$dir"; done)
report '建 ui.Tester 的测试包要在 TestMain 开头调 uifonts.Pin()，固定 Linux 上排字用的字体（windows/internal/ui/uitest/uifonts）' "$unpinned"

exit "$fail"
