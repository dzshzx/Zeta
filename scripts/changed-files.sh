# shellcheck shell=bash
# 由 scripts/check.sh 和 tools/acceptance 引入：两处都按这次改动涉及的文件决定跑哪些检查。

# 这次要合入的改动涉及的文件，一行一个：相对 origin/master 分叉点的全部改动（已提交、未提交的都算，改名记新旧两个），
# 加上未跟踪、未忽略的新文件。wt check 先把分支变基到刚拉取的 origin/master 上再跑检查，分叉点就是它；
# 在 master 自己的提交上（CI、release.yml）分叉点是 HEAD，没有未提交的改动时输出为空。
# 不在 git 仓里、没有 origin/master、git 出错时失败。
changed_files() {
  local base
  base=$(git merge-base HEAD refs/remotes/origin/master 2>/dev/null) || return 1
  git -c core.quotePath=false diff --name-only --no-renames "$base" -- &&
    git -c core.quotePath=false ls-files --others --exclude-standard
}

# outside_app <路径>：这个路径进不了测试版，构建、单元测试和设备脚本也都不读它：仓的说明与文档、CI 配置、别的端、
# 发版工具和截图工具。合入前检查和成套验收都先问它，各自另外读不到的路径再各自列。拿不准的不往这里加。
outside_app() {
  case $1 in
    AGENTS.md | README.md | CONTRIBUTING.md | SECURITY.md | TODO.md | docs/*) ;;
    .github/* | .gitignore | .gitleaks-test-values.toml) ;;
    windows/* | ios/*) ;;
    tools/release/* | tools/shots) ;;
    *) return 1 ;;
  esac
}
