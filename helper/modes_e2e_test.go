package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

func TestEachMessageRunsInItsSendersModeThroughCore(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	fakeAgyIn(t, e, []fakeagy.Turn{
		{Steps: []fakeagy.Step{{Text: "后台跑第一次"}}},
		{Steps: []fakeagy.Step{{Text: "你自己发的"}}},
		{Steps: []fakeagy.Step{{Text: "后台跑第二次"}}},
		{Steps: []fakeagy.Step{{Text: "又是你自己发的"}}},
	})
	// Antigravity 的默认：和这里用到的另外两样都不同，分得出是不是照它跑的
	settings := filepath.Join(e.Agy, "settings.json")
	const defaults = `{"agentMode":"plan"}`
	writeFile(t, settings, defaults)

	c := startServe(t, e, testIdle)
	view := &convView{}
	c.send(`{"id":1,"method":"conv.open","conv":"a","harness":"agy","cwd":` + quote(e.Home) + `}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("1") })
	turn := func(id, request string) {
		t.Helper()
		c.send(request)
		finished := view.until(t, c, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
		if finished["outcome"] != "done" {
			t.Fatalf("第 %s 条的结局：%v", id, finished)
		}
	}
	turn("1", `{"id":2,"method":"conv.send","conv":"a","text":"fake-mode-run","mode":"auto"}`)
	session := view.state["session"]
	turn("2", `{"id":3,"method":"conv.send","conv":"a","text":"fake-mode-mine"}`)
	turn("3", `{"id":4,"method":"conv.send","conv":"a","text":"fake-mode-run","mode":"auto"}`)
	c.send(`{"id":5,"method":"conv.mode","conv":"a","value":"acceptEdits"}`)
	turn("4", `{"id":6,"method":"conv.send","conv":"a","text":"fake-mode-mine-2"}`)
	if view.state["session"] != session {
		t.Fatalf("四轮该是同一个会话：%v，后来 %v", session, view.state["session"])
	}

	key, _ := view.state["host_key"].(string)
	modes, errors := initModes(t, filepath.Join(e.Hosts, key, "out.jsonl"))
	if want := []string{"auto", "plan", "auto", "acceptEdits"}; !slices.Equal(modes, want) {
		t.Fatalf("每轮开头的权限模式 %v，该是 %v", modes, want)
	}
	if len(errors) != 0 {
		t.Fatalf("控制请求出错：%v", errors)
	}
	if got := fsutil.ReadText(settings); got != defaults {
		t.Fatalf("settings.json 被改成了 %s", got)
	}
}

// initModes 读托管进程的输出 path：每轮开头 SessionInitBody 报的权限模式，和出错的控制应答（无额度查询除外）。
func initModes(t *testing.T, path string) (modes, errors []string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		_, body, err := bridgeproto.DecodeLenient(lines.Bytes())
		if err != nil {
			continue
		}
		switch b := body.(type) {
		case bridgeproto.SessionInitBody:
			modes = append(modes, b.Mode.Canonical)
		case bridgeproto.ControlResponseBody:
			if !b.OK && b.Error != "quota query unavailable" && b.Error != locales.M("errNoSubscription").String() {
				errors = append(errors, b.Error)
			}
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	return modes, errors
}
