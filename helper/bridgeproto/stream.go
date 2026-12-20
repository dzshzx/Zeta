package bridgeproto

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"sync"
	"time"
)

// StreamWriter 是并发安全的强类型 NDJSON 总线写出器，负责自动分配单调递增序号、
// 填充 bus_protocol=2、显式 harness 与时间戳，支持持久化到 out.jsonl 与实时管道传输。
type StreamWriter struct {
	mu      sync.Mutex
	out     *bufio.Writer
	harness string
	dir     Direction
	seq     uint64
	now     func() time.Time
}

// NewStreamWriter 创建写出器；harness 必须为合法非空工具名（无静默回退）。
func NewStreamWriter(w io.Writer, harness string, dir Direction) (*StreamWriter, error) {
	if err := ValidateHarness(harness); err != nil {
		return nil, err
	}
	return &StreamWriter{
		out:     bufio.NewWriterSize(w, 64*1024),
		harness: harness,
		dir:     dir,
		now:     time.Now,
	}, nil
}

// SetNow 替换时间戳来源（供确定性测试使用）。
func (w *StreamWriter) SetNow(fn func() time.Time) {
	w.mu.Lock()
	w.now = fn
	w.mu.Unlock()
}

// SetStartSeq 设置续接写入时的起始序号（下一帧将使用 seq+1）。
func (w *StreamWriter) SetStartSeq(seq uint64) {
	w.mu.Lock()
	w.seq = seq
	w.mu.Unlock()
}

// LastSeq 返回最近一次成功写出的帧序号。
func (w *StreamWriter) LastSeq() uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.seq
}

// Write 编码并立即刷新一条强类型总线帧，返回写出的帧序号。
func (w *StreamWriter) Write(hdr Header, body Body) (uint64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if hdr.BusProtocol == 0 {
		hdr.BusProtocol = ProtocolVersion
	}
	if hdr.Harness == "" {
		hdr.Harness = w.harness
	}
	if hdr.Direction == "" {
		hdr.Direction = w.dir
	}
	nextSeq := hdr.Seq
	if nextSeq == 0 {
		nextSeq = w.seq + 1
		hdr.Seq = nextSeq
	}
	if hdr.TimestampMs == 0 && w.now != nil {
		hdr.TimestampMs = w.now().UnixMilli()
	}

	pe := getFrameEncoder()
	defer putFrameEncoder(pe)
	if err := encodeFrameTo(pe, hdr, body); err != nil {
		return 0, err
	}
	if _, err := w.out.Write(pe.buf.Bytes()); err != nil {
		return 0, err
	}
	if err := w.out.WriteByte('\n'); err != nil {
		return 0, err
	}
	if err := w.out.Flush(); err != nil {
		return 0, err
	}
	if nextSeq > w.seq {
		w.seq = nextSeq
	}
	return nextSeq, nil
}

// ReplayOptions 控制 out.jsonl 崩溃续接与回放行为。
type ReplayOptions struct {
	// AfterSeq 仅回调 Seq > AfterSeq 的帧（用于按序号断线/崩溃续接）。
	AfterSeq uint64
	// SkipLines 跳过前 SkipLines 条有效物理行（用于与 host.sock 的 from 行号续接对齐）。
	SkipLines int
	// Lenient 为真时允许跳过未知 FrameKind（回调 UnknownBody）；为假时遇未知 Kind 报错。
	Lenient bool
	// RecoverTruncatedTail 为真时，若文件最后一行缺少换行且解码失败（典型崩溃半写行），
	// 容错丢弃该尾行并在 ReplayStats.TruncatedTail 中标记。
	RecoverTruncatedTail bool
}

// ReplayStats 记录一次 out.jsonl 回放/续接的统计结果。
type ReplayStats struct {
	TotalLines    int
	Delivered     int
	LastSeq       uint64
	TruncatedTail bool
}

// ReplayLog 从 r 按行读取持久化 NDJSON 日志（不设 64KB bufio.Scanner 上限，支持大 diff/图片帧），
// 将满足续接条件的帧按序交给 fn；返回统计信息与首个致命错误。
func ReplayLog(r io.Reader, opts ReplayOptions, fn func(Frame, Body) error) (ReplayStats, error) {
	br := bufio.NewReaderSize(r, 256*1024)
	var stats ReplayStats
	for {
		raw, readErr := br.ReadBytes('\n')
		hasNewline := len(raw) > 0 && raw[len(raw)-1] == '\n'
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 {
			var (
				f    Frame
				body Body
				err  error
			)
			if opts.Lenient {
				f, body, err = DecodeLenient(trimmed)
			} else {
				f, body, err = Decode(trimmed)
			}
			if err != nil {
				if opts.RecoverTruncatedTail && !hasNewline && errors.Is(readErr, io.EOF) {
					stats.TruncatedTail = true
					return stats, nil
				}
				return stats, err
			}
			stats.TotalLines++
			if f.Seq > stats.LastSeq {
				stats.LastSeq = f.Seq
			}
			if stats.TotalLines > opts.SkipLines && (opts.AfterSeq == 0 || f.Seq > opts.AfterSeq) {
				stats.Delivered++
				if fn != nil {
					if cbErr := fn(f, body); cbErr != nil {
						return stats, cbErr
					}
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return stats, nil
			}
			return stats, readErr
		}
	}
}
