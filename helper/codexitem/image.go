package codexitem

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const maxImageBytes = 8 * 1024 * 1024

// Image 是步骤带的一张图：要么是数据（Data 为 base64），要么是本机文件 Path。
type Image struct {
	MediaType string
	Data      string
	Path      string
}

// ParseDataURL 读 data:image/…;base64,… 写法的图片。
func ParseDataURL(s string) (Image, bool) {
	rest, ok := strings.CutPrefix(s, "data:")
	if !ok {
		return Image{}, false
	}
	mediaType, data, ok := strings.Cut(rest, ";base64,")
	return Image{MediaType: mediaType, Data: data}, ok
}

// Usable 报告图片现在能不能取到：给的是文件时要求是认得的图片格式、还在、不超过 8 MB。
func (im Image) Usable() bool {
	if im.Path == "" {
		return im.Data != ""
	}
	if sessionproto.ImageMimeByExt(im.Path) == "" {
		return false
	}
	fi, err := os.Stat(im.Path)
	return err == nil && fi.Mode().IsRegular() && fi.Size() > 0 && fi.Size() <= maxImageBytes
}

// Load 取出图片的格式和 base64 数据。
func (im Image) Load() (mediaType, data string, ok bool) {
	if !im.Usable() {
		return "", "", false
	}
	if im.Path == "" {
		return im.MediaType, im.Data, true
	}
	b, err := os.ReadFile(im.Path)
	if err != nil {
		return "", "", false
	}
	return sessionproto.ImageMimeByExt(im.Path), base64.StdEncoding.EncodeToString(b), true
}

// CountImages 数内容块 content 里有几张图片，和 ParseOutput 给的一一对应；只看开头，不把图片数据解出来。
func CountImages(content json.RawMessage) int {
	var blocks []struct {
		ImageURL imageProbe `json:"image_url"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return 0
	}
	n := 0
	for _, b := range blocks {
		if b.ImageURL {
			n++
		}
	}
	return n
}

// imageProbe 报告一个字段是不是带数据的图片地址。
type imageProbe bool

func (p *imageProbe) UnmarshalJSON(raw []byte) error {
	head := raw[:min(len(raw), 64)]
	*p = imageProbe(bytes.HasPrefix(head, []byte(`"data:`)) && bytes.Contains(head, []byte(";base64,")))
	return nil
}
