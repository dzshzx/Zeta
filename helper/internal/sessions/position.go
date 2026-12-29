package sessions

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/occupancy"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// position 和手动位置一起原子落盘。订阅重连、核心交班或多端同时扫描同一份记录时，
// 只有第一个看到续聊的扫描会改变位置。Owner 是进程号和启动时刻，空串表示已结束。
type position struct {
	harness.ThreadCursor
	Rank  float64
	Rev   uint64
	Owner string
	Armed bool
}

// 仅文件属性变化不写回位置文件，订阅在内存中保留读取进度。
func (p position) sameState(other position) bool {
	p.Size, p.Mtime, p.Ino = other.Size, other.Mtime, other.Ino
	return p == other
}

func decodePosition(line string) (position, bool) {
	var p position
	if strings.HasPrefix(line, "{") {
		err := json.Unmarshal([]byte(line), &p)
		return p, err == nil
	}
	// 旧 order 每行只有会话号和用户排定的位置，首次扫描补齐记录进度。
	rank, err := strconv.ParseFloat(line, 64)
	if err != nil || math.IsNaN(rank) || math.IsInf(rank, 0) {
		return p, false
	}
	p.Rank = rank
	return p, true
}

func positions(lines map[string]string) map[string]position {
	out := make(map[string]position, len(lines))
	for id, line := range lines {
		if p, ok := decodePosition(line); ok {
			out[id] = p
		}
	}
	return out
}

func OrderSession(e *harness.Env, id string, rank float64) (uint64, error) {
	if !fsutil.IsSessionID(id) {
		return 0, ErrBadSession
	}
	files := validCopies(context.Background(), SortedSessionFiles(e.SessionFilesNamed(id)))
	if len(files) == 0 && harness.SessionHarness(e, id) == nil {
		return 0, ErrNoSession
	}
	var rev uint64
	err := editMarks(e, e.Order, func(lines map[string]string) {
		p, _ := decodePosition(lines[id])
		// 拖拽前已经写入、尚未推送的续聊不能在下一次扫描时覆盖这次拖拽。
		if len(files) > 0 && files[0].Exists {
			p.scan(context.Background(), files[0], e.OccupancyManager().SessionOwners()[id])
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

// 在文件锁外读记录。只有要保存位置时才加锁，期间有人拖拽或提交了续聊则重新核对。
func workingSet(ctx context.Context, e *harness.Env, files []SessionFileMeta, cache map[string]position) ([]string, SessionMarks, error) {
	return workingSetWith(ctx, e, files, cache, nil)
}

func workingSetWith(ctx context.Context, e *harness.Env, files []SessionFileMeta, cache map[string]position, pre *occupancy.ListMarks) ([]string, SessionMarks, error) {
	var marks SessionMarks
	var rows []candidate
	var saveErr error
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return nil, SessionMarks{}, ctx.Err()
		}
		base := ReadMarkLines(e.Order)
		marks = readSessionMarks(e, positions(base), pre)
		pre = nil
		rows = orderCandidates(ctx, files, marks, cache)
		if ctx.Err() != nil {
			return nil, SessionMarks{}, ctx.Err()
		}
		changes := map[string]string{}
		for _, r := range rows {
			if old, ok := marks.Order[r.id]; !ok || !old.sameState(r.pos) {
				changes[r.id] = fsutil.CompactJSON(r.pos)
			}
			marks.Order[r.id] = r.pos
		}
		if len(changes) == 0 {
			break
		}
		var retry bool
		err := lockedMarks(ctx, e.Order, func(lines map[string]string) bool {
			retry = !maps.Equal(lines, base)
			if retry {
				return false
			}
			maps.Copy(lines, changes)
			return true
		})
		if err == nil && !retry {
			break
		}
		if ctx.Err() != nil {
			return nil, SessionMarks{}, ctx.Err()
		}
		if err == nil && attempt < 2 {
			cache = marks.Order
			continue
		}
		saveErr = cmp.Or(err, errors.New("会话位置正在被其他客户端修改"))
		log.Printf("更新会话位置：%v", saveErr)
		// 保存失败或争用持续时只展示已提交的位置，不能提前确认版本。
		marks.Order = positions(ReadMarkLines(e.Order))
		for i := range rows {
			r := &rows[i]
			if old, ok := marks.Order[r.id]; ok {
				r.pos = old
			}
		}
		break
	}
	slices.SortFunc(rows, func(a, b candidate) int {
		return sessionproto.ComparePosition(a.pos.Rank, b.pos.Rank, "", "", a.id, b.id)
	})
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
	return slices.Concat(normal, pinned, archived), marks, saveErr
}

func orderCandidates(ctx context.Context, files []SessionFileMeta, m SessionMarks, cache map[string]position) []candidate {
	rows := make([]candidate, 0, len(files))
	high := math.Inf(-1)
	var bumps []int
	for _, f := range files {
		if ctx.Err() != nil {
			return nil
		}
		if !f.Exists || (f.Regular && f.Size == 0) {
			continue
		}
		id := f.record.SessionID()
		pin, archive, skip := f.record.ListFlags(m.Pinned[id], m.Archived[id])
		if skip {
			continue
		}
		r := candidate{id: id, path: f.Path, pinned: pin, archived: archive}
		p, exists := m.Order[id]
		if prev, ok := cache[id]; ok && exists && prev.sameState(p) {
			p = prev
		}
		created, bump, ok := p.scan(ctx, f, m.Owners[id])
		if !ok {
			continue
		}
		if !exists {
			// 缺失创建时间的旧记录沿用原来初次展示的位置，只初始化一次。
			p.Rank = float64(cmp.Or(created, f.MtimeNs/1e6))
		}
		if !r.pinned && !r.archived {
			if bump > 0 {
				r.bump = bump
				bumps = append(bumps, len(rows))
			}
			high = max(high, p.Rank)
		}
		r.pos = p
		rows = append(rows, r)
	}
	// 一批离线续聊按事件发生时间依次放到最前，避免目录遍历顺序影响结果。
	slices.SortFunc(bumps, func(i, j int) int {
		a, b := rows[i], rows[j]
		return cmp.Or(cmp.Compare(a.bump, b.bump), strings.Compare(b.id, a.id))
	})
	for _, i := range bumps {
		r := rows[i]
		next := math.Nextafter(high, math.Inf(1))
		if math.IsInf(next, 1) {
			next = high
		}
		high = max(float64(r.bump), next)
		rows[i].pos.Rank = high
		rows[i].pos.Rev++
	}
	return rows
}

// 打开进程不等于发送消息。等到第一条有效事件才消耗上浮机会。
// 进程从启动到退出都落在两次扫描之间时，也能从新增记录识别续聊。
func (p *position) observe(owner string, event sessionproto.ThreadEvent) bool {
	if !p.Initialized {
		p.Initialized = true
		p.Rev = max(1, p.Rev)
		p.Event = event
		p.Awaiting = event.User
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

func (p *position) scan(ctx context.Context, f SessionFileMeta, owner string) (created, bump int64, ok bool) {
	if !f.Regular || (p.Initialized && p.Size == f.Size && p.Mtime == f.MtimeNs && p.Ino == f.Ino) {
		p.observe(owner, p.Event)
		return 0, 0, true
	}
	created, first, last, err := f.record.ThreadTimes(ctx, p.ThreadCursor)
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
	p.Size, p.Mtime, p.Ino = f.Size, f.MtimeNs, f.Ino
	return created, bump, true
}
