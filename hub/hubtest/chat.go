package hubtest

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/host"
)

// ChatLink 是内存对话/大块连接桩：记下发来的请求，按 Devices.OnRPC → Devices.Handle → ChatLink.OnCall 应答
// （均未拦截时答空对象 {}）；推送、招呼、连接的变化由测试经 Push、Greet、Connect、Drop 送来。
// 像 serve 那条连接上一行行写出那样，sessions.image 的应答没写完时，推送等着它（wire）。
type ChatLink struct {
	Host string

	devices      *Devices
	wire         sync.Mutex
	mu           sync.Mutex
	calls        []Call
	quotaWatches []Call
	harnesses    func() (json.RawMessage, error)
	onCall       func(Call) (json.RawMessage, error)
	push         func(kind string, line []byte)
	hello        func(hostlink.Hello)
	problem      func(string)
	closed       bool
	pushed       atomic.Int64
}

// Call 是发来的一个请求。
type Call struct {
	Ctx    context.Context
	Method string
	Params map[string]any
}

func (c Call) Conv() string { s, _ := c.Params["conv"].(string); return s }

func (c Call) Str(key string) string { s, _ := c.Params[key].(string); return s }

// Strs 是参数 key 的字符串列表（客户端给的 []string）；没有时是 nil。
func (c Call) Strs(key string) []string {
	v, _ := c.Params[key].([]string)
	return v
}

// Uint64 是参数 key 的正无符号整数值（兼容内存整型、json.Number 与 JSON 解码的整数 float64）；缺失、非正数、非整数或溢出返回 0。
func (c Call) Uint64(key string) uint64 {
	switch n := c.Params[key].(type) {
	case uint64:
		return n
	case uint:
		return uint64(n)
	case uint32:
		return uint64(n)
	case int:
		if n > 0 {
			return uint64(n)
		}
	case int64:
		if n > 0 {
			return uint64(n)
		}
	case int32:
		if n > 0 {
			return uint64(n)
		}
	case float64:
		if n > 0 && n < 0x1p64 && math.Trunc(n) == n {
			return uint64(n)
		}
	case json.Number:
		if u, err := strconv.ParseUint(n.String(), 10, 64); err == nil {
			return u
		}
	}
	return 0
}

// JSON 是参数的 JSON，键按字母排好。
func (c Call) JSON() string {
	b, _ := json.Marshal(c.Params)
	return string(b)
}

func (l *ChatLink) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, errors.New("和 zeta-helper serve 的连接已关闭")
	}
	c := Call{Ctx: ctx, Method: method, Params: params}
	if method == "quota.watch" {
		l.quotaWatches = append(l.quotaWatches, c)
		l.mu.Unlock()
		return json.RawMessage(`{}`), nil
	}
	if method == "system.harnesses" {
		answer := l.harnesses
		l.mu.Unlock()
		if answer == nil {
			return builtinHarnesses()
		}
		return answer()
	}
	if method != "system.cpu" {
		l.devices.recordCall(l.Host, c)
		if !strings.HasPrefix(method, "sessions.") && method != "images.file" && method != "files.ls" {
			l.calls = append(l.calls, c)
		}
	}
	onCall := l.onCall
	l.mu.Unlock()

	if method == "sessions.image" {
		l.wire.Lock()
		defer l.wire.Unlock()
	}
	before := l.pushes()
	result, err := l.dispatch(c, onCall)
	if method == "conv.prepare" && err == nil && l.pushes() == before {
		l.Push(`{"type":"conv.items","conv":"` + c.Conv() + `","full":true,"items":[{"kind":"notice","id":"n1","text":"启动失败：假设备上没有 agy",` +
			`"code":"noticeStartFailed","args":{"reason":"假设备上没有 agy"}}]}`)
	}
	return result, err
}

