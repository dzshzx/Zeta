// Package atomicfile 提供同目录临时文件同步写盘后原子替换的写文件工具。
package atomicfile

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"time"
)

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

// Rename 将 oldpath 重命名为 newpath；在 Windows 遇瞬时句柄占用时按有界退避重试。
func Rename(oldpath, newpath string) error {
	return renameFile(oldpath, newpath)
}

// SyncDir 同步目录项以确保持久化写入在断电后不丢失（Windows 下跳过）。
func SyncDir(dir string) error {
	return syncDir(dir)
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
		err = renameFile(tmp, path)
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

// renameWithRetry 在 renameFn 返回可重试的瞬时错误（例如 Windows 杀软/索引器短暂占住句柄）时按有界退避重试。
func renameWithRetry(
	oldpath, newpath string,
	renameFn func(string, string) error,
	retryable func(error) bool,
	delays []time.Duration,
	sleep func(time.Duration),
) error {
	err := renameFn(oldpath, newpath)
	if err == nil || !retryable(err) {
		return err
	}
	for _, d := range delays {
		sleep(d)
		err = renameFn(oldpath, newpath)
		if err == nil || !retryable(err) {
			return err
		}
	}
	return err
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
