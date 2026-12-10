package host

import (
	"context"
	"io"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

type cleanupTarget struct {
	target string
	gen    uint64
}

type cleanupJob struct {
	local     *hostlink.DebianEnv
	targets   []cleanupTarget
	kickAfter bool
}

type hostEndpoint struct {
	via     string
	target  string
	key     string
	hostKey string
}

func endpointOf(h sshlink.Host) hostEndpoint {
	return hostEndpoint{via: h.Via, target: h.Target, key: h.Key, hostKey: h.HostKey}
}

func (d *Devices) hasConnected(h sshlink.Host) bool {
	if h.ID == "" {
		return false
	}
	d.mu.Lock()
	ep, ok := d.everConnected[h.ID]
	d.mu.Unlock()
	if !ok {
		return false
	}
	cur := endpointOf(h)
	if ep == cur {
		return true
	}
	// 直连自动选钥模式首次连通时记下 key=""，随后 SetHostMatchedKey 回填真实 keyID 仍属同一端点
	return ep.key == "" && cur.key != "" &&
		ep.via == cur.via && ep.target == cur.target && ep.hostKey == cur.hostKey
}

func (d *Devices) markConnected(h sshlink.Host) {
	if h.ID == "" {
		return
	}
	d.mu.Lock()
	if d.everConnected == nil {
		d.everConnected = map[string]hostEndpoint{}
	}
	d.everConnected[h.ID] = endpointOf(h)
	d.mu.Unlock()
}

func (d *Devices) startServe(h sshlink.Host, retryInitial, trackConnected bool, opts hostlink.ServeOptions) *hostlink.Serve {
	opts.HostID = h.ID
	opts.RetryInitial = retryInitial
	opts.Open = func(ctx context.Context) (*sshlink.Process, error) {
		shell, err := d.shell(h)
		if err != nil {
			return nil, err
		}
		return hostlink.OpenServeContext(ctx, shell, d.Helper)
	}
	opts.Lang = i18n.Locale
	hello := opts.Hello
	if trackConnected {
		opts.Hello = func(greet hostlink.Hello) {
			d.markConnected(h)
			if hello != nil {
				hello(greet)
			}
		}
	}
	return hostlink.StartServe(opts)
}

// Devices 是中枢碰设备的真实现：探测、会话列表订阅、对话与大块连接、文件传输，以及可选的手机本机 Debian 环境。
type Devices struct {
	Links  *sshlink.Links
	Helper *hostlink.Program
	// Device 是这台设备的名字，对话连接连上时报给核心（core.client），空是不报（见 ThisDevice）。
	Device string
	// Local 是手机本机 Debian 环境（可选）；为 nil 时仅支持直连 SSH（桌面版保持为 nil）。
	Local *hostlink.DebianEnv

	mu             sync.Mutex
	tz             string
	shared         []hostlink.SharedFolder
	everConnected  map[string]hostEndpoint
	debianTargets  map[string]string
	probedDebian   map[string]struct{}
	targetGen      map[string]uint64
	closingTarget  map[string]chan struct{}
	cleanupQueue   []cleanupJob
	cleanupRunning bool
	cleanupClosed  bool
	cleanupWorker  bool
	cleanupCond    *sync.Cond
	closeMastersFn func(local *hostlink.DebianEnv, targets []string)
}

// NewDevices 用认证 auth 和已加载的 zeta-helper 建 Devices，SSH 连接闲一分钟断开。Device 由调用方填。
func NewDevices(auth sshlink.Resolver, helper *hostlink.Program) *Devices {
	return NewDevicesWithLinks(sshlink.NewLinks(auth, time.Minute), helper)
}

// NewDevicesWithLinks 用已建好的 SSH 连接池 links 和已加载的 zeta-helper 建 Devices，复用调用方配置的拨号器与回调；Device 由调用方填。
func NewDevicesWithLinks(links *sshlink.Links, helper *hostlink.Program) *Devices {
	return &Devices{Links: links, Helper: helper}
}

// LocalEnv 返回当前配置的本机 Debian 环境；未配置时为 nil。
func (d *Devices) LocalEnv() *hostlink.DebianEnv {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Local
}

// SetLocal 直接设置（或传入 nil 清除）本机 Debian 环境。
func (d *Devices) SetLocal(env *hostlink.DebianEnv) {
	d.mu.Lock()
	d.Local = env
	shared := slices.Clone(d.shared)
	tz := d.tz
	d.mu.Unlock()
	if env != nil {
		applyLocalPrefs(env, shared, tz)
	}
}

// applyLocalPrefs 把已设的共享文件夹（env 自己还没有时）和时区交给本机 Debian 环境 env。
func applyLocalPrefs(env *hostlink.DebianEnv, shared []hostlink.SharedFolder, tz string) {
	if len(shared) > 0 && len(env.SharedFolders()) == 0 {
		env.SetSharedFolders(shared)
	}
	if tz != "" {
		env.SetTimeZone(tz)
	}
}

// SetLocalConfig 按配置启用或更新本机 Debian 环境；Rootfs 为空时停用本机 Debian。
func (d *Devices) SetLocalConfig(cfg hostlink.DebianConfig) {
	d.mu.Lock()
	if cfg.Rootfs == "" {
		d.Local = nil
		d.mu.Unlock()
		return
	}
	if d.Local == nil {
		env := hostlink.NewDebianEnv(cfg)
		applyLocalPrefs(env, d.shared, d.tz)
		d.Local = env
		d.mu.Unlock()
		return
	}
	local := d.Local
	d.mu.Unlock()
	local.SetConfig(cfg)
}

// SetLocalSharedFolders 更新本机 Debian 的共享文件夹挂载表。
func (d *Devices) SetLocalSharedFolders(folders []hostlink.SharedFolder) {
	d.mu.Lock()
	d.shared = slices.Clone(folders)
	local := d.Local
	d.mu.Unlock()
	if local != nil {
		local.SetSharedFolders(folders)
	}
}

// SetTimeZone 设置设备连接使用的 IANA 时区（如 "Asia/Shanghai"）；空串回退系统默认时区。
func (d *Devices) SetTimeZone(tz string) {
	tz = strings.TrimSpace(tz)
	d.mu.Lock()
	d.tz = tz
	local := d.Local
	d.mu.Unlock()
	if local != nil {
		local.SetTimeZone(tz)
	}
}

func (d *Devices) timeZone() string {
	d.mu.Lock()
	tz := d.tz
	d.mu.Unlock()
	if tz != "" {
		return tz
	}
	return hostlink.LocalTimeZone()
}

func (d *Devices) trackDebianTarget(id, target string) {
	if id == "" || target == "" {
		return
	}
	d.mu.Lock()
	if d.debianTargets == nil {
		d.debianTargets = map[string]string{}
	}
	d.debianTargets[id] = target
	d.mu.Unlock()
}

func (d *Devices) trackProbedDebianTarget(target string) {
	if target == "" {
		return
	}
	d.mu.Lock()
	if d.probedDebian == nil {
		d.probedDebian = map[string]struct{}{}
	}
	d.probedDebian[target] = struct{}{}
	d.mu.Unlock()
}

// requireLocal 返回本机 Debian 环境；未配置时报错。
func (d *Devices) requireLocal() (*hostlink.DebianEnv, error) {
	if local := d.LocalEnv(); local != nil {
		return local, nil
	}
	return nil, locales.Err(locales.HostLocalNotConfigured)
}

func (d *Devices) shell(h sshlink.Host) (hostlink.Shell, error) {
	if h.ID == hostlink.LocalBackendID {
		local, err := d.requireLocal()
		if err != nil {
			return hostlink.Shell{}, err
		}
		return hostlink.NewLocalShell(local, LinuxName), nil
	}
	if h.Via == sshlink.ViaDebian {
		local := d.LocalEnv()
		if local == nil {
			name := h.Name()
			return hostlink.Shell{}, locales.Err(func() string { return locales.HubHostNeedsDebian(name) })
		}
		d.beginDebianUse(h.Target)
		d.trackDebianTarget(h.ID, h.Target)
		return hostlink.NewDebianSSHShell(local, h, LinuxName, d.timeZone()), nil
	}
	return hostlink.NewDirectShell(d.Links, h, LinuxName, d.timeZone()), nil
}

// FetchHostKey 执行两步 TOFU 第一步：仅握手取远端主机公钥与 SHA-256 指纹，不进入私钥认证。阻塞。
func (d *Devices) FetchHostKey(ctx context.Context, target string) (sshlink.HostKeyInfo, error) {
	return d.Links.FetchHostKey(ctx, target)
}

// ProbeVerified 执行两步 TOFU 第二步：仅在远端主机公钥严格匹配 expected 时完成认证和远端探测。阻塞。
func (d *Devices) ProbeVerified(ctx context.Context, target, expected, key string) (Found, error) {
	return ProbeVerifiedWithTZ(ctx, d.Links, target, expected, key, d.timeZone())
}

// Probe 见 host.ProbeWithTZ。
func (d *Devices) Probe(target, expected, key string) (Found, error) {
	return ProbeWithTZ(d.Links, target, expected, key, d.timeZone())
}

// ProbeVia 按连法 via（ViaDirect 或 ViaDebian）探测目标一次；via 为空时按 ViaDirect 处理。
func (d *Devices) ProbeVia(target, via, expected, key string) (Found, error) {
	if via == sshlink.ViaDebian {
		local, err := d.requireLocal()
		if err != nil {
			return Found{}, err
		}
		if sshlink.ValidOpenSSH(target) {
			d.beginDebianUse(target)
			d.trackProbedDebianTarget(target)
		}
		return ProbeDebian(local, target, d.timeZone())
	}
	return ProbeWithTZ(d.Links, target, expected, key, d.timeZone())
}

// SessionWatch 是会话列表订阅的回调，都在后台 goroutine 上调用：Update 是推来的列表，Activity 是核心报的各会话忙闲
// （conv.activity，每次整份），Hello 是每次连上时 serve 的招呼，Problem 是连上（空）、断开或连不上（原因）。
type SessionWatch struct {
	Hello    func(hostlink.Hello)
	Update   func(hostlink.SessionsUpdate)
	Activity func(map[string]hostlink.Activity)
	Problem  func(string)
}

// WatchSessions 订阅设备 h 的会话列表和各会话的忙闲（同一条连接，同 Kotlin 版的 SessionList）。
func (d *Devices) WatchSessions(h sshlink.Host, w SessionWatch) io.Closer {
	return d.startServe(h, d.hasConnected(h), true, hostlink.ServeOptions{
		Name:          "sessions:" + h.ID,
		Subscriptions: []string{"sessions.watch", "conv.activity"},
		Hello:         w.Hello,
		Message: func(kind string, line []byte) {
			switch kind {
			case "zeta_sessions":
				u, err := parseNormalizedSessions(line, h.ID)
				if err != nil {
					log.Printf("host: 会话列表的推送解不开：%v", err)
					return
				}
				w.Update(u)
			case "conv.activity":
				a, err := hostlink.ParseActivity(line)
				if err != nil {
					log.Printf("host: 会话忙闲的推送解不开：%v", err)
					return
				}
				w.Activity(a)
			}
		},
		Problem: w.Problem,
	})
}

// parseNormalizedSessions 解一行 zeta_sessions 并把每项的 Harness 归一（兼容旧版核心不返回 harness 字段）。
func parseNormalizedSessions(line []byte, backend string) (hostlink.SessionsUpdate, error) {
	u, err := hostlink.ParseSessions(line, backend)
	if err != nil {
		return u, err
	}
	for i := range u.Upsert {
		u.Upsert[i].Harness = sessionproto.NormalizeHarness(u.Upsert[i].Harness)
	}
	return u, nil
}

// ConfigHosts 经本机 Debian 单次进环境扫描 ~/.ssh/config 里可选的主机别名；未配置本机 Debian 时返回 nil。
func (d *Devices) ConfigHosts() ([]string, error) {
	if local := d.LocalEnv(); local != nil {
		return local.ConfigHosts()
	}
	return nil, nil
}

// Retain 只留下 ids 这几台的直连 SSH 连接，并把不再保留的主机及 dropDebianTargets 的 OpenSSH ControlMaster
// 交由内部串行后台回收器异步关闭（不阻塞调用方，并按 target 代次防止误杀新建主连接）。
func (d *Devices) Retain(ids []string, dropDebianTargets ...string) {
	if d.Links != nil {
		d.Links.Retain(ids)
	}
	keep := make(map[string]bool, len(ids))
	for _, id := range ids {
		keep[id] = true
	}
	d.mu.Lock()
	activeTargets := make(map[string]bool, len(d.debianTargets))
	for id, target := range d.debianTargets {
		if keep[id] && target != "" {
			activeTargets[target] = true
		}
	}
	dropped := make([]string, 0, len(dropDebianTargets)+len(d.debianTargets))
	for _, target := range dropDebianTargets {
		if target != "" && !activeTargets[target] {
			dropped = append(dropped, target)
		}
	}
	for id, target := range d.debianTargets {
		if !keep[id] {
			delete(d.debianTargets, id)
			if target != "" && !activeTargets[target] {
				dropped = append(dropped, target)
			}
		}
	}
	for _, target := range dropped {
		delete(d.probedDebian, target)
	}
	local := d.Local
	d.enqueueCleanupLocked(local, dropped, false)
	d.mu.Unlock()
}

// closeDebianMasters 经本机 Debian local 关闭 targets 的 OpenSSH ControlMaster（尽力而为）；local 为 nil 或没有目标时不做事。
func closeDebianMasters(local *hostlink.DebianEnv, targets []string) {
	if local != nil && len(targets) > 0 {
		_ = hostlink.CloseMasters(local, targets, 15*time.Second)
	}
}

// DropAll 统一断开所有直连 SSH（sshlink.Links.DropAll），将经本机 Debian 建立的 OpenSSH ControlMaster 清理
// 与随后的 Serve 唤醒排进内部串行后台回收器（不阻塞调用方；同步等待见 WaitCleanup）。
func (d *Devices) DropAll(targets ...string) {
	if d.Links != nil {
		d.Links.DropAll()
	}
	d.mu.Lock()
	all := make([]string, 0, len(targets)+len(d.debianTargets)+len(d.probedDebian))
	all = append(all, targets...)
	for _, target := range d.debianTargets {
		all = append(all, target)
	}
	for target := range d.probedDebian {
		all = append(all, target)
	}
	clear(d.probedDebian)
	local := d.Local
	queued := d.enqueueCleanupLocked(local, all, true)
	d.mu.Unlock()
	if !queued {
		hostlink.KickRemote()
	}
}

// DropIdle 静默清理无活跃租约的远程主机底层连接：关闭直连 SSH 空闲池（sshlink.Links.DropIdle）
// 以及对应 ViaDebian 主机的 OpenSSH ControlMaster（kickAfter=false，绝不唤醒退避中的 Serve）。
func (d *Devices) DropIdle(idleHostIDs ...string) {
	if d.Links != nil {
		d.Links.DropIdle(idleHostIDs...)
	}
	d.CloseIdleDebianMasters(idleHostIDs)
}

// CloseIdleDebianMasters 仅对 idleHostIDs 中不再被其他非空闲主机共享目标的 ViaDebian 设备执行静默 ControlMaster 回收
// （kickAfter=false，绝不调用 KickAll）。
func (d *Devices) CloseIdleDebianMasters(idleHostIDs []string) {
	if len(idleHostIDs) == 0 {
		return
	}
	idleSet := make(map[string]struct{}, len(idleHostIDs))
	for _, id := range idleHostIDs {
		if id != "" && id != hostlink.LocalBackendID {
			idleSet[id] = struct{}{}
		}
	}
	if len(idleSet) == 0 {
		return
	}
	d.mu.Lock()
	busyTargets := make(map[string]bool)
	for id, target := range d.debianTargets {
		if target == "" {
			continue
		}
		if _, idle := idleSet[id]; !idle {
			busyTargets[target] = true
		}
	}
	var targets []string
	for id := range idleSet {
		if target := d.debianTargets[id]; target != "" && !busyTargets[target] {
			targets = append(targets, target)
		}
	}
	local := d.Local
	d.enqueueCleanupLocked(local, targets, false)
	d.mu.Unlock()
}

// WaitCleanup 阻塞等待当前已排队的经 Debian OpenSSH ControlMaster 回收任务全部完成（供停机与测试同步使用）。
func (d *Devices) WaitCleanup() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ensureCondLocked()
	for len(d.cleanupQueue) > 0 || d.cleanupRunning {
		d.cleanupCond.Wait()
	}
}

