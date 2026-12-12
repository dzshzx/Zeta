package main

import (
	"net"
	"os"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

type takeover struct {
	Type     string `json:"type"`
	Replaced bool   `json:"replaced"`
	Build    int64  `json:"build"`
}

func cmdCoreTakeover(e *harness.Env, o *fsutil.Emitter) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	p, err := core.Locate(e.Home, e.Name)
	if err != nil {
		return err
	}
	replaced := false
	end := time.Now().Add(handoverWait)
	dialer := net.Dialer{Deadline: end}
	if conn, err := dialer.Dial("unix", p.Socket); err == nil {
		if err := handOver(conn, p, end); err != nil {
			return err
		}
		replaced = true
	}
	conn, info, err := core.ConnectBefore(p, exe, end.Add(core.StartWait))
	if err != nil {
		return err
	}
	_ = conn.Close()
	e.EndIdleHosted()
	o.Out(takeover{Type: "zeta_takeover", Replaced: replaced, Build: info.Build})
	return nil
}
