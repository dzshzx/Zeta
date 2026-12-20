package sessions

import (
	"context"
	"errors"
	"maps"
	"os"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/occupancy"
	"github.com/dzshzx/Zeta/helper/sessionstore"
)

// WatchOptions 是会话列表订阅的节奏。
type WatchOptions struct {
	Debounce time.Duration
	Poll     time.Duration
}

var DefaultWatchOptions = WatchOptions{Debounce: 2 * time.Second, Poll: 10 * time.Second}

// SessionsHandler 管会话列表的订阅（sessions.watch、sessions.unwatch）。
type SessionsHandler struct {
	e    *harness.Env
	opts WatchOptions

	mu      sync.Mutex
	watches map[*core.Client]*SessionWatch
}

func NewSessionsHandler(e *harness.Env, opts WatchOptions) *SessionsHandler {
	return &SessionsHandler{e: e, opts: opts, watches: map[*core.Client]*SessionWatch{}}
}

func (h *SessionsHandler) Request(c *core.Client, r core.Request) (any, error) {
	switch r.Method {
	case "sessions.unwatch":
		h.Gone(c)
		return nil, nil
	case "sessions.watch":
	default:
		return nil, errors.New("unknown method: " + r.Method)
	}
	h.mu.Lock()
	w := h.watches[c]
	if w == nil {
		w = StartSessionWatch(h.e, h.opts, c.Send)
		h.watches[c] = w
	} else {
		w.Resend()
	}
	h.mu.Unlock()
	// 等首次登记完成再确认订阅。目录扫描时其他客户端仍能操作自己的订阅。
	<-w.ready
	return nil, nil
}

func (h *SessionsHandler) Gone(c *core.Client) {
	h.mu.Lock()
	w := h.watches[c]
	delete(h.watches, c)
	h.mu.Unlock()
	if w != nil {
		w.Close()
	}
}

func (h *SessionsHandler) Idle() bool { return true }

func (h *SessionsHandler) Push(ids ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, w := range h.watches {
		w.Force(ids)
	}
}

type SessionWatch struct {
	ctx    context.Context
	cancel context.CancelFunc
	retry  bool
	e      *harness.Env
	opts   WatchOptions
	send   func(any) error
	ready  chan struct{}
	again  chan struct{}
	now    chan struct{}
	stop   chan struct{}
	done   chan struct{}

	mu     sync.Mutex
	forced map[string]bool

	notify    *os.File
	watched   map[string]watch
	cache     map[string]cached
	shown     map[string]string
	blind     bool
	marks     occupancy.ListMarks
	positions map[string]position
}

type watch struct {
	wd   int32
	mask uint32
}

type cached struct {
	size      int64
	mtime     int64
	metaStamp string
	s         harness.Summary
	ok        bool
}

const (
	fullMask = syscall.IN_CREATE | syscall.IN_DELETE | syscall.IN_MODIFY | syscall.IN_ATTRIB |
		syscall.IN_MOVED_FROM | syscall.IN_MOVED_TO | syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF
	parentMask = syscall.IN_CREATE | syscall.IN_MOVED_TO | syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF
)

func StartSessionWatch(e *harness.Env, opts WatchOptions, send func(any) error) *SessionWatch {
	ctx, cancel := context.WithCancel(context.Background())
	w := &SessionWatch{
		ctx: ctx, cancel: cancel, e: e, opts: opts, send: send,
		ready: make(chan struct{}), again: make(chan struct{}, 1), now: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}),
		watched: map[string]watch{}, cache: map[string]cached{},
	}
	go w.run()
	return w
}

func (w *SessionWatch) Resend() { wake(w.again) }

func (w *SessionWatch) Force(ids []string) {
	w.mu.Lock()
	if w.forced == nil {
		w.forced = map[string]bool{}
	}
	for _, id := range ids {
		w.forced[id] = true
	}
	w.mu.Unlock()
	wake(w.now)
}

func (w *SessionWatch) takeForced() map[string]bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	forced := w.forced
	w.forced = nil
	return forced
}