// Close 停止内部后台主连接回收器并等待已排队的回收任务全部执行完毕，幂等安全。
func (d *Devices) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ensureCondLocked()
	d.cleanupClosed = true
	d.cleanupCond.Broadcast()
	for d.cleanupWorker {
		d.cleanupCond.Wait()
	}
}

func (d *Devices) ensureCondLocked() {
	if d.cleanupCond == nil {
		d.cleanupCond = sync.NewCond(&d.mu)
	}
}

// beginDebianUse 推进 target 的连接代次（作废队列中尚未开始的旧回收），并等待同 target 正在执行的 CloseMasters 完成。
func (d *Devices) beginDebianUse(target string) {
	if target == "" {
		return
	}
	d.mu.Lock()
	for {
		if d.targetGen == nil {
			d.targetGen = map[string]uint64{}
		}
		d.targetGen[target]++
		ch := d.closingTarget[target]
		if ch == nil {
			d.mu.Unlock()
			return
		}
		d.mu.Unlock()
		<-ch
		d.mu.Lock()
	}
}

func (d *Devices) enqueueCleanupLocked(local *hostlink.DebianEnv, targets []string, kickAfter bool) bool {
	if local == nil || d.cleanupClosed {
		return false
	}
	seen := make(map[string]bool, len(targets))
	cts := make([]cleanupTarget, 0, len(targets))
	for _, target := range targets {
		if target == "" || seen[target] {
			continue
		}
		seen[target] = true
		cts = append(cts, cleanupTarget{target: target, gen: d.targetGen[target]})
	}
	if len(cts) == 0 {
		return false
	}
	d.ensureCondLocked()
	d.cleanupQueue = append(d.cleanupQueue, cleanupJob{local: local, targets: cts, kickAfter: kickAfter})
	if !d.cleanupWorker {
		d.cleanupWorker = true
		go d.runCleanupWorker()
	}
	d.cleanupCond.Broadcast()
	return true
}

