package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/fastgui"
	"github.com/dzshzx/Zeta/helper/harnesscfg"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/configrpc"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/peerhub"
	"github.com/dzshzx/Zeta/helper/internal/phonehub"
	"github.com/dzshzx/Zeta/helper/internal/readstate"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/openaiclient"
	"github.com/dzshzx/Zeta/helper/redact"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/thinktranslate"
)

func coreHandler(e *harness.Env) core.Handler {
	return newCoreHandler(e, sessions.DefaultWatchOptions)
}

func newCoreHandler(e *harness.Env, watch sessions.WatchOptions) core.Handler {
	var m core.Mux
	quota := acctrpc.NewQuotaWatch(harness.QuotaBackends(e), func(name string) string {
		if h, err := harness.Lookup(name); err == nil {
			return h.Name()
		}
		return ""
	})
	logins := acctrpc.NewLoginWatch(harness.LoginSources(e))
	harness.WatchLogins(e, logins.Saved, quota.ChangedFor)

	coreSettings := sysops.NewSettingsStore(e.Settings, e.Idle, e.DetectDefaultHarness)
	readState := readstate.New(e.ReadState)
	translateSvc := newThinkingTranslateService(coreSettings)
	translateHandler := newThinkingTranslateHandler(coreSettings, translateSvc, nil)
	fastGUISvc := newFastGUIService(coreSettings)
	fastGUITestHandler := newFastGUITestHandler(coreSettings, nil)

	var convs *sessions.Conversations
	phone := phonehub.New(phonehub.Options{
		ZetaName:  e.Name,
		CachePath: phoneCacheFile(e),
		DataDir:   phoneDataDir(e),
		ConfigDir: filepath.Dir(e.Settings),
		FastGUI:   fastGUISvc,
		Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
			if convs == nil {
				return conv.PhoneBinding{}, false
			}
			return convs.Manager.LookupByHostKey(hostKey, providerClient)
		},
		StandbyEndpoint: func(failedEndpointID string) (string, string) {
			return pickFastGUIStandbyEndpoint(coreSettings, failedEndpointID)
		},
		OnGUIProgress: func(ev phonehub.GUIProgressEvent) {
			if convs == nil {
				return
			}
			convs.Manager.UpdatePhoneGUIProgress(conv.PhoneGUIProgress{
				ConvKey: ev.ConvKey,
				HostKey: ev.HostKey,
				Hint:    ev.Hint,
				Output:  ev.Output,
				Done:    ev.Done,
			})
		},
	})
	convs = sessions.NewConversations(e, quota, coreSettings, sessions.PhoneHooks{
		Cancel:     phone.OnCancel,
		Supplement: phone.OnUserSupplement,
		TaskOutput: phone.TaskOutput,
	}, conv.ReadStateHooks{
		Get:              readState.Get,
		RecordTurnFinish: readState.RecordTurnFinish,
	})
	m.Handle("conv.", convs)
	m.Handle("phone.", phone)
	m.Handle("readstate.", readState)
	m.HandleAsync("peer.", newPeerHub(e, convs.Manager))

	sessWatch := sessions.NewSessionsHandler(e, watch)
	m.Handle("sessions.watch", sessWatch)
	m.Handle("sessions.unwatch", sessWatch)
	m.Handle("sessions.search", sessions.NewSessionSearches(e))
	m.HandleAsync("sessions.", sessions.SessionOps{
		Env:   e,
		Convs: convs.Manager,
		Lists: sessWatch,
		ReadState: sessions.ReadStateHooks{
			MarkArchived: readState.MarkArchived,
			Forget:       readState.Forget,
		},
	})
	m.HandleAsync("sessions.end_elsewhere", sessions.EndElsewhereHandler{Env: e})

	coreSettings.OnChange(func(prev, next sessionproto.CoreSettings) {
		if prev.ThinkingTranslateEnabled == next.ThinkingTranslateEnabled &&
			prev.ThinkingTranslateBaseURL == next.ThinkingTranslateBaseURL &&
			prev.ThinkingTranslateModel == next.ThinkingTranslateModel &&
			prev.ThinkingTranslateReasoningEffort == next.ThinkingTranslateReasoningEffort &&
			prev.ThinkingTranslateHasKey == next.ThinkingTranslateHasKey &&
			prev.ThinkingTranslateKeyRev == next.ThinkingTranslateKeyRev {
			return
		}
		syncThinkingTranslateService(coreSettings, translateSvc, next)
	})
	coreSettings.OnChange(func(prev, next sessionproto.CoreSettings) {
		prevActive, prevHasActive := prev.ActiveFastGUIEndpoint()
		nextActive, nextHasActive := next.ActiveFastGUIEndpoint()
		if prev.FastGUIEnabled == next.FastGUIEnabled &&
			prev.FastGUIActiveID == next.FastGUIActiveID &&
			prev.EffectiveFastGUIMaxTurns() == next.EffectiveFastGUIMaxTurns() &&
			prev.FastGUIStandbyCount() == next.FastGUIStandbyCount() &&
			prevHasActive == nextHasActive &&
			prevActive == nextActive &&
			slices.Equal(prev.FastGUIEndpoints, next.FastGUIEndpoints) {
			return
		}
		syncFastGUIService(coreSettings, fastGUISvc, next)
	})
	settingsHandler := sessions.NewSettingsHandler(coreSettings)
	m.Handle("system.settings", settingsHandler)
	m.Handle("system.set_settings", settingsHandler)
	m.Handle("system.settings_watch", settingsHandler)
	m.Handle("system.save_fastgui_endpoint", settingsHandler)
	m.Handle("system.delete_fastgui_endpoint", settingsHandler)
	m.HandleAsync("system.translate_thinking", translateHandler)
	m.HandleAsync("system.test_thinking_translate", translateHandler)
	m.HandleAsync("system.test_fastgui", fastGUITestHandler)

	ops := sessions.OneShotHandler{Env: e}
	m.HandleAsync("storage.", ops)
	m.HandleAsync("files.", ops)
	m.HandleAsync("images.", ops)
	m.HandleAsync("system.", ops)
	m.HandleAsync("diag.", ops)

	accts := acctrpc.Handler{Resolver: harness.AccountsResolver(e), Quota: quota, Logins: logins}
	m.HandleAsync("accounts.", accts)
	m.Handle("accounts.watch", accts)
	m.Handle("quota.watch", accts)
	m.HandleAsync("quota.", accts)

	cfgStore := configrpc.NewStoreFor(e.Home, e.Name, func(h harnessdef.Harness, home string) harnesscfg.RelayOps {
		return harness.Of(h).RelayOps(home)
	})
	m.HandleAsync("config.", configrpc.Handler{
		Store:             cfgStore,
		OnDefaultsChanged: convs.Manager.RefreshDefaults,
	})
	return &m
}