func (l *ChatLink) dispatch(c Call, onCall func(Call) (json.RawMessage, error)) (json.RawMessage, error) {
	onRPC, handler := l.devices.lookupHandler(c.Method)
	if onRPC != nil {
		if res, handled, err := onRPC(l, c); handled {
			return res, err
		}
	}
	if handler != nil {
		return handler(l, c)
	}
	if onCall != nil {
		res, err := onCall(c)
		if res != nil || err != nil {
			return res, err
		}
	}
	if c.Method == "sessions.order" {
		return json.RawMessage(`{"rank_rev":1}`), nil
	}
	if strings.HasPrefix(c.Method, "sessions.") || c.Method == "files.ls" {
		return json.RawMessage(`{}`), nil
	}
	switch c.Method {
	case "system.settings":
		b, _ := json.Marshal(l.devices.CoreSettings(l.Host))
		return json.RawMessage(b), nil
	case "system.set_settings":
		snap, err := l.devices.applyCoreSettingsPatch(l.Host, c.Params)
		if err != nil {
			return nil, err
		}
		b, _ := json.Marshal(snap)
		return json.RawMessage(b), nil
	case "system.settings_watch":
		return json.RawMessage(`{}`), nil
	case "readstate.mark_read":
		entry := l.devices.applyMarkRead(l.Host, c.Str("session"), int64(c.Uint64("up_to")))
		b, _ := json.Marshal(entry)
		return json.RawMessage(b), nil
	case "readstate.watch", "readstate.unwatch":
		return json.RawMessage(`{}`), nil
	}
	return nil, nil
}

func (l *ChatLink) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	return nil
}

func (l *ChatLink) Closed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

// OnCall 定怎么应答之后的请求：fn 返回 result 和错误；它可以先 Push 几行，像核心在应答之前推来的。
func (l *ChatLink) OnCall(fn func(Call) (json.RawMessage, error)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.onCall = fn
}

// Took 取走到现在发来的对话/配置请求。
func (l *ChatLink) Took() []Call {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.calls
	l.calls = nil
	return c
}

// Methods 取走到现在发来的对话/配置请求，只留方法名。
func (l *ChatLink) Methods() []string {
	var out []string
	for _, c := range l.Took() {
		out = append(out, c.Method)
	}
	return out
}

// QuotaWatches 返回到现在收到的全部 quota.watch 订阅请求。
func (l *ChatLink) QuotaWatches() []Call {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.quotaWatches)
}

// Push 推来一行（serve 原样转来的核心推送）。
func (l *ChatLink) Push(line string) {
	l.wire.Lock()
	defer l.wire.Unlock()
	l.pushed.Add(1)
	var head struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal([]byte(line), &head)
	l.push(head.Type, []byte(line))
}

// PushAll 按顺序推来多行核心推送。
func (l *ChatLink) PushAll(lines []string) {
	for _, line := range lines {
		l.Push(line)
	}
}

// PushMatch 推一行名叫 search 的搜索命中（sessions.match）。
func (l *ChatLink) PushMatch(search any, session, snippet string) {
	l.PushMatchItem(search, session, snippet, nil)
}

// PushMatchItem 推一行名叫 search 的搜索命中（sessions.match），可选带上会话列表项 item。
func (l *ChatLink) PushMatchItem(search any, session, snippet string, item *hostlink.Session) {
	m := map[string]any{"type": "sessions.match", "search": search, "id": session, "role": "user", "snippet": snippet}
	if item != nil {
		m["item"] = struct {
			hostlink.Session
			Live bool `json:"live"`
		}{Session: *item, Live: !item.Ended}
	}
	line, _ := json.Marshal(m)
	l.Push(string(line))
}

// Greet 交来 serve 的招呼（像每次连上时那样），带主机名 hostname。
func (l *ChatLink) Greet(hostname string) {
	if l.hello != nil {
		l.hello(hostlink.Hello{Hostname: hostname})
	}
}

// Connect 报连上了（serve 收到招呼）；Drop 报断开了，why 是原因。
func (l *ChatLink) Connect()        { l.problem("") }
func (l *ChatLink) Drop(why string) { l.problem(why) }

// OpenChat 见 hub.Connector：起一条内存连接桩，记下来，测试用 Chat 拿到它。
func (d *Devices) OpenChat(h sshlink.Host, push func(string, []byte), hello func(hostlink.Hello), problem func(string)) host.ChatLink {
	l := &ChatLink{Host: h.ID, devices: d, push: push, hello: hello, problem: problem}
	d.mu.Lock()
	d.chats = append(d.chats, l)
	onOpen := d.OnChat
	d.mu.Unlock()
	if onOpen != nil {
		onOpen(l)
	}
	return l
}

// Chat 是设备 id 最近一条对话连接；没有时是 nil。
func (d *Devices) Chat(id string) *ChatLink {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := len(d.chats) - 1; i >= 0; i-- {
		if d.chats[i].Host == id {
			return d.chats[i]
		}
	}
	return nil
}

// OpenBulk 见 hub.Connector：起一条内存大块连接桩，不收推送；记下来，测试用 Bulks 拿到。
func (d *Devices) OpenBulk(h sshlink.Host) host.ChatLink {
	l := &ChatLink{Host: h.ID, devices: d, push: func(string, []byte) {}, problem: func(string) {}}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bulks = append(d.bulks, l)
	return l
}

