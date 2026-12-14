package sessions

import (
	"cmp"
	"encoding/json"
	"io"
	"log"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/lastline"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// position 和手动位置一起原子落盘。订阅重连、核心交班或多端同时扫描同一份记录时，
// 只有第一个看到续聊的扫描会改变位置。Owner 是进程号和启动时刻，空串表示已结束。
type position struct {
	Rank        float64
	Initialized bool
	Rev         uint64
	Owner       string
	Armed       bool
	Awaiting    bool
	Event       sessionproto.ThreadEvent
	Size        int64
	Mtime       int64
	Ino         uint64
}

func positions(lines map[string]string) map[string]position {
	out := make(map[string]position, len(lines))
	for id, s := range lines {
		var p position
		if strings.HasPrefix(s, "{") {
			if json.Unmarshal([]byte(s), &p) != nil {
				continue
			}
		} else {
			// 旧 order 每行只有会话号和用户排定的位置，首次扫描补齐记录进度。
			v, err := strconv.ParseFloat(s, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			p.Rank = v
		}
		out[id] = p
	}
	return out
}

func setPosition(e *harness.Env, id string, rank float64) (uint64, error) {
	var rev uint64
	err := editMarks(e, e.Order, func(lines map[string]string) {
		p := positions(lines)[id]
		// 拖拽前已经写入、尚未推送的续聊不能在下一次扫描时覆盖这次拖拽。
		if files := SortedSessionFiles(e.SessionFilesNamed(id)); len(files) > 0 && files[0].StatOK {
			owner := readSessionMarks(e, nil).Owners[id]
			p.scan(files[0], harness.RecordHarness(files[0].Path).Name(), owner)
		}
		p.Rank = rank
		p.Rev++
		rev = p.Rev
		lines[id] = fsutil.CompactJSON(p)
	})
	return rev, err
}

type candidate struct {
	id, path         string
	pinned, archived bool
	pos              position
	bump             int64
}

// workingSet 在同一把锁里观察会话进程和磁盘记录。先确定位置，再截取普通对话。
// 置顶项全部保留，归档有自己的窗口。搜索正文与订阅共用这份选择。
func workingSet(e *harness.Env, files []SessionFileMeta) ([]string, SessionMarks) {
	var marks SessionMarks
	var rows []candidate
	err := lockedMarks(e.Order, func(lines map[string]string) {
		marks = readSessionMarks(e, positions(lines))
		rows = orderCandidates(e, files, marks)
		for _, r := range rows {
			if old, ok := marks.Order[r.id]; !ok || old != r.pos {
				lines[r.id] = fsutil.CompactJSON(r.pos)
				marks.Order[r.id] = r.pos
			}
		}
	})
	if err != nil {
		log.Printf("更新会话位置：%v", err)
		if marks.Live == nil {
			marks = ReadSessionMarks(e)
			rows = orderCandidates(e, files, marks)
		}
	}
	var normal, archived, pinned []string
	for _, r := range rows {
		switch {
		case r.archived:
			if len(archived) < ListLimit || r.pinned {
				archived = append(archived, r.path)
			}
		case r.pinned:
			pinned = append(pinned, r.path)
		case len(normal) < ListLimit:
			normal = append(normal, r.path)
		}
	}
	return slices.Concat(normal, pinned, archived), marks
}

func orderCandidates(e *harness.Env, files []SessionFileMeta, m SessionMarks) []candidate {
	rows := make([]candidate, 0, len(files))
	high := math.Inf(-1)
	for _, f := range DeduplicateSessionFiles(files) {
		if !f.StatOK || harness.IsSubagentRecord(f.Path) || (f.Regular && f.Size == 0) {
			continue
		}
		id := harness.SessionIDOfPath(f.Path)
		r := candidate{id: id, path: f.Path, pinned: m.Pinned[id], archived: m.Archived[id]}
		name := harness.RecordHarness(f.Path).Name()
		if name == sessionproto.HarnessAgy {
			ann := agystore.ReadAnnotation(e.Agy, id)
			r.pinned, r.archived = ann.Pinned, ann.Archived
		}
		p, exists := m.Order[id]
		created, bump, ok := p.scan(f, name, m.Owners[id])
		if !ok {
			continue
		}
		if !exists {
			// 缺失创建时间的旧记录沿用原来初次展示的位置，只初始化一次。
			p.Rank = float64(cmp.Or(created, f.MtimeNano/1e6))
		}
		if !r.pinned && !r.archived {
			r.bump = bump
			high = max(high, p.Rank)
		}
		r.pos = p
		rows = append(rows, r)
	}
	// 一批离线续聊按事件发生时间依次放到最前，避免目录遍历顺序影响结果。
	slices.SortFunc(rows, func(a, b candidate) int { return cmp.Or(cmp.Compare(a.bump, b.bump), strings.Compare(b.id, a.id)) })
	for i, r := range rows {
		if r.bump == 0 {
			continue
		}
		next := math.Nextafter(high, math.Inf(1))
		if math.IsInf(next, 1) {
			next = high
		}
		high = max(float64(r.bump), next)
		rows[i].pos.Rank = high
		rows[i].pos.Rev++
	}
	slices.SortFunc(rows, func(a, b candidate) int {
		return sessionproto.ComparePosition(a.pos.Rank, b.pos.Rank, "", "", a.id, b.id)
	})
	return rows
}

// 打开进程不等于发送消息。等到第一条有效事件才消耗上浮机会。
// 进程从启动到退出都落在两次扫描之间时，也能从新增记录识别续聊。
func (p *position) observe(owner string, event sessionproto.ThreadEvent) bool {
	if !p.Initialized {
		p.Initialized = true
		p.Rev = max(1, p.Rev)
		p.Event = event
		p.Owner = owner
		p.Armed = owner == ""
		return false
	}
	if owner != "" && owner != p.Owner {
		p.Armed = true
	}
	advanced := event.After(p.Event)
	bump := advanced && p.Armed && !(p.Awaiting && !event.User)
	if advanced {
		p.Event = event
		p.Armed = false
		p.Awaiting = event.User
	}
	if owner == "" {
		p.Armed = true
	}
	p.Owner = owner
	return bump
}

func (p *position) scan(f SessionFileMeta, name, owner string) (created, bump int64, ok bool) {
	if !f.Regular || (p.Initialized && p.Size == f.Size && p.Mtime == f.MtimeNano && p.Ino == f.Ino) {
		p.observe(owner, p.Event)
		return 0, 0, true
	}
	created, first, last, err := p.threadTimes(f.Path, name)
	if err != nil {
		return 0, 0, p.Initialized
	}
	if p.observe(owner, first) {
		bump = first.At
	}
	if last.After(p.Event) {
		p.Event = last
		p.Awaiting = last.User
	}
	p.Size, p.Mtime, p.Ino = f.Size, f.MtimeNano, f.Ino
	return created, bump, true
}

func (p position) threadTimes(path, name string) (int64, sessionproto.ThreadEvent, sessionproto.ThreadEvent, error) {
	if name == sessionproto.HarnessCodex && strings.HasSuffix(path, ".zst") {
		created, ev, err := codexstore.CompressedThread(path)
		return created, ev, ev, err
	}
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
	parse := claudestore.ThreadEvent
	switch name {
	case sessionproto.HarnessAgy:
		parse = agystore.ThreadEvent
	case sessionproto.HarnessCodex:
		parse = codexstore.ThreadEvent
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
