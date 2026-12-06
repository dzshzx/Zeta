package fsutil

import (
	"bufio"
	"encoding/json"
	"io"
)

// CodedError 是带代号的出错：核心回 ok:false 时把代号放进 reply 的 code，客户端按它认出要做什么。
type CodedError struct {
	CodeStr string
	Err     error
}

// NewCodedError 构造带错误码的错误。
func NewCodedError(code string, err error) CodedError {
	return CodedError{CodeStr: code, Err: err}
}

func (e CodedError) Error() string { return e.Err.Error() }
func (e CodedError) Code() string  { return e.CodeStr }
func (e CodedError) Unwrap() error { return e.Err }

// Emitter 把结果一行一个 JSON 写到输出：不转义 HTML 字符，非 ASCII 原样输出。
type Emitter struct {
	w   *bufio.Writer
	enc *json.Encoder
}

func NewEmitter(w io.Writer) *Emitter {
	b := bufio.NewWriterSize(w, 64*1024)
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	return &Emitter{w: b, enc: enc}
}

func (o *Emitter) Out(v any) {
	_ = o.enc.Encode(v)
}

func (o *Emitter) Flush() { _ = o.w.Flush() }
