//go:build !no_embed_assets

package assets

import "embed"

//go:embed gen
var files embed.FS

func IsEmbedded() bool { return true }

func readFallback(name string) ([]byte, error) {
	return files.ReadFile("gen/" + name)
}
