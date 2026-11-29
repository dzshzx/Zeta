//go:build !no_embed_assets

package assets

import "embed"

//go:embed gen
var files embed.FS

// IsEmbedded 报告当前构建是否内嵌了 gen/ 资产。
func IsEmbedded() bool { return true }

func readFallback(name string) ([]byte, error) {
	return files.ReadFile("gen/" + name)
}
