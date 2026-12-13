//go:build no_embed_assets

package fonts

var misansFontData []byte

func isEmbedded() bool { return false }
