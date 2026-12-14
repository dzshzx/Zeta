package sessions

import (
	"bytes"
	"cmp"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/occupancy"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const ListLimit = harness.ListLimit

// SessionMarks 是列表每一项要带的几样标记，按会话 id。
type SessionMarks struct {
	External map[string]bool
	Live     map[string]bool
	Archived map[string]bool
	Pinned   map[string]bool
	Order    map[string]position
	Owners   map[string]string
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
	return fsutil.Obj{
		"id": s.ID, "file": s.File, "cwd": s.Cwd, "title": s.Title,
		"preview": s.Preview, "preview_code": s.PreviewCode(),
		"updated": s.Updated, "created": s.Created, "replied": cmp.Or(s.Replied, s.Created),
		"rank": pos.Rank, "rank_rev": pos.Rev, "harness": cmp.Or(s.Harness, sessionproto.HarnessClaude),
		"external": marks.External[s.ID], "archived": archived, "pinned": pinned,
		"live": marks.Live[s.ID],
	}
}

func ReadSessionMarks(e *harness.Env) SessionMarks {
	return readSessionMarks(e, positions(ReadMarkLines(e.Order)))
}

func readSessionMarks(e *harness.Env, order map[string]position) SessionMarks {
	m := SessionMarks{
		Live:     map[string]bool{},
		External: map[string]bool{},
		Owners:   map[string]string{},
		Archived: ArchivedSessions(e),
		Pinned:   PinnedSessions(e),
		Order:    order,
	}
	for _, h := range e.OccupancyManager().Holders(occupancy.ScanOptions{WithHost: true}) {
		if h.Session == "" {
			continue
		}
		m.Live[h.Session] = true
		if !h.OwnHost {
			m.External[h.Session] = true
		}
		owner := strconv.Itoa(h.PID) + "/" + h.Start
		if prev := m.Owners[h.Session]; prev == "" || owner < prev {
			m.Owners[h.Session] = owner
		}
	}
	return m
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

func SessionOrder(e *harness.Env) map[string]float64 {
	order := map[string]float64{}
	for id, p := range positions(ReadMarkLines(e.Order)) {
		order[id] = p.Rank
	}
	return order
}

func OrderSession(e *harness.Env, id string, rank float64) error {
	_, err := setPosition(e, id, rank)
	return err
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
	return lockedMarks(path, func(marks map[string]string) {
		if len(marks) > 0 {
			existing := e.SessionIDs()
			for id := range marks {
				if !existing[id] {
					delete(marks, id)
				}
			}
		}
		edit(marks)
	})
}

func lockedMarks(path string, edit func(map[string]string)) error {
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
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	marks := parseMarkLines(data)
	edit(marks)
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
	return fsutil.WriteFileAtomic(path, []byte(b.String()))
}

func ListedFiles(e *harness.Env) []string {
	files, _ := workingSet(e, SortedSessionFiles(e.SessionFiles()))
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
