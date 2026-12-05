package main

import (
	"cmp"
	"io"
	"os"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 托管的后台对话（~/.cache/<name>/hosts/<key>）：由独立的 host-run 守护进程托管，状态经 host.sock 实时获取。

// hostedProcesses 是本包仍在运行的托管进程（核心起来时接回在干活的用），顺手清掉无效残留目录和过期附件。
func hostedProcesses(e *env) []conv.Hosted {
	e.pruneUploads()
	snaps := e.hostManager().List()
	hosted := make([]conv.Hosted, 0, len(snaps))
	for _, snap := range snaps {
		hosted = append(hosted, e.hostItem(snap))
	}
	return hosted
}

func (e *env) hostItem(snap host.Snapshot) conv.Hosted {
	session := snap.Meta.Session
	var files []string
	if session != "" {
		files = e.sessionFilesNamed(session)
	}
	// 会话记录里的标题（改过的名字、自动起的标题）比启动时记下的新；都没有时才整份读一遍取开头那句
	title := ""
	if len(files) > 0 {
		title = sessionTitle(files[0])
	}
	if title == "" {
		title = snap.Meta.Title
	}
	if title == "" && len(files) > 0 {
		if s, ok, err := summarize(files[0]); err == nil && ok {
			title = runePrefix(s.preview, 40)
		}
	}
	var file string
	if len(files) > 0 {
		file = files[0]
	}
	return conv.Hosted{
		Key:        snap.Key,
		Cwd:        cmp.Or(snap.Meta.Cwd, e.tilde()),
		Title:      title,
		Harness:    sessionproto.NormalizeHarness(snap.Meta.Harness),
		Session:    session,
		File:       file,
		Lines:      snap.Lines,
		Busy:       snap.Busy,
		Pending:    snap.Pending,
		Mode:       snap.Mode,
		UserMode:   snap.Meta.UserMode,
		AllowAll:   snap.Meta.AllowAll,
		Tasks:      snap.Tasks,
		TaskEvents: snap.TaskEvents,
	}
}

// pruneUploads：应用送进来的附件留七天，够会话用完；之后清掉。
func (e *env) pruneUploads() {
	limit := float64(time.Now().UnixNano())/1e9 - 7*86400
	for _, name := range globNames(e.uploads, false, nil) {
		dir := joinPath(e.uploads, name)
		if fi, err := os.Stat(dir); err == nil && mtimeOf(fi) < limit {
			removeTree(dir)
		}
	}
}

// readText 读一个小文本文件，去掉首尾空白；读不了是空串。
func readText(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(decodeString(data))
}

// sessionTitle 是会话记录里的标题，规矩同 summarize：改过的名字（custom-title）压过自动起的（ai-title），不看先后。
// 只看这两种行（按字节筛，不解码别的行），没有标题是空串。
func sessionTitle(path string) string {
	var f titleFollower
	return f.read(path)
}

// titleFollower 跟读一份会话记录里的标题行（custom-title、ai-title）：每次只读上次之后新写完的整行，
// 换了文件或文件变短了从头读。改名是往记录末尾追加一行（cmdRename、Claude Code 的 /rename），跟读得到。
type titleFollower struct {
	path string
	off  int64
	s    summaryScan
}

// read 读到 path 现在为止的标题，照记录所属的工具读（record.title）。
func (t *titleFollower) read(path string) string { return openRecord(path).title(t) }

// readClaude 跟读 Claude Code 的记录 path；path 是空串或读不了时给出上次读到的。
func (t *titleFollower) readClaude(path string) string {
	if path != t.path {
		*t = titleFollower{path: path}
	}
	if f, err := openFile(path); err == nil {
		t.follow(f)
		f.Close()
	}
	if t.s.custom != "" {
		return t.s.custom
	}
	return t.s.ai
}

func (t *titleFollower) follow(f *os.File) {
	if fi, err := f.Stat(); err != nil || fi.Size() < t.off {
		*t = titleFollower{path: t.path}
	}
	if _, err := f.Seek(t.off, io.SeekStart); err != nil {
		return
	}
	lr := newLineReader(f)
	for line, ok := lr.next(); ok && line[len(line)-1] == '\n'; line, ok = lr.next() {
		t.off += int64(len(line))
		if has(line, `-title"`) && validUTF8(line) {
			t.s.title(line)
		}
	}
}

func validUTF8(b []byte) bool { return firstInvalidUTF8(b) < 0 }

// epochMillis 把记录里的 ISO 8601 时刻（2026-11-20T08:00:00.123Z，或带时区偏移，或不带时区按本地时间）换成毫秒。
func epochMillis(v any) (int64, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	s = strings.ReplaceAll(s, "Z", "+00:00")
	for _, layout := range []string{"2006-01-02T15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return int64(float64(t.UnixMicro()) / 1e6 * 1000), true
		}
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return int64(float64(t.UnixMicro()) / 1e6 * 1000), true
		}
	}
	return 0, false
}