func phoneCacheFile(e *harness.Env) string {
	p, err := core.Locate(e.Home, e.Name)
	if err != nil {
		return phonehub.CachePath(filepath.Join(e.Home, ".cache", e.Name, "core"))
	}
	return phonehub.CachePath(filepath.Dir(p.Socket))
}

func phoneDataDir(e *harness.Env) string {
	return filepath.Join(e.Home, ".local", "share", cmp.Or(e.Name, "zeta"))
}

func newPeerHub(e *harness.Env, mgr *conv.Manager) *peerhub.Hub {
	return peerhub.New(peerhub.Options{
		ZetaName:        e.Name,
		SenderByHostKey: mgr.PeerSenderByHostKey,
		ActiveConvs:     mgr.PeerSnapshots,
		LookupActive:    mgr.PeerLookupActive,
		ScanOccupancy:   e.ExternalSessions,
		ListSessions: func(ctx context.Context, wantHarness string, limit int) []peerhub.SessionEntry {
			files := sessions.ListedFiles(e)
			out := make([]peerhub.SessionEntry, 0, min(len(files), limit))
			for _, f := range files {
				if len(out) >= limit || ctx.Err() != nil {
					break
				}
				if wantHarness != "" {
					if rh := harness.RecordHarness(f); rh == nil || rh.Name() != wantHarness {
						continue
					}
				}
				if s, ok, err := harness.Summarize(f); err == nil && ok {
					if mgr.IsDelegatedSession(s.ID) {
						continue
					}
					out = append(out, summaryToPeerEntry(s))
				}
			}
			return out
		},
		LookupSession: func(sessionID string) (peerhub.SessionEntry, bool) {
			if mgr.IsDelegatedSession(sessionID) {
				return peerhub.SessionEntry{}, false
			}
			f := e.SessionFile(sessionID)
			if f == "" {
				return peerhub.SessionEntry{}, false
			}
			s, ok, err := harness.Summarize(f)
			if err != nil || !ok {
				return peerhub.SessionEntry{}, false
			}
			return summaryToPeerEntry(s), true
		},
		Deliver:         mgr.DeliverPeerContext,
		Delegate:        mgr.DelegateTask,
		DelegationState: mgr.GetDelegationStatus,
		Followup:        mgr.FollowupDelegation,
		Cancel:          mgr.CancelDelegation,
		Cleanup:         mgr.CleanupDelegation,
	})
}

