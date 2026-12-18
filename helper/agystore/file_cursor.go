package agystore

import (
	"bufio"
	"io"
	"os"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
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

// refreshAnchors 给出扫描推进到 nextOffset 后的锚点：没有推进就沿用 prev，否则重读。
// 不能续扫（首次、截断或被改写）时调用方已从头扫，prevOffset 为 0。
func refreshAnchors(f *os.File, prev fsutil.FileAnchors, prevOffset, nextOffset int64) (fsutil.FileAnchors, bool) {
	if nextOffset > 0 && nextOffset == prevOffset && prev.Present() {
		return prev, true
	}
	return fsutil.ReadFileAnchors(f, nextOffset, fileAnchorBytes)
}
