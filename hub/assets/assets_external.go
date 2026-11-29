//go:build no_embed_assets

package assets

import "fmt"

// IsEmbedded 报告当前构建是否内嵌了 gen/ 资产（no_embed_assets 构建恒为 false）。
func IsEmbedded() bool { return false }

func readFallback(name string) ([]byte, error) {
	return nil, fmt.Errorf("assets: %s 未配置外部路径（当前为 no_embed_assets 构建）", name)
}
