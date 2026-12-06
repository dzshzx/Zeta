package main

import (
	"net"
	"os"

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
	if conn, err := net.Dial("unix", p.Socket); err == nil {
		handOver(conn)
		replaced = true
	}
	conn, info, err := core.Connect(p, exe)
	if err != nil {
		return err
	}
	_ = conn.Close()
	e.EndIdleHosted()
	o.Out(takeover{Type: "zeta_takeover", Replaced: replaced, Build: info.Build})
	return nil
}