func summaryToPeerEntry(s harness.Summary) peerhub.SessionEntry {
	title := s.Title
	if title == "" {
		title = s.Preview
	}
	cwd, _ := s.Cwd.(string)
	return peerhub.SessionEntry{
		SessionID: s.ID,
		Harness:   s.Harness,
		Title:     title,
		Cwd:       cwd,
		Summary:   fsutil.RunePrefix(s.Preview, sessionproto.MaxTurnPreviewRunes),
	}
}

func newThinkingTranslateService(store *sysops.SettingsStore) *thinktranslate.Service {
	if store == nil {
		return thinktranslate.NewService(thinktranslate.Config{})
	}
	snap, apiKey, err := store.ReadThinkingTranslateConfig()
	if err != nil {
		log.Printf("初始化思维链翻译配置失败：%v", sanitizeThinkingError(err.Error()))
		return thinktranslate.NewService(thinktranslate.Config{})
	}
	return thinktranslate.NewService(thinktranslate.Config{
		Enabled:         snap.ThinkingTranslateEnabled,
		BaseURL:         snap.ThinkingTranslateBaseURL,
		APIKey:          apiKey,
		Model:           snap.ThinkingTranslateModel,
		ReasoningEffort: snap.ThinkingTranslateReasoningEffort,
	})
}

func syncThinkingTranslateService(store *sysops.SettingsStore, svc *thinktranslate.Service, snap sessionproto.CoreSettings) {
	if svc == nil {
		return
	}
	// 关闭开关或无密钥时直接按已提交快照更新，避免二次读密钥文件失败导致运行态与已广播状态失步。
	if !snap.ThinkingTranslateEnabled || !snap.ThinkingTranslateHasKey {
		if err := svc.UpdateConfig(thinktranslate.Config{
			Enabled:         snap.ThinkingTranslateEnabled,
			BaseURL:         snap.ThinkingTranslateBaseURL,
			Model:           snap.ThinkingTranslateModel,
			ReasoningEffort: snap.ThinkingTranslateReasoningEffort,
		}); err != nil {
			log.Printf("热更新思维链翻译服务失败，已停用翻译服务：%v", sanitizeThinkingError(err.Error()))
			_ = svc.UpdateConfig(thinktranslate.Config{})
		}
		return
	}
	if store == nil {
		_ = svc.UpdateConfig(thinktranslate.Config{})
		return
	}
	latestSnap, apiKey, err := store.ReadThinkingTranslateConfig()
	if err != nil {
		log.Printf("热更新读取思维链翻译配置失败，已停用翻译服务：%v", sanitizeThinkingError(err.Error()))
		_ = svc.UpdateConfig(thinktranslate.Config{})
		return
	}
	if err := svc.UpdateConfig(thinktranslate.Config{
		Enabled:         latestSnap.ThinkingTranslateEnabled,
		BaseURL:         latestSnap.ThinkingTranslateBaseURL,
		APIKey:          apiKey,
		Model:           latestSnap.ThinkingTranslateModel,
		ReasoningEffort: latestSnap.ThinkingTranslateReasoningEffort,
	}); err != nil {
		log.Printf("热更新思维链翻译服务失败，已停用翻译服务：%v", sanitizeThinkingError(err.Error(), apiKey))
		_ = svc.UpdateConfig(thinktranslate.Config{})
	}
}

type thinkingTranslateHandler struct {
	store *sysops.SettingsStore
	svc   *thinktranslate.Service
	probe func(context.Context, thinktranslate.Config) error
}

var (
	_ core.Handler        = (*thinkingTranslateHandler)(nil)
	_ core.ContextHandler = (*thinkingTranslateHandler)(nil)
	_ core.Drainer        = (*thinkingTranslateHandler)(nil)
)

