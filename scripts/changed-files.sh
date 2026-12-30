# shellcheck shell=bash
# 由 scripts/check.sh 和 tools/acceptance 引入：两处都按这次改动涉及的文件决定跑哪些检查。

# 这次要合入的改动涉及的文件，一行一个：相对 origin/master 分叉点的全部改动（已提交、未提交的都算，改名记新旧两个），
# 加上未跟踪、未忽略的新文件。wt land 先把分支变基到刚拉取的 origin/master 上再跑检查，分叉点就是它；
# 在 master 自己的提交上（CI、release.yml）分叉点是 HEAD，没有未提交的改动时输出为空。
# 不在 git 仓里、没有 origin/master、git 出错时失败。
changed_files() {
  local base
  base=$(git merge-base HEAD refs/remotes/origin/master 2>/dev/null) || return 1
  git -c core.quotePath=false diff --name-only --no-renames "$base" -- &&
    git -c core.quotePath=false ls-files --others --exclude-standard
}

# outside_app <路径>：这个路径进不了测试版，构建、单元测试和设备脚本也都不读它：仓的说明与文档、CI 配置、别的端、
# 发版工具。合入前检查和成套验收都先问它，各自另外读不到的路径再各自列。拿不准的不往这里加。
outside_app() {
  case $1 in
    AGENTS.md | README.md | CONTRIBUTING.md | SECURITY.md | TODO.md | docs/*) ;;
    .agents/* | .github/* | .gitignore | .gitleaks-test-values.toml) ;;
    windows/*) ;;
    tools/release/*) ;;
    *) return 1 ;;
  esac
}

gradle_blind() {
  outside_app "$1" && return 0
  case $1 in
    scripts/source-rules.sh | scripts/uidlint-budget.txt | scripts/harness-count.sh | scripts/harness-budget.txt) ;;
    tools/assets.sh | tools/phone-probes/* | tools/emu | tools/phone-lock | tools/phone-run | tools/devicetest | tools/device-queue.sh | tools/acceptance | tools/install.sh | tools/config.sh | tools/ssh-fixture.sh) ;;
    tools/vd | tools/vdisplay/* | tools/todogate/* | tools/uidlint/* | tools/designsync/*) ;;
    *_test.go | internal/testinput/* | hub/hubtest/* | hub/testasset/* | hub/harnesscfg/cfgtest/* | client/sshtest/* | helper/hosttest/* | helper/tests/contract/agy/* | helper/tests/contract/harness/*) ;;
    *) return 1 ;;
  esac
}

core_go_blind() {
  case $1 in
    devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/HelperInstallTest.kt) return 1 ;;
    AGENTS.md | README.md | CONTRIBUTING.md | SECURITY.md | TODO.md | THIRD_PARTY.md | docs/*) ;;
    .agents/* | .github/* | .gitignore | .gitleaks-test-values.toml) ;;
    app/* | devicetest/* | gradle/* | gradlew | build.gradle.kts | settings.gradle.kts | gradle.properties | tools/gradle | tools/java-home | tools/own-scope.sh) ;;
    windows/*) ;;
    scripts/source-rules.sh | scripts/uidlint-budget.txt | scripts/harness-count.sh | scripts/harness-budget.txt) ;;
    tools/release/* | tools/vd | tools/vdisplay/* | tools/todogate/* | tools/uidlint/* | tools/designsync/*) ;;
    tools/phone-probes/* | tools/emu | tools/phone-lock | tools/phone-run | tools/devicetest | tools/device-queue.sh | tools/acceptance | tools/install.sh | tools/config.sh | tools/ssh-fixture.sh) ;;
    *) return 1 ;;
  esac
}

windows_go_blind() {
  case $1 in
    app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/ZetaIcons.kt) return 1 ;;
    AGENTS.md | README.md | CONTRIBUTING.md | SECURITY.md | TODO.md | THIRD_PARTY.md | docs/*) ;;
    .agents/* | .github/* | .gitignore | .gitleaks-test-values.toml) ;;
    app/* | devicetest/* | gradle/* | gradlew | build.gradle.kts | settings.gradle.kts | gradle.properties | tools/gradle | tools/java-home | tools/own-scope.sh) ;;
    scripts/source-rules.sh | scripts/uidlint-budget.txt | scripts/harness-count.sh | scripts/harness-budget.txt) ;;
    tools/release/* | tools/vd | tools/vdisplay/* | tools/todogate/* | tools/uidlint/* | tools/designsync/*) ;;
    tools/phone-probes/* | tools/emu | tools/phone-lock | tools/phone-run | tools/devicetest | tools/device-queue.sh | tools/acceptance | tools/install.sh | tools/config.sh | tools/ssh-fixture.sh) ;;
    helper/*_test.go | hub/*_test.go | client/*_test.go | internal/*_test.go | helper/hosttest/* | helper/tests/contract/agy/* | helper/tests/contract/harness/*) ;;
    *) return 1 ;;
  esac
}

go_static_blind() {
  case $1 in
    *.go) return 1 ;;
    app/* | devicetest/* | gradle/* | gradlew | build.gradle.kts | settings.gradle.kts | gradle.properties | docs/* | *.md | .agents/*) return 0 ;;
    *) return 1 ;;
  esac
}
