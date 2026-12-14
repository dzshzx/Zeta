package harness

import (
	"cmp"
	"io"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/lastline"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ThreadCursor 记录上次扫描停在哪里，以及最近一次输入是否还在等待回复。
type ThreadCursor struct {
	Initialized bool
	Awaiting    bool
	Event       sessionproto.ThreadEvent
	Size        int64
	Mtime       int64
	Ino         uint64
}

func (r agyRecord) ListFlags(_, _ bool) (bool, bool, bool) {
	ann := agystore.ReadAnnotation(r.agyDir, r.id)
	return ann.Pinned, ann.Archived, false
}

func (r codexRecord) ListFlags(pin, archive bool) (bool, bool, bool) {
	return pin, archive, codexstore.IsSubagentRecord(r.path)
}

func (claudeRecord) ListFlags(pin, archive bool) (bool, bool, bool) { return pin, archive, false }

func (r agyRecord) ThreadTimes(p ThreadCursor) (int64, sessionproto.ThreadEvent, sessionproto.ThreadEvent, error) {
	return readThreadTimes(r.path, p, agystore.ThreadEvent)
}

func (r claudeRecord) ThreadTimes(p ThreadCursor) (int64, sessionproto.ThreadEvent, sessionproto.ThreadEvent, error) {
	return readThreadTimes(r.path, p, claudestore.ThreadEvent)
}

func (r codexRecord) ThreadTimes(p ThreadCursor) (int64, sessionproto.ThreadEvent, sessionproto.ThreadEvent, error) {
	if strings.HasSuffix(r.path, ".zst") {
		created, ev, err := codexstore.CompressedThread(r.path)
		return created, ev, ev, err
	}
	return readThreadTimes(r.path, p, codexstore.ThreadEvent)
}

func readThreadTimes(path string, p ThreadCursor, parse func([]byte) sessionproto.ThreadEvent) (int64, sessionproto.ThreadEvent, sessionproto.ThreadEvent, error) {
	file, st, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return 0, p.Event, p.Event, err
	}
	defer file.Close()
	var created int64
	if !p.Initialized {
		lr := fsutil.NewLineReaderSize(file, 4096)
		for line, ok := lr.Next(); ok; line, ok = lr.Next() {
			if o, ok := fsutil.ParseObject(line); ok {
				created, _ = fsutil.EpochMillis(cmp.Or(fsutil.AsString(o["timestamp"]), fsutil.AsString(o["created_at"])))
				if created != 0 || o["type"] == "user" {
					break
				}
			}
		}
		if lr.Err != nil {
			return 0, p.Event, p.Event, lr.Err
		}
	}
	// 追加写入只读新行。遇到半行、截断、原子替换或压缩时重新定位最后的有效事件。
	var prev [1]byte
	if p.Initialized && p.Ino == st.Ino && st.Size > p.Size && p.Size > 0 {
		if _, err := file.ReadAt(prev[:], p.Size-1); err == nil && prev[0] == '\n' {
			lr := fsutil.NewLineReaderSize(io.NewSectionReader(file, p.Size, st.Size-p.Size), 16384)
			first, last := p.Event, p.Event
			for line, ok := lr.Next(); ok; line, ok = lr.Next() {
				ev := parse(line)
				if !ev.After(last) {
					continue
				}
				if first == p.Event || (p.Awaiting && !first.User && ev.User) {
					first = ev
				}
				last = ev
			}
			return created, first, last, lr.Err
		}
	}
	var event sessionproto.ThreadEvent
	_, err = lastline.Find(file, 0, st.Size, func(line []byte) bool {
		event = parse(line)
		return event.At > 0
	})
	return created, event, event, err
}