func newThinkingTranslateHandler(
	store *sysops.SettingsStore,
	svc *thinktranslate.Service,
	probe func(context.Context, thinktranslate.Config) error,
) *thinkingTranslateHandler {
	return &thinkingTranslateHandler{
		store: store,
		svc:   svc,
		probe: probe,
	}
}

func (h *thinkingTranslateHandler) Request(c *core.Client, r core.Request) (any, error) {
	return h.RequestContext(context.Background(), c, r)
}

func (h *thinkingTranslateHandler) RequestContext(ctx context.Context, c *core.Client, r core.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch r.Method {
	case "system.translate_thinking":
		return h.handleTranslate(ctx, c, r.Raw)
	case "system.test_thinking_translate":
		return h.handleTest(ctx, r.Raw)
	default:
		return nil, errors.New("unknown method: " + r.Method)
	}
}

func (h *thinkingTranslateHandler) handleTranslate(ctx context.Context, c *core.Client, raw json.RawMessage) (any, error) {
	var p coreapi.ThinkingTranslateRequest
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, errors.New("bad params: " + err.Error())
		}
	}
	lang := strings.TrimSpace(p.Lang)
	if lang == "" && c != nil {
		lang = strings.TrimSpace(c.Lang())
	}
	lang = thinktranslate.NormalizeTargetLang(lang)
	res := h.svc.Translate(ctx, thinktranslate.Request{
		Text:   p.Text,
		Lang:   lang,
		Manual: p.Manual,
	})
	if res.Reason != "" {
		res.Reason = sanitizeThinkingError(res.Reason)
	}
	return res, nil
}

func (h *thinkingTranslateHandler) handleTest(ctx context.Context, raw json.RawMessage) (any, error) {
	var p coreapi.ThinkingTranslateTestRequest
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, errors.New("bad params: " + err.Error())
		}
	}
	var storedBaseURL, storedModel, storedEffort, storedKey string
	if p.APIKey == nil {
		storedSnap, key, err := h.store.ReadThinkingTranslateConfig()
		if err != nil {
			return coreapi.ThinkingTranslateTestResult{OK: false, Error: sanitizeThinkingError(err.Error())}, nil
		}
		storedBaseURL = strings.TrimSpace(storedSnap.ThinkingTranslateBaseURL)
		storedModel = strings.TrimSpace(storedSnap.ThinkingTranslateModel)
		storedEffort = strings.TrimSpace(storedSnap.ThinkingTranslateReasoningEffort)
		storedKey = key
	} else if p.BaseURL == nil || p.Model == nil || p.ReasoningEffort == nil {
		storedSnap, _, err := h.store.ReadSnapshot()
		if err != nil {
			return coreapi.ThinkingTranslateTestResult{OK: false, Error: sanitizeThinkingError(err.Error())}, nil
		}
		storedBaseURL = strings.TrimSpace(storedSnap.ThinkingTranslateBaseURL)
		storedModel = strings.TrimSpace(storedSnap.ThinkingTranslateModel)
		storedEffort = strings.TrimSpace(storedSnap.ThinkingTranslateReasoningEffort)
	}
	baseURL := storedBaseURL
	if p.BaseURL != nil {
		baseURL = strings.TrimSpace(*p.BaseURL)
	}
	model := storedModel
	if p.Model != nil {
		model = strings.TrimSpace(*p.Model)
	}
	effort := storedEffort
	if p.ReasoningEffort != nil {
		effort = strings.TrimSpace(*p.ReasoningEffort)
	}
	if err := sysops.ValidateThinkingTranslateEndpoint(baseURL, model, false); err != nil {
		return nil, err
	}
	if !sessionproto.ValidOpenAIReasoningEffort(effort) {
		return nil, locales.Err("errFastGUIReasoningEffort")
	}

	var apiKey string
	if p.APIKey != nil {
		draftKey, err := sysops.ValidateThinkingTranslateAPIKey(*p.APIKey)
		if err != nil {
			return nil, err
		}
		apiKey = draftKey
	} else if storedKey != "" {
		if !openaiclient.SameOrigin(storedBaseURL, baseURL) {
			return nil, locales.Err("errThinkingTranslateOriginKeyRequired")
		}
		apiKey = storedKey
	}

	probeFn := h.probe
	if probeFn == nil {
		probeFn = thinktranslate.Probe
	}
	if err := probeFn(ctx, thinktranslate.Config{
		BaseURL:         baseURL,
		APIKey:          apiKey,
		Model:           model,
		ReasoningEffort: effort,
	}); err != nil {
		return coreapi.ThinkingTranslateTestResult{
			OK:    false,
			Error: sanitizeThinkingError(err.Error(), apiKey, storedKey),
		}, nil
	}
	return coreapi.ThinkingTranslateTestResult{OK: true}, nil
}

