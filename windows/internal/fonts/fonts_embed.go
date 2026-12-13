//go:build !no_embed_assets

package fonts

import _ "embed"

//go:embed gen/MiSansVF.ttf
var misansFontData []byte

func isEmbedded() bool { return true }
