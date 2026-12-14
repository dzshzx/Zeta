package harness

import (
	"cmp"
	"context"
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

func (r agyRecord) ThreadTimes(ctx context.Context, p ThreadCursor) (int64, sessionproto.ThreadEvent, sessionproto.ThreadEvent, error) {
	return readThreadTimes(ctx, r.path, p, agystore.ThreadEvent)
}

func (r claudeRecord) ThreadTimes(ctx context.Context, p ThreadCursor) (int64, sessionproto.ThreadEvent, sessionproto.ThreadEvent, error) {
	return readThreadTimes(ctx, r.path, p, claudestore.ThreadEvent)
}

func (r codexRecord) ThreadTimes(ctx context.Context, p ThreadCursor) (int64, sessionproto.ThreadEvent, sessionproto.ThreadEvent, error) {
	if strings.HasSuffix(r.path, ".zst") {
		stream, err := codexstore.OpenCompressedThread(r.path)
		if err != nil {
			return 0, p.Event, p.Event, err
		}
		defer stream.Close()
		return foldThread(ctx, stream, p, codexstore.ThreadEvent)
	}
	return readThreadTimes(ctx, r.path, p, codexstore.ThreadEvent)
}

func readThreadTimes(ctx context.Context, path string, p ThreadCursor, parse func([]byte) sessionproto.ThreadEvent) (int64, sessionproto.ThreadEvent, sessionproto.ThreadEvent, error) {
	file, st, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return 0, p.Event, p.Event, err
	}
	defer file.Close()
	// 只有追加到完整行后才能跳过已读部分。替换、截断或半行都从头折叠。
	if p.Initialized {
		var prev [1]byte
		var off int64
		if p.Ino == st.Ino && st.Size > p.Size && p.Size > 0 {
			if _, err := file.ReadAt(prev[:], p.Size-1); err == nil && prev[0] == '\n' {
				off = p.Size
			}
		}
		return foldThread(ctx, io.NewSectionReader(file, off, st.Size-off), p, parse)
	}
	// 只建历史基线时不需要折叠中间所有轮次。
	var created int64
	lr := fsutil.NewLineReaderSize(file, 4096)
	for line, ok := lr.Next(); ok; line, ok = lr.Next() {
		if err := ctx.Err(); err != nil {
			return 0, p.Event, p.Event, err
		}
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
	var event sessionproto.ThreadEvent
	_, err = lastline.Find(file, 0, st.Size, func(line []byte) bool {
		if ctx.Err() != nil {
			return true
		}
		event = parse(line)
		return event.At > 0
	})
	return created, event, event, cmp.Or(err, ctx.Err())
}

// 同一批读到输入和完整回答时按首次续聊上浮，末条只用于下次去重。
func foldThread(ctx context.Context, src io.Reader, p ThreadCursor, parse func([]byte) sessionproto.ThreadEvent) (int64, sessionproto.ThreadEvent, sessionproto.ThreadEvent, error) {
	lr := fsutil.NewLineReaderSize(src, 16384)
	first, last := p.Event, p.Event
	var created int64
	for line, ok := lr.Next(); ok; line, ok = lr.Next() {
		if err := ctx.Err(); err != nil {
			return 0, p.Event, p.Event, err
		}
		if !p.Initialized && created == 0 {
			if o, ok := fsutil.ParseObject(line); ok {
				created, _ = fsutil.EpochMillis(o["timestamp"])
			}
		}
		ev := parse(line)
		if !ev.After(last) {
			continue
		}
		if first == p.Event || (p.Awaiting && !first.User && ev.User) {
			first = ev
		}
		last = ev
	}
	if !p.Initialized {
		first = last
	}
	return created, first, last, lr.Err
}