func (h *thinkingTranslateHandler) Gone(*core.Client) {}

func (h *thinkingTranslateHandler) Idle() bool {
	if h.svc == nil {
		return true
	}
	return h.svc.Idle()
}

func (h *thinkingTranslateHandler) Drain() {
	if h.svc != nil {
		h.svc.Drain()
	}
}

func sanitizeThinkingError(msg string, secrets ...string) string {
	out := msg
	for _, secret := range secrets {
		if secret != "" {
			out = openaiclient.RedactSecret(out, secret)
		}
	}
	return redact.Text(out)
}

type fastGUIProbeFunc func(context.Context, openaiclient.ClientConfig) (fastgui.ProbeResult, error)

func newFastGUIService(store *sysops.SettingsStore) *fastgui.Service {
	return fastgui.NewService(readFastGUIServiceConfig(store, nil))
}

func syncFastGUIService(store *sysops.SettingsStore, svc *fastgui.Service, next sessionproto.CoreSettings) {
	if svc == nil {
		return
	}
	// 关闭总开关时直接按快照停用并取消所有历史端点在途任务，避免受读盘错误阻断。
	if !next.FastGUIEnabled {
		_ = svc.UpdateConfig(fastgui.ServiceConfig{
			Enabled:      false,
			MaxTurns:     next.EffectiveFastGUIMaxTurns(),
			StandbyCount: next.FastGUIStandbyCount(),
		})
		return
	}
	sc := readFastGUIServiceConfig(store, &next)
	if err := svc.UpdateConfig(sc); err != nil {
		msg := fastgui.FormatAPIError(err, sc.APIKey)
		log.Printf("热更新 FastGUI 服务失败：%v", msg)
		sc.ConfigError = msg
		_ = svc.UpdateConfig(sc)
	}
}

func pickFastGUIStandbyEndpoint(store *sysops.SettingsStore, failedEndpointID string) (string, string) {
	if store == nil {
		return "", ""
	}
	snap, _, err := store.ReadSnapshot()
	if err != nil {
		return "", ""
	}
	failedID := strings.TrimSpace(failedEndpointID)
	activeID := strings.TrimSpace(snap.FastGUIActiveID)
	isComplete := func(ep sessionproto.FastGUIEndpoint) bool {
		return ep.ID != "" && strings.TrimSpace(ep.BaseURL) != "" && strings.TrimSpace(ep.Model) != ""
	}
	// 优先推荐显式允许故障转移且非失败端点的备用配置。
	for _, ep := range snap.FastGUIEndpoints {
		if ep.AllowFailover && isComplete(ep) && ep.ID != failedID && (failedID != "" || ep.ID != activeID) {
			return ep.ID, ep.Name
		}
	}
	// 其次推荐任意非失败且非当前激活的完整端点。
	for _, ep := range snap.FastGUIEndpoints {
		if isComplete(ep) && ep.ID != failedID && ep.ID != activeID {
			return ep.ID, ep.Name
		}
	}
	// 若当前失败的是已降级的备用端点，可回推仍完整的主用端点。
	for _, ep := range snap.FastGUIEndpoints {
		if isComplete(ep) && ep.ID != failedID {
			return ep.ID, ep.Name
		}
	}
	return "", ""
}

