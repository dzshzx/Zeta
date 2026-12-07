package sessions

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/desk"
	"github.com/dzshzx/Zeta/helper/internal/files"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/storage"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// OneShotParams 是一次性 RPC 方法（storage.*、files.*、images.*、system.*、diag.*）的请求参数。
type OneShotParams struct {
	Harness  string   `json:"harness"`
	Keep     []string `json:"keep"`
	Project  string   `json:"project"`
	Kind     string   `json:"kind"`
	Path     string   `json:"path"`
	DirsOnly bool     `json:"dirs_only"`
	Bytes    int64    `json:"bytes"`
	Minutes  *int     `json:"minutes"`
	Redact   bool     `json:"redact"`
	lang     string
}

var ErrBadRequest = errors.New("参数不合要求")

var oneShots = map[string]func(e *harness.Env, p OneShotParams) (any, error){
	"storage.scan":       storageScanMethod,
	"storage.sessions":   storageSessionsMethod,
	"storage.clean":      storageCleanMethod,
	"files.ls":           lsMethod,
	"files.read":         readMethod,
	"images.file":        fileImageMethod,
	"system.cpu":         systemCPUMethod,
	"system.idle":        systemIdleMethod,
	"system.set_idle":    systemSetIdleMethod,
	"system.cli":         systemCLIMethod,
	"system.cli_update":  systemCLIUpdateMethod,
	"system.cli_install": systemCLIInstallMethod,
	"system.harnesses":   systemHarnessesMethod,
	"diag.files":         diagFilesMethod,
	"diag.tail":          diagTailMethod,
}

func init() {
	for _, h := range harness.All {
		name := h.Name()
		tool := h.CLI()
		oneShots["system."+name] = func(e *harness.Env, _ OneShotParams) (any, error) { return tool.Status(e.Tilde()), nil }
		oneShots["system."+name+"_update"] = func(e *harness.Env, p OneShotParams) (any, error) { return tool.Update(e.Tilde(), p.lang) }
		oneShots["system."+name+"_install"] = func(e *harness.Env, p OneShotParams) (any, error) { return tool.Install(e.Tilde(), p.lang) }
	}
}

// OneShotHandler 挂载 storage.、files.、images.、system.、diag. 方法。
type OneShotHandler struct{ Env *harness.Env }

func (h OneShotHandler) Request(c *core.Client, r core.Request) (any, error) {
	run := oneShots[r.Method]
	if run == nil {
		return nil, errors.New("unknown method: " + r.Method)
	}
	var p OneShotParams
	if err := json.Unmarshal(r.Raw, &p); err != nil {
		return nil, errors.New("bad params: " + err.Error())
	}
	if c != nil {
		p.lang = c.Lang()
	}
	return run(h.Env, p)
}

func (OneShotHandler) Gone(*core.Client) {}
func (OneShotHandler) Idle() bool        { return true }

func keepIDs(ids []string) bool { return fsutil.AllOf(ids, fsutil.IsSessionID) }

func storageScanMethod(e *harness.Env, p OneShotParams) (any, error) {
	if !keepIDs(p.Keep) {
		return nil, ErrBadRequest
	}
	return storage.Scan(e.StorageHostPaths(), harness.StorageProviders(), p.Keep), nil
}

func storageSessionsMethod(e *harness.Env, p OneShotParams) (any, error) {
	if p.Project == "" || !keepIDs(p.Keep) {
		return nil, ErrBadRequest
	}
	return storage.Sessions(e.StorageHostPaths(), harness.StorageProviders(), p.Project, p.Keep)
}

func storageCleanMethod(e *harness.Env, p OneShotParams) (any, error) {
	if !storage.Cleanable(harness.StorageProviders(), p.Kind) || !keepIDs(p.Keep) {
		return nil, ErrBadRequest
	}
	return storage.Clean(e.StorageHostPaths(), harness.StorageProviders(), p.Kind, p.Keep), nil
}

func lsMethod(_ *harness.Env, p OneShotParams) (any, error) {
	if !strings.HasPrefix(p.Path, "/") {
		return nil, ErrBadRequest
	}
	return files.ListPath(p.Path, p.DirsOnly)
}

func readMethod(_ *harness.Env, p OneShotParams) (any, error) {
	if !strings.HasPrefix(p.Path, "/") || p.Bytes < 0 {
		return nil, ErrBadRequest
	}
	if p.Bytes == 0 {
		p.Bytes = files.PreviewBytes
	}
	return files.ReadPreview(p.Path, p.Bytes)
}

func fileImageMethod(e *harness.Env, p OneShotParams) (any, error) {
	if p.Path == "" {
		return nil, ErrBadRequest
	}
	return files.FileImage(e.ExpandUser, p.Path)
}

func systemCPUMethod(_ *harness.Env, _ OneShotParams) (any, error) {
	return sysops.ReadHostCPU(), nil
}

