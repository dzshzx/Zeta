package fsutil

import (
	"bytes"
	"io"
)

const anchorStackBufBytes = 512

// FileAnchors 保存已扫描文件前缀 [0, offset) 的头尾内容锚点，
// 用于在同 inode、甚至同 size/mtime 条件下识别文件截断、原子替换或原地覆写。
//
// 当已扫描前缀长度不超过锚点宽度时，Head 与 Tail 各自保存该前缀的一份独立拷贝；
// 超过宽度时分别保存前缀首部与末尾各至多 width 字节。
type FileAnchors struct {
	Head []byte
	Tail []byte
}

// Present 判断头尾锚点是否均已记录（均非空）。
func (a FileAnchors) Present() bool {
	return len(a.Head) > 0 && len(a.Tail) > 0
}

// SameHeadPrefix 判断两份锚点的头部在较短长度前缀内是否一致；任一方头部为空时返回 true。
func (a FileAnchors) SameHeadPrefix(other FileAnchors) bool {
	n := min(len(a.Head), len(other.Head))
	return n == 0 || bytes.Equal(a.Head[:n], other.Head[:n])
}

// AnchorsFromBytes 从完整的内存前缀 data 提取头尾各至多 width 字节的独立锚点拷贝。
// data 为空或 width <= 0 时返回零值；返回切片不与 data 共享底层数组，避免持有大块缓存内存。
func AnchorsFromBytes(data []byte, width int) FileAnchors {
	if len(data) == 0 || width <= 0 {
		return FileAnchors{}
	}
	if len(data) <= width {
		head := bytes.Clone(data)
		return FileAnchors{Head: head, Tail: bytes.Clone(head)}
	}
	return FileAnchors{
		Head: bytes.Clone(data[:width]),
		Tail: bytes.Clone(data[len(data)-width:]),
	}
}

// ReadFileAnchors 从 r 读取 [0, size) 对应的头尾锚点（各至多 width 字节）。
// width <= 0 返回 (FileAnchors{}, false)；size <= 0 时返回 (FileAnchors{}, true)；
// 发生 I/O 错误或文件不足 size 字节（例如并发截断）时返回 (FileAnchors{}, false)。
func ReadFileAnchors(r io.ReaderAt, size int64, width int) (FileAnchors, bool) {
	if width <= 0 {
		return FileAnchors{}, false
	}
	if size <= 0 {
		return FileAnchors{}, true
	}
	n := min(int64(width), size)
	head, ok := ReadExactAt(r, n, 0)
	if !ok {
		return FileAnchors{}, false
	}
	if n == size {
		return FileAnchors{Head: head, Tail: bytes.Clone(head)}, true
	}
	tail, ok := ReadExactAt(r, n, size-n)
	if !ok {
		return FileAnchors{}, false
	}
	return FileAnchors{Head: head, Tail: tail}, true
}

// Extend 按增量追加的完整前缀字节 appended 更新并返回新的头尾锚点，绝不原地修改旧锚点切片。
// Head 在未满 width 字节前补齐；Tail 始终滚动保留最近至多 width 字节。
func (a FileAnchors) Extend(appended []byte, width int) FileAnchors {
	if width <= 0 {
		return FileAnchors{}
	}
	if len(appended) == 0 {
		return a
	}
	return FileAnchors{
		Head: extendHeadAnchor(a.Head, appended, width),
		Tail: extendTailAnchor(a.Tail, appended, width),
	}
}

func extendHeadAnchor(prev, appended []byte, width int) []byte {
	if len(prev) >= width || len(appended) == 0 {
		return prev
	}
	need := min(width-len(prev), len(appended))
	out := make([]byte, len(prev)+need)
	copy(out, prev)
	copy(out[len(prev):], appended[:need])
	return out
}

func extendTailAnchor(prev, appended []byte, width int) []byte {
	if len(appended) >= width {
		return bytes.Clone(appended[len(appended)-width:])
	}
	keepPrev := min(len(prev), width-len(appended))
	out := make([]byte, keepPrev+len(appended))
	copy(out, prev[len(prev)-keepPrev:])
	copy(out[keepPrev:], appended)
	return out
}

// Match 校验 r 在前缀 [0, offset) 处的头尾内容是否与锚点一致。
// offset < 0 返回 false；offset == 0 时仅当头尾锚点均为空才返回 true；
// offset > 0 时要求头尾锚点均非空且长度均不超过 offset，当文件被截断、替换或原地覆写时返回 false。
func (a FileAnchors) Match(r io.ReaderAt, offset int64) bool {
	if offset < 0 {
		return false
	}
	if offset == 0 {
		return len(a.Head) == 0 && len(a.Tail) == 0
	}
	if !a.Present() || offset < int64(len(a.Head)) || offset < int64(len(a.Tail)) {
		return false
	}
	if !EqualAt(r, 0, a.Head) {
		return false
	}
	// 短文件前缀（offset == len(Tail) 且 Head == Tail）免去第二次 ReadAt 系统调用
	if offset == int64(len(a.Tail)) && bytes.Equal(a.Head, a.Tail) {
		return true
	}
	return EqualAt(r, offset-int64(len(a.Tail)), a.Tail)
}

// ReadExactAt 从 r 的 offset 处精确读取 length 字节；length <= 0 时返回 (nil, true)。
// 若到达 EOF 仍不足 length 字节、offset 为负或发生 I/O 错误，返回 (nil, false)。
func ReadExactAt(r io.ReaderAt, length, offset int64) ([]byte, bool) {
	if length <= 0 {
		return nil, true
	}
	if r == nil || offset < 0 {
		return nil, false
	}
	buf := make([]byte, length)
	n, err := r.ReadAt(buf, offset)
	if int64(n) != length || (err != nil && err != io.EOF) {
		return nil, false
	}
	return buf, true
}

// EqualAt 判断 r 从 offset 起的 len(want) 字节是否与 want 完全一致；want 为空时返回 true。
// 不超过 anchorStackBufBytes 时使用栈上缓冲区，避免高频缓存校验产生堆分配。
func EqualAt(r io.ReaderAt, offset int64, want []byte) bool {
	if len(want) == 0 {
		return true
	}
	if r == nil || offset < 0 {
		return false
	}
	if len(want) <= anchorStackBufBytes {
		var buf [anchorStackBufBytes]byte
		n, err := r.ReadAt(buf[:len(want)], offset)
		return n == len(want) && (err == nil || err == io.EOF) && bytes.Equal(buf[:n], want)
	}
	got, ok := ReadExactAt(r, int64(len(want)), offset)
	return ok && bytes.Equal(got, want)
}