func readFastGUIServiceConfig(store *sysops.SettingsStore, fallback *sessionproto.CoreSettings) fastgui.ServiceConfig {
	if store == nil {
		return fastgui.ServiceConfig{}
	}
	cfg, err := store.ReadFastGUIConfig()
	sc := fastgui.ServiceConfig{
		Enabled:      cfg.Enabled,
		MaxTurns:     cfg.MaxTurns,
		StandbyCount: cfg.StandbyCount,
	}
	if cfg.HasActive {
		sc.EndpointID = cfg.Active.ID
		sc.EndpointName = cfg.Active.Name
		sc.BaseURL = cfg.Active.BaseURL
		sc.APIKey = cfg.APIKey
		sc.Model = cfg.Active.Model
		sc.ReasoningEffort = cfg.Active.ReasoningEffort
	}
	if len(cfg.Failover) > 0 {
		sc.FailoverEndpoints = make([]fastgui.EndpointRuntimeConfig, 0, len(cfg.Failover))
		for _, fb := range cfg.Failover {
			sc.FailoverEndpoints = append(sc.FailoverEndpoints, fastgui.EndpointRuntimeConfig{
				EndpointID:      fb.Endpoint.ID,
				EndpointName:    fb.Endpoint.Name,
				BaseURL:         fb.Endpoint.BaseURL,
				APIKey:          fb.APIKey,
				Model:           fb.Endpoint.Model,
				ReasoningEffort: fb.Endpoint.ReasoningEffort,
			})
		}
	}
	if err != nil {
		if fallback != nil && !sc.Enabled {
			sc.Enabled = fallback.FastGUIEnabled
			sc.MaxTurns = fallback.EffectiveFastGUIMaxTurns()
			sc.StandbyCount = fallback.FastGUIStandbyCount()
		}
		errText := sanitizeThinkingError(locales.Said(err, ""), cfg.APIKey)
		log.Printf("读取 FastGUI 配置失败：%v", errText)
		if sc.Enabled {
			if sc.StandbyCount > 0 {
				sc.ConfigError = errText + " 请去主机设置 → 手机快速操作切换备用端点。"
			} else {
				sc.ConfigError = errText + " 请前往主机设置 → 手机快速操作检查或添加备用配置。"
			}
		} else {
			sc.ConfigError = errText
		}
	}
	return sc
}

// fastGUITestHandler 挂载 system.test_fastgui（异步 ContextHandler），
// 默认委托给 fastgui.Probe 并保留脱敏返回；在途排空与取消由 core.Mux.HandleAsync 统一管理。
type fastGUITestHandler struct {
	store *sysops.SettingsStore
	probe fastGUIProbeFunc
}

var (
	_ core.Handler        = (*fastGUITestHandler)(nil)
	_ core.ContextHandler = (*fastGUITestHandler)(nil)
)

func newFastGUITestHandler(store *sysops.SettingsStore, probe fastGUIProbeFunc) *fastGUITestHandler {
	return &fastGUITestHandler{
		store: store,
		probe: probe,
	}
}

func (h *fastGUITestHandler) Request(c *core.Client, r core.Request) (any, error) {
	return h.RequestContext(context.Background(), c, r)
}

func (h *fastGUITestHandler) RequestContext(ctx context.Context, c *core.Client, r core.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.Method != "system.test_fastgui" {
		return nil, errors.New("unknown method: " + r.Method)
	}
	return h.handleTest(ctx, c, r.Raw)
}

func (h *fastGUITestHandler) handleTest(ctx context.Context, c *core.Client, raw json.RawMessage) (any, error) {
	var p coreapi.FastGUITestRequest
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, errors.New("bad params: " + err.Error())
		}
	}
	resolved, err := h.store.ResolveFastGUITestConfig(sysops.FastGUITestInput{
		EndpointID:      p.EndpointID,
		BaseURL:         p.BaseURL,
		APIKey:          p.APIKey,
		Model:           p.Model,
		ReasoningEffort: p.ReasoningEffort,
	})
	if err != nil {
		if coded, ok := errors.AsType[*locales.Error](err); ok && coded.Code() == "errFastGUIKeyUnavailable" {
			lang := ""
			if c != nil {
				lang = c.Lang()
			}
			return coreapi.FastGUITestResult{
				OK:    false,
				Error: locales.Said(err, lang),
			}, nil
		}
		return nil, err
	}

	probeFn := h.probe
	if probeFn == nil {
		probeFn = fastgui.ProbeDetailed
	}
	pr, err := probeFn(ctx, fastgui.ClientConfig{
		BaseURL:         resolved.BaseURL,
		APIKey:          resolved.APIKey,
		Model:           resolved.Model,
		ReasoningEffort: resolved.ReasoningEffort,
	})
	if err != nil {
		return coreapi.FastGUITestResult{
			OK:        false,
			Error:     fastgui.FormatAPIError(err, resolved.APIKey),
			LatencyMs: pr.LatencyMs,
		}, nil
	}
	return coreapi.FastGUITestResult{OK: true, LatencyMs: pr.LatencyMs}, nil
}

func (h *fastGUITestHandler) Gone(*core.Client) {}

func (h *fastGUITestHandler) Idle() bool { return true }
