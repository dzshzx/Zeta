package sessions

import (
	"cmp"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const ListLimit = harness.ListLimit

// SessionMarks 是列表每一项要带的几样标记，按会话 id。
type SessionMarks struct {
	External map[string]bool
	Live     map[string]bool
	Archived map[string]bool
	Pinned   map[string]bool
	Order    map[string]float64
}

// SummaryItem 把会话概要和标记合成推送/查询项。
func SummaryItem(s harness.Summary, marks SessionMarks) fsutil.Obj {
	archived, pinned := marks.Archived[s.ID], marks.Pinned[s.ID]
	if s.OwnMarks {
		archived, pinned = s.Archived, s.Pinned
	}
	rank := float64(s.Created)
	if r, ok := marks.Order[s.ID]; ok {
		rank = r
	}
	return fsutil.Obj{
		"id": s.ID, "file": s.File, "cwd": s.Cwd, "title": s.Title,
		"preview": s.Preview, "preview_code": s.PreviewCode(),
		"updated": s.Updated, "created": s.Created, "replied": cmp.Or(s.Replied, s.Created),
		"rank": rank, "harness": cmp.Or(s.Harness, sessionproto.HarnessClaude),
		"external": marks.External[s.ID], "archived": archived, "pinned": pinned,
		"live": marks.Live[s.ID],
	}
}

func ReadSessionMarks(e *harness.Env) SessionMarks {
	live, external := e.OccupancyManager().SessionMarks()
	return SessionMarks{
		External: external,
		Live:     live,
		Archived: ArchivedSessions(e),
		Pinned:   PinnedSessions(e),
		Order:    SessionOrder(e),
	}
}

func LiveKey(live map[string]bool) string {
	return strings.Join(slices.Sorted(maps.Keys(live)), " ")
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
	data, err := os.ReadFile(path)
	if err != nil {
		return marks
	}
	for _, line := range strings.Split(fsutil.DecodeString(data), "\n") {
		if id, value, _ := strings.Cut(strings.TrimSpace(line), " "); id != "" {
			marks[id] = value
		}
	}
	return marks
}

func SessionOrder(e *harness.Env) map[string]float64 {
	order := map[string]float64{}
	for id, value := range ReadMarkLines(e.Order) {
		if rank, err := strconv.ParseFloat(value, 64); err == nil && !math.IsInf(rank, 0) && !math.IsNaN(rank) {
			order[id] = rank
		}
	}
	return order
}

func OrderSession(e *harness.Env, id string, rank float64) error {
	return editMarks(e, e.Order, func(marks map[string]string) {
		marks[id] = strconv.FormatFloat(rank, 'g', -1, 64)
	})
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
	if err := os.MkdirAll(fsutil.DirName(path), 0o777); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0o666)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	marks := ReadMarkLines(path)
	if len(marks) > 0 {
		existing := e.SessionIDs()
		for id := range marks {
			if !existing[id] {
				delete(marks, id)
			}
		}
	}
	edit(marks)
	var b strings.Builder
	for _, id := range slices.Sorted(maps.Keys(marks)) {
		b.WriteString(id)
		if v := marks[id]; v != "" {
			b.WriteString(" " + v)
		}
		b.WriteString("\n")
	}
	return fsutil.WriteFileAtomic(path, []byte(b.String()))
}

func ListedFiles(e *harness.Env, pinned map[string]bool) []string {
	files := e.SessionFiles()
	fsutil.SortNewestFirst(files)
	return ListedFrom(e, files, pinned)
}

// newestListed 是最新的 ListLimit 份会单独列出的记录；子代理的不列，也不占名额。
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

func ListedFrom(e *harness.Env, newest []string, pinned map[string]bool) []string {
	files := newestListed(newest)
	listed := make(map[string]bool, len(files))
	for _, path := range files {
		listed[harness.SessionIDOfPath(path)] = true
	}
	var far []string
	for id := range pinned {
		if listed[id] {
			continue
		}
		if path := e.SessionFile(id); path != "" {
			far = append(far, path)
		}
	}
	fsutil.SortNewestFirst(far)
	return append(files, far...)
}

func LookupSessions(e *harness.Env, ids []string) []fsutil.Obj {
	marks := ReadSessionMarks(e)
	items := []fsutil.Obj{}
	for _, id := range ids {
		for _, path := range e.SessionFilesNamed(id) {
			s, ok, err := harness.SummarizeAfter(path, claudestore.ReplyMark{})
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
