package main

import (
	"cmp"
	"context"
	"path/filepath"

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
	"github.com/dzshzx/Zeta/helper/sessionproto"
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

	settingsHandler := sessions.NewSettingsHandler(coreSettings)
	m.Handle("system.settings", settingsHandler)
	m.Handle("system.set_settings", settingsHandler)
	m.Handle("system.settings_watch", settingsHandler)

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
