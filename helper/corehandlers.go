package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnesscfg"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/configrpc"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/peerhub"
	"github.com/dzshzx/Zeta/helper/internal/phonehub"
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
	translateSvc := newThinkingTranslateService(coreSettings)
	translateHandler := newThinkingTranslateHandler(coreSettings, translateSvc, nil)

	var convs *sessions.Conversations
	phone := phonehub.New(phonehub.Options{
		ZetaName:  e.Name,
		CachePath: phoneCacheFile(e),
		DataDir:   phoneDataDir(e),
		ConfigDir: filepath.Dir(e.Settings),
		Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
			if convs == nil {
				return conv.PhoneBinding{}, false
			}
			return convs.Manager.LookupByHostKey(hostKey, providerClient)
		},
	})
	convs = sessions.NewConversations(e, quota, coreSettings, sessions.PhoneHooks{
		Cancel: phone.OnCancel,
	})
	m.Handle("conv.", convs)
	m.Handle("phone.", phone)
	m.HandleAsync("peer.", newPeerHub(e, convs.Manager))

	sessWatch := sessions.NewSessionsHandler(e, watch)
	m.Handle("sessions.watch", sessWatch)
	m.Handle("sessions.unwatch", sessWatch)
	m.Handle("sessions.search", sessions.NewSessionSearches(e))
	m.HandleAsync("sessions.", sessions.SessionOps{Env: e, Convs: convs.Manager, Lists: sessWatch})
	m.HandleAsync("sessions.end_elsewhere", sessions.EndElsewhereHandler{Env: e})

	settingsHandler := sessions.NewSettingsHandler(coreSettings, func(snap sessionproto.CoreSettings) {
		syncThinkingTranslateService(coreSettings, translateSvc, snap)
	})
	m.Handle("system.settings", settingsHandler)
	m.Handle("system.set_settings", settingsHandler)
	m.Handle("system.settings_watch", settingsHandler)
	m.HandleAsync("system.translate_thinking", translateHandler)
	m.HandleAsync("system.test_thinking_translate", translateHandler)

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
		Enabled: snap.ThinkingTranslateEnabled,
		BaseURL: snap.ThinkingTranslateBaseURL,
		APIKey:  apiKey,
		Model:   snap.ThinkingTranslateModel,
	})
}

func syncThinkingTranslateService(store *sysops.SettingsStore, svc *thinktranslate.Service, snap sessionproto.CoreSettings) {
	if svc == nil {
		return
	}
	// 关闭开关或无密钥时直接按已提交快照更新，避免二次读密钥文件失败导致运行态与已广播状态失步。
	if !snap.ThinkingTranslateEnabled || !snap.ThinkingTranslateHasKey {
		if err := svc.UpdateConfig(thinktranslate.Config{
			Enabled: snap.ThinkingTranslateEnabled,
			BaseURL: snap.ThinkingTranslateBaseURL,
			Model:   snap.ThinkingTranslateModel,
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
		Enabled: latestSnap.ThinkingTranslateEnabled,
		BaseURL: latestSnap.ThinkingTranslateBaseURL,
		APIKey:  apiKey,
		Model:   latestSnap.ThinkingTranslateModel,
	}); err != nil {
		log.Printf("热更新思维链翻译服务失败，已停用翻译服务：%v", sanitizeThinkingError(err.Error(), apiKey))
		_ = svc.UpdateConfig(thinktranslate.Config{})
	}
}

type thinkingTranslateTestResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type thinkingTranslateHandler struct {
	store     *sysops.SettingsStore
	svc       *thinktranslate.Service
	probe     func(context.Context, thinktranslate.Config) error
	drainOnce sync.Once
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
	var p struct {
		Text   string `json:"text"`
		Lang   string `json:"lang"`
		Manual bool   `json:"manual"`
	}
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
	var p struct {
		BaseURL *string `json:"base_url"`
		APIKey  *string `json:"api_key"`
		Model   *string `json:"model"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, errors.New("bad params: " + err.Error())
		}
	}
	storedSnap, storedKey, err := h.store.ReadThinkingTranslateConfig()
	if err != nil {
		return thinkingTranslateTestResult{OK: false, Error: sanitizeThinkingError(err.Error())}, nil
	}
	storedBaseURL := strings.TrimSpace(storedSnap.ThinkingTranslateBaseURL)
	baseURL := storedBaseURL
	if p.BaseURL != nil {
		baseURL = strings.TrimSpace(*p.BaseURL)
	}
	model := strings.TrimSpace(storedSnap.ThinkingTranslateModel)
	if p.Model != nil {
		model = strings.TrimSpace(*p.Model)
	}
	if err := openaiclient.ValidateBaseURL(baseURL); err != nil {
		return nil, locales.Err("errThinkingTranslateBaseURL")
	}
	if err := openaiclient.ValidateModel(model); err != nil {
		return nil, locales.Err("errThinkingTranslateModel")
	}

	var apiKey string
	if p.APIKey != nil {
		draftKey := strings.TrimSpace(*p.APIKey)
		if len(draftKey) > sysops.MaxThinkingTranslateKeyBytes {
			return nil, locales.Err("errThinkingTranslateKeyTooLong")
		}
		if err := openaiclient.ValidateAPIKey(draftKey); err != nil {
			return nil, locales.Err("errThinkingTranslateAPIKey")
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
		BaseURL: baseURL,
		APIKey:  apiKey,
		Model:   model,
	}); err != nil {
		return thinkingTranslateTestResult{
			OK:    false,
			Error: sanitizeThinkingError(err.Error(), apiKey, storedKey),
		}, nil
	}
	return thinkingTranslateTestResult{OK: true}, nil
}

func (h *thinkingTranslateHandler) Gone(*core.Client) {}

func (h *thinkingTranslateHandler) Idle() bool {
	if h.svc == nil {
		return true
	}
	return h.svc.Idle()
}

func (h *thinkingTranslateHandler) Drain() {
	h.drainOnce.Do(func() {
		if h.svc != nil {
			h.svc.Drain()
		}
	})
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
