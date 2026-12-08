// Package helperbin 内嵌要分发到远程主机上的 zeta-helper（linux arm64、amd64 两份）。
// 独立于 hub/assets，避免修改 helper/ 导致仅依赖 ratex/licenses 的下游包测试缓存整体失效。
package helperbin

import "github.com/dzshzx/Zeta/hub/assets"

// Read 读取 gen 下的相对路径（如 "zeta-helper/linux-amd64"），优先使用 assets.SetFile 与 assets.SetExternalDir 的外部覆盖，
// 未命中时回退到当前构建的内嵌资源（no_embed_assets 构建返回错误）。
func Read(name string) ([]byte, error) {
	return assets.ReadWith(name, readFallback)
}