// Bulks 是起过的取大块数据的连接，按先后。
func (d *Devices) Bulks() []*ChatLink {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.bulks)
}

// Chats 是起过的对话连接数。
func (d *Devices) Chats() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.chats)
}

// CheckDir 见 hub.Files：先看 DirCheckErr（按路径或 "" 兜底），再照 DirProblems 答（没列的进得去）。
func (d *Devices) CheckDir(_ sshlink.Host, path string) (error, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.checked = append(d.checked, path)
	if err := d.DirCheckErr[path]; err != nil {
		return nil, err
	}
	if err := d.DirCheckErr[""]; err != nil {
		return nil, err
	}
	return d.DirProblems[path], nil
}

func (d *Devices) Checked() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.checked)
}

//go:embed recorded
var recorded embed.FS

// Recorded 是录好的一段协议消息（recorded/<name>.jsonl，从真的 serve 和核心录的，见 hub 的 TestConversationThroughCore），
// 对话名换成 conv。空行不算。
func Recorded(name, conv string) []string {
	data, err := recorded.ReadFile("recorded/" + name + ".jsonl")
	if err != nil {
		panic(err)
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" {
			out = append(out, strings.ReplaceAll(line, `"conv":"`+RecordedConv+`"`, `"conv":"`+conv+`"`))
		}
	}
	return out
}

// RecordedConv 是录的时候的对话名。
const RecordedConv = "w1"

type recordedFrame struct {
	typ    string
	fields map[string]json.RawMessage
}

type recordedBundle struct {
	frames        []recordedFrame
	earlier       int
	epoch         string
	digest        string
	prevDigest    string
	epochRaw      json.RawMessage
	digestRaw     json.RawMessage
	prevDigestRaw json.RawMessage
	itemCount     int
}

var recordedBundleCache sync.Map // name -> *recordedBundle

func parsedRecorded(name string) *recordedBundle {
	if v, ok := recordedBundleCache.Load(name); ok {
		return v.(*recordedBundle)
	}
	data, err := recorded.ReadFile("recorded/" + name + ".jsonl")
	if err != nil {
		panic(err)
	}
	b := &recordedBundle{}
	for idx, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &fields); err != nil || fields == nil {
			panic(fmt.Errorf("recorded/%s.jsonl:%d: invalid json object: %v", name, idx+1, err))
		}
		var typ string
		if err := json.Unmarshal(fields["type"], &typ); err != nil || typ == "" {
			panic(fmt.Errorf("recorded/%s.jsonl:%d: missing or invalid type: %v", name, idx+1, err))
		}
		switch typ {
		case "conv.state":
			if raw, ok := fields["earlier"]; ok {
				_ = json.Unmarshal(raw, &b.earlier)
			}
		case "conv.items":
			if raw, ok := fields["epoch"]; ok && json.Unmarshal(raw, &b.epoch) == nil && b.epoch != "" {
				b.epochRaw = raw
			}
			if raw, ok := fields["digest"]; ok && json.Unmarshal(raw, &b.digest) == nil && b.digest != "" {
				b.digestRaw = raw
			}
			if raw, ok := fields["prev_digest"]; ok && json.Unmarshal(raw, &b.prevDigest) == nil && b.prevDigest != "" {
				b.prevDigestRaw = raw
			}
			if raw, ok := fields["items"]; ok {
				var list []json.RawMessage
				if err := json.Unmarshal(raw, &list); err != nil {
					panic(fmt.Errorf("recorded/%s.jsonl:%d: invalid items array: %w", name, idx+1, err))
				}
				b.itemCount = len(list)
			}
		}
		b.frames = append(b.frames, recordedFrame{typ: typ, fields: fields})
	}
	actual, _ := recordedBundleCache.LoadOrStore(name, b)
	return actual.(*recordedBundle)
}

func callSyncHint(v any) *coreapi.SyncHint {
	switch h := v.(type) {
	case *coreapi.SyncHint:
		return h
	case coreapi.SyncHint:
		return &h
	case map[string]any:
		raw, err := json.Marshal(h)
		if err != nil {
			return nil
		}
		var hint coreapi.SyncHint
		if json.Unmarshal(raw, &hint) != nil {
			return nil
		}
		return &hint
	}
	return nil
}

var (
	itemsSyncUnchangedRaw = json.RawMessage(`"unchanged"`)
	emptyStringRaw        = json.RawMessage(`""`)
)

