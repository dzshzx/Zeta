package conv

import (
	"os"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 会话被 Zeta 之外的进程占着（blocked）时，核心自己盯着那个进程：每个对话只盯一份，查到的样子放进 conv.state 的 occupant，
// 「别处运行」卡片照它画；那边退出了（没人占着了）就解开 blocked。客户端不用轮询 conv.occupant、也不用代发 conv.handoff，
// 只在用户点「接管」时发 conv.handoff。

// occupantPoll 是 blocked 时多久查一次占着会话的进程；测试里调快。
var occupantPoll = 3 * time.Second

// occupantAfter 是盯着那边时每轮等多久的计时；测试里换成由测试自己放行的。
var occupantAfter = time.After

// occupantView 是 conv.state 的 occupant：blocked 时查到的样子，不 blocked 或还没查到时为 nil。
func (c *Conversation) occupantView() *sessionproto.Occupancy {
	if !c.blocked {
		return nil
	}
	return c.occupant
}

// noProcessHere：背后没有自己的 Claude Code 进程（没起过、已结束，也没有等历史载完再接上的），又没锁着，
// 别处后来开了这个会话它不会知道（打开时要查，见 Manager.open）。在对话的 goroutine 里调用。
func (c *Conversation) noProcessHere() bool {
	return c.proc == nil && c.attachAfterHistory == nil && !c.blocked
}

// withoutProcess 是在别的 goroutine 里问的 noProcessHere；对话已关闭时为假。
func (c *Conversation) withoutProcess() bool {
	v, err := c.Call(func() (any, error) { return c.noProcessHere(), nil })
	return err == nil && v == true
}

// blockReopened：再打开这个已有的对话时查到别处占着（occupant）。背后还是没有自己的进程就锁上，
// 拿着它的别的客户端也随 conv.state 出「别处运行」卡片。
func (c *Conversation) blockReopened(occupant sessionproto.Occupancy) error {
	_, err := c.Call(func() (any, error) {
		if c.noProcessHere() {
			c.block(&occupant)
		}
		return nil, nil
	})
	return err
}

// block：会话到了别处（打开时、要起进程时它正被别处占着，或终端里接回去了）。known 是已经查到的那边的样子（没查过时为 nil）。
// 锁住输入栏，记下会话记录这时的样子，开始盯着那边。
func (c *Conversation) block(known *sessionproto.Occupancy) {
	if !c.blocked {
		c.blockedRecord = stampOf(c.recordFile())
	}
	c.blocked = true
	c.occupant = known
	c.changed()
	c.startOccupantWatch(known != nil)
}

func (c *Conversation) startOccupantWatch(wait bool) {
	if c.watchingOccupant || c.deps.Coord.Occupant == nil || c.allHoldersSilent() {
		return
	}
	c.watchingOccupant = true
	c.bg.Add(1)
	go func() {
		defer c.bg.Done()
		c.followOccupant(c.session, wait)
	}()
}

// resumeOccupantWatch 在客户端退出静默且会话仍处于外部占用锁定时恢复轮询。
func (c *Conversation) resumeOccupantWatch() {
	if !c.blocked || c.watchingOccupant || c.deps.Coord.Occupant == nil || c.allHoldersSilent() {
		return
	}
	c.startOccupantWatch(false)
}

// unblock：会话接过来了（或那边自己退出了），解开输入栏。fresh 是锁着期间别处写过会话记录时读出的最新一段历史
// （recordAfterBlock），照它换掉列表：之后 --resume 起的进程只送新输出，那边答的几轮不重读就看不到。
// 还在盯着的那份下次查到时自己停下。
func (c *Conversation) unblock(fresh *freshRecord) {
	if fresh != nil && c.blocked && c.proc == nil && !c.loadingHistory {
		c.reloadHistory(fresh)
	}
	c.blocked = false
	c.occupant = nil
	c.drainQueuedPeers()
	c.changed()
}

// recordStamp 是会话记录文件的大小和修改时刻（纳秒）；读不到时是零值。
type recordStamp struct{ size, mod int64 }

func stampOf(file string) recordStamp {
	fi, err := os.Stat(file)
	if err != nil {
		return recordStamp{}
	}
	return recordStamp{fi.Size(), fi.ModTime().UnixNano()}
}

// recordFile 是这个对话现在的会话记录：按会话号找（新对话打开时还没有），找不到时用打开时给的。
func (c *Conversation) recordFile() string {
	if file := c.deps.Store.sessionFile(c.session); file != "" {
		return file
	}
	return c.file
}

// freshRecord 是解开前读出的一段历史（Deps.Store.History 的结果）。
type freshRecord struct {
	file string
	res  HistoryResult
	err  error
}

// recordAfterBlock 在别的 goroutine 里调，要解开前用：锁着期间会话记录变了（终端里又答了几轮）时读出最新的一段历史，
// 没变或不用重读（有自己的进程、历史还在载入）时为 nil。读的时候还锁着，发不了消息，列表里不会多出记录以外的东西。
func (c *Conversation) recordAfterBlock() *freshRecord {
	v, err := c.Call(func() (any, error) {
		if !c.blocked || c.proc != nil || c.loadingHistory || c.deps.Store.History == nil {
			return [2]string{}, nil
		}
		file := c.recordFile()
		if file == "" || stampOf(file) == c.blockedRecord {
			return [2]string{}, nil
		}
		return [2]string{file, c.cwd}, nil
	})
	pair, _ := v.([2]string)
	file, cwd := pair[0], pair[1]
	if err != nil || file == "" {
		return nil
	}
	res, err := c.deps.Store.History(HistoryRequest{File: file, Cwd: cwd})
	return &freshRecord{file, res, err}
}

func (c *Conversation) occupantPollAllowed() bool {
	ch := make(chan bool, 1)
	c.do(func() {
		if !c.blocked || c.allHoldersSilent() {
			c.watchingOccupant = false
			ch <- false
			return
		}
		ch <- true
	})
	select {
	case ok := <-ch:
		return ok
	case <-c.quit:
		return false
	}
}

// followOccupant 在自己的 goroutine 里隔 occupantPoll 查一次占着会话 session 的进程（wait 为假时先马上查一次），
// 交回对话的 goroutine 处理，直到不再 blocked、全员静默或对话关了。
func (c *Conversation) followOccupant(session string, wait bool) {
	for {
		if wait {
			select {
			case <-occupantAfter(occupantPoll):
			case <-c.quit:
				return
			}
		}
		wait = true
		if !c.occupantPollAllowed() {
			return
		}
		seen := c.deps.Coord.Occupant(session)
		var fresh *freshRecord
		if seen.Status == nil {
			fresh = c.recordAfterBlock()
		}
		next := make(chan string, 1)
		c.do(func() { next <- c.occupantSeen(seen, fresh) })
		select {
		case s, ok := <-next:
			if !ok || s == "" {
				return
			}
			session = s
		case <-c.quit:
			return
		}
	}
}

// occupantSeen：查到了那边的样子 seen。没人占着了就解开（fresh 同 unblock 的）；返回接着要查的会话号，不用再查时为空。
func (c *Conversation) occupantSeen(seen sessionproto.Occupancy, fresh *freshRecord) string {
	switch {
	case !c.blocked:
	case seen.Status == nil:
		c.unblock(fresh)
	default:
		c.occupant = &seen
		c.changed()
		if c.session != "" && !c.allHoldersSilent() {
			return c.session
		}
	}
	c.watchingOccupant = false
	return ""
}
