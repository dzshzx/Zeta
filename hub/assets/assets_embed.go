//go:build !no_embed_assets

package assets

import "embed"

//go:embed gen/licenses gen/ratex
var files embed.FS

//go:embed gen/fonts/ZetaSC-VF.ttc
var zetaFontData []byte

func IsEmbedded() bool { return true }

func readFallback(name string) ([]byte, error) {
	if name == "fonts/ZetaSC-VF.ttc" {
		return zetaFontData, nil
	}
	return files.ReadFile("gen/" + name)
}
