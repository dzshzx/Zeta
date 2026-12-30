package sessions

import (
	"errors"
	"log"
	"path/filepath"
	"sync"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/occupancy"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

// Conversations 把对话（helper/conv）挂到核心进程上。
type Conversations struct {
	Manager *conv.Manager

	mu      sync.Mutex
	clients map[int]*core.Client
}

// PhoneHooks 把对话里的手机事件回调转给核心层的 phonehub。
type PhoneHooks struct {
	Cancel     func(conv.PhoneHostEvent)
	Supplement func(conv.PhoneHostEvent) bool
	TaskOutput func(convKey string) (string, bool)
}

func NewConversations(e *harness.Env, quota *acctrpc.QuotaWatch, coreSettings *sysops.SettingsStore, phone PhoneHooks, readState conv.ReadStateHooks) *Conversations {
	h := &Conversations{clients: map[int]*core.Client{}}
	windows, err := ctxusage.LoadWindows(e.Home + "/.config/" + e.Name + "/context-windows.json")
	if err != nil {
		log.Print(err)
	}
	efforts, err := conv.LoadEffortStore(e.Home + "/.config/" + e.Name + "/session-efforts.json")
	if err != nil {
		log.Print(err)
	}
	tools := map[string]*conv.Harness{}
	for _, t := range harness.All {
		name := t.Name()
		tools[name] = t.Conversation(e, func() { quota.ChangedFor(name) })
	}
	h.Manager = conv.NewManager(conv.Deps{
		Host: conv.HostRuntime{
			Start: func(o host.StartOptions) (conv.Link, error) {
				th, err := harness.Lookup(o.Harness)
				if err != nil {
					return nil, err
				}
				o.Args, o.Env = th.Launch(e, o.Args, o.Env)
				return e.HostManager().Start(o)
			},
			Attach: func(key string, from int) (conv.Link, error) {
				return e.HostManager().Attach(key, from)
			},
			EndHosted: func(session string) bool { return e.StopOwnHosts(session) > 0 },
			Running: func(session string) (host.Meta, bool) {
				snap, ok := e.HostManager().FindRunningSession(session)
				return snap.Meta, ok
			},
			UpdateMeta: func(key string, patch host.MetaPatch) error {
				_, err := e.HostManager().UpdateMeta(key, patch)
				if err != nil {
					log.Print("更新托管元信息：", err)
				}
				return err
			},
			OutputPath: func(key string) string { return fsutil.JoinPath(fsutil.JoinPath(e.Hosts, key), "out.jsonl") },
		},
		Store: conv.SessionStore{
			History: func(req conv.HistoryRequest) (conv.HistoryResult, error) {
				return ReadHistory(e, req)
			},
			Subagent: func(req conv.SubagentRequest) (conv.SubagentResult, error) {
				return ReadSubagent(e, req, SubagentChunk)
			},
			SessionFile: func(session string) string { return e.SessionFile(session) },
			SessionHarness: func(session, file string) string {
				if h := harness.OpenHarness(e, session, file); h != nil {
					return h.Name()
				}
				return ""
			},
			Rename:        harness.RenameSession,
			SessionTitle:  harness.SessionTitleInfo,
			SessionImage:  func(file, ref string) (conv.Image, error) { return ConvImage(e, file, ref) },
			SessionTitles: func(cwd string) []string { return SessionTitles(e, cwd) },
			Windows:       windows,
			Efforts:       efforts,
			PeerLedger:    conv.LoadPeerLedger(filepath.Join(e.Home, ".cache", e.Name, "core", "peer-ledger.json")),
			Delegations:   conv.LoadDelegationStore(filepath.Join(e.Home, ".cache", e.Name, "core", "delegations.json")),
			Commands:      conv.NewCommandStore(CommandsFile(e)).WithHome(e.Home),
			Home:          e.Home,
			FileVersion:   FileVersionOf,
			FullToolResult: func(file, stepID string, maxBytes, maxLines int) (string, int, int, bool, bool, error) {
				if !e.InsideRoot(file) {
					return "", 0, 0, false, false, nil
				}
				return harness.OpenRecord(file).FullToolResult(stepID, maxBytes, maxLines)
			},
			CompactionSummary: func(file, boundaryAnchor, summaryAnchor string, maxBytes int) (string, bool, bool, error) {
				if !e.InsideRoot(file) {
					return "", false, false, nil
				}
				return harness.OpenRecord(file).CompactionSummary(boundaryAnchor, summaryAnchor, maxBytes)
			},
		},
		Coord: conv.SessionCoord{
			Occupant: e.Occupancy,
			PathOccupants: func(path string) []conv.PathOccupant {
				holders := e.OccupancyManager().PathOccupants(path)
				if len(holders) == 0 {
					return nil
				}
				out := make([]conv.PathOccupant, 0, len(holders))
				for _, h := range holders {
					out = append(out, conv.PathOccupant{
						PID:       h.PID,
						Harness:   h.Harness,
						Session:   h.Session,
						Cwd:       h.Cwd,
						Status:    h.Status,
						OwnHost:   h.OwnHost,
						Delegated: h.Delegated,
						Shared:    h.Shared,
					})
				}
				return out
			},
			HandoffContext:  e.HandOffContext,
			ClientDevice:    h.device,
			ClientLang:      h.lang,
			PhoneCancel:     phone.Cancel,
			PhoneSupplement: phone.Supplement,
			PhoneTaskOutput: phone.TaskOutput,
		},
		Settings: func() sessionproto.CoreSettings {
			if coreSettings != nil {
				// 设置暂时不可读时对话仍可用默认值启动。
				settings, _ := coreSettings.Read()
				return settings
			}
			return sessionproto.DefaultCoreSettings(e.DetectDefaultHarness())
		},
		ReadState: readState,
		Harnesses: tools,
	}, h.send)
	if coreSettings != nil {
		coreSettings.OnChange(func(prev, next sessionproto.CoreSettings) {
			if prev.NextSuggestion && !next.NextSuggestion {
				h.Manager.ClearNextSuggestions()
			}
		})
	}
	go h.Manager.Adopt(e.HostedProcesses())
	return h
}

func (h *Conversations) Request(c *core.Client, r core.Request) (any, error) {
	id := int(c.ID())
	h.mu.Lock()
	h.clients[id] = c
	h.mu.Unlock()
	v, err := h.Manager.Start(id, r.Method, r.Raw)
	if p, ok := v.(conv.Pending); ok && err == nil {
		go func() {
			v, err := p()
			c.Reply(r.ID, v, err)
		}()
		return core.Later, nil
	}
	return v, err
}

func (h *Conversations) lang(client int) string {
	h.mu.Lock()
	c := h.clients[client]
	h.mu.Unlock()
	if c == nil {
		return ""
	}
	return c.Lang()
}

func (h *Conversations) device(client int) conv.Device {
	h.mu.Lock()
	c := h.clients[client]
	h.mu.Unlock()
	if c == nil {
		return conv.Device{}
	}
	return ClientDevice(c)
}

func (h *Conversations) Gone(c *core.Client) {
	id := int(c.ID())
	h.mu.Lock()
	delete(h.clients, id)
	h.mu.Unlock()
	h.Manager.Gone(id)
}

func (h *Conversations) Idle() bool { return h.Manager.Idle() }

func (h *Conversations) Release() { h.Manager.Release() }

func (h *Conversations) send(client int, msg any) {
	h.mu.Lock()
	c := h.clients[client]
	h.mu.Unlock()
	if c != nil {
		_ = c.Send(msg)
	}
}

// ClientDevice 返回客户端 c 所在的设备；未握手时返回未知。
func ClientDevice(c *core.Client) conv.Device {
	d := occupancy.IntroducedDevice(c.Introduced())
	return conv.Device{Name: d.Name, Local: d.Local}
}

// ConvImage 取回会话记录 file 里位置 ref 的一张图（同 sessions.image）。
func ConvImage(e *harness.Env, file, ref string) (conv.Image, error) {
	if !e.InsideRoot(file) {
		return conv.Image{}, errors.New("not a session record")
	}
	img, err := harness.SessionImage(file, ref)
	if err != nil {
		return conv.Image{}, err
	}
	mediaType, _ := img.MediaType.(string)
	data, _ := img.Data.(string)
	if mediaType == "" || data == "" {
		return conv.Image{}, errors.New("not an image")
	}
	return conv.Image{MediaType: mediaType, Data: data}, nil
}

// CommandsFile 是核心记各工作目录斜杠命令的文件（conv.CommandStore）。
func CommandsFile(e *harness.Env) string {
	p, err := core.Locate(e.Home, e.Name)
	if err != nil {
		return e.Home + "/.cache/" + e.Name + "/core/commands.json"
	}
	return filepath.Join(filepath.Dir(p.Socket), "commands.json")
}
