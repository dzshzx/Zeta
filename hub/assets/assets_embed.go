//go:build !no_embed_assets

package assets

import "embed"

//go:embed gen/licenses gen/ratex
var files embed.FS

//go:embed gen/fonts/MiSansVF.ttf
var misansFontData []byte

func IsEmbedded() bool { return true }

func readFallback(name string) ([]byte, error) {
	if name == "fonts/MiSansVF.ttf" {
		return misansFontData, nil
	}
	return files.ReadFile("gen/" + name)
}
