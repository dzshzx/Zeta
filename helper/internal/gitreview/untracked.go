package gitreview

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

// 未跟踪文件不会出现在 git diff 中。只读 ls-files 排除了忽略规则之后列出的文件，
// 不跑 git add -N，也不把链接指向的文件内容当作新增行。
func (r *repo) untracked(path string, out *coreapi.ReviewResult) error {
	args := []string{"ls-files", "--others", "--exclude-standard", "-z", "--"}
	if path != "" {
		args = append(args, path)
	}
	data, cut, err := r.run(maxList, args...)
	if err != nil {
		return r.mapErr(err, readError)
	}
	out.Truncated = out.Truncated || cut
	if len(data) == 0 {
		return nil
	}
	root, err := os.OpenRoot(r.dir)
	if err != nil {
		return readError
	}
	defer root.Close()
	deleted := make(map[string]int)
	for i, f := range out.Files {
		if f.Status == "D" {
			deleted[f.Path] = i
		}
	}
	budget := 8 * maxPatch
	for len(data) > 0 {
		name, rest, ok := bytes.Cut(data, []byte{0})
		if !ok {
			break
		}
		data = rest
		p := string(name)
		if !validPath(p) || (path != "" && p != path) {
			continue
		}
		if len(out.Files) >= maxFiles {
			out.Truncated = true
			break
		}
		if perr := r.parentErr(); perr != nil {
			return perr
		}
		if r.ctx.Err() != nil {
			return readError
		}
		limit := min(maxPatch, budget)
		f := coreapi.ReviewFile{Path: p, Status: "?", Truncated: true}
		if limit > 0 {
			content, mode, err := readNew(root, p, limit)
			if err != nil && path != "" {
				return readError
			}
			if err == nil {
				budget -= len(content)
				f.Truncated = len(content) > limit
				f.Binary = bytes.IndexByte(content[:min(len(content), 8192)], 0) >= 0
				if !f.Binary {
					f.Added = bytes.Count(content, []byte{'\n'})
					if len(content) > 0 && content[len(content)-1] != '\n' {
						f.Added++
					}
				}
				if path != "" {
					appendNewPatch(out, f, mode, content)
					return nil
				}
			}
		}
		// 暂存删除又在原位置新建时，清单只列一次，详情保留删除与新建两个补丁。
		if i, ok := deleted[p]; ok {
			f.Status = "M"
			f.Deleted = out.Files[i].Deleted
			f.Binary = f.Binary || out.Files[i].Binary
			out.Files[i] = f
		} else {
			out.Files = append(out.Files, f)
		}
	}
	return nil
}

func appendNewPatch(out *coreapi.ReviewResult, f coreapi.ReviewFile, mode string, data []byte) {
	out.Binary = out.Binary || f.Binary
	if out.Binary {
		return
	}
	out.Diff += newPatch(f, mode, data)
	out.Truncated = out.Truncated || f.Truncated || len(out.Diff) > maxPatch
	if len(out.Diff) > maxPatch {
		out.Diff = out.Diff[:maxPatch]
	}
	out.Diff = strings.ToValidUTF8(out.Diff, "�")
}

func readNew(root *os.Root, path string, limit int) ([]byte, string, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := root.Readlink(path)
		return []byte(target), "120000", err
	}
	if !info.Mode().IsRegular() {
		return nil, "", readError
	}
	f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	mode := "100644"
	if info.Mode()&0111 != 0 {
		mode = "100755"
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	return b, mode, err
}

func newPatch(f coreapi.ReviewFile, mode string, data []byte) string {
	var b strings.Builder
	src, dst := "a/"+f.Path, "b/"+f.Path
	if strings.ContainsAny(f.Path, "\n\t\r\"\\") {
		src, dst = strconv.Quote(src), strconv.Quote(dst)
	}
	fmt.Fprintf(&b, "diff --git %s %s\nnew file mode %s\n", src, dst, mode)
	if f.Added == 0 {
		return b.String()
	}
	fmt.Fprintf(&b, "--- /dev/null\n+++ %s\n@@ -0,0 +1,%d @@\n", dst, f.Added)
	for len(data) > 0 {
		line, rest, newline := bytes.Cut(data, []byte{'\n'})
		b.WriteByte('+')
		b.Write(line)
		b.WriteByte('\n')
		if !newline && !f.Truncated {
			b.WriteString("\\ No newline at end of file\n")
		}
		data = rest
	}
	return b.String()
}
