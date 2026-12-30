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
  'createTempDirectory' app/src/test app/src/androidTest ':!app/src/test/kotlin/com/dzshzx/zeta/core/TestDirs.kt'

# Android 上 Process.waitFor(超时) 每 100 ms 才看一次进程结束没有。
ban_code 'Android 上别用 Process.waitFor(超时)（每 100 ms 轮询），改用 Process.exitsWithin（core/ProcessWait.kt）' \
  '\.waitFor\([^)]*,' app/src/main app/src/androidTest devicetest/src

# 正式版和测试版装在同一台手机上，按包名分开的东西（组件名、数据目录、远程主机上的缓存与配置目录）从运行中的包推出来。
ban_code '包名和按包分开的目录别写死，从 AppVariant 取（packageName、linuxName 等）' \
  'com\.dzshzx\.zeta(\.dev)?(["/$]|$)|\.(cache|config)/zeta' app/src/main/kotlin \
  ':!app/src/main/kotlin/com/dzshzx/zeta/core/AppVariant.kt'

# 设备测试等事件不等秒数；kit/Device.kt 的 waitFor 自己按间隔轮询，是唯一可以 sleep 的地方。
ban_code '设备测试别写 Thread.sleep、SystemClock.sleep，改用 waitUntil 或 within 等事件（kit/Device.kt）' \
  '(Thread|SystemClock)\.sleep\(' app/src/androidTest devicetest/src \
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

# 任务文档（docs/task/README.md）按日期起名，完成后直接删除，不设 archive/。
bad=$(files 'docs/task/**' | grep -vxE 'docs/task/README\.md|docs/task/[0-9]{2}-[0-9]{2}-[0-9]{2}-[^/]+\.md' || true)
report '任务文档仅命名为 docs/task/YY-MM-DD-<简短主题>.md（做完直接删除，禁留 archive/）' "$bad"

ban_api 'Android 界面字符串走 Zeta 文字表（Strings / CoreStrings），别用 stringResource' \
  '(^[[:space:]]*import[[:space:]]+androidx\.compose\.ui\.res\.(stringResource|\*)([[:space:]]+as[[:space:]]+[[:alnum:]_]+)?([[:space:]]*(;|//|/\*|$))|(^|[^[:alnum:]_])stringResource([^[:alnum:]_]|$))' app/src/main/kotlin

ban_api '返回键统一走 ui/components/BackHandler.kt（BackHandler / PredictiveBackHandler），别导入或使用 androidx.activity.compose.BackHandler' \
  'androidx\.activity\.compose\.BackHandler([^[:alnum:]_]|$)' app/src

# 颜色定义集中于 ZetaColors.kt 与 StatusTone.kt，业务 UI 零硬编码色白名单。
ban_code '业务 UI 文件别写死 Color(0x...)、argb(0x...) 或 Color.Gray，改用 Miuix 配色或 ui/components/ZetaColors.kt 扩展槽' \
  '(Color\(0[xX]|argb\(0[xX]|Color\.Gray([^[:alnum:]_]|$))' \
  app/src/main/kotlin/com/dzshzx/zeta/ui \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaColors.kt' \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/StatusTone.kt'

# 全应用采用 HyperOS 4.0 轻量半透明实色 + 定向高光描边（零实时模糊），禁绝引入 miuix-glass / miuix-blur / 实时背景录制或已废除的 ClearGlass。
ban_api '禁止引入 miuix-glass / miuix-blur / 实时背景模糊采样或已废除的 ClearGlass，统一走 SolidSurface（零实时模糊）' \
  '(top\.yukonga\.miuix\.kmp\.(glass|blur)\.|miuix-glass|(^|[^[:alnum:]_])(ClearGlass|clearGlass|clearPanelGlass|ClearGlassButton|rememberLayerBackdrop|layerBackdrop|drawBackdrop|PageLayerBackdrop|pageBlurSource|rememberPageBackdrop)([^[:alnum:]_]|$))' \
  app/src/main/kotlin app/build.gradle.kts gradle/libs.versions.toml

