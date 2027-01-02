package fsutil

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/filelock"
)

var (
	// ErrEditRead 包着 EditFile 读不出原文件的出错（不是普通文件、没权限、符号链接成环）。
	ErrEditRead = errors.New("读不了原文件")
	// ErrEditBusy 是 EditFile 重做几次都撞上不拿这把锁的程序（如命令行工具自己）改同一个文件。
	ErrEditBusy = errors.New("文件一直在被别的程序修改")
)

const (
	editAttempts = 3
	editMode     = 0o600
)

// EditFile 拿着 lockPath 这把锁对 path 读、改、写：把整份内容（不存在时 exists 为假）交给 edit，再把它返回的内容以 0600
// 原子写回符号链接的真实目标。edit 报错时不写，错误原样返回；返回 nil 内容是不用写，返回原样内容只把权限收紧到 0600。
// 写之前再核对一次：期间被不拿这把锁的程序改过时，在新内容上重做，所以 edit 可能被调多次，每次都要从收到的内容算起。
func EditFile(lockPath, path string, edit func(raw []byte, exists bool) ([]byte, error)) error {
	return filelock.WithFileLock(lockPath, func() error {
		target, err := filelock.ResolveWritePath(path)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrEditRead, err)
		}
		for range editAttempts {
			raw, mode, exists, err := readForEdit(target)
			if err != nil {
				return err
			}
			next, err := edit(bytes.Clone(raw), exists)
			if err != nil || next == nil {
				return err
			}
			if exists && bytes.Equal(next, raw) {
				if mode == editMode {
					return nil
				}
				return os.Chmod(target, editMode)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
				return err
			}
			cur, _, curExists, err := readForEdit(target)
			if err != nil {
				return err
			}
			if curExists != exists || !bytes.Equal(cur, raw) {
				continue
			}
			return atomicfile.WriteDurable(target, next, editMode)
		}
		return ErrEditBusy
	})
}

func readForEdit(path string) (raw []byte, mode fs.FileMode, exists bool, err error) {
	f, st, err := OpenForScan(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, fmt.Errorf("%w: %w", ErrEditRead, err)
	}
	defer f.Close()
	if !st.Mode().IsRegular() {
		err = &os.PathError{Op: "read", Path: path, Err: fs.ErrInvalid}
	} else {
		raw, err = io.ReadAll(f)
	}
	if err != nil {
		return nil, 0, false, fmt.Errorf("%w: %w", ErrEditRead, err)
	}
	return raw, st.Mode().Perm(), true, nil
}
