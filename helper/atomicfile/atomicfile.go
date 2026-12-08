// Package atomicfile 提供同目录临时文件同步写盘后原子替换的写文件工具。
package atomicfile

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
)

// tempPath 返回替换 path 时使用的同目录隐藏临时文件路径。
func tempPath(path, token string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+"."+token+".tmp")
}

// Write 先确保父目录存在（按 0700 创建），再以精确权限 mode 同步写入并原子替换 path（含文件与父目录同步）。
func Write(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return WriteDurable(path, data, mode)
}

// WriteAtomic 把 path 整份替换为 data，不自动建父目录；新文件权限按 0666 减去 umask。
func WriteAtomic(path string, data []byte) error {
	return replace(path, data, 0, false)
}

// WriteDurable 把 path 整份替换为 data，不自动建父目录；权限精确为 mode，且同步文件与父目录以防断电丢失。
func WriteDurable(path string, data []byte, mode os.FileMode) error {
	return replace(path, data, mode.Perm(), true)
}

// replace 的 mode 为 0 时按 0666 减去 umask 建文件，否则建好后改成精确的 mode。
func replace(path string, data []byte, mode os.FileMode, durable bool) error {
	token := make([]byte, 8)
	if _, err := rand.Read(token); err != nil {
		return err
	}
	create := os.FileMode(0o666)
	if mode != 0 {
		create = mode
	}
	tmp := tempPath(path, hex.EncodeToString(token))
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, create)
	if err != nil {
		return err
	}
	err = fill(file, data, mode, durable)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if durable {
		return syncDir(filepath.Dir(path))
	}
	return nil
}

func fill(file *os.File, data []byte, mode os.FileMode, durable bool) error {
	if mode != 0 {
		if err := file.Chmod(mode); err != nil { // 不受 umask 影响
			return err
		}
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if durable {
		return file.Sync()
	}
	return nil
}