func wake(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (w *SessionWatch) Close() {
	if w.cancel != nil {
		w.cancel()
	}
	close(w.stop)
	<-w.done
}

func (w *SessionWatch) run() {
	defer close(w.done)
	events := w.open()
	defer func() {
		if w.notify != nil {
			_ = w.notify.Close()
			for range events {
			}
		}
	}()
	w.loop(events)
}

func (w *SessionWatch) loop(events <-chan bool) {
	w.ensureWatches(w.wantedDirs)
	close(w.ready)
	if w.publish(true) != nil {
		return
	}
	poll := time.NewTicker(w.opts.Poll)
	defer poll.Stop()
	var settle <-chan time.Time
	for {
		full := false
		var polled *occupancy.ListMarks
		select {
		case <-w.stop:
			return
		case ok := <-events:
			if !ok {
				events = nil
				if w.notify != nil {
					_ = w.notify.Close()
					w.notify = nil
				}
				w.blind = true
			}
			if settle == nil {
				settle = time.After(w.opts.Debounce)
			}
			continue
		case <-settle:
			settle = nil
		case <-w.now:
		case <-poll.C:
			if !w.retry && !w.blind {
				cur := w.e.OccupancyManager().SessionMarks()
				if maps.Equal(cur.Owners, w.marks.Owners) && maps.Equal(cur.External, w.marks.External) && maps.Equal(cur.Shared, w.marks.Shared) {
					continue
				}
				polled = &cur
			}
		case <-w.again:
			full = true
		}
		w.ensureWatches(w.wantedDirs)
		if w.publishWith(full, polled) != nil {
			return
		}
	}
}

func (w *SessionWatch) open() <-chan bool {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		w.blind = true
		return nil
	}
	w.notify = os.NewFile(uintptr(fd), "inotify")
	events := make(chan bool, 1)
	go readEvents(w.notify, events)
	return events
}

func readEvents(notify *os.File, events chan<- bool) {
	defer close(events)
	buf := make([]byte, 64*1024)
	for {
		n, err := notify.Read(buf)
		if err != nil {
			return
		}
		if n < syscall.SizeofInotifyEvent {
			continue
		}
		select {
		case events <- true:
		default:
		}
	}
}

func (w *SessionWatch) wantedDirs() map[string]uint32 {
	e := w.e
	dirs := []string{fsutil.DirName(e.Archive)}
	for _, d := range harnessdef.All {
		dirs = append(dirs, harness.Of(d).WatchDirs(e)...)
	}
	want := map[string]uint32{}
	for _, d := range dirs {
		if fsutil.IsDirFollow(d) {
			want[d] = fullMask
			continue
		}
		parent := existingParent(d, e.Home)
		if parent == "" {
			w.blind = true
			continue
		}
		if _, ok := want[parent]; !ok {
			want[parent] = parentMask
		}
	}
	return want
}

func existingParent(p, home string) string {
	for {
		up := fsutil.DirName(p)
		if up == "" || up == p || (home != "" && !strings.HasPrefix(up+"/", home+"/")) {
			return ""
		}
		if fsutil.IsDirFollow(up) {
			return up
		}
		p = up
	}
}

func (w *SessionWatch) ensureWatches(wanted func() map[string]uint32) {
	if w.notify == nil {
		w.blind = true
		return
	}
	for {
		w.blind = false
		if !w.syncWatches(wanted()) {
			return
		}
		select {
		case <-w.stop:
			return
		default:
		}
	}
}

func (w *SessionWatch) syncWatches(want map[string]uint32) (added bool) {
	fd := int(w.notify.Fd())
	for dir, have := range w.watched {
		if mask, ok := want[dir]; !ok || mask != have.mask || !fsutil.IsDirFollow(dir) {
			_, _ = syscall.InotifyRmWatch(fd, uint32(have.wd))
			delete(w.watched, dir)
		}
	}
	for dir, mask := range want {
		// 已登记的也再登记一次：还是原来那个目录时内核给回同一个编号；删掉重建、挪走换新的，编号会变。
		wd, err := syscall.InotifyAddWatch(fd, dir, mask)
		if err != nil {
			w.blind = true
			continue
		}
		have, ok := w.watched[dir]
		if ok && have.wd == int32(wd) {
			continue
		}
		if ok {
			_, _ = syscall.InotifyRmWatch(fd, uint32(have.wd))
		}
		w.watched[dir] = watch{wd: int32(wd), mask: mask}
		added = true
	}
	return added
}