ban_code '全应用已在 ZetaTheme.kt 统一启用 Miuix 原生超椭圆，禁止在源码中关闭 LocalSquircleEnabled' \
  '(^|[^[:alnum:]_])LocalSquircleEnabled[[:space:]]+provides[[:space:]]+false([^[:alnum:]_]|$)' \
  app/src/main/kotlin

ban_code '业务代码禁直接调用裸 DisableSelection（会漏清 LocalSelectableBlockRegistry 导致串选），统一改用 DisableTextSelection' \
  '(^|[^[:alnum:]_])DisableSelection([^[:alnum:]_]|$)' \
  app/src/main/kotlin \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/TextSelection.kt'

ban_code '横向滚动区直接裁切、不画左右边缘渐隐（仅保留纵向 overflowFade）' \
  '(\.overflowFade[[:space:]]*\([^)]*Orientation\.Horizontal|(^|[^[:alnum:]_])fadeHorizontalEdge([^[:alnum:]_]|$))' \
  app/src/main/kotlin

ban_code '流式逐字显现走整字素单次裁剪，禁止在 markdown 显现修饰符分配 saveLayer / saveLayerAlpha' \
  '(^|[^[:alnum:]_])saveLayer(Alpha)?([^[:alnum:]_]|$)' \
  app/src/main/kotlin/com/dzshzx/zeta/ui/markdown

ban_code '全仓禁止使用离屏 squircleSurface / squircleClip，改用 squircleBackground / clip(rememberSquircleShape(...)) / rememberSquircleIndication' \
  '(^|[^[:alnum:]_])(squircleSurface|squircleClip)([^[:alnum:]_]|$)' \
  app/src/main/kotlin

ban_api '全仓禁止直接导入离屏 Miuix Card，改用零离屏 ZetaCard' \
  '^[[:space:]]*import[[:space:]]+top\.yukonga\.miuix\.kmp\.basic\.Card([^[:alnum:]_]|$)' \
  app/src/main/kotlin

# ── Android UI Design Token 确定性硬禁令（跨行语义槽棘轮另见 tools/uidlint/） ──

ban_code '业务 UI 文件别直接写死 FontWeight.<名>，改用 ui/components/ZetaFonts.kt 的 ZetaFontWeight 语义字重' \
  '(^|[^[:alnum:]_])FontWeight\.[A-Z]' \
  app/src/main/kotlin/com/dzshzx/zeta/ui \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaFonts.kt'

ban_code '业务 UI 文件别在圆角接口里写死非零 .dp，改用 ui/components/miuix/Surfaces.kt 的 ZetaCorner 阶梯' \
  'RoundedCornerShape\([^)]*[1-9][0-9]*(\.[0-9]+)?\.dp' \
  app/src/main/kotlin/com/dzshzx/zeta/ui \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/Surfaces.kt'

ban_api '分割线统一走 ui/components/miuix/Dividers.kt（默认 0.5dp 发丝线），别直接导入 Miuix 原生 HorizontalDivider / VerticalDivider' \
  'top\.yukonga\.miuix\.kmp\.basic\.(HorizontalDivider|VerticalDivider|\*)([[:space:]]|$|;|\()' \
  app/src/main/kotlin \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/Dividers.kt'

ban_code '业务 UI 文件别写死描边宽度（.border(N.dp) / squircleBorder(N.dp) / strokeWidth = N.dp），改用 ui/components/ZetaSpacing.kt 的 ZetaStroke 阶梯' \
  '(\.(border|squircleBorder)\([[:space:]]*(width[[:space:]]*=[[:space:]]*)?[0-9]+(\.[0-9]+)?\.dp|strokeWidth[[:space:]]*=[[:space:]]*[0-9]+(\.[0-9]+)?\.dp)' \
  app/src/main/kotlin/com/dzshzx/zeta/ui \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaSpacing.kt' \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/Surfaces.kt' \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/Dividers.kt'

ban_code '业务 UI 文件别写死非零 .shadow(n.dp) 或 elevation = n.dp，改用 ui/components/ZetaSizing.kt 的 ZetaElevation' \
  '(\.shadow\([[:space:]]*[1-9][0-9]*(\.[0-9]+)?\.dp|elevation[[:space:]]*=[[:space:]]*[1-9][0-9]*(\.[0-9]+)?\.dp)' \
  app/src/main/kotlin/com/dzshzx/zeta/ui \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/Surfaces.kt' \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaSizing.kt'

