//go:build !no_embed_assets

package helperbin

import "embed"

//go:embed gen
var files embed.FS

func readFallback(name string) ([]byte, error) {
	return files.ReadFile("gen/" + name)
}
