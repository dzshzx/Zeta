// Package filelock 提供进程内按真实路径键控互斥与跨进程独占文件锁（Unix 用 flock，Windows 用 LockFileEx）。
package filelock

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ErrBusy 表示非阻塞 TryLock 时锁已被当前进程内其他调用方或其他进程持有。
var ErrBusy = errors.New("filelock: lock busy")

var pollBackoffs = []time.Duration{
	2 * time.Millisecond,
	5 * time.Millisecond,
	10 * time.Millisecond,
	25 * time.Millisecond,
	50 * time.Millisecond,
}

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

func acquireEntry(key string) *fileLockEntry {
	fileLocks.mu.Lock()
	entry := fileLocks.m[key]
	if entry == nil {
		entry = &fileLockEntry{}
		fileLocks.m[key] = entry
	}
	entry.refs++
	fileLocks.mu.Unlock()
	return entry
}

func releaseEntryRef(key string, entry *fileLockEntry) {
	fileLocks.mu.Lock()
	entry.refs--
	if entry.refs == 0 {
		delete(fileLocks.m, key)
	}
	fileLocks.mu.Unlock()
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

func absWithoutClean(p string) (string, error) {
	if filepath.IsAbs(p) {
		return p, nil
	}
	if vol := filepath.VolumeName(p); vol != "" {
		// Windows 盘符相对路径（如 C:a\link\..\app.lock）：仅对盘符本身取 Abs，避免 Clean 折叠后续 ..。
		base, err := filepath.Abs(vol)
		if err != nil {
			return "", err
		}
		rest := p[len(vol):]
		if rest == "" {
			return base, nil
		}
		if isPathSep(rune(rest[0])) || strings.HasSuffix(base, string(filepath.Separator)) || (runtime.GOOS == "windows" && strings.HasSuffix(base, "/")) {
			return base + rest, nil
		}
		return base + string(filepath.Separator) + rest, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" && len(p) > 0 && isPathSep(rune(p[0])) {
		return filepath.VolumeName(wd) + p, nil
	}
	if strings.HasSuffix(wd, string(filepath.Separator)) || (runtime.GOOS == "windows" && strings.HasSuffix(wd, "/")) {
		return wd + p, nil
	}
	return wd + string(filepath.Separator) + p, nil
}

func lastPathSepIndex(s string) int {
	if runtime.GOOS == "windows" {
		return strings.LastIndexAny(s, `/\`)
	}
	return strings.LastIndexByte(s, '/')
}

func splitLockParentBase(abs string) (parent, base string) {
	vol := filepath.VolumeName(abs)
	rest := abs[len(vol):]
	// 去除尾部多余路径分隔符，保留根路径分隔符。
	for len(rest) > 1 && isPathSep(rune(rest[len(rest)-1])) {
		rest = rest[:len(rest)-1]
	}
	if rest == "" || (len(rest) == 1 && isPathSep(rune(rest[0]))) {
		return vol + rest, ""
	}
	idx := lastPathSepIndex(rest)
	if idx < 0 {
		return vol, rest
	}
	if idx == 0 {
		return vol + rest[:1], rest[1:]
	}
	parentPart := rest[:idx]
	for len(parentPart) > 1 && isPathSep(rune(parentPart[len(parentPart)-1])) {
		parentPart = parentPart[:len(parentPart)-1]
	}
	return vol + parentPart, rest[idx+1:]
}

func prepareLockTarget(lockPath string) (string, error) {
	if lockPath == "" {
		return "", os.ErrInvalid
	}
	// 直接拼接 cwd 而非调用 filepath.Abs，防止 filepath.Clean 在解引父目录符号链接之前折叠 ..。
	abs, err := absWithoutClean(lockPath)
	if err != nil {
		return "", err
	}
	vol := filepath.VolumeName(abs)
	rest := abs[len(vol):]
	if len(rest) > 0 && isPathSep(rune(rest[len(rest)-1])) {
		return "", fmt.Errorf("%w: lock path %q must name a file, not a directory", os.ErrInvalid, lockPath)
	}
	parent, base := splitLockParentBase(abs)
	if base == "" || base == "." || base == ".." {
		return "", fmt.Errorf("%w: lock path %q must name a file, not a directory", os.ErrInvalid, lockPath)
	}
	// 先将未经词法折叠的父目录交给 ResolveWritePath 逐段解引符号链接后再处理 ..，
	// 保留最终锁文件名交由 openLockFile（Unix 携带 O_NOFOLLOW）打开，拒绝符号链接锁文件。
	realDir, err := ResolveWritePath(parent)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(realDir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(realDir, base), nil
}

func acquireFileLock(lockPath string, blocking bool) (func(), error) {
	target, err := prepareLockTarget(lockPath)
	if err != nil {
		return nil, err
	}
	entry := acquireEntry(target)
	if blocking {
		entry.mu.Lock()
	} else if !entry.mu.TryLock() {
		releaseEntryRef(target, entry)
		return nil, ErrBusy
	}
	unlockFile, err := lockOSFile(target, blocking)
	if err != nil {
		entry.mu.Unlock()
		releaseEntryRef(target, entry)
		return nil, err
	}
	return func() {
		unlockFile()
		entry.mu.Unlock()
		releaseEntryRef(target, entry)
	}, nil
}

// LockFile 拿住 lockPath 这把锁（进程内互斥锁 + 跨进程文件锁：Unix 为 flock，Windows 为 LockFileEx），
// 拿到前一直等，返回放开锁的回调。
// 进程内按解析父目录符号链接后的锁文件路径键控互斥锁，避免进程内锁与跨进程文件锁割裂。
// 最终锁文件本身不应为符号链接（Unix 平台打开时使用 O_NOFOLLOW 拒绝）。锁不可重入。
// 锁要跨函数拿着、或拿锁的出错要另外报时用它，其余用 WithFileLock。
func LockFile(lockPath string) (func(), error) {
	return acquireFileLock(lockPath, true)
}

// TryLock 非阻塞尝试拿住 lockPath 这把锁（进程内 TryLock + 跨进程非阻塞文件锁：
// Unix 为 LOCK_EX|LOCK_NB，Windows 为 LOCKFILE_EXCLUSIVE_LOCK|LOCKFILE_FAIL_IMMEDIATELY）。
// 锁已被占用时立即返回 ErrBusy。
func TryLock(lockPath string) (func(), error) {
	return acquireFileLock(lockPath, false)
}

func nextBackoff(ctx context.Context, attempt int) time.Duration {
	d := pollBackoffs[min(attempt, len(pollBackoffs)-1)]
	if dl, ok := ctx.Deadline(); ok {
		if rem := time.Until(dl); rem < d {
			return max(rem, 0)
		}
	}
	return d
}

func lockFileContext(ctx context.Context, lockPath string) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target, err := prepareLockTarget(lockPath)
	if err != nil {
		return nil, err
	}
	entry := acquireEntry(target)
	var (
		procLocked bool
		file       *os.File
		timer      *time.Timer
		acquired   bool
	)
	defer func() {
		if timer != nil {
			timer.Stop()
		}
		if acquired {
			return
		}
		if file != nil {
			_ = file.Close()
		}
		if procLocked {
			entry.mu.Unlock()
		}
		releaseEntryRef(target, entry)
	}()

	wait := func(attempt int) error {
		d := nextBackoff(ctx, attempt)
		if timer == nil {
			timer = time.NewTimer(d)
		} else {
			timer.Reset(d)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}

	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !procLocked {
			if !entry.mu.TryLock() {
				if err := wait(attempt); err != nil {
					return nil, err
				}
				continue
			}
			procLocked = true
		}
		if file == nil {
			f, err := openLockFile(target)
			if err != nil {
				return nil, err
			}
			file = f
		}
		err := tryLockOSHandle(file)
		if err == nil {
			acquired = true
			unlockFile := unlockAndClose(file)
			return func() {
				unlockFile()
				entry.mu.Unlock()
				releaseEntryRef(target, entry)
			}, nil
		}
		if !errors.Is(err, ErrBusy) {
			return nil, err
		}
		// 退避等待前释放句柄与进程内锁，既避免堵住同进程协程，也确保唤醒后重开当前路径以防 Unix unlink+recreate 误锁旧 inode。
		_ = file.Close()
		file = nil
		entry.mu.Unlock()
		procLocked = false
		if err := wait(attempt); err != nil {
			return nil, err
		}
	}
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

// WithFileLockContext 在 ctx 未取消/超时前轮询获取 lockPath 独占锁并执行 fn。
func WithFileLockContext(ctx context.Context, lockPath string, fn func() error) error {
	unlock, err := lockFileContext(ctx, lockPath)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

// WithFileLockTimeout 在 timeout 内获取 lockPath 独占锁并执行 fn。
func WithFileLockTimeout(lockPath string, timeout time.Duration, fn func() error) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return WithFileLockContext(ctx, lockPath, fn)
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

func isPathSep(r rune) bool {
	return r == '/' || (runtime.GOOS == "windows" && r == '\\')
}

func trimPathSeps(s string) string {
	if runtime.GOOS == "windows" {
		return strings.Trim(s, `/\`)
	}
	return strings.Trim(s, "/")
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
	trimmed := trimPathSeps(rest)
	if trimmed == "" {
		return root, nil
	}
	return root, strings.FieldsFunc(trimmed, isPathSep)
}

func resolveRealPath(name string) (string, bool) {
	abs, err := absWithoutClean(name)
	if err != nil {
		abs = name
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
		trimmed := trimPathSeps(target)
		if trimmed != "" {
			targetParts = strings.FieldsFunc(trimmed, isPathSep)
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
