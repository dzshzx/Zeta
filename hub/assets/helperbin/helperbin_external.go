//go:build no_embed_assets

package helperbin

import "fmt"

func readFallback(name string) ([]byte, error) {
	return nil, fmt.Errorf("helperbin: %s 未配置外部路径（当前为 no_embed_assets 构建）", name)
}
