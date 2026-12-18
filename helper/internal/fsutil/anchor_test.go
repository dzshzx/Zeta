package fsutil

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type eofAtEndReader struct {
	data []byte
}

func (r eofAtEndReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= int64(len(r.data)) {
		return 0, io.EOF
	}
	n := copy(p, r.data[off:])
	if off+int64(n) >= int64(len(r.data)) {
		return n, io.EOF
	}
	return n, nil
}

type failingReaderAt struct {
	err error
}

func (r failingReaderAt) ReadAt([]byte, int64) (int, error) {
	return 0, r.err
}

func TestReadAndMatchFileAnchorsBoundaries(t *testing.T) {
	t.Parallel()
	const width = 64

	// 非正宽度与空文件
	if a, ok := ReadFileAnchors(bytes.NewReader([]byte("abc")), 3, 0); ok || a.Present() {
		t.Fatalf("width=0 应失败: a=%+v ok=%v", a, ok)
	}
	if a, ok := ReadFileAnchors(bytes.NewReader([]byte("abc")), 0, 0); ok || a.Present() {
		t.Fatalf("size=0 且 width=0 应失败: a=%+v ok=%v", a, ok)
	}
	empty, ok := ReadFileAnchors(bytes.NewReader(nil), 0, width)
	if !ok || empty.Head != nil || empty.Tail != nil || empty.Present() {
		t.Fatalf("空文件锚点异常: %+v ok=%v", empty, ok)
	}
	if !empty.Match(bytes.NewReader(nil), 0) {
		t.Fatal("空锚点在 offset=0 应匹配")
	}
	if empty.Match(bytes.NewReader([]byte("x")), 1) {
		t.Fatal("空锚点在 offset>0 不应匹配")
	}
	if empty.Match(bytes.NewReader(nil), -1) {
		t.Fatal("负 offset 不应匹配")
	}

	// 验证过短、恰好等于 width、以及 width+1 边界长度
	for _, size := range []int{1, 17, width - 1, width, width + 1, width*2 + 13} {
		data := make([]byte, size)
		for i := range data {
			data[i] = byte('A' + (i % 26))
		}
		a, ok := ReadFileAnchors(bytes.NewReader(data), int64(size), width)
		if !ok || !a.Present() {
			t.Fatalf("size=%d 读取锚点失败: %+v ok=%v", size, a, ok)
		}
		wantLen := min(size, width)
		if len(a.Head) != wantLen || len(a.Tail) != wantLen {
			t.Fatalf("size=%d 锚点长度=(%d,%d)，期望 %d", size, len(a.Head), len(a.Tail), wantLen)
		}
		if !bytes.Equal(a.Head, data[:wantLen]) || !bytes.Equal(a.Tail, data[size-wantLen:]) {
			t.Fatalf("size=%d 锚点内容不符", size)
		}
		// Head 与 Tail 必须拥有独立底层数组（短文件下改 Head 不得影响 Tail）
		saved := a.Tail[0]
		a.Head[0] ^= 0xff
		if a.Tail[0] != saved {
			t.Fatalf("size=%d Head 与 Tail 共享底层数组", size)
		}
		a.Head[0] ^= 0xff

		if !a.Match(bytes.NewReader(data), int64(size)) {
			t.Fatalf("size=%d 原数据匹配失败", size)
		}
		// 即使 ReaderAt 在正好读满末尾时返回 io.EOF 也应匹配成功
		if !a.Match(eofAtEndReader{data: data}, int64(size)) {
			t.Fatalf("size=%d eofAtEndReader 匹配失败", size)
		}
		if a.Match(bytes.NewReader(data), 0) {
			t.Fatalf("size=%d 非空锚点在 offset=0 不应匹配", size)
		}
		if a.Match(bytes.NewReader(data), int64(wantLen-1)) {
			t.Fatalf("size=%d offset 小于锚点长度不应匹配", size)
		}

		// 仅文件尾部继续追加字节时，前缀 [0, size) 仍应匹配
		grown := append(append([]byte(nil), data...), []byte("appended-tail-bytes")...)
		if !a.Match(bytes.NewReader(grown), int64(size)) {
			t.Fatalf("size=%d 追加后前缀锚点应仍匹配", size)
		}

		// 截断为更短文件时必须失败
		if a.Match(bytes.NewReader(data[:size-1]), int64(size)) {
			t.Fatalf("size=%d 截断后不应匹配", size)
		}
		// 头部被覆写时必须失败
		modHead := bytes.Clone(data)
		modHead[0] ^= 0x01
		if a.Match(bytes.NewReader(modHead), int64(size)) {
			t.Fatalf("size=%d 头部覆写后不应匹配", size)
		}
		// 尾部被覆写时必须失败
		modTail := bytes.Clone(data)
		modTail[size-1] ^= 0x01
		if a.Match(bytes.NewReader(modTail), int64(size)) {
			t.Fatalf("size=%d 尾部覆写后不应匹配", size)
		}
	}

	// 短文件下若被手工构造出 Head != Tail 的异常锚点，不得通过校验
	badShort := FileAnchors{Head: []byte("abcd"), Tail: []byte("abce")}
	if badShort.Match(bytes.NewReader([]byte("abcd")), 4) {
		t.Fatal("Head != Tail 的损坏短锚点不应匹配")
	}

	// ReadFileAnchors 偏移超出文件实际长度时必须失败且返回零值
	if a, ok := ReadFileAnchors(bytes.NewReader([]byte("short")), 128, width); ok || a.Head != nil || a.Tail != nil {
		t.Fatalf("越界 ReadFileAnchors 应失败: a=%+v ok=%v", a, ok)
	}
}

