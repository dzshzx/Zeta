package files

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// AssetErrorText 返回 file-asset 写到标准错误的内容。中间目录不存在或不是目录时，网页都按资源缺失处理。
func AssetErrorText(err error) string {
	switch code := pathError(err); code {
	case "not_dir":
		return "missing"
	case "missing", "denied":
		return code
	default:
		return err.Error()
	}
}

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
		// os.Root 拒绝越界链接时没有系统调用错误码。向预览页按拒绝访问处理，保留真实的磁盘错误。
		if _, ok := errors.AsType[syscall.Errno](err); !ok {
			return errors.Join(os.ErrPermission, err)
		}
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return os.ErrPermission
	}
	_, err = io.Copy(dst, f)
	return err
}
