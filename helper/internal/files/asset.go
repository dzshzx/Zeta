package files

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// WriteHTMLAsset 由主机在文档目录内打开资源，路径中的符号链接也不能越出目录。
func WriteHTMLAsset(dst io.Writer, document, asset string) error {
	if !filepath.IsAbs(document) || !filepath.IsAbs(asset) {
		return os.ErrInvalid
	}
	dir := filepath.Dir(document)
	rel, err := filepath.Rel(dir, asset)
	if err != nil || !filepath.IsLocal(rel) {
		return os.ErrPermission
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("预览资源必须是普通文件")
	}
	_, err = io.Copy(dst, f)
	return err
}
