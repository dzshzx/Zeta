package files

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const statHeadBytes = 4096

// statAbs 展开 ~ 并规整路径后取元信息；相对路径与取不到元信息时返回带 code 的 CodedError。
func statAbs(expandUser func(string) string, path string) (string, os.FileInfo, error) {
	if expandUser != nil {
		path = expandUser(path)
	}
	if !strings.HasPrefix(path, "/") {
		return "", nil, fsutil.NewCodedError("error", errors.New("path must be absolute"))
	}
	path = fsutil.NormPath(path)
	info, err := os.Stat(path)
	if err != nil {
		return "", nil, fileProblem(err)
	}
	return path, info, nil
}

// StatFile 查看主机上的路径 path（支持 ~ 展开），返回元信息与识别出的预览种类。
// 目录返回 Dir=true；普通文件读前 4 KiB 经 sessionproto.ClassifyFile 分类；
// 不存在、无权限或非普通文件/目录返回带 code 的 CodedError（missing / denied / not_file / error）。
func StatFile(expandUser func(string) string, path string) (sessionproto.FileStat, error) {
	path, info, err := statAbs(expandUser, path)
	if err != nil {
		return sessionproto.FileStat{}, err
	}
	out := sessionproto.FileStat{
		Path:  path,
		Name:  displayName(filepath.Base(path)),
		Dir:   info.IsDir(),
		Size:  info.Size(),
		Mtime: info.ModTime().UnixNano(),
	}
	if info.IsDir() {
		out.Kind = sessionproto.ArtifactBinary
		return out, nil
	}
	if !info.Mode().IsRegular() {
		return sessionproto.FileStat{}, fsutil.NewCodedError("not_file", errors.New(path+" is not a regular file"))
	}
	head, err := readHead(path, statHeadBytes)
	if err != nil {
		return sessionproto.FileStat{}, fileProblem(err)
	}
	head = fsutil.TrimPartialRune(head)
	kind, mime := sessionproto.ClassifyFile(out.Name, head)
	// 纯文本可能用 GB18030 编码，UTF-8 校验失败但无 NUL 且解码为可读文本时归为文本预览（含 CSV/TSV/Markdown/HTML 等）。
	if kind == sessionproto.ArtifactBinary && len(head) > 0 && bytes.IndexByte(head, 0) < 0 {
		if text, ok := decodeGB18030(head); ok && oddChars(text)*20 <= utf8.RuneCountInString(text) {
			kind, mime = sessionproto.ClassifyTextFile(out.Name, []byte(text))
		}
	}
	out.Kind = kind
	out.Mime = mime
	return out, nil
}
