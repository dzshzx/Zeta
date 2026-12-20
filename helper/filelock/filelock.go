// Package filelock 提供进程内按真实路径键控互斥与跨进程独占文件锁（Unix 用 flock，Windows 用 LockFileEx）。
package filelock

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type fileLockEntry struct {
	mu   sync.Mutex
	refs int
}

var fileLocks = struct {
	mu sync.Mutex
	m  map[string]*fileLockEntry
}{
	m: map[string]*fileLockEntry{},
}

func acquireProcessLock(key string) func() {
	fileLocks.mu.Lock()
	entry := fileLocks.m[key]
	if entry == nil {
		entry = &fileLockEntry{}
		fileLocks.m[key] = entry
	}
	entry.refs++
	fileLocks.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		fileLocks.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(fileLocks.m, key)
		}
		fileLocks.mu.Unlock()
	}
}

// ResolveWritePath 将目标路径解引到实际要写入的目标；若解引后仍为符号链接或父目录段存在符号链接成环，返回错误。
func ResolveWritePath(path string) (string, error) {
	real, looped := resolveRealPath(path)
	if looped {
		return "", &os.PathError{Op: "readlink", Path: path, Err: lockLoopErr}
	}
	if fi, err := os.Lstat(real); (err == nil && fi.Mode()&fs.ModeSymlink != 0) || (err != nil && errors.Is(err, lockLoopErr)) {
		return "", &os.PathError{Op: "readlink", Path: path, Err: lockLoopErr}
	}
	return real, nil
}

// LockFile 拿住 lockPath 这把锁（进程内互斥锁 + 跨进程文件锁：Unix 为 flock，Windows 为 LockFileEx），
// 拿到前一直等，返回放开锁的回调。
// 进程内按解析符号链接后的锁文件路径键控互斥锁，避免进程内锁与跨进程文件锁割裂。锁不可重入。
// 锁要跨函数拿着、或拿锁的出错要另外报时用它，其余用 WithFileLock。
func LockFile(lockPath string) (func(), error) {
	if lockPath == "" {
		return nil, os.ErrInvalid
	}
	target, err := ResolveWritePath(lockPath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return nil, err
	}
	releaseProc := acquireProcessLock(target)
	unlockFile, err := lockOSFile(target)
	if err != nil {
		releaseProc()
		return nil, err
	}
	return func() {
		unlockFile()
		releaseProc()
	}, nil
}

// WithFileLock 拿着 lockPath 这把锁（见 LockFile）运行 fn。
func WithFileLock(lockPath string, fn func() error) error {
	unlock, err := LockFile(lockPath)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

type resolvedLink struct {
	path string
	done bool
}

type resolverItem struct {
	part   string
	marker bool
}

type pathResolver struct {
	root   string
	path   string
	stack  []resolverItem
	count  int
	seen   map[string]resolvedLink
	looped bool
}

func splitRootAndParts(p string) (root string, parts []string) {
	vol := filepath.VolumeName(p)
	rest := p[len(vol):]
	sep := string(filepath.Separator)
	if vol != "" {
		root = vol + sep
	} else {
		root = sep
	}
	trimmed := strings.Trim(rest, `/\`)
	if trimmed == "" {
		return root, nil
	}
	return root, strings.FieldsFunc(trimmed, func(r rune) bool { return r == '/' || r == '\\' })
}

func resolveRealPath(name string) (string, bool) {
	abs := name
	if !filepath.IsAbs(abs) {
		if wd, err := os.Getwd(); err == nil {
			abs = filepath.Join(wd, abs)
		}
	}
	root, parts := splitRootAndParts(abs)
	r := pathResolver{
		root: root,
		path: root,
		seen: map[string]resolvedLink{},
	}
	r.push(parts)
	for r.count > 0 && !r.looped {
		r.step()
	}
	return r.path, r.looped
}

func (r *pathResolver) push(parts []string) {
	for i := len(parts) - 1; i >= 0; i-- {
		r.stack = append(r.stack, resolverItem{part: parts[i]})
	}
	r.count += len(parts)
}

func (r *pathResolver) pop() resolverItem {
	it := r.stack[len(r.stack)-1]
	r.stack = r.stack[:len(r.stack)-1]
	return it
}

func (r *pathResolver) step() {
	it := r.pop()
	if it.marker {
		r.seen[r.pop().part] = resolvedLink{path: r.path, done: true}
		return
	}
	r.count--
	switch it.part {
	case "", ".":
		return
	case "..":
		if r.path != r.root {
			parent := filepath.Dir(r.path)
			if len(parent) < len(r.root) {
				parent = r.root
			}
			r.path = parent
		}
		return
	}
	next := filepath.Join(r.path, it.part)
	fi, err := os.Lstat(next)
	if err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		r.path = next
		return
	}
	if link, ok := r.seen[next]; ok {
		if !link.done {
			r.looped = true
			r.path = next
			return
		}
		r.path = link.path
		return
	}
	target, err := os.Readlink(next)
	if err != nil {
		r.path = next
		return
	}
	var targetParts []string
	if filepath.IsAbs(target) {
		var targetRoot string
		targetRoot, targetParts = splitRootAndParts(target)
		r.root = targetRoot
		r.path = targetRoot
	} else {
		trimmed := strings.Trim(target, `/\`)
		if trimmed != "" {
			targetParts = strings.FieldsFunc(trimmed, func(r rune) bool { return r == '/' || r == '\\' })
		}
	}
	if len(targetParts) == 0 {
		r.seen[next] = resolvedLink{path: r.path, done: true}
		return
	}
	r.seen[next] = resolvedLink{}
	r.stack = append(r.stack, resolverItem{part: next}, resolverItem{marker: true})
	r.push(targetParts)
}
