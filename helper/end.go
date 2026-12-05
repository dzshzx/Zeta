package main

import (
	"time"
)

// endGrace 是 SIGTERM 之后等外部进程自己退出的时间。
const endGrace = 10 * time.Second

// endedResult 是 sessions.end 与 sessions.end_elsewhere 的结果：结束了几个进程。
type endedResult struct {
	Ended int `json:"ended"`
}

// endElsewhere 结束本包之外正占着会话 id 的进程，给出结束了几个。
func endElsewhere(e *env, id string) int {
	return e.occupancyManager().EndElsewhere(id)
}
