package sessions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/files"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/gitreview"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/storage"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// OneShotParams 是一次性 RPC 方法（storage.*、files.*、images.*、system.*、diag.*）的请求参数。
type OneShotParams struct {
	Review   coreapi.ReviewQuery `json:"query"`
	Harness  string              `json:"harness"`
	Keep     []string            `json:"keep"`
	Project  string              `json:"project"`
	Kind     string              `json:"kind"`
	Path     string              `json:"path"`
	DirsOnly bool                `json:"dirs_only"`
	Bytes    int64               `json:"bytes"`
	Redact   bool                `json:"redact"`
	MaxEdge  int                 `json:"max_edge,omitempty"`
	MinEdge  int                 `json:"min_edge,omitempty"`
	lang     string
}

var ErrBadRequest = errors.New("参数不合要求")

var oneShots = map[string]func(ctx context.Context, e *harness.Env, p OneShotParams) (any, error){
	"storage.scan":     storageScanMethod,
	"storage.sessions": storageSessionsMethod,
	"storage.clean":    storageCleanMethod,
	"files.ls":         lsMethod,
	"files.read":       readMethod,
	"files.stat":       statMethod,
	"files.archive_ls": archiveLsMethod,
	"files.review": func(ctx context.Context, _ *harness.Env, p OneShotParams) (any, error) {
		return gitreview.Read(ctx, p.Review)
	},
	"images.file":        fileImageMethod,
	"system.cpu":         systemCPUMethod,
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
		oneShots["system."+name] = func(ctx context.Context, e *harness.Env, _ OneShotParams) (any, error) {
			return tool.Status(ctx, e.Tilde())
		}
		oneShots["system."+name+"_update"] = func(ctx context.Context, e *harness.Env, p OneShotParams) (any, error) {
			return tool.Update(ctx, e.Tilde(), p.lang)
		}
		oneShots["system."+name+"_install"] = func(ctx context.Context, e *harness.Env, p OneShotParams) (any, error) {
			return tool.Install(ctx, e.Tilde(), p.lang)
		}
	}
}

// OneShotHandler 挂载 storage.、files.、images.、system.、diag. 方法，并实现 core.ContextHandler，
// 经 core.Mux.HandleAsync 挂载后随客户端断开或核心排空取消在途子进程。
type OneShotHandler struct{ Env *harness.Env }

func (h OneShotHandler) Request(c *core.Client, r core.Request) (any, error) {
	return h.RequestContext(context.Background(), c, r)
}

func (h OneShotHandler) RequestContext(ctx context.Context, c *core.Client, r core.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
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
	return run(ctx, h.Env, p)
}

func (OneShotHandler) Gone(*core.Client) {}
func (OneShotHandler) Idle() bool        { return true }

func keepIDs(ids []string) bool { return fsutil.AllOf(ids, fsutil.IsSessionID) }

func storageScanMethod(ctx context.Context, e *harness.Env, p OneShotParams) (any, error) {
	if !keepIDs(p.Keep) {
		return nil, ErrBadRequest
	}
	return storage.ScanContext(ctx, e.StorageHostPaths(), harness.StorageProviders(), p.Keep)
}

func storageSessionsMethod(ctx context.Context, e *harness.Env, p OneShotParams) (any, error) {
	if p.Project == "" || !keepIDs(p.Keep) {
		return nil, ErrBadRequest
	}
	return storage.SessionsContext(ctx, e.StorageHostPaths(), harness.StorageProviders(), p.Project, p.Keep)
}

func storageCleanMethod(ctx context.Context, e *harness.Env, p OneShotParams) (any, error) {
	if !storage.Cleanable(harness.StorageProviders(), p.Kind) || !keepIDs(p.Keep) {
		return nil, ErrBadRequest
	}
	return storage.CleanContext(ctx, e.StorageHostPaths(), harness.StorageProviders(), p.Kind, p.Keep)
}

func lsMethod(_ context.Context, _ *harness.Env, p OneShotParams) (any, error) {
	if !strings.HasPrefix(p.Path, "/") {
		return nil, ErrBadRequest
	}
	return files.ListPath(p.Path, p.DirsOnly)
}

