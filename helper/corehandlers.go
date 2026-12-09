package main

import (
	"path/filepath"

	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/configrpc"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/phonehub"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

// coreHandler 是核心上挂的处理器，按方法前缀把请求装配到各内部子域。
func coreHandler(e *harness.Env) core.Handler {
	return newCoreHandler(e, sessions.DefaultWatchOptions)
}

func newCoreHandler(e *harness.Env, watch sessions.WatchOptions) core.Handler {
	var m core.Mux
	quota := acctrpc.NewQuotaWatch(harness.QuotaBackends(e), func(name string) string { return harness.For(name).Name() })
	harness.WatchLogins(e, quota.ChangedFor)

	var convs *sessions.Conversations
	phone := phonehub.New(phonehub.Options{
		ZetaName:  e.Name,
		CachePath: phoneCacheFile(e),
		Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
			if convs == nil {
				return conv.PhoneBinding{}, false
			}
			return convs.Manager.LookupByHostKey(hostKey, providerClient)
		},
		SyncHostClients: func(hostKey string, clients []string) {
			_, _ = e.HostManager().UpdateMeta(hostKey, host.MetaPatch{PhoneClients: &clients})
		},
	})
	convs = sessions.NewConversations(e, quota, sessions.PhoneHooks{
		ReplyStarted: phone.OnReplyStarted,
		Cancel:       phone.OnCancel,
		HostExited:   phone.OnHostExited,
		AdoptHosted:  phone.AdoptHosted,
	})
	m.Handle("conv.", convs)
	m.Handle("phone.", phone)

	sessWatch := sessions.NewSessionsHandler(e, watch)
	m.Handle("sessions.watch", sessWatch)
	m.Handle("sessions.unwatch", sessWatch)
	m.Handle("sessions.search", sessions.NewSessionSearches(e))
	m.HandleAsync("sessions.", sessions.SessionOps{Env: e, Convs: convs.Manager, Lists: sessWatch})
	m.HandleAsync("sessions.end_elsewhere", sessions.EndElsewhereHandler{Env: e})

	ops := sessions.OneShotHandler{Env: e}
	m.HandleAsync("storage.", ops)
	m.HandleAsync("files.", ops)
	m.HandleAsync("images.", ops)
	m.HandleAsync("system.", ops)
	m.HandleAsync("diag.", ops)

	accts := acctrpc.Handler{Resolver: harness.AccountsResolver(e), Quota: quota}
	m.HandleAsync("accounts.", accts)
	m.Handle("quota.watch", accts)
	m.HandleAsync("quota.", accts)

	cfgStore := configrpc.NewStoreFor(e.Home, e.Name, func(h harnessdef.Harness, home string) claudecfg.RelayOps {
		return harness.Of(h).RelayOps(home)
	})
	m.HandleAsync("config.", configrpc.Handler{Store: cfgStore})
	return &m
}

func phoneCacheFile(e *harness.Env) string {
	p, err := core.Locate(e.Home, e.Name)
	if err != nil {
		return phonehub.CachePath(filepath.Join(e.Home, ".cache", e.Name, "core"))
	}
	return phonehub.CachePath(filepath.Dir(p.Socket))
}