// Snapshot 拍一次当前会话列表快照（测试或一次性拉取使用）。
func Snapshot(e *harness.Env) []fsutil.Obj {
	return (&SessionWatch{e: e}).snapshot()
}

func (w *SessionWatch) snapshot() []fsutil.Obj {
	return w.snapshotWith(nil)
}

func (w *SessionWatch) snapshotWith(pre *occupancy.ListMarks) []fsutil.Obj {
	ctx := w.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	files, marks, err := workingSetWith(ctx, w.e, sessionFiles(ctx, w.e), w.positions, pre)
	w.retry = err != nil
	w.marks = marks.ListMarks
	w.positions = marks.Order
	seen := map[string]bool{}
	kept := make(map[string]cached, len(files))
	dbRows := map[string]map[string]string{}
	var items []fsutil.Obj
	for _, path := range files {
		if ctx.Err() != nil {
			return nil
		}
		c, ok := w.summaryOf(path, dbRows)
		if !ok {
			continue
		}
		kept[path] = c
		if !c.ok || seen[c.s.ID] {
			continue
		}
		seen[c.s.ID] = true
		items = append(items, SummaryItem(c.s, marks))
	}
	w.cache = kept
	return items
}

func (w *SessionWatch) summaryOf(path string, dbRows map[string]map[string]string) (cached, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return cached{}, false
	}
	size, mtime := fi.Size(), fi.ModTime().UnixNano()
	stamp := harness.RecordMetaStamp(path, dbRows)
	if c, ok := w.cache[path]; ok && c.size == size && c.mtime == mtime && c.metaStamp == stamp {
		return c, true
	}
	var known sessionstore.ReplyMark
	if c, ok := w.cache[path]; ok && c.ok && c.size < size {
		known = sessionstore.ReplyMark{Size: c.size, At: c.s.Replied}
	}
	s, ok, err := harness.SummarizeAfter(path, known)
	if err != nil {
		return cached{}, false
	}
	return cached{size: size, mtime: mtime, metaStamp: stamp, s: s, ok: ok}, true
}

func (w *SessionWatch) publish(full bool) error {
	return w.publishWith(full, nil)
}

func (w *SessionWatch) publishWith(full bool, pre *occupancy.ListMarks) error {
	forced := w.takeForced()
	for p, c := range w.cache {
		if forced[c.s.ID] {
			delete(w.cache, p)
		}
	}
	items := w.snapshotWith(pre)
	if w.ctx != nil && w.ctx.Err() != nil {
		return w.ctx.Err()
	}
	next := make(map[string]string, len(items))
	upsert := []fsutil.Obj{}
	for _, it := range items {
		id := it["id"].(string)
		j := fsutil.CompactJSON(it)
		next[id] = j
		if full || forced[id] || w.shown[id] != j {
			upsert = append(upsert, it)
		}
	}
	remove := []string{}
	if !full {
		remove = unlisted(next, w.shown, forced)
	}
	w.shown = next
	if !full && len(upsert) == 0 && len(remove) == 0 {
		return nil
	}
	return w.send(fsutil.Obj{"type": "zeta_sessions", "full": full, "upsert": upsert, "remove": remove})
}

func unlisted(next, shown map[string]string, forced map[string]bool) []string {
	gone := map[string]bool{}
	for id := range shown {
		gone[id] = true
	}
	for id := range forced {
		gone[id] = true
	}
	remove := []string{}
	for id := range gone {
		if _, ok := next[id]; !ok {
			remove = append(remove, id)
		}
	}
	sort.Strings(remove)
	return remove
}