func TestAnchorsFromBytesAndExtendEquivalence(t *testing.T) {
	t.Parallel()
	const width = 64

	if got := AnchorsFromBytes(nil, width); got.Present() {
		t.Fatalf("空切片应返回零值: %+v", got)
	}
	if got := AnchorsFromBytes([]byte("abc"), 0); got.Present() {
		t.Fatalf("width=0 应返回零值: %+v", got)
	}

	raw := make([]byte, 200)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	// AnchorsFromBytes 拷贝内容且不 pin 原切片
	fromBytes := AnchorsFromBytes(raw, width)
	rawCopy := bytes.Clone(raw)
	raw[0] ^= 0xff
	raw[len(raw)-1] ^= 0xff
	if !bytes.Equal(fromBytes.Head, rawCopy[:width]) || !bytes.Equal(fromBytes.Tail, rawCopy[len(rawCopy)-width:]) {
		t.Fatal("AnchorsFromBytes 与原数据不符或共享了原切片底层数组")
	}
	if !fromBytes.Match(bytes.NewReader(rawCopy), int64(len(rawCopy))) {
		t.Fatal("AnchorsFromBytes 结果应与原文匹配")
	}

	// 逐段任意切分 Extend 结果必须与一次性 AnchorsFromBytes 等价，且绝不污染旧快照
	var cur FileAnchors
	cur = cur.Extend(nil, width) // 空追加不报错
	if cur.Present() {
		t.Fatal("空追加后不应非空")
	}
	splits := [][]byte{
		rawCopy[:10],     // 短于 width
		rawCopy[10:64],   // 恰好达到 width
		rawCopy[64:70],   // 超出 width 一点
		rawCopy[70:150],  // 单次追加大于 width
		rawCopy[150:200], // 小于 width 的尾追加
	}
	var snapshots []FileAnchors
	for _, chunk := range splits {
		prevHead := bytes.Clone(cur.Head)
		prevTail := bytes.Clone(cur.Tail)
		next := cur.Extend(chunk, width)
		// 旧切片内容不可被修改
		if !bytes.Equal(cur.Head, prevHead) || !bytes.Equal(cur.Tail, prevTail) {
			t.Fatal("Extend 原地修改了旧锚点切片")
		}
		snapshots = append(snapshots, next)
		cur = next
	}
	if !bytes.Equal(cur.Head, fromBytes.Head) || !bytes.Equal(cur.Tail, fromBytes.Tail) {
		t.Fatalf("分段 Extend 与 AnchorsFromBytes 不一致:\ngot  head=%x tail=%x\nwant head=%x tail=%x",
			cur.Head, cur.Tail, fromBytes.Head, fromBytes.Tail)
	}
	if got := cur.Extend([]byte("x"), 0); got.Head != nil || got.Tail != nil {
		t.Fatalf("Extend width=0 应返回零值: %+v", got)
	}
	// 各历史快照与同一文件前缀应保持 SameHeadPrefix 一致
	for i, snap := range snapshots {
		if !snap.SameHeadPrefix(cur) || !cur.SameHeadPrefix(snap) {
			t.Fatalf("快照 %d 应与最终锚点具有相同头部前缀", i)
		}
	}
	diffHead := FileAnchors{Head: []byte{0xff, 0x00}}
	if cur.SameHeadPrefix(diffHead) || diffHead.SameHeadPrefix(cur) {
		t.Fatal("不同头部前缀不应判为 SameHeadPrefix")
	}
	if !cur.SameHeadPrefix(FileAnchors{}) {
		t.Fatal("空头部应返回 SameHeadPrefix=true")
	}
}

