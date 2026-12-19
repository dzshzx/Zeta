package speech

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// DefaultOpenAIModel 是 OpenAI 兼容接口没填模型时用的。
const DefaultOpenAIModel = "whisper-1"

const maxReply = 1 << 20

// 不跟随跳转：跳到别处会把录音和密钥交给没核对过的地址。
var uploader = &http.Client{
	Timeout:       finishTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// transcriptionURL 接受接口的根地址（…/v1）或写全的转写地址。
func transcriptionURL(base string) string {
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(base, "/audio/transcriptions") {
		return base
	}
	return base + "/audio/transcriptions"
}

// runOpenAI 攒齐整段录音，说完后一次传上去。这类接口没有中间结果。
func runOpenAI(ctx context.Context, s *Session, cfg Config) error {
	return runBatchUpload(ctx, s, cfg, transcriptionURL(cfg.URL), false, func(audio []byte) ([]byte, string, error) {
		return transcriptionForm(audio, cfg)
	})
}

func runBatchUpload(
	ctx context.Context,
	s *Session,
	cfg Config,
	targetURL string,
	allowTopMessage bool,
	buildForm func(pcm []byte) (body []byte, contentType string, err error),
) error {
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
	body, kind, err := buildForm(audio)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return describe(err)
	}
	req.Header.Set("Content-Type", kind)
	if cfg.Key != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.Key)
	}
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
		topMsg := ""
		if allowTopMessage {
			topMsg = reply.Message
		}
		return refused(resp.StatusCode, cmp.Or(reply.Error.Message, topMsg, resp.Status), cfg.Key)
	}
	s.sentence(strings.TrimSpace(reply.Text), true)
	return nil
}

func transcriptionForm(audio []byte, cfg Config) (body []byte, contentType string, err error) {
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	fields := [][2]string{{"model", cfg.Model}, {"response_format", "json"}}
	if cfg.Prompt != "" {
		fields = append(fields, [2]string{"prompt", cfg.Prompt})
	}
	for _, f := range fields {
		if err := form.WriteField(f[0], f[1]); err != nil {
			return nil, "", err
		}
	}
	file, err := form.CreateFormFile("file", "speech.wav")
	if err != nil {
		return nil, "", err
	}
	if _, err := file.Write(wavHeader(len(audio))); err != nil {
		return nil, "", err
	}
	if _, err := file.Write(audio); err != nil {
		return nil, "", err
	}
	if err := form.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), form.FormDataContentType(), nil
}

func wavHeader(size int) []byte {
	h := make([]byte, 0, 44)
	le := binary.LittleEndian
	h = append(h, "RIFF"...)
	h = le.AppendUint32(h, uint32(36+size))
	h = append(h, "WAVEfmt "...)
	h = le.AppendUint32(h, 16)
	h = le.AppendUint16(h, 1) // PCM
	h = le.AppendUint16(h, 1) // 单声道
	h = le.AppendUint32(h, SampleRate)
	h = le.AppendUint32(h, bytesPerSecond)
	h = le.AppendUint16(h, 2)
	h = le.AppendUint16(h, 16)
	h = append(h, "data"...)
	return le.AppendUint32(h, uint32(size))
}
