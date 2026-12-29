#!/bin/bash
# 在当前版本的临时副本里补齐 WebView2 退出清理。打包和 Windows 原生预览测试共用。
# createEnvironmentWith 为默认环境加了一次引用。等进程开始卸载 DLL 才释放，会让输入法在退出时访问失效的句柄。
set -euo pipefail

module=github.com/egoist/mygo
version=$(go list -m -f '{{if not .Replace}}{{.Version}}{{end}}' "$module")
if [[ -z $version ]]; then
  exec "$@"
fi
if [[ $version != v1.0.0-beta.18 ]]; then
  echo "with-mygo.sh: mygo 版本已变为 $version（当前补丁仅核对过 v1.0.0-beta.18），请检查新版本 internal/windows/app.go 的 Exiting() 是否已释放 b.env，再更新补丁" >&2
  exit 1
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
@@ -454,6 +454,8 @@
 	b.postMu.Lock()
 	b.appHwnd = 0
 	b.postMu.Unlock()
+	release(b.env)
+	b.env = 0
 }
 
 // ownClass reports whether hwnd is of one of the window classes that
PATCH

cp "$root/go.mod" "$work/build.mod"
cp "$root/go.sum" "$work/build.sum"
go mod edit -modfile="$work/build.mod" -replace="$module=$work/mygo"
GOFLAGS="$(go env GOFLAGS) '-modfile=$work/build.mod'" "$@"
