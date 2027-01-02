package agystore

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// SavedImage 是 Zeta 为 agy 会话保存的一张用户上传图片记录（存于 brain/<id>/.zeta_images.json）。
type SavedImage struct {
	Turn      int    `json:"turn"`
	File      string `json:"file"`
	MediaType string `json:"mediaType"`
}

// ReadUserImages 读取 brain/<id>/.zeta_images.json 里的用户图片索引；不存在时返回 nil。
func ReadUserImages(agyDir, id string) []SavedImage {
	if !IsSessionID(id) {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(agyDir, "brain", id, ".zeta_images.json"))
	if err != nil {
		return nil
	}
	var list []SavedImage
	if json.Unmarshal(data, &list) != nil {
		return nil
	}
	return list
}

// ReadSavedImage 按 "agy:<filename>" 引用从 brain/<id>/.zeta_images/ 读取图片（base64）。
func ReadSavedImage(agyDir, id, ref string) (mediaType, data string, err error) {
	name, ok := strings.CutPrefix(ref, "agy:")
	if !ok {
		return "", "", errors.New("bad agy image ref")
	}
	p, _, err := sessionFileIn(filepath.Join(agyDir, "brain", id, ".zeta_images"), id, name)
	if err != nil {
		return "", "", err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return "", "", err
	}
	mt := cmp.Or(sessionproto.ImageMimeByExt(name), "image/png")
	for _, entry := range ReadUserImages(agyDir, id) {
		if entry.File == name && entry.MediaType != "" {
			mt = entry.MediaType
			break
		}
	}
	return mt, base64.StdEncoding.EncodeToString(raw), nil
}
