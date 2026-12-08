package agystore

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"syscall"
)

const fileAnchorBytes = 64

type fileStat struct {
	exists  bool
	regular bool
	size    int64
	mtimeNs int64
	ino     uint64
}

func statFromInfo(fi os.FileInfo) fileStat {
	st := fileStat{
		exists:  true,
		regular: fi.Mode().IsRegular(),
		size:    fi.Size(),
		mtimeNs: fi.ModTime().UnixNano(),
	}
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok && sys != nil {
		st.ino = sys.Ino
	}
	return st
}

func statFile(path string) fileStat {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStat{}
	}
	return statFromInfo(fi)
}

// openRegularFile 打开普通文件并原子读取其文件元数据；非普通文件或出错时关闭句柄并返回错误。
func openRegularFile(path string) (*os.File, fileStat, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fileStat{}, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fileStat{}, err
	}
	st := statFromInfo(fi)
	if !st.regular {
		_ = f.Close()
		return nil, st, os.ErrInvalid
	}
	return f, st, nil
}

func readExactAt(f *os.File, length, offset int64) ([]byte, bool) {
	if length <= 0 {
		return nil, true
	}
	buf := make([]byte, length)
	n, err := f.ReadAt(buf, offset)
	if err != nil || int64(n) != length {
		return nil, false
	}
	return buf, true
}

func equalAt(f *os.File, offset int64, want []byte) bool {
	if len(want) == 0 {
		return true
	}
	if len(want) <= fileAnchorBytes {
		var buf [fileAnchorBytes]byte
		n, err := f.ReadAt(buf[:len(want)], offset)
		return err == nil && n == len(want) && bytes.Equal(buf[:n], want)
	}
	got, ok := readExactAt(f, int64(len(want)), offset)
	return ok && bytes.Equal(got, want)
}

func anchorsMatch(f *os.File, offset int64, head, tail []byte) bool {
	if len(head) > 0 && !equalAt(f, 0, head) {
		return false
	}
	if len(tail) > 0 {
		if offset < int64(len(tail)) {
			return false
		}
		if offset == int64(len(tail)) && bytes.Equal(head, tail) {
			return true
		}
		if !equalAt(f, offset-int64(len(tail)), tail) {
			return false
		}
	}
	return true
}

func readAnchors(f *os.File, offset int64) (head, tail []byte, ok bool) {
	if offset <= 0 {
		return nil, nil, true
	}
	n := min(int64(fileAnchorBytes), offset)
	head, ok = readExactAt(f, n, 0)
	if !ok {
		return nil, nil, false
	}
	if n == offset {
		return head, bytes.Clone(head), true
	}
	tail, ok = readExactAt(f, n, offset-n)
	if !ok {
		return nil, nil, false
	}
	return head, tail, true
}

// readCompleteLinesFromFile 从 offset 处顺序读取以换行符结尾的完整行，返回实际已消费并回调 onLine 的新偏移。
// 末尾不含换行符的半行留待下次读取。
func readCompleteLinesFromFile(f *os.File, offset, size int64, onLine func([]byte)) (int64, error) {
	offset = max(int64(0), offset)
	if size <= offset {
		return offset, nil
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return offset, err
	}
	br := bufio.NewReaderSize(f, 64*1024)
	nextOffset := offset
	for {
		line, rerr := br.ReadBytes('\n')
		if rerr != nil {
			if rerr == io.EOF {
				return nextOffset, nil
			}
			return nextOffset, rerr
		}
		nextOffset += int64(len(line))
		onLine(line)
	}
}