// OpenRecorded 按真实核心的 conv.open 协议回放录音：接着旧会话打开时推冷客户端首次打开已有会话录的 history（含完整历史），
// 新对话推 open；并按本次请求回显 conv、session、slot 与 fence，携带匹配 sync 游标时返回 items_sync:"unchanged" 并跳过 conv.items。
func OpenRecorded(c Call) []string {
	if c.Str("session") != "" {
		return recordedOpen("history", c)
	}
	return recordedOpen("open", c)
}

// OpenEmpty 按真实核心的 conv.open 协议回放空对话录音 open（即便带 session 也不下发历史条目），
// 回显与条件同步语义同 OpenRecorded。
func OpenEmpty(c Call) []string {
	return recordedOpen("open", c)
}

func recordedOpen(name string, c Call) []string {
	sid := c.Str("session")
	bundle := parsedRecorded(name)
	hint := callSyncHint(c.Params["sync"])
	unchanged := hint != nil && hint.Epoch != "" && bundle.epoch != "" &&
		hint.Epoch == bundle.epoch && hint.Earlier == bundle.earlier &&
		hint.Count == bundle.itemCount && hint.Digest == bundle.digest

	convRaw, _ := json.Marshal(c.Conv())
	var sidRaw, slotRaw, fenceRaw json.RawMessage
	if sid != "" {
		sidRaw, _ = json.Marshal(sid)
	}
	if slot := c.Str("slot"); slot != "" {
		slotRaw, _ = json.Marshal(slot)
	}
	if fence := c.Uint64("fence"); fence > 0 {
		fenceRaw = strconv.AppendUint(nil, fence, 10)
	}

	out := make([]string, 0, len(bundle.frames))
	for _, f := range bundle.frames {
		if unchanged && f.typ == "conv.items" {
			continue
		}
		msg := maps.Clone(f.fields)
		msg["conv"] = convRaw
		switch f.typ {
		case "conv.state":
			if sidRaw != nil {
				msg["session"] = sidRaw
			}
			if unchanged {
				msg["items_sync"] = itemsSyncUnchangedRaw
				msg["items_epoch"] = bundle.epochRaw
				if bundle.digestRaw != nil {
					msg["items_digest"] = bundle.digestRaw
				} else {
					msg["items_digest"] = emptyStringRaw
				}
				if bundle.prevDigestRaw != nil {
					msg["items_prev_digest"] = bundle.prevDigestRaw
				} else {
					msg["items_prev_digest"] = emptyStringRaw
				}
			}
		case "conv.items":
			if slotRaw != nil {
				msg["slot"] = slotRaw
			} else {
				delete(msg, "slot")
			}
			if fenceRaw != nil {
				msg["fence"] = fenceRaw
			} else {
				delete(msg, "fence")
			}
		}
		b, err := json.Marshal(msg)
		if err != nil {
			panic(err)
		}
		out = append(out, string(b))
	}
	return out
}

// Upload 见 hub.Files：不连设备，内容读进 Uploaded，路径照真的格式编（/home/<名字>/.cache/zeta/files/<序号>/<名字>）。
func (d *Devices) Upload(_ context.Context, h sshlink.Host, u host.Upload, progress func(int64)) (string, error) {
	name, size := u.Name, int64(len(u.Data))
	if u.Local != "" {
		name = filepath.Base(u.Local)
		if st, err := os.Stat(u.Local); err == nil && !u.Folder {
			size = st.Size()
		}
	}
	if progress != nil {
		progress(size)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.uploaded = append(d.uploaded, u)
	return fmt.Sprintf("%s/.cache/zeta/files/%08d/%s", h.Home, len(d.uploaded), hostlink.CleanName(name)), nil
}

// RemoveUploaded 见 hub.Files：不连设备，只把路径记进 Removed。
func (d *Devices) RemoveUploaded(_ sshlink.Host, path string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.removed = append(d.removed, path)
	if d.removedMore != nil {
		d.removedMore.Broadcast()
	}
}

// Removed 是叫删掉的已传附件的路径，按先后。
func (d *Devices) Removed() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.removed)
}

// WaitRemoved 等到叫删掉的已传附件有 n 个，返回它们的路径（删是在后台做的）。
func (d *Devices) WaitRemoved(n int) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.removedMore == nil {
		d.removedMore = sync.NewCond(&d.mu)
	}
	for len(d.removed) < n {
		d.removedMore.Wait()
	}
	return slices.Clone(d.removed)
}

