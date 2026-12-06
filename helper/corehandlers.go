package main

import (
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/configrpc"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

// coreHandler 是核心上挂的处理器，按方法前缀把请求装配到各内部子域。
func coreHandler(e *harness.Env) core.Handler {
	return newCoreHandler(e, sessions.DefaultWatchOptions)
}

func newCoreHandler(e *harness.Env, watch sessions.WatchOptions) core.Handler {
	var m core.Mux
	quota := acctrpc.NewQuotaWatch(harness.QuotaBackends(e), func(name string) string { return harness.For(name).Name() })
	convs := sessions.NewConversations(e, quota)
	m.Handle("conv.", convs)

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
	m.HandleAsync("quota.", accts)

	cfgStore := configrpc.NewStore(e.Home, func(h harnessdef.Harness, home string) claudecfg.RelayOps {
		return harness.Of(h).RelayOps(home)
	})
	m.HandleAsync("config.", configrpc.Handler{Store: cfgStore})
	return &m
}
