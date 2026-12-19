package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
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
	var audio []byte
	for {
		pcm, last, err := s.take(ctx)
		if err != nil {
			return err
		}
		audio = append(audio, pcm...)
		if last {
			break
		}
	}
	if len(audio) < audioBytes(time.Second)/5 {
		return nil
	}
	encoded, err := encodeOggOpus(audio)
	if err != nil {
		return err
	}
	body, kind, err := deepseekForm(encoded)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, deepseekURL(cfg.URL), bytes.NewReader(body))
	if err != nil {
		return describe(err)
	}
	req.Header.Set("Content-Type", kind)
	req.Header.Set("Authorization", "Bearer "+cfg.Key)
	resp, err := uploader.Do(req)
	if err != nil {
		return describe(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReply))
	if err != nil {
		return describe(err)
	}
	var reply struct {
		Text    string `json:"text"`
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parsed := json.Unmarshal(raw, &reply) == nil
	if resp.StatusCode != http.StatusOK || !parsed {
		detail := reply.Error.Message
		if detail == "" {
			detail = reply.Message
		}
		if detail == "" {
			detail = resp.Status
		}
		return refused(resp.StatusCode, detail, cfg.Key)
	}
	s.sentence(strings.TrimSpace(reply.Text), true)
	return nil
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
