package main

import (
	"io"
	"slices"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/helper/occupancy"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// handoffGrace 是 SIGINT 之后等终端进程退出的时间；测试里通过 setHandoffGrace 改短。
var handoffGrace atomic.Int64

func init() {
	handoffGrace.Store(int64(15 * time.Second))
}

// releaseGrace 是写 end_session 之后等托管进程退出的时间。
const releaseGrace = 10 * time.Second

func (e *env) occupancyManager() *occupancy.Manager {
	return occupancy.New(occupancy.Config{
		Home:              e.home,
		Package:           e.name,
		ClaudeSessionsDir: e.sessions,
		AgyDir:            e.agy,
		Host: &occupancy.LegacyHostBackend{
			Home:       e.home,
			IsBusyFunc: hostBusy,
		},
		HandoffGrace: time.Duration(handoffGrace.Load()),
		ReleaseGrace: releaseGrace,
		EndGrace:     endGrace,
	})
}

func (e *env) occupancy(id string) sessionproto.Occupancy {
	return e.occupancyManager().Query(id)
}

func (e *env) handOff(id string) sessionproto.Handoff {
	return e.occupancyManager().HandOff(id)
}

func (e *env) releaseSession(id string, wait time.Duration) (released int, busy bool) {
	return e.occupancyManager().ReleaseHosted(id, wait)
}

// waitOwnHostGone 等本包托管、占着会话 id 的进程都退出，最多 wait。
func (e *env) waitOwnHostGone(id string, wait time.Duration) {
	m := e.occupancyManager()
	deadline := time.Now().Add(wait)
	for (slices.ContainsFunc(m.HostedHolders(id), func(h occupancy.Holder) bool { return h.OwnHost }) || len(e.ownHostKeys(id)) > 0) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
}

// hostBusy 报告传统托管目录中的进程这一轮是否还在进行或有后台任务；读不了日志时当它忙。
func hostBusy(dir string) bool {
	scan, err := scanHost(dir)
	return err != nil || scan.busy || scan.tasks > 0
}

const (
	claudeResumeCmd = "claude --resume"
	agyResumeCmd    = "agy --conversation"
)

// cmdSessionStart 是终端 CLI 的 SessionStart hook：终端里接着一个会话时，
// 让 Zeta 那边占着它的进程退出（releaseSession）。Zeta 正忙时按对应 CLI 的 hook 契约输出提醒；
// 出错也以 0 退出，不挡终端里的会话。
func cmdSessionStart(e *env, o *emitter, in io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(in, 1<<20))
	if err != nil {
		return nil
	}
	input, _ := parseObject(data)
	target := sessionStartTarget(input)
	if target.id == "" {
		return nil
	}
	if _, busy := e.releaseSession(target.id, 0); busy {
		msg := "Zeta 一侧仍在执行此会话的本轮回答。请等它结束后再在这里发送消息，否则两侧会同时写入同一份会话记录；" +
			"结束后重新运行 " + target.resumeCmd + "，Zeta 那边会自动退出。"
		if target.isAgy {
			o.out(obj{"injectSteps": []obj{{"systemMessage": obj{"systemMessage": msg}}}})
		} else {
			o.out(obj{"systemMessage": msg})
		}
	}
	return nil
}

type sessionStartInfo struct {
	id        string
	resumeCmd string
	isAgy     bool
}

func sessionStartTarget(input obj) sessionStartInfo {
	if sid := asString(input["session_id"]); sid != "" {
		if !isSessionID(sid) || asString(input["source"]) != "resume" {
			return sessionStartInfo{}
		}
		return sessionStartInfo{id: sid, resumeCmd: claudeResumeCmd}
	}
	cid := asString(input["conversationId"])
	if cid == "" {
		cid = asString(input["conversation_id"])
	}
	src := asString(input["source"])
	if !isSessionID(cid) || (src != "" && src != "resume") {
		return sessionStartInfo{}
	}
	return sessionStartInfo{id: cid, resumeCmd: agyResumeCmd, isAgy: true}
}
