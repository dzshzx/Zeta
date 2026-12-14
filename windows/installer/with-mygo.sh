#!/bin/bash
# 在当前版本的临时副本里补齐 WebView2 退出清理。打包和 Windows 原生预览测试共用。
# createEnvironmentWith 为默认环境加了一次引用。等进程开始卸载 DLL 才释放，会让输入法在退出时访问失效的句柄。
set -euo pipefail

module=github.com/egoist/mygo
version=$(go list -m -f '{{if not .Replace}}{{.Version}}{{end}}' "$module")
if [[ $version != v1.0.0-beta.13 ]]; then
  exec "$@"
fi

go mod download "$module"
src=$(go list -m -f '{{.Dir}}' "$module")
root=$(dirname "$(go env GOMOD)")
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cp -R --no-preserve=mode "$src" "$work/mygo"
patch --silent --fuzz=0 -d "$work/mygo" -p1 <<'PATCH'
--- a/internal/windows/app.go
+++ b/internal/windows/app.go
@@ -397,2 +397,4 @@ func (b *Backend) Exiting() {
-	b.appHwnd = 0
+	b.appHwnd = 0
+	release(b.env)
+	b.env = 0
 }
PATCH

cp "$root/go.mod" "$work/build.mod"
cp "$root/go.sum" "$work/build.sum"
go mod edit -modfile="$work/build.mod" -replace="$module=$work/mygo"
GOFLAGS="$(go env GOFLAGS) '-modfile=$work/build.mod'" "$@"