func systemIdleMethod(e *harness.Env, _ OneShotParams) (any, error) {
	return fsutil.Obj{"minutes": sysops.ReadIdleMinutes(e.Idle)}, nil
}

func systemSetIdleMethod(e *harness.Env, p OneShotParams) (any, error) {
	if err := sysops.WriteIdleMinutes(e.Idle, p.Minutes); err != nil {
		return nil, err
	}
	return fsutil.Obj{"minutes": *p.Minutes}, nil
}

func systemCLIMethod(e *harness.Env, p OneShotParams) (any, error) {
	return harness.For(p.Harness).CLI().Status(e.Tilde()), nil
}

func systemCLIUpdateMethod(e *harness.Env, p OneShotParams) (any, error) {
	return harness.For(p.Harness).CLI().Update(e.Tilde(), p.lang)
}

func systemCLIInstallMethod(e *harness.Env, p OneShotParams) (any, error) {
	return harness.For(p.Harness).CLI().Install(e.Tilde(), p.lang)
}

func systemHarnessesMethod(_ *harness.Env, _ OneShotParams) (any, error) {
	return sessionproto.HarnessesReply{Harnesses: harnessdef.Infos()}, nil
}

func diagFilesMethod(e *harness.Env, _ OneShotParams) (any, error) {
	return sysops.ListDiagFiles(e.Hosts, e.DiagCache(), e.DebugLogSources()), nil
}

func diagTailMethod(e *harness.Env, p OneShotParams) (any, error) {
	if !sysops.DiagReadable(e.Hosts, e.DiagCache(), e.DebugLogSources(), p.Path) {
		return nil, ErrBadRequest
	}
	return sysops.ReadDiagTail(p.Path, p.Redact)
}

// CmdSessionStart 是终端 CLI 的 SessionStart hook 子命令：
// 登记三家工具（claude / codex / agy）的会话账号归属，并仅在 resume 时释放 Zeta 托管进程。
// 登记失败只写 stderr、不污染 stdout、退出码保持 0。
func CmdSessionStart(e *harness.Env, o *fsutil.Emitter, in io.Reader) error {
	return CmdSessionStartWithStderr(e, o, in, os.Stderr)
}

// CmdSessionStartWithStderr 是可指定 stderr 输出目标的 SessionStart hook 实现。
func CmdSessionStartWithStderr(e *harness.Env, o *fsutil.Emitter, in io.Reader, stderr io.Writer) error {
	data, err := io.ReadAll(io.LimitReader(in, 1<<20))
	if err != nil {
		writeSessionStartErr(stderr, err)
		return nil
	}
	input, ok := fsutil.ParseObject(data)
	if !ok {
		if len(bytes.TrimSpace(data)) > 0 {
			writeSessionStartErr(stderr, errors.New("stdin 不是 hook JSON"))
		}
		return nil
	}
	target, ok := harness.SessionStartTarget(input)
	if !ok {
		return nil
	}
	if err := registerSessionAccount(e.Tilde(), target, time.Now()); err != nil {
		writeSessionStartErr(stderr, err)
	}
	if target.Release {
		if _, busy := e.ReleaseSession(target.ID, 0); busy {
			msg := "Zeta 一侧仍在执行此会话的本轮回答。请等它结束后再在这里发送消息，否则两侧会同时写入同一份会话记录；" +
				"结束后重新运行 " + target.ResumeCmd + "，Zeta 那边会自动退出。"
			o.Out(target.BusyReply(msg))
		}
	}
	return nil
}

func registerSessionAccount(home string, target harness.SessionStartInfo, now time.Time) error {
	tool := acctrpc.NormalizeTool(target.Harness)
	name, accountID, isTarget := acctrpc.CurrentSessionAccount(home, tool)
	name = cmp.Or(name, tool)
	return acctlog.AppendSession(acctlog.DataDir(home), acctlog.SessionEntry{
		Tool:      tool,
		SessionID: target.ID,
		Account:   name,
		AccountID: accountID,
		Target:    isTarget,
		Source:    target.Source,
	}, now)
}

func writeSessionStartErr(stderr io.Writer, err error) {
	if stderr != nil && err != nil {
		fmt.Fprintf(stderr, "zeta-helper session-start: %v\n", err)
	}
}

// CmdDesk 运行 tmux 里的 desk 接续循环。
func CmdDesk(e *harness.Env, w io.Writer, id, cwd string) error {
	var titles harness.TitleFollower
	return desk.Run(w, id, cwd, desk.RunHooks{
		SessionFilesNamed: e.SessionFilesNamed,
		ReadTitle:         titles.Read,
		ResumeCommand: func(id, file string) string {
			return harness.DeskHarness(e, id, file).ResumeCommand(id)
		},
		Resume: func(w io.Writer, id, file, cwd string) {
			harness.DeskHarness(e, id, file).Resume(w, e, id, cwd)
		},
		Release: e.ReleaseSession,
	})
}