report '业务 UI 文件禁止出现小数 .sp 字号或行高（如 11.5.sp），统一收敛至整数 .sp 或 ZetaType' \
  "$(search '[0-9]+\.[0-9]+\.sp' app/src/main/kotlin/com/dzshzx/zeta/ui | code_lines | grep -vE 'letterSpacing[[:space:]]*=' || true)"

ban_code '业务 UI 文件别直接构造 tween/spring/folmeSpring/CubicBezierEasing/FloatSpringSpec/SpringSpec/TweenSpec/keyframes/repeatable（含泛型形式），改用 ui/components/ZetaMotion.kt（滚动条特例除外）' \
  '(^|[^[:alnum:]_])(tween|spring|folmeSpring|CubicBezierEasing|FloatSpringSpec|SpringSpec|TweenSpec|keyframes|repeatable|infiniteRepeatable)(<[^>]+>)?\(' \
  app/src/main/kotlin/com/dzshzx/zeta/ui \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaMotion.kt' \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/components/HorizontalScrollbar.kt'

ban_code '业务 UI 文件别省略显隐/展开过渡的 animationSpec（裸 fadeIn()/fadeOut()/expand*/shrink*/scale* 会退化为默认 spring），改用 ZetaMotion.* 或 InlineTrailingVisibility / FoldEnter' \
  '(^|[^[:alnum:]_])(fadeIn|fadeOut|expandHorizontally|shrinkHorizontally|expandVertically|shrinkVertically|scaleIn|scaleOut)\([[:space:]]*\)' \
  app/src/main/kotlin/com/dzshzx/zeta/ui

