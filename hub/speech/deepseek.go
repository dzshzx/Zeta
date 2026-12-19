package speech

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

// DeepSeek 语音识别接口的默认地址和服务端单次时长上限。
const (
	DefaultDeepSeekURL  = "https://api.deepseek.com/v1/tools/asr"
	DeepSeekMaxDuration = 2 * time.Minute
)

// deepseekURL 接受完整地址（…/v1/tools/asr）、根地址（https://api.deepseek.com 或 …/v1）或自定义反代路径。
func deepseekURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	p := strings.TrimRight(u.Path, "/")
	switch p {
	case "":
		u.Path = "/v1/tools/asr"
	case "/v1":
		u.Path = "/v1/tools/asr"
	default:
		u.Path = p
	}
	return u.String()
}

// runDeepSeek 攒齐整段录音，编成 Ogg Opus 后一次传上去。该接口没有中间结果，单次最多 120 秒。
func runDeepSeek(ctx context.Context, s *Session, cfg Config) error {
	return runBatchUpload(ctx, s, cfg, deepseekURL(cfg.URL), true, func(audio []byte) ([]byte, string, error) {
		encoded, err := encodeOggOpus(audio)
		if err != nil {
			return nil, "", err
		}
		return deepseekForm(encoded)
	})
}

func deepseekForm(oggData []byte) (body []byte, contentType string, err error) {
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="speech.ogg"`)
	h.Set("Content-Type", "audio/ogg")
	part, err := form.CreatePart(h)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(oggData); err != nil {
		return nil, "", err
	}
	if err := form.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), form.FormDataContentType(), nil
}