func TestReadExactAtAndEqualAtLargeAndErrorCases(t *testing.T) {
	t.Parallel()
	// 覆盖超过 anchorStackBufBytes(512) 的堆分配路径与 512 栈路径
	payload := bytes.Repeat([]byte("0123456789abcdef"), 64) // 1024 字节
	r := bytes.NewReader(payload)

	if got, ok := ReadExactAt(r, 0, 10); !ok || got != nil {
		t.Fatalf("length=0 应返回 (nil, true): got=%v ok=%v", got, ok)
	}
	if _, ok := ReadExactAt(nil, 4, 0); ok {
		t.Fatal("nil ReaderAt 应返回 false")
	}
	if _, ok := ReadExactAt(r, 4, -1); ok {
		t.Fatal("负 offset 应返回 false")
	}
	if _, ok := ReadExactAt(failingReaderAt{err: errors.New("boom")}, 4, 0); ok {
		t.Fatal("I/O 错误应返回 false")
	}
	if got, ok := ReadExactAt(eofAtEndReader{data: payload}, 512, 512); !ok || !bytes.Equal(got, payload[512:]) {
		t.Fatalf("精确读到末尾返回 io.EOF 应成功: ok=%v len=%d", ok, len(got))
	}

	if !EqualAt(r, 0, nil) {
		t.Fatal("want 为空应返回 true")
	}
	if EqualAt(nil, 0, []byte("a")) || EqualAt(r, -1, []byte("a")) {
		t.Fatal("nil ReaderAt 或负 offset 应返回 false")
	}
	if !EqualAt(r, 128, payload[128:128+anchorStackBufBytes]) {
		t.Fatal("栈缓冲区路径匹配失败")
	}
	if !EqualAt(r, 64, payload[64:64+700]) {
		t.Fatal("超长堆缓冲区路径匹配失败")
	}
	modified := bytes.Clone(payload[64 : 64+700])
	modified[699] ^= 0xff
	if EqualAt(r, 64, modified) {
		t.Fatal("超长内容不一致不应匹配")
	}
	if EqualAt(failingReaderAt{err: errors.New("boom")}, 0, []byte("abc")) {
		t.Fatal("I/O 错误 EqualAt 应返回 false")
	}

	// 大 width（>512，如 768）读写与校验
	largeAnchors, ok := ReadFileAnchors(r, int64(len(payload)), 768)
	if !ok || len(largeAnchors.Head) != 768 || len(largeAnchors.Tail) != 768 {
		t.Fatalf("大 width ReadFileAnchors 失败: ok=%v len=(%d,%d)", ok, len(largeAnchors.Head), len(largeAnchors.Tail))
	}
	if !largeAnchors.Match(r, int64(len(payload))) {
		t.Fatal("大 width Match 失败")
	}
}

func TestFileAnchorsOnRealFileOverwriteTruncateAndAtomicReplace(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	orig := bytes.Repeat([]byte("line-payload-0123456789\n"), 40) // 960 字节
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	origStat := StatFile(path)

	f, st, err := OpenRegularFile(path)
	if err != nil {
		t.Fatal(err)
	}
	anchors, ok := ReadFileAnchors(f, st.Size, 512)
	_ = f.Close()
	if !ok || !anchors.Present() {
		t.Fatal("真实文件读取锚点失败")
	}

	// 1. 原地覆写：同 inode、同长度、同 mtime，只改头或尾
	sameLenModified := bytes.Clone(orig)
	sameLenModified[len(sameLenModified)-2] = 'X'
	f, err = os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(sameLenModified); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	mt := time.Unix(0, origStat.MtimeNs)
	_ = os.Chtimes(path, mt, mt)

	f, curStat, err := OpenRegularFile(path)
	if err != nil {
		t.Fatal(err)
	}
	matched := anchors.Match(f, origStat.Size)
	_ = f.Close()
	if curStat.Size != origStat.Size || curStat.Ino != origStat.Ino {
		t.Fatalf("原地覆写前置条件不成立: before=%+v after=%+v", origStat, curStat)
	}
	if matched {
		t.Fatal("同 inode/size/mtime 原地修改尾部后，锚点必须判为不匹配")
	}

	// 2. 截断为更短文件后校验失败，且 ReadFileAnchors 用旧 offset 读必失败
	if err := os.WriteFile(path, orig[:100], 0o644); err != nil {
		t.Fatal(err)
	}
	f, _, err = OpenRegularFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if anchors.Match(f, origStat.Size) {
		_ = f.Close()
		t.Fatal("截断后锚点不应匹配旧偏移")
	}
	if _, ok := ReadFileAnchors(f, origStat.Size, 512); ok {
		_ = f.Close()
		t.Fatal("截断后按旧长度 ReadFileAnchors 应返回 false")
	}
	_ = f.Close()
}
