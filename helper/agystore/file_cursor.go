package agystore

import (
	"bufio"
	"io"
	"os"
)

// fileAnchorBytes 是 agystore 文件头尾内容锚点的字节宽度。
const fileAnchorBytes = 64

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
