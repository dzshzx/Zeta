package claudestore

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ToolResultImagePrefix 是后台 mcp_task 落盘在 <session>/tool-results/<file> 的图片引用前缀。
const ToolResultImagePrefix = "claude-tool-result:"

const maxToolResultImageBytes = 30 * 1024 * 1024

// ReadSessionImage 按位置（行号.块序号[.内层序号] 或 claude-tool-result:<文件名>）取回 Claude Code 记录 path 里的一张图片（media_type、base64 data）。
func ReadSessionImage(path, position string) (mediaType, data any, err error) {
	if name, ok := strings.CutPrefix(position, ToolResultImagePrefix); ok {
		return readToolResultImage(path, name)
	}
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

func readToolResultImage(sessionFile, name string) (mediaType, data any, err error) {
	if !strings.HasSuffix(sessionFile, ".jsonl") || !fsutil.IsSafePathSegment(name) {
		return nil, nil, errors.New("bad tool-result image ref")
	}
	dir := strings.TrimSuffix(sessionFile, ".jsonl")
	root, err := os.OpenRoot(filepath.Dir(sessionFile))
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	rel := filepath.Base(dir)
	for _, part := range []string{rel, filepath.Join(rel, "tool-results")} {
		st, err := root.Lstat(part)
		if err != nil || !st.IsDir() {
			return nil, nil, errors.New("tool-result image not found")
		}
	}
	f, err := root.OpenFile(filepath.Join(rel, "tool-results", name), os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxToolResultImageBytes {
		return nil, nil, errors.New("tool-result image not found")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxToolResultImageBytes+1))
	if err != nil || len(raw) > maxToolResultImageBytes {
		return nil, nil, errors.New("tool-result image too large")
	}
	mt := sessionproto.ImageOrSVGMime(raw)
	if mt == "" {
		return nil, nil, errors.New("not an image")
	}
	return mt, base64.StdEncoding.EncodeToString(raw), nil
}
