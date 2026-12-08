package fsutil

import (
	"io"
	"os"
)

// LinkExecutable 将当前可执行文件硬链接到 dst；硬链接失败时回退为流式复制并保留 0o755 权限。
func LinkExecutable(dst string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return linkOrCopyExecutable(self, dst, os.Link)
}

func linkOrCopyExecutable(src, dst string, linkFn func(string, string) error) error {
	if linkFn != nil && linkFn(src, dst) == nil {
		return nil
	}
	return copyExecutable(src, dst)
}

func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return os.Chmod(dst, 0o755)
}
