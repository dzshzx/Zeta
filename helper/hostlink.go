package main

import (
	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/host"
)

// 对话（helper/conv）经 helper/host 起和接托管进程：这里把两边接起来。

type hostLink struct{ *host.Link }

func (l hostLink) Stop() { l.Link.Stop() }

func (e *env) hostManager() *host.Manager {
	return &host.Manager{
		Home: e.home,
		Name: e.name,
		HeldElsewhere: func(_, session string) bool {
			return e.occupancy(session).Status != nil
		},
	}
}

func startHost(e *env) func(conv.StartOptions, conv.Events) (conv.Link, error) {
	return func(o conv.StartOptions, ev conv.Events) (conv.Link, error) {
		args, envMap := prepareHostLaunch(e, o)
		l, err := e.hostManager().Start(host.StartOptions{
			Key:     o.Key,
			Cwd:     o.Cwd,
			Title:   o.Title,
			Args:    args,
			Harness: o.Harness,
			Env:     envMap,
			OnJoin:  o.OnJoin,
		})
		if err != nil {
			return nil, err
		}
		go pump(l, ev)
		return hostLink{l}, nil
	}
}

func prepareHostLaunch(e *env, o conv.StartOptions) ([]string, map[string]string) {
	return harnessFor(o.Harness).launch(e, o.Args, o.Env)
}

// launchArgs 是交给 claude 的参数：切换记录指着中转（claude-switch 的非账号目标）时前面加上 --settings <那份设置>，
// Claude Code 才照它的 env.ANTHROPIC_BASE_URL 和 apiKeyHelper 连中转；不带时它当成没登录（2.1.330 实测：
// 「Not logged in · Please run /login」）。每次起进程时读，换过中转、换回账号后新起的进程跟着变。
func launchArgs(home string, args []string) []string {
	if s := accounts.Settings(home); s != "" {
		return append([]string{"--settings", s}, args...)
	}
	return args
}

func attachHost(e *env) func(string, int, conv.Events) (conv.Link, error) {
	return func(key string, from int, ev conv.Events) (conv.Link, error) {
		l, err := e.hostManager().Attach(key, from)
		if err != nil {
			return nil, err
		}
		go pump(l, ev)
		return hostLink{l}, nil
	}
}

// pump 把托管连接的事件按到达顺序交给对话，直到连接结束。
func pump(l *host.Link, ev conv.Events) {
	for e := range l.Events() {
		switch x := e.(type) {
		case host.Attached:
			ev.Attached(conv.Attached{Key: x.Key, From: x.From, Joined: x.Joined})
		case host.Line:
			ev.Line(x.Data)
		case host.Exit:
			ev.Exit(conv.Exit{Code: x.Code, Stderr: x.Stderr, Reason: x.Reason})
		}
	}
}

// stopOwnHosts 结束本包托管、正跑着会话 session 的进程，不等它们退出；给出有几个。
func stopOwnHosts(e *env, session string) int {
	keys := e.ownHostKeys(session)
	mgr := e.hostManager()
	for _, key := range keys {
		go func(k string) { _ = mgr.Stop(k, false) }(key)
	}
	return len(keys)
}

// ownHostKeys 是本包正跑着会话 session 的托管目录标识。
func (e *env) ownHostKeys(session string) []string {
	if session == "" {
		return nil
	}
	var keys []string
	for _, snap := range e.hostManager().List() {
		if snap.Meta.Session == session {
			keys = append(keys, snap.Key)
		}
	}
	return keys
}
