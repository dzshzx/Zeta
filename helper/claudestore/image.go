package claudestore

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// ReadSessionImage 按位置（行号.块序号[.内层序号]）取回 Claude Code 记录 path 里的一张图片（media_type、base64 data）。
func ReadSessionImage(path, position string) (mediaType, data any, err error) {
	var index []int
	for _, part := range strings.Split(position, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, nil, fmt.Errorf("bad position: %q", position)
		}
		index = append(index, n)
	}
	line, err := lineAt(path, index[0])
	if err != nil {
		return nil, nil, err
	}
	block, err := imageBlock(line, index)
	if err != nil {
		return nil, nil, err
	}
	source := fsutil.AsObj(block["source"])
	if block["type"] != "image" || source["type"] != "base64" {
		return nil, nil, errors.New("not an image")
	}
	return source["media_type"], source["data"], nil
}

func lineAt(path string, number int) ([]byte, error) {
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	lr := fsutil.NewLineReader(f)
	for n := 0; ; n++ {
		line, ok := lr.Next()
		if !ok {
			if lr.Err != nil {
				return nil, lr.Err
			}
			return nil, errors.New("no such line")
		}
		if n == number {
			return line, nil
		}
	}
}

func imageBlock(line []byte, index []int) (fsutil.Obj, error) {
	o, ok := fsutil.ParseObject(line)
	if !ok {
		return nil, errors.New("not a JSON object")
	}
	if len(index) < 2 {
		return nil, errors.New("no block index")
	}
	content := fsutil.AsObj(o["message"])["content"]
	if !fsutil.Truthy(content) {
		content = fsutil.AsObj(o["attachment"])["prompt"]
	}
	block, err := nth(content, index[1])
	if err != nil {
		return nil, err
	}
	if len(index) > 2 {
		if block, err = nth(fsutil.AsObj(block)["content"], index[2]); err != nil {
			return nil, err
		}
	}
	m, ok := block.(fsutil.Obj)
	if !ok {
		return nil, errors.New("not an image")
	}
	return m, nil
}

// nth 是列表里第 i 项；单个对象当作只有一项的列表（tool_result 的 content 可以是单个块）。
func nth(list any, i int) (any, error) {
	if m, ok := list.(fsutil.Obj); ok {
		list = []any{m}
	}
	l, ok := list.([]any)
	if !ok || i < 0 || i >= len(l) {
		return nil, errors.New("no such block")
	}
	return l[i], nil
}