func readMethod(_ context.Context, e *harness.Env, p OneShotParams) (any, error) {
	path := e.ExpandUser(p.Path)
	if !strings.HasPrefix(path, "/") || p.Bytes < 0 {
		return nil, ErrBadRequest
	}
	if p.Bytes == 0 {
		p.Bytes = files.PreviewBytes
	}
	return files.ReadPreview(path, p.Bytes)
}

func statMethod(_ context.Context, e *harness.Env, p OneShotParams) (any, error) {
	if p.Path == "" {
		return nil, ErrBadRequest
	}
	return files.StatFile(e.ExpandUser, p.Path)
}

func archiveLsMethod(ctx context.Context, e *harness.Env, p OneShotParams) (any, error) {
	if p.Path == "" {
		return nil, ErrBadRequest
	}
	return files.ListArchive(ctx, e.ExpandUser, p.Path)
}

func fileImageMethod(_ context.Context, e *harness.Env, p OneShotParams) (any, error) {
	if p.Path == "" {
		return nil, ErrBadRequest
	}
	img, err := files.FileImage(e.ExpandUser, p.Path)
	if err != nil {
		return nil, err
	}
	return files.Thumbnail(img, p.MaxEdge, p.MinEdge), nil
}

func systemCPUMethod(_ context.Context, _ *harness.Env, _ OneShotParams) (any, error) {
	return sysops.ReadHostCPU(), nil
}

func systemCLIMethod(ctx context.Context, e *harness.Env, p OneShotParams) (any, error) {
	h, err := harness.Lookup(p.Harness)
	if err != nil {
		return nil, err
	}
	return h.CLI().Status(ctx, e.Tilde())
}

func systemCLIUpdateMethod(ctx context.Context, e *harness.Env, p OneShotParams) (any, error) {
	h, err := harness.Lookup(p.Harness)
	if err != nil {
		return nil, err
	}
	return h.CLI().Update(ctx, e.Tilde(), p.lang)
}

func systemCLIInstallMethod(ctx context.Context, e *harness.Env, p OneShotParams) (any, error) {
	h, err := harness.Lookup(p.Harness)
	if err != nil {
		return nil, err
	}
	return h.CLI().Install(ctx, e.Tilde(), p.lang)
}

func systemHarnessesMethod(_ context.Context, _ *harness.Env, _ OneShotParams) (any, error) {
	return sessionproto.HarnessesReply{Harnesses: harnessdef.Infos()}, nil
}

func diagFilesMethod(_ context.Context, e *harness.Env, _ OneShotParams) (any, error) {
	return sysops.ListDiagFiles(e.Hosts, e.DiagCache(), e.DebugLogSources()), nil
}

func diagTailMethod(_ context.Context, e *harness.Env, p OneShotParams) (any, error) {
	root, ok := sysops.DiagReadableRoot(e.Hosts, e.DiagCache(), e.DebugLogSources(), p.Path)
	if !ok {
		return nil, ErrBadRequest
	}
	return sysops.ReadDiagTailInRoot(root, p.Path, p.Redact)
}

// CmdSessionStartWithStderr 是终端 CLI 的 SessionStart hook 子命令（可指定 stderr 输出目标）：
// 登记各工具（agy / codex）的会话账号归属，并仅在 resume 时释放 Zeta 托管进程。
// 登记失败只写 stderr、不污染 stdout、退出码保持 0。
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
		if _, busy := e.ReleaseSession(target.ID); busy {
			msg := "Zeta 一侧仍在执行此会话的本轮回答。请等它结束后再在这里发送消息，否则两侧会同时写入同一份会话记录；" +
				"结束后重新运行 " + target.ResumeCmd + "，Zeta 那边会自动退出。"
			o.Out(target.BusyReply(msg))
		}
	}
	return nil
}

func registerSessionAccount(home string, target harness.SessionStartInfo, now time.Time) error {
	tool, err := acctrpc.ParseTool(target.Harness)
	if err != nil {
		return err
	}
	name, accountID, isTarget := acctrpc.CurrentSessionAccount(home, tool)
	if name == "" {
		// 有明确账号标识却未命中已知槽位时说明默认槽位已被其他账号占用，不强行回退默认槽位。
		if accountID != "" {
			return nil
		}
		name = acctlog.FirstSlot(tool)
	}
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