// Uploaded 是传上去的东西，按传的先后。
func (d *Devices) Uploaded() []host.Upload {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.uploaded)
}

// CheckPath 见 hub.Files：照 Paths 答，没列的是没有。
func (d *Devices) CheckPath(_ sshlink.Host, path string) (hostlink.PathKind, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if kind, ok := d.Paths[path]; ok {
		return kind, nil
	}
	return hostlink.PathMissing, nil
}

// Download 见 hub.Files：从测试桩预置的 DownloadFiles 映射里读内容。
func (d *Devices) Download(_ context.Context, _ sshlink.Host, path, document string, dst io.Writer, limit int64, progress func(int64)) (int64, error) {
	d.mu.Lock()
	data, ok := d.DownloadFiles[path]
	d.mu.Unlock()
	if !ok {
		return 0, os.ErrNotExist
	}
	if limit > 0 && int64(len(data)) > limit {
		return 0, hostlink.ErrTooLarge
	}
	n, err := dst.Write(data)
	if progress != nil {
		progress(int64(n))
	}
	return int64(n), err
}

// DownloadArchiveEntry 见 hub.Files：从测试桩预置的 ArchiveEntries[archive][entry] 读内容。
func (d *Devices) DownloadArchiveEntry(_ context.Context, _ sshlink.Host, archive, entry string, dst io.Writer, limit int64, progress func(int64)) (int64, error) {
	d.mu.Lock()
	var data []byte
	var ok bool
	if byEntry := d.ArchiveEntries[archive]; byEntry != nil {
		data, ok = byEntry[entry]
	}
	d.mu.Unlock()
	if !ok {
		return 0, os.ErrNotExist
	}
	if limit > 0 && int64(len(data)) > limit {
		return 0, hostlink.ErrTooLarge
	}
	n, err := dst.Write(data)
	if progress != nil {
		progress(int64(n))
	}
	return int64(n), err
}

func (l *ChatLink) pushes() int64 {
	return l.pushed.Load()
}

// SetHarnesses 定之后的 system.harnesses 怎么答：fn 返回 result 和错误；nil 是答中枢编进去的那份。
func (l *ChatLink) SetHarnesses(fn func() (json.RawMessage, error)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.harnesses = fn
}

func builtinHarnesses() (json.RawMessage, error) {
	return json.Marshal(sessionproto.HarnessesReply{Harnesses: harnessdef.Infos()})
}

func JSON(v any) (json.RawMessage, error) { return json.Marshal(v) }

// PNG 把图片字节编成 sessions.image / images.file 的应答 JSON。
func PNG(data []byte) (json.RawMessage, error) {
	return json.Marshal(map[string]any{"media_type": "image/png", "data": data})
}

// RenameReply 是 sessions.rename 的纯协议应答助手。
func RenameReply(_ *ChatLink, c Call) (json.RawMessage, error) {
	return JSON(map[string]any{"title": sessionproto.CleanTitle(c.Str("title"))})
}

// ExportReply 是 sessions.export 的纯协议应答助手（与核心的 CombineExports / ExportFileName 格式一致）。
func ExportReply(_ *ChatLink, c Call) (json.RawMessage, error) {
	ids := c.Strs("sessions")
	parts := make([]sessionproto.ExportPart, len(ids))
	for i, id := range ids {
		parts[i] = sessionproto.ExportPart{Session: id, Title: "对话 " + id, Markdown: "# 对话 " + id + "\n\n正文\n"}
	}
	title, markdown := sessionproto.CombineExports(parts, "")
	offset, _ := c.Params["utc_offset"].(int)
	at := time.Date(2026, 11, 22, 15, 0, 0, 0, time.FixedZone("", offset*60))
	return JSON(map[string]any{
		"title": title, "markdown": markdown,
		"file_name": sessionproto.ExportFileName(title, at, ""),
		"exported":  ids, "failed": []string{}, "parts": parts,
	})
}

// ListingReply 把 coreapi.Listing 按 dirsOnly 过滤并编成 files.ls 的应答 JSON。
func ListingReply(path string, l coreapi.Listing, dirsOnly bool) (json.RawMessage, error) {
	if l.Path == "" {
		l.Path = path
	}
	entries := make([]coreapi.DirEntry, 0, len(l.Entries))
	for _, e := range l.Entries {
		if dirsOnly && !e.Dir {
			continue
		}
		entries = append(entries, e)
	}
	l.Entries = entries
	if l.Total == 0 {
		l.Total = len(entries)
	}
	return json.Marshal(l)
}