check_animate_as_state_spec() {
  local f
  while IFS= read -r -d '' f; do
    [[ -f $f && ! -L $f ]] || continue
    awk -v file="$f" '
      function strip_line_comment(s,    idx) {
        idx = index(s, "//")
        return idx > 0 ? substr(s, 1, idx - 1) : s
      }
      {
        raw = strip_line_comment($0)
        if (!in_call && raw ~ /(^|[^A-Za-z0-9_])animate(Color|Dp|Float|Int|Size)AsState\(/) {
          in_call = 1
          start_line = NR
          buf = ""
          depth = 0
          pos = match(raw, /animate(Color|Dp|Float|Int|Size)AsState\(/)
          chunk = substr(raw, pos)
        } else if (in_call) {
          chunk = raw
        } else {
          next
        }
        buf = buf " " chunk
        for (i = 1; i <= length(chunk); i++) {
          ch = substr(chunk, i, 1)
          if (ch == "(") depth++
          else if (ch == ")") {
            depth--
            if (depth == 0) {
              if (buf !~ /(animationSpec|ZetaMotion\.|Spec\b|snap\()/) {
                printf "%s:%d:%s\n", file, start_line, buf
              }
              in_call = 0
              buf = ""
              break
            }
          }
        }
      }
    ' "$f"
  done < <(git ls-files -z --cached --others --exclude-standard -- 'app/src/main/kotlin/com/dzshzx/zeta/ui/*.kt' 'app/src/main/kotlin/com/dzshzx/zeta/ui/**/*.kt')
}
report '业务 UI 文件别省略 animate*AsState（含多行调用）的 animationSpec（会退化为默认欠阻尼 spring），请显式传 ZetaMotion.*' \
  "$(check_animate_as_state_spec)"

ban_api '业务对话框请走 ConfirmDialog / NoticeDialog / TextInputDialog / PageDialog，别直接裸调 Compose Dialog（全屏媒体、虚拟屏与全屏编辑器除外）' \
  '(^[[:space:]]*import[[:space:]]+androidx\.compose\.ui\.window\.Dialog([^[:alnum:]_]|$))' \
  app/src/main/kotlin/com/dzshzx/zeta/ui \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ImageViewer.kt' \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/chat/AgentDisplayView.kt' \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ComposerFullScreenEditor.kt'

ban_api '开关设置行改用无障碍合标封装 com.dzshzx.zeta.ui.components.miuix.SwitchPreference（ui/components/miuix/InputRows.kt），别直接导入 Miuix 原生 SwitchPreference' \
  '^[[:space:]]*import[[:space:]]+top\.yukonga\.miuix\.kmp\.preference\.(SwitchPreference|\*)([[:space:]]+as[[:space:]]+[[:alnum:]_]+)?([[:space:]]*(;|//|/\*|$))' app/src/main/kotlin

# 换主题时 Miuix 就地修改同一个 colorScheme 对象，remember(colorScheme) 或局部别名 remember(colors) 会拿到旧颜色。
ban_code '别用 remember(colorScheme) 或局部别名 remember(colors/scheme)（换主题就地修改同一对象会缓存旧色），按具体颜色值做键' \
  'remember\(([^)]*[^[:alnum:]_])?(colorScheme|colors|scheme)([[:space:]]*[,)]|$)' app/src/main/kotlin

# 聊天底栏的 IME 安全区与焦点守卫统一收口于 ChatBottomBar / ImeFocusGuard / ComposerFullScreenEditor，避免子面板私自叠扣键盘或分散读 IME。
ban_api 'ui/chat 下禁止私自读取/导入 Compose IME 或 safeDrawing inset（含 barSafeWithImeInsets），请由 ChatBottomAwareLayout 扣顶栏、ChatBottomBar 统一扣安全区与键盘后沿 Constraints 下传（仅 ChatBottomBar / ImeFocusGuard / ComposerFullScreenEditor 豁免）' \
  '(androidx\.compose\.foundation\.layout\.(ime|imeAnimationTarget|isImeVisible|imePadding|safeDrawing)([^[:alnum:]_]|$)|WindowInsets(\.Companion)?\.(ime|imeAnimationTarget|isImeVisible|safeDrawing)([^[:alnum:]_]|$)|(^|[^[:alnum:]_])(imePadding|barSafeWithImeInsets)\()' \
  app/src/main/kotlin/com/dzshzx/zeta/ui/chat \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ChatBottomBar.kt' \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ImeFocusGuard.kt' \
  ':!app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ComposerFullScreenEditor.kt'

# 仅允许非小米 Android 16+ 适配层（core/LiveUpdateAdapter.kt，经 NotificationTrackPolicy 隔离 HyperOS）调用；HyperOS 前台通知栏调用它会空白并覆盖 miui.focus.* 参数。
ban_code '除 core/LiveUpdateAdapter.kt（经 NotificationTrackPolicy 隔离非 HyperOS）外，别调 setRequestPromotedOngoing（HyperOS 前台通知栏会空白并覆盖 miui.focus.* 参数）' \
  'setRequestPromotedOngoing' app/src/main/kotlin \
  ':!app/src/main/kotlin/com/dzshzx/zeta/core/LiveUpdateAdapter.kt'

# Windows 端界面测试经 uitest/tester 建 ui.Tester，它先固定 Linux 上排字用的字体（原因见该包文档）。
ban_code '界面测试用 tester.New / tester.NewWith（windows/internal/ui/uitest/tester）建 Tester，别直接调 ui.NewTester：要先固定排字用的字体' \
  'ui\.NewTester(With)?\(' windows ':!windows/internal/ui/uitest/tester'

# ── 去 Claude 运行时静态防回潮禁令（仅保留历史只读夹具白名单例外） ──

# 1. 禁绝已移除的遗留包名、协议/工具符号与假 Claude 替身引用。
ban_api '禁止回潮已移除的遗留 Claude 包/符号/替身（claudecfg/claudeswitch/claudestore/cc-socks/cc-plugin-diff/remoteClaude/forClaude/fake-claude/FakeClaude/FAKE_CLAUDE_PHONE_BIN）' \
  '(^|[^[:alnum:]_])(claudecfg|claudeswitch|claudestore|cc-socks|cc-plugin-diff|remoteClaude|forClaude|fake-claude|FakeClaude|FAKE_CLAUDE_PHONE_BIN)([^[:alnum:]_]|$)' \
  helper hub windows client app devicetest tools .github \
  ':!*/testdata/*'

# 2. 禁绝运行时 NormalizeHarness 与 HarnessClaude 回退符号。
ban_api '运行时禁止使用已废弃的 NormalizeHarness 或 HarnessClaude，统一用严格 fail-closed ParseHarness / Lookup 与显式 harness' \
  '(^|[^[:alnum:]_])(NormalizeHarness|HarnessClaude)([^[:alnum:]_]|$)' \
  helper hub windows client app devicetest tools .github

# 3. 禁绝在测试代码中使用 ~/.claude/ 或 .claude/ 路径（仅历史只读夹具例外）。
ban_code '测试代码禁止使用 .claude/ 路径，请改用 Antigravity / Codex 原生目录或 fake-agy 夹具' \
  '(^|[^[:alnum:]_])\.claude/' \
  app/src/test app/src/androidTest devicetest/src tools 'helper/*_test.go' 'hub/*_test.go' 'windows/*_test.go' 'client/*_test.go' \
  ':!*/testdata/*'

# 4. 禁绝 Kotlin 测试里未登记的 @Ignore / Assume.* / AssumptionViolatedException（缺失环境须显式失败而非静默跳过）。
ban_api 'Kotlin 测试禁止未登记的 @Ignore / Assume.* / AssumptionViolatedException，缺失前置条件应直接失败' \
  '(@Ignore([^[:alnum:]_]|$)|(^|[^[:alnum:]_])Assume\.[[:alnum:]_]+|org\.junit\.Assume([^[:alnum:]_]|$)|AssumptionViolatedException)' \
  app/src/test app/src/androidTest devicetest/src

# ── 多语言孤立词条守门（四份文字表在各自消费域内零引用即报错，防止大重构残留死词条） ──

check_orphan_i18n() {
  local catalog=$1 f
  shift
  local src_files=()
  while IFS= read -r -d '' f; do
    [[ -f $f && ! -L $f ]] || continue
    src_files+=("$f")
  done < <(git ls-files -z --cached --others --exclude-standard -- "$@")
  [ ${#src_files[@]} -gt 0 ] || return 0
  printf '%s\0' "${src_files[@]}" | xargs -0 cat -- | awk -v cat_file="$catalog" '
    BEGIN {
      while ((getline line < cat_file) > 0) {
        if (line ~ /^  "[^@"][^"]*":/) {
          k = line
          sub(/^  "/, "", k)
          sub(/":.*/, "", k)
          need[k] = 1
          p = toupper(substr(k, 1, 1)) substr(k, 2)
          pascal[p] = k
        }
      }
      close(cat_file)
      FS = "[^A-Za-z0-9_]+"
    }
    {
      for (i = 1; i <= NF; i++) {
        tok = $i
        if (tok in need) delete need[tok]
        if (tok in pascal) delete need[pascal[tok]]
      }
    }
    END {
      for (k in need) print cat_file ":" k
    }
  ' | LC_ALL=C sort
}

orphan_i18n=$(
  check_orphan_i18n app/src/main/locales/zh-Hans.json \
    'app/src/*.kt' 'app/src/*.kts' 'app/src/*.xml' 'devicetest/src/*.kt' \
    ':!app/src/main/kotlin/com/dzshzx/zeta/i18n/*.gen.kt'
  check_orphan_i18n helper/locales/zh-Hans.json \
    'helper/*.go' 'helper/*.json' 'hub/*.go' 'client/*.go' 'windows/*.go' \
    'app/src/*.kt' 'app/src/*.kts' 'app/src/*.xml' 'devicetest/src/*.kt' \
    ':!**/catalog_gen.go' ':!app/src/main/kotlin/com/dzshzx/zeta/i18n/*.gen.kt' \
    ':!helper/locales/*.json' ':!hub/locales/*.json' ':!windows/internal/locales/*.json'
  check_orphan_i18n hub/locales/zh-Hans.json \
    'hub/*.go' 'windows/*.go' 'client/*.go' 'app/src/*.kt' \
    ':!**/catalog_gen.go' ':!app/src/main/kotlin/com/dzshzx/zeta/i18n/*.gen.kt'
  check_orphan_i18n windows/internal/locales/zh-Hans.json \
    'windows/*.go' \
    ':!**/catalog_gen.go'
)
report '多语言文字表禁止残留孤立词条（删除无引用键并重跑 mygo generate / ktlocales）' "$orphan_i18n"

exit "$fail"
