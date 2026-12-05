package bridgekit

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"
	"time"
)

// Emitter 向桥接标准输出写出 stream-json 帧。
// 调用方负责在单一事件循环中串行调用。
type Emitter struct {
	out *bufio.Writer
}

// NewEmitter 创建带 64KB 写缓冲的帧输出器。
func NewEmitter(w io.Writer) *Emitter {
	return &Emitter{out: bufio.NewWriterSize(w, 64*1024)}
}

// Emit 序列化 v 并写入一行 JSON；当 v 是 map[string]any 且未设 session_id 时自动补上 sessionID。
func (e *Emitter) Emit(sessionID string, v any) {
	if m, ok := v.(map[string]any); ok {
		if _, has := m["session_id"]; !has && sessionID != "" {
			m["session_id"] = sessionID
		}
	}
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	e.EmitRaw(data)
}

// EmitRaw 写入原始 JSON 字节并立即刷新。
func (e *Emitter) EmitRaw(data []byte) {
	_, _ = e.out.Write(data)
	_ = e.out.WriteByte('\n')
	_ = e.out.Flush()
}

// ReplyControlSuccess 写出成功的 control_response 帧。
func (e *Emitter) ReplyControlSuccess(sessionID, reqID string, resp any) {
	e.Emit(sessionID, map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": reqID,
			"response":   resp,
		},
	})
}

// ReplyControlError 写出失败的 control_response 帧。
func (e *Emitter) ReplyControlError(sessionID, reqID, errMsg string) {
	e.Emit(sessionID, map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "error",
			"request_id": reqID,
			"error":      errMsg,
		},
	})
}

// InboundFrame 是桥接从标准输入收到的顶层 stream-json 帧。
type InboundFrame struct {
	Type        string          `json:"type"`
	UUID        string          `json:"uuid"`
	Command     string          `json:"command"`
	ShouldQuery *bool           `json:"shouldQuery"`
	RequestID   string          `json:"request_id"`
	Request     json.RawMessage `json:"request"`
	Response    json.RawMessage `json:"response"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// ParseInboundFrame 解析一条入站 JSON 帧。
func ParseInboundFrame(line []byte) (InboundFrame, bool) {
	var f InboundFrame
	if json.Unmarshal(line, &f) != nil {
		return InboundFrame{}, false
	}
	return f, true
}

// ParseControlResponse 解析 control_response.response 中的 request_id 与载荷。
func ParseControlResponse(raw json.RawMessage) (reqID string, resp json.RawMessage, ok bool) {
	var r struct {
		RequestID string          `json:"request_id"`
		Response  json.RawMessage `json:"response"`
	}
	if json.Unmarshal(raw, &r) != nil || r.RequestID == "" {
		return "", nil, false
	}
	return r.RequestID, r.Response, true
}

// ReadLines 按行读取 r，去除空白后把非空行交给 onLine；遇到 EOF 或错误后调用 onEOF 返回。
func ReadLines(r io.Reader, onLine func([]byte), onEOF func()) {
	br := bufio.NewReaderSize(r, 256*1024)
	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 && onLine != nil {
			onLine(trimmed)
		}
		if err != nil {
			if onEOF != nil {
				onEOF()
			}
			return
		}
	}
}

// RunBashCommand 在 cwd 下通过 bash -lc 执行本地命令（2 分钟超时，超时杀整个进程组），
// 返回供对话回放与上下文附注使用的输入与输出标记文本。
func RunBashCommand(parent context.Context, cwd, command string) (inText, outText string) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-lc", command)
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = time.Second
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	err := cmd.Run()
	exitCode := 0
	if ctx.Err() == context.DeadlineExceeded {
		exitCode = 124
	} else if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		exitCode = ee.ExitCode()
	} else if err != nil {
		exitCode = 1
	}

	inText = "<bash-input>" + command + "</bash-input>"
	outText = "<bash-stdout>" + stdoutBuf.String() + "</bash-stdout><bash-stderr>" + stderrBuf.String() + "</bash-stderr>"
	if exitCode != 0 {
		outText += fmt.Sprintf("<bash-exit-code>%d</bash-exit-code>", exitCode)
	}
	return inText, outText
}