func (d *Devices) runCleanupWorker() {
	d.mu.Lock()
	for {
		for len(d.cleanupQueue) == 0 && !d.cleanupClosed {
			d.cleanupCond.Wait()
		}
		if len(d.cleanupQueue) == 0 && d.cleanupClosed {
			d.cleanupWorker = false
			d.cleanupCond.Broadcast()
			d.mu.Unlock()
			return
		}
		job := d.cleanupQueue[0]
		d.cleanupQueue = d.cleanupQueue[1:]
		active, doneChans := d.claimCleanupTargetsLocked(job.targets)
		d.cleanupRunning = true
		closeFn := d.closeMastersFn
		if closeFn == nil {
			closeFn = closeDebianMasters
		}
		d.mu.Unlock()

		if len(active) > 0 {
			sshlink.RunSafe("host.closeDebianMasters", func() {
				closeFn(job.local, active)
			})
		}
		if job.kickAfter {
			hostlink.KickRemote()
		}

		d.mu.Lock()
		for i, target := range active {
			delete(d.closingTarget, target)
			close(doneChans[i])
		}
		d.cleanupRunning = false
		d.cleanupCond.Broadcast()
	}
}

func (d *Devices) claimCleanupTargetsLocked(targets []cleanupTarget) ([]string, []chan struct{}) {
	if d.closingTarget == nil {
		d.closingTarget = map[string]chan struct{}{}
	}
	var active []string
	var doneChans []chan struct{}
	for _, ct := range targets {
		if d.targetGen[ct.target] != ct.gen {
			continue
		}
		active = append(active, ct.target)
		ch := make(chan struct{})
		d.closingTarget[ct.target] = ch
		doneChans = append(doneChans, ch)
	}
	return active, doneChans
}

// EnsureLocalHelper 确认手机本机 Debian 里装好了 zeta-helper（没装就装上，留几份、链接怎么换见 hostlink.Program.Ensure），
// 返回装好的那一份相对家目录的路径。手机端自己跑 zeta-helper 的单次子命令（文件浏览、共享文件夹、图片）也经这里装，
// 和会话列表、对话起 serve 时装的是同一套。阻塞。
func (d *Devices) EnsureLocalHelper() (string, error) {
	local, err := d.requireLocal()
	if err != nil {
		return "", err
	}
	shell := hostlink.NewLocalShell(local, LinuxName)
	if err := hostlink.EnsureProgram(shell, d.Helper); err != nil {
		return "", err
	}
	return d.Helper.RelativePath(shell.Name), nil
}
