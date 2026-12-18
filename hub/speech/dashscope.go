package speech

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/hub/locales"
	"golang.org/x/net/websocket"
)

// 百炼（DashScope）实时语音识别的默认地址和模型。控制台给了工作空间专属地址时由用户填。
const (
	DefaultDashScopeURL   = "wss://dashscope.aliyuncs.com/api-ws/v1/inference"
	DefaultDashScopeModel = "fun-asr-realtime"
	// frameBytes 是一帧 100 毫秒，文档建议的大小；攒着的声音也按它切开送。
	frameBytes = bytesPerSecond / 10
	maxEvent   = 1 << 20
)

type taskHeader struct {
	Action       string `json:"action,omitempty"`
	TaskID       string `json:"task_id,omitempty"`
	Streaming    string `json:"streaming,omitempty"`
	Event        string `json:"event,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
}

type taskEvent struct {
	Header  taskHeader `json:"header"`
	Payload struct {
		Output struct {
			Sentence struct {
				Text        string `json:"text"`
				SentenceEnd bool   `json:"sentence_end"`
				Heartbeat   bool   `json:"heartbeat"`
			} `json:"sentence"`
		} `json:"output"`
	} `json:"payload"`
}

func taskID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func runTask(cfg Config, id string) any {
	params := map[string]any{"format": "pcm", "sample_rate": SampleRate}
	if cfg.Vocabulary != "" {
		params["vocabulary_id"] = cfg.Vocabulary
	}
	if strings.HasPrefix(cfg.Model, "paraformer") {
		// Fun-ASR 自己认语种（这一项只有第一个值有效），Paraformer 写明中英混说
		params["language_hints"] = []string{"zh", "en"}
	}
	return map[string]any{
		"header": taskHeader{Action: "run-task", TaskID: id, Streaming: "duplex"},
		"payload": map[string]any{
			"task_group": "audio", "task": "asr", "function": "recognition",
			"model": cfg.Model, "parameters": params, "input": struct{}{},
		},
	}
}

func finishTask(id string) any {
	return map[string]any{
		"header":  taskHeader{Action: "finish-task", TaskID: id, Streaming: "duplex"},
		"payload": map[string]any{"input": struct{}{}},
	}
}

// dialDashScope 建连接并等到 task-started。网络一时不通时再试一次；服务明确拒绝的不重试。
func dialDashScope(ctx context.Context, cfg Config, id string) (*websocket.Conn, error) {
	var last error
	for range dialAttempts {
		ws, err := dialOnce(ctx, cfg, id)
		if err == nil {
			return ws, nil
		}
		last = err
		var said interface{ UserFacing() }
		if ctx.Err() != nil || errors.As(err, &said) {
			break
		}
	}
	return nil, last
}

func dialOnce(ctx context.Context, cfg Config, id string) (*websocket.Conn, error) {
	conf, err := websocket.NewConfig(cfg.URL, "https://localhost/")
	if err != nil {
		return nil, err
	}
	conf.Header = http.Header{"Authorization": {"Bearer " + cfg.Key}}
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	ws, err := conf.DialContext(dialCtx)
	if err != nil {
		// DialError 没有 Unwrap；握手被拒时这个库也不给状态码，只能让用户核对密钥和地址
		var dial *websocket.DialError
		if errors.As(err, &dial) && errors.Is(dial.Err, websocket.ErrBadStatus) {
			return nil, locales.Err(locales.SpeechHandshake)
		}
		return nil, err
	}
	ws.MaxPayloadBytes = maxEvent
	_ = ws.SetDeadline(time.Now().Add(dialTimeout))
	if err := websocket.JSON.Send(ws, runTask(cfg, id)); err != nil {
		_ = ws.Close()
		return nil, err
	}
	for {
		var ev taskEvent
		if err := receive(ws, &ev); err != nil {
			_ = ws.Close()
			return nil, err
		}
		switch ev.Header.Event {
		case "task-started":
			return ws, ws.SetDeadline(time.Time{})
		case "task-failed":
			_ = ws.Close()
			return nil, taskFailed(ev.Header, cfg.Key)
		}
	}
}

func receive(ws *websocket.Conn, ev *taskEvent) error {
	var raw []byte
	if err := websocket.Message.Receive(ws, &raw); err != nil {
		return err
	}
	return json.Unmarshal(raw, ev)
}

func taskFailed(h taskHeader, key string) error {
	status := 0
	code := strings.ToLower(h.ErrorCode)
	switch {
	case strings.Contains(code, "apikey"), strings.Contains(code, "accessdenied"), strings.Contains(code, "unauthorized"):
		status = http.StatusUnauthorized
	case strings.Contains(code, "throttling"), strings.Contains(code, "quota"):
		status = http.StatusTooManyRequests
	}
	detail := h.ErrorMessage
	if detail == "" {
		detail = h.ErrorCode
	}
	return refused(status, detail, key)
}

func runDashScope(ctx context.Context, s *Session, cfg Config) error {
	id := taskID()
	ws, err := dialDashScope(ctx, cfg, id)
	if err != nil {
		return describe(err)
	}
	defer ws.Close()
	// 取消时关掉连接，读写两边都会立刻返回
	stop := context.AfterFunc(ctx, func() { _ = ws.Close() })
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		if sendAudio(ctx, ws, s, id) != nil {
			_ = ws.Close()
		}
	}()
	for {
		var ev taskEvent
		if err := receive(ws, &ev); err != nil {
			return describe(err)
		}
		switch ev.Header.Event {
		case "result-generated":
			if st := ev.Payload.Output.Sentence; !st.Heartbeat {
				s.sentence(st.Text, st.SentenceEnd)
			}
		case "task-finished":
			return nil
		case "task-failed":
			return taskFailed(ev.Header, cfg.Key)
		}
	}
}

func sendAudio(ctx context.Context, ws *websocket.Conn, s *Session, id string) error {
	for {
		pcm, last, err := s.take(ctx)
		if err != nil {
			return err
		}
		for len(pcm) > 0 {
			n := min(len(pcm), frameBytes)
			if err := websocket.Message.Send(ws, pcm[:n]); err != nil {
				return err
			}
			pcm = pcm[n:]
		}
		if last {
			return websocket.JSON.Send(ws, finishTask(id))
		}
	}
}
