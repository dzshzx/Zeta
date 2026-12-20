package ui

import (
	"context"
	"errors"
	"slices"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type adding struct {
	keys       []string // 这台电脑 ~/.ssh 里能选的私钥
	key        string   // 接下来加的设备用哪把，空是自动选择
	config     []string // SSH 配置里还没加过的主机
	configErr  string   // 读不到 SSH 配置的原因
	configRead bool     // 读完了（读成没读成都算）
	draft      string   // 手动添加的地址

	generation uint64             // 每次发起取指纹、取消或离开页面都递增，拒绝迟到结果
	cancel     context.CancelFunc // 取消当前进行中的握手或探测
	fetching   string             // 第 1 步正在获取主机指纹的地址
	probing    string             // 第 2 步正在认证并探测的地址；同一时间只连一个

	confirming         bool   // 第 1 步拿到指纹后，正在请用户确认
	changedOpen        bool   // 第 1、2 步之间主机密钥变更，提示用户取消或基于新密钥重新确认
	pendingTarget      string // 待确认的目标地址
	pendingKey         string // 待确认的私钥标识（空是自动选择）
	pendingHostKey     string // 待确认的主机公钥（base64）
	pendingFingerprint string // 待确认的主机 SHA-256 指纹
	pendingAlgorithm   string // 待确认的主机公钥算法
	pendingPrevFP      string // 若发生变更，记录上一步确认过的主机指纹
}

func (a *adding) busy() bool {
	return a.fetching != "" || a.probing != ""
}

func (a *adding) clearPending() {
	a.confirming = false
	a.changedOpen = false
	a.pendingTarget = ""
	a.pendingKey = ""
	a.pendingHostKey = ""
	a.pendingFingerprint = ""
	a.pendingAlgorithm = ""
	a.pendingPrevFP = ""
}

// cancelAdding 取消进行中的取指纹/探测并清空待确认状态，递增 generation 忽略迟到回调。
func (a *App) cancelAdding() {
	a.add.generation++
	if a.add.cancel != nil {
		cancel := a.add.cancel
		a.add.cancel = nil
		cancel()
	}
	a.add.fetching = ""
	a.add.probing = ""
	a.add.clearPending()
}

// startAdding 打开添加远程设备页时读一遍这台电脑的 SSH 配置和私钥。
func (a *App) startAdding() {
	a.cancelAdding()
	known := make([]string, 0, len(a.hub.Hosts()))
	for _, x := range a.hub.Hosts() {
		known = append(known, x.Target)
	}
	a.add.configRead = false
	a.async(func() func() {
		keys := a.hub.Keys()
		config, err := a.hub.ConfigHosts(known)
		return func() {
			a.add.keys, a.add.config, a.add.configRead = keys, config, true
			a.add.configErr = ""
			if err != nil {
				a.add.configErr = err.Error()
			}
		}
	})
}

// devicesPage 是添加远程设备：私钥、从 SSH 配置导入、手动添加。加好的各台列在设置页上。
func (a *App) devicesPage() {
	a.subPage(locales.DevicesTitle(), "devices", nil, func() { a.addSection() })
	a.addDialogs()
}

// modelRows 在行数据改变时重建这个分组。mygo 负责在原父元素下挂载新的一组控件。
func modelRows[T comparable](read func() []T, build func([]T)) {
	rows := ui.NewMemoFunc(viewstate.Bind(read), slices.Equal)
	ui.Dynamic(func() { build(rows.Get()) })
}

// addSection 画私钥选择、从 SSH 配置导入和手动添加。
func (a *App) addSection() {
	widget.Group(locales.SettingsAddDevice(), locales.DevicesFooter(), func(l *widget.List) {
		l.Row(widget.Row{Title: locales.DevicesSshKey(), End: func() {
			modelRows(func() []string { return a.add.keys }, func(keys []string) {
				type choice struct {
					key  string
					busy bool
				}
				ui.DynamicOn(viewstate.Bind(func() choice { return choice{a.add.key, a.add.busy()} }), func(v choice) {
					keyChoice(keys, v.key, v.busy, func(key string) { a.add.key = key })
				})
			})
		}})
	})
	type configRow struct {
		name, err                      string
		ready, fetching, probing, busy bool
	}
	modelRows(func() []configRow {
		items := []configRow{{err: a.add.configErr, ready: a.add.configRead}}
		busy := a.add.busy()
		for _, alias := range a.add.config {
			items = append(items, configRow{
				name:     alias,
				fetching: a.add.fetching == alias,
				probing:  a.add.probing == alias,
				busy:     busy,
			})
		}
		return items
	}, func(items []configRow) {
		widget.Group(locales.DevicesImport(), locales.DevicesImportFooter(), func(l *widget.List) {
			switch {
			case !items[0].ready:
				widget.LoadingRow(l, locales.DevicesReadingConfig())
			case items[0].err != "":
				widget.ErrorRow(l, locales.DevicesConfigError(items[0].err), "", a.startAdding)
			case len(items) == 1:
				widget.EmptyRow(l, locales.DevicesConfigEmpty())
			}
			for _, item := range items[1:] {
				l.Row(widget.Row{Key: item.name, Title: item.name, End: func() {
					switch {
					case item.fetching:
						ui.Text(locales.DevicesFetchingFingerprint()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(widget.Of().Secondary))
					case item.probing:
						ui.Text(locales.CommonConnecting()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(widget.Of().Secondary))
					default:
						widget.SmallButton(locales.CommonAdd()).Key("add-" + item.name).Disabled(item.busy).OnClick(viewstate.Action(func() { a.fetchHostKey(item.name, a.add.key) }))
					}
				}})
			}
		})
	})
	submit := viewstate.Action(func() {
		if a.add.busy() {
			return
		}
		if t, ok := sshlink.TargetFor(a.add.draft); ok {
			a.fetchHostKey(t, a.add.key)
		}
	})
	type submitState uint8
	const (
		submitIdle submitState = iota
		submitFetching
		submitProbing
	)
	widget.Group(locales.DevicesManual(), sshlink.ConfigHint(), func(l *widget.List) {
		l.Custom(func() {
			widget.Input(&a.add.draft).Placeholder(locales.DevicesAddressPlaceholder()).OnSubmit(submit).Key("draft").
				Label(locales.DevicesAddress()).Style(style.Grow(1))
			ui.DynamicOn(viewstate.Bind(func() submitState {
				target, ok := sshlink.TargetFor(a.add.draft)
				if !ok {
					return submitIdle
				}
				switch target {
				case a.add.fetching:
					return submitFetching
				case a.add.probing:
					return submitProbing
				default:
					return submitIdle
				}
			}), func(st submitState) {
				label := locales.CommonAdd()
				switch st {
				case submitFetching:
					label = locales.DevicesFetchingFingerprint()
				case submitProbing:
					label = locales.CommonConnecting()
				}
				widget.SmallPrimaryButton(label, widget.ButtonHeight(widget.ControlLG)).Disabled(viewstate.Bind(func() bool {
					_, ok := sshlink.TargetFor(a.add.draft)
					return !ok || a.add.busy()
				})).OnClick(submit)
			})
		})
	})
}

func (a *App) addDialogs() {
	cleanup := func() {
		if !a.add.confirming && !a.add.changedOpen && a.add.probing == "" {
			a.add.clearPending()
		}
	}
	ui.Show(viewstate.Bind(func() bool { return a.add.confirming }), func() {
		message := locales.DevicesVerifyMessage(
			sshlink.DisplayTarget(a.add.pendingTarget),
			a.add.pendingAlgorithm,
			a.add.pendingFingerprint,
		)
		widget.Confirm(&a.add.confirming, locales.DevicesVerifyTitle(), message,
			widget.Action{Label: locales.DevicesTrustAndAdd(), Style: widget.Recommend, Run: a.confirmAddHost})
		ui.OnCleanup(cleanup)
	})
	ui.Show(viewstate.Bind(func() bool { return a.add.changedOpen }), func() {
		message := locales.DevicesVerifyChangedMessage(
			sshlink.DisplayTarget(a.add.pendingTarget),
			a.add.pendingPrevFP,
			a.add.pendingAlgorithm,
			a.add.pendingFingerprint,
		)
		widget.Confirm(&a.add.changedOpen, locales.DevicesVerifyChangedTitle(), message,
			widget.Action{Label: locales.DevicesTrustNewAndAdd(), Style: widget.Recommend, Run: a.confirmAddHost})
		ui.OnCleanup(cleanup)
	})
}

// hostKeyDetails 补齐主机指纹与算法名（当外部桩未填 Algorithm/Fingerprint 时从公钥解析）。
func hostKeyDetails(info sshlink.HostKeyInfo) (fp, alg string) {
	fp, alg = info.Fingerprint, info.Algorithm
	if pub := sshlink.ParseHostKey(info.HostKey); pub != nil {
		_, parsedFP, parsedAlg := sshlink.PublicKeyInfo(pub)
		if fp == "" {
			fp = parsedFP
		}
		if alg == "" {
			alg = parsedAlg
		}
	}
	return fp, alg
}

// fetchHostKey 执行两步 TOFU 第 1 步：仅做 SSH 传输层握手取回主机公钥与指纹，不认证、不入库。
func (a *App) fetchHostKey(target, key string) {
	a.cancelAdding()
	generation := a.add.generation
	ctx, cancel := context.WithCancel(context.Background())
	a.add.cancel = cancel
	a.add.fetching = target
	a.async(func() func() {
		defer cancel()
		info, err := a.hub.FetchHostKey(ctx, target)
		return func() {
			if a.add.generation != generation || a.page != pageDevices {
				return
			}
			a.add.cancel = nil
			a.add.fetching = ""
			shown := sshlink.DisplayTarget(target)
			if err != nil {
				a.say(locales.DevicesNotAdded(shown), sshlink.Describe(err))
				return
			}
			fp, alg := hostKeyDetails(info)
			if info.HostKey == "" || fp == "" {
				a.say(locales.DevicesNotAdded(shown), locales.DevicesHostKeyMissing())
				return
			}
			if alg == "" {
				alg = "-"
			}
			a.add.pendingTarget = target
			a.add.pendingKey = key
			a.add.pendingHostKey = info.HostKey
			a.add.pendingFingerprint = fp
			a.add.pendingAlgorithm = alg
			a.add.pendingPrevFP = ""
			a.add.changedOpen = false
			a.add.confirming = true
		}
	})
}

// confirmAddHost 执行两步 TOFU 第 2 步：以已确认的主机公钥做钉扎认证与远端探测，通过后才保存设备。
func (a *App) confirmAddHost() {
	if a.add.probing != "" || a.add.pendingTarget == "" || a.add.pendingHostKey == "" {
		return
	}
	target := a.add.pendingTarget
	key := a.add.pendingKey
	expected := a.add.pendingHostKey
	prevFP := a.add.pendingFingerprint
	a.cancelAdding()
	generation := a.add.generation
	ctx, cancel := context.WithCancel(context.Background())
	a.add.cancel = cancel
	a.add.probing = target
	a.async(func() func() {
		defer cancel()
		f, err := a.hub.ProbeVerified(ctx, target, expected, key)
		return func() {
			if a.add.generation != generation || a.page != pageDevices {
				return
			}
			a.add.cancel = nil
			a.add.probing = ""
			shown := sshlink.DisplayTarget(target)
			var changed *sshlink.HostKeyChangedError
			if errors.As(err, &changed) {
				newFP, newAlg := hostKeyDetails(sshlink.HostKeyInfo{HostKey: changed.Seen})
				if changed.Seen == "" || newFP == "" {
					a.say(locales.DevicesNotAdded(shown), sshlink.Describe(err))
					return
				}
				if newAlg == "" {
					newAlg = "-"
				}
				a.add.pendingTarget = target
				a.add.pendingKey = key
				a.add.pendingHostKey = changed.Seen
				a.add.pendingFingerprint = newFP
				a.add.pendingAlgorithm = newAlg
				a.add.pendingPrevFP = prevFP
				a.add.confirming = false
				a.add.changedOpen = true
				return
			}
			if err != nil {
				a.say(locales.DevicesNotAdded(shown), sshlink.Describe(err))
				return
			}
			x, err := a.hub.AddHost(target, key, f)
			if err != nil {
				a.say(locales.DevicesNotSaved(x.Name()), err.Error())
				return
			}
			a.add.draft = ""
			a.add.config = without(a.add.config, target)
			a.say(locales.DevicesAdded(x.Name()), addedSummary(f, key))
		}
	})
}

// addedSummary 是加上以后给人看的：工具版本、系统、私钥、主机指纹。
func addedSummary(f host.Found, key string) string {
	text := f.Summary()
	if key != "" {
		text += " · " + locales.DevicesSummaryKey(sshlink.KeyName(key))
	}
	if fp := sshlink.Fingerprint(f.HostKey); fp != "" {
		text += "\n" + locales.DevicesSummaryFingerprint(fp)
	}
	return text
}

// keyChoice 是「SSH 密钥」下拉：自动选择（照 ~/.ssh/config），或 keys 里的一把。选着的那把已经不在 ~/.ssh 里了也列出来。
func keyChoice(keys []string, chosen string, disabled bool, onChange func(string)) {
	options := []string{""}
	options = append(options, keys...)
	if chosen != "" && !contains(keys, chosen) {
		options = append(options, chosen)
	}
	labels := make([]string, len(options))
	selected := 0
	for i, key := range options {
		labels[i] = keyLabel(key)
		if key == chosen {
			selected = i
		}
	}
	widget.SelectMenu("key", locales.DevicesSshKey(), labels, selected, disabled, func(i int) {
		onChange(options[i])
	})
}

func keyLabel(key string) string {
	if key == "" {
		return locales.DevicesAutoKey()
	}
	return sshlink.KeyName(key)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func without(list []string, s string) []string {
	var out []string
	for _, x := range list {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}
