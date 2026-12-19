package sessions

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/occupancy"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const ListLimit = harness.ListLimit

// SessionMarks 是列表每一项要带的几样标记，按会话 id。
type SessionMarks struct {
	occupancy.ListMarks
	Archived map[string]bool
	Pinned   map[string]bool
	Order    map[string]position
}

// SummaryItem 把会话概要和标记合成推送/查询项。
func SummaryItem(s harness.Summary, marks SessionMarks) fsutil.Obj {
	archived, pinned := marks.Archived[s.ID], marks.Pinned[s.ID]
	if s.OwnMarks {
		archived, pinned = s.Archived, s.Pinned
	}
	pos, ok := marks.Order[s.ID]
	if !ok {
		pos.Rank = float64(s.Created)
	}
	item := fsutil.Obj{
		"id": s.ID, "file": s.File, "cwd": s.Cwd, "title": s.Title,
		"preview": s.Preview, "preview_code": s.PreviewCode(),
		"updated": s.Updated, "created": s.Created, "replied": cmp.Or(s.Replied, s.Created),
		"rank": pos.Rank, "rank_rev": pos.Rev, "harness": cmp.Or(s.Harness, sessionproto.HarnessClaude),
		"external": marks.External[s.ID], "archived": archived, "pinned": pinned,
		"live": marks.Owners[s.ID] != "",
	}
	if code, ok := marks.Shared[s.ID]; ok {
		item["shared"] = true
		if code != "" {
			item["shared_note_code"] = code
			item["shared_note"] = locales.Msg{Key: code}.String()
		}
	}
	return item
}

func ReadSessionMarks(e *harness.Env) SessionMarks {
	return readSessionMarks(e, positions(ReadMarkLines(e.Order)), nil)
}

func readSessionMarks(e *harness.Env, order map[string]position, pre *occupancy.ListMarks) SessionMarks {
	var m occupancy.ListMarks
	if pre != nil {
		m = *pre
	} else {
		m = e.OccupancyManager().SessionMarks()
	}
	return SessionMarks{
		ListMarks: m,
		Archived:  ArchivedSessions(e),
		Pinned:    PinnedSessions(e),
		Order:     order,
	}
}

func ArchivedSessions(e *harness.Env) map[string]bool { return ReadMarks(e.Archive) }
func PinnedSessions(e *harness.Env) map[string]bool   { return ReadMarks(e.Pinned) }

func ReadMarks(path string) map[string]bool {
	ids := map[string]bool{}
	for id := range ReadMarkLines(path) {
		ids[id] = true
	}
	return ids
}

func ReadMarkLines(path string) map[string]string {
	marks := map[string]string{}
	data, err := fsutil.ReadRegularFile(path)
	if err != nil {
		return marks
	}
	return parseMarkLines(data)
}

func parseMarkLines(data []byte) map[string]string {
	marks := map[string]string{}
	for _, line := range strings.Split(fsutil.DecodeString(data), "\n") {
		if id, value, _ := strings.Cut(strings.TrimSpace(line), " "); id != "" {
			marks[id] = value
		}
	}
	return marks
}

func ArchiveSessions(e *harness.Env, sessions []string, on bool) error {
	return markEach(e, harness.MarkArchived, e.Archive, sessions, on)
}

func PinSessions(e *harness.Env, sessions []string, on bool) error {
	return markEach(e, harness.MarkPinned, e.Pinned, sessions, on)
}

func markEach(e *harness.Env, mark, path string, sessions []string, on bool) error {
	var local []string
	for _, id := range sessions {
		done, err := markOwn(e, id, mark, on)
		if err != nil {
			return err
		}
		if !done {
			local = append(local, id)
		}
	}
	if len(local) == 0 {
		return nil
	}
	return markSessions(e, path, local, on)
}

func markOwn(e *harness.Env, id, mark string, on bool) (bool, error) {
	for _, h := range harness.All {
		if done, err := h.Mark(e, id, mark, on); done || err != nil {
			return done, err
		}
	}
	return false, nil
}

func markSessions(e *harness.Env, path string, sessions []string, on bool) error {
	return editMarks(e, path, func(marks map[string]string) {
		for _, id := range sessions {
			if on {
				marks[id] = ""
			} else {
				delete(marks, id)
			}
		}
	})
}

func editMarks(e *harness.Env, path string, edit func(marks map[string]string)) error {
	return lockedMarks(context.Background(), path, func(marks map[string]string) bool {
		if len(marks) > 0 {
			existing := e.SessionIDs()
			for id := range marks {
				if !existing[id] && (!fsutil.IsSessionID(id) || len(e.SessionFilesNamed(id)) == 0) {
					delete(marks, id)
				}
			}
		}
		edit(marks)
		return true
	})
}

func lockedMarks(ctx context.Context, path string, edit func(map[string]string) bool) error {
	if err := os.MkdirAll(fsutil.DirName(path), 0o777); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0o666)
	if err != nil {
		return err
	}
	defer lock.Close()
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	data, err := fsutil.ReadRegularFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	marks := parseMarkLines(data)
	if !edit(marks) {
		return nil
	}
	var b strings.Builder
	for _, id := range slices.Sorted(maps.Keys(marks)) {
		b.WriteString(id)
		if v := marks[id]; v != "" {
			b.WriteString(" " + v)
		}
		b.WriteString("\n")
	}
	if bytes.Equal(data, []byte(b.String())) {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fsutil.WriteFileAtomic(path, []byte(b.String()))
}

func ListedFiles(e *harness.Env) []string {
	ctx := context.Background()
	files, _, _ := workingSet(ctx, e, sessionFiles(ctx, e), nil)
	return files
}

func newestListed(newest []string) []string {
	files := make([]string, 0, min(len(newest), ListLimit))
	for _, path := range newest {
		if len(files) == ListLimit {
			break
		}
		if !harness.IsSubagentRecord(path) {
			files = append(files, path)
		}
	}
	return files
}

func LookupSessions(e *harness.Env, ids []string) []fsutil.Obj {
	marks := ReadSessionMarks(e)
	items := []fsutil.Obj{}
	files := e.SessionFilesByID(context.Background(), ids)
	for _, id := range ids {
		for _, f := range validCopies(context.Background(), SortedSessionFiles(files[id])) {
			s, ok, err := f.record.Summarize(&claudestore.ReplyMark{})
			if err == nil && ok {
				items = append(items, SummaryItem(s, marks))
				break
			}
		}
	}
	return items
}

func SessionTitles(e *harness.Env, cwd string) []string {
	files := e.SessionFiles()
	fsutil.SortNewestFirst(files)
	var titles []string
	for _, path := range newestListed(files) {
		if s, ok, err := harness.Summarize(path); err == nil && ok && s.Cwd == any(cwd) && s.Title != "" {
			titles = append(titles, s.Title)
		}
	}
	return titles
}
