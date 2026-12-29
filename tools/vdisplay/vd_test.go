package main

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	good := [][]string{
		{"build"}, {"start"}, {"start", "1220", "2656", "520"}, {"shot", "a.png"}, {"tap", "1", "2"},
		{"swipe", "1", "2", "3", "4"}, {"swipe", "1", "2", "3", "4", "300"}, {"text", "hi"}, {"key", "KEYCODE_BACK"},
		{"prefs", "a", "b_c"}, {"prefs-set", "cwd=/tmp", "phoneDisplay:int=3"},
		{"hub-prefs"}, {"hub-prefs", "backend"}, {"--release", "hub-prefs", "dark"},
		{"hub-prefs-set", "backend=local", "dark:b=true", "updateNotified:i=905", "updateCheckedAt:l=1795000300000", `pinnedTags:set=["a=1"]`},
		{"status"}, {"stop"}, {"--release", "stop"}, {"sh", "ls"}, {"sh", "--stdin", "cat"},
		{"nodes"}, {"nodes", "^继续$"}, {"nodes", "--main"}, {"nodes", "--json"}, {"nodes", "--main", "^图片$"},
		{"nodes", "--main", "--json", "^diff_"}, {"nodes", "--json", "--main"}, {"nodes", "--json", "^diff_"},
		{"tap-text", "结束"}, {"tap-text", "--main", "结束"}, {"launch", "--main"}, {"shot", "--main", "a.png"}, {"main-check"},
		{"devicetest-ctl", "--dir", "/tmp/x"},
	}
	for _, argv := range good {
		if _, err := parse(argv); err != nil {
			t.Errorf("%q: %v", argv, err)
		}
	}
	bad := [][]string{
		{}, {"nope"},
		{"start", "1"}, {"start", "1", "2"}, {"tap", "1"}, {"tap", "1", "x"}, {"swipe", "1", "2", "3"},
		{"key", "3; reboot"}, {"prefs"}, {"prefs", "a=b"}, {"prefs-set", "a b=c"}, {"prefs-set", "n:int=x"},
		{"hub-prefs", "a", "b"}, {"hub-prefs", "a=b"}, {"hub-prefs-set"}, {"--release", "hub-prefs-set", "backend=local"},
		{"hub-prefs-set", "dark:b=1"}, {"hub-prefs-set", "n:i=x"}, {"hub-prefs-set", "n:l=x"},
		{"hub-prefs-set", "x:set=notjson"}, {"hub-prefs-set", "x:set=null"}, {"hub-prefs-set", "x:int=1"},
		{"--release", "prefs-set", "a=b"}, {"sh"}, {"sh", "--stdin"}, {"sh", "a", "b"},
		{"tap-text"}, {"tap-text", "--main"}, {"nodes", "--main", "a", "b"}, {"nodes", "--json", "a", "b"}, {"nodes", "("}, {"--release", "nodes"}, {"--release", "nodes", "--json"}, {"status", "extra"}, {"main-check", "x"},
	}
	for _, argv := range bad {
		if _, err := parse(argv); err == nil {
			t.Errorf("%q should be rejected before touching the device", argv)
		}
	}
	c, _ := parse([]string{"sh", "--release", "--stdin", "cat > x"})
	if !c.release || !c.stdin || c.args[0] != "cat > x" {
		t.Errorf("flags: %+v", c)
	}
}

const prefsXML = `<?xml version='1.0' encoding='utf-8' standalone='yes' ?>
<map>
    <string name="cwd">/home/zeta</string>
    <int name="phoneDisplay" value="7" />
    <string name="commands">[{"a":1},
{"b":"x"}]</string>
    <boolean name="dark" value="true" />
</map>
`

func TestPrefSpan(t *testing.T) {
	cases := map[string]string{
		"cwd":          "    <string name=\"cwd\">/home/zeta</string>\n",
		"phoneDisplay": "    <int name=\"phoneDisplay\" value=\"7\" />\n",
		"commands":     "    <string name=\"commands\">[{\"a\":1},\n{\"b\":\"x\"}]</string>\n",
		"dark":         "    <boolean name=\"dark\" value=\"true\" />\n",
	}
	for key, want := range cases {
		s, e, ok := prefSpan(prefsXML, key)
		if !ok || prefsXML[s:e] != want {
			t.Errorf("%s: got %q", key, prefsXML[s:e])
		}
	}
	if _, _, ok := prefSpan(prefsXML, "cw"); ok {
		t.Error("a key must match the whole name")
	}
	if _, _, ok := prefSpan(prefsXML, "c.d"); ok {
		t.Error("a key is not a pattern")
	}
}

func TestPrefsSetAndRestore(t *testing.T) {
	orig := map[string]*string{}
	text, keys := applyPrefs(prefsXML, []string{"cwd=/a&<b>", "phoneDisplay:int=12", "fresh=1"}, orig)
	if !slices.Equal(keys, []string{"cwd", "phoneDisplay", "fresh"}) {
		t.Errorf("keys %v", keys)
	}
	for _, want := range []string{`<string name="cwd">/a&amp;&lt;b&gt;</string>`, `<int name="phoneDisplay" value="12" />`, `<string name="fresh">1</string>`} {
		if strings.Count(text, want) != 1 {
			t.Errorf("missing %s in\n%s", want, text)
		}
	}
	if strings.Contains(text, "/home/zeta") || strings.Contains(text, `value="7"`) || !strings.HasSuffix(text, "</map>\n") {
		t.Errorf("old values must be replaced, </map> kept:\n%s", text)
	}
	if orig["fresh"] != nil || orig["cwd"] == nil || *orig["cwd"] != "    <string name=\"cwd\">/home/zeta</string>\n" {
		t.Errorf("orig %v", orig)
	}
	// 第二次改同一个键：原值还是最早那一份
	text, _ = applyPrefs(text, []string{"cwd=/b"}, orig)
	if !strings.Contains(*orig["cwd"], "/home/zeta") {
		t.Errorf("second change must keep the first original: %q", *orig["cwd"])
	}
	back := restorePrefs(text, orig)
	for _, want := range []string{"/home/zeta", `name="commands"`, `name="dark"`} {
		if !strings.Contains(back, want) {
			t.Errorf("restore lost %s:\n%s", want, back)
		}
	}
	if strings.Contains(back, "fresh") || strings.Contains(back, "phoneDisplay") {
		t.Errorf("restore must drop new keys and phoneDisplay:\n%s", back)
	}
}

func TestPickDeviceAndResolveSerial(t *testing.T) {
	if got, err := pickDevice(true, ""); err != nil || got != "emu" {
		t.Errorf("dev default: (%q, %v)", got, err)
	}
	if got, err := pickDevice(true, "phone"); err != nil || got != "phone" {
		t.Errorf("dev phone: (%q, %v)", got, err)
	}
	if got, err := pickDevice(false, ""); err != nil || got != "phone" {
		t.Errorf("release default: (%q, %v)", got, err)
	}
	if _, err := pickDevice(true, "pixel"); err == nil {
		t.Error("invalid ZETA_DEVICE should fail")
	}

	if got, err := resolveSerial("emu", ""); err != nil || got != emuSerial {
		t.Errorf("emu serial: (%q, %v)", got, err)
	}
	if got, err := resolveSerial("phone", "192.168.1.9:5555"); err != nil || got != "192.168.1.9:5555" {
		t.Errorf("phone serial: (%q, %v)", got, err)
	}
	for _, bad := range []string{"", "   ", "emulator-5554", "emulator-5556", "bad serial"} {
		if _, err := resolveSerial("phone", bad); err == nil {
			t.Errorf("phone serial %q should be rejected", bad)
		}
	}
}

func TestRunArgv(t *testing.T) {
	emu := &vd{sdk: "/sdk", device: "emu", serial: emuSerial}
	gotEmu := emu.runArgv("echo hi", 30)
	wantEmu := []string{"/sdk/platform-tools/adb", "-s", "emulator-5554", "shell", "-T", "timeout 30 /system/bin/sh -c 'export PATH=/system/bin:$PATH; echo hi'"}
	if !slices.Equal(gotEmu, wantEmu) {
		t.Errorf("emu argv = %q, want %q", gotEmu, wantEmu)
	}

	phone := &vd{sdk: "/sdk", device: "phone", serial: "xiaomi-abc"}
	gotPhone := phone.runArgv("echo hi", 30)
	if len(gotPhone) != 6 || gotPhone[0] != "/sdk/platform-tools/adb" || gotPhone[1] != "-s" || gotPhone[2] != "xiaomi-abc" || gotPhone[3] != "shell" || gotPhone[4] != "-T" {
		t.Fatalf("phone argv prefix unexpected: %q", gotPhone)
	}
	if !strings.HasPrefix(gotPhone[5], "su -c ") {
		t.Errorf("phone command must elevate via su -c: %q", gotPhone[5])
	}
}

func TestShJoin(t *testing.T) {
	got := shJoin([]string{"timeout", "60", "", "a b", "it's", "/x/y.sh", "$HOME"})
	want := `timeout 60 '' 'a b' 'it'"'"'s' /x/y.sh '$HOME'`
	if got != want {
		t.Errorf("got %s", got)
	}
}

func TestParseNodes(t *testing.T) {
	list := "610\t80\t\t点按展开控制\n1102\t84\t\t更多\n100\t250\t继续执行 下一步\t\n\n"
	nodes, err := parseNodes(list)
	if err != nil || len(nodes) != 3 || nodes[0] != (node{610, 80, "", "点按展开控制"}) || nodes[2].text != "继续执行 下一步" {
		t.Fatalf("%v %v", nodes, err)
	}
	if nodes[1].String() != "1102\t84\t\t更多" {
		t.Errorf("a node prints back as its line: %q", nodes[1].String())
	}
	if hit := matching(nodes, regexp.MustCompile(`^继续`)); len(hit) != 1 || hit[0].x != 100 {
		t.Errorf("text match: %v", hit)
	}
	if hit := matching(nodes, regexp.MustCompile(`展开`)); len(hit) != 1 || hit[0].y != 80 {
		t.Errorf("description match, topmost first: %v", hit)
	}
	if all := matching(nodes, regexp.MustCompile(``)); len(all) != 3 {
		t.Errorf("an empty pattern lists every node: %v", all)
	}
	for _, bad := range []string{"1\t2\tonly three\n", "x\t2\ta\tb\n"} {
		if _, err := parseNodes(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestParseBroadcast(t *testing.T) {
	out := "Broadcasting: Intent { flg=0x400000 cmp=com.dzshzx.zeta.dev/com.dzshzx.zeta.core.diag.UiNodes (has extras) }\n" +
		"Broadcast completed: result=0, data=\"100\t200\t继续\t\n300\t400\t说 \"好\"\t按钮\n\"\n"
	code, data, err := parseBroadcast(out)
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v", code, err)
	}
	nodes, err := parseNodes(data)
	if err != nil || len(nodes) != 2 || nodes[1].text != `说 "好"` || nodes[1].desc != "按钮" {
		t.Fatalf("nodes=%+v err=%v", nodes, err)
	}
	if code, data, _ := parseBroadcast("Broadcast completed: result=1, data=\"连不上\"\n"); code != 1 || data != "连不上" {
		t.Fatalf("code=%d data=%q", code, data)
	}
	if code, data, err := parseBroadcast("Broadcast completed: result=0\n"); err != nil || code != 0 || data != "" {
		t.Fatalf("没有 data：code=%d data=%q err=%v", code, data, err)
	}
	if _, _, err := parseBroadcast("Error: no receiver\n"); err == nil {
		t.Fatal("没等到结果应当报错")
	}
}

func TestCommandsTable(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range commands {
		if s.help == "" || s.run == nil || seen[s.name] {
			t.Errorf("%s: 缺说明或执行，或名字重复", s.name)
		}
		seen[s.name] = true
	}
}

func TestParseMain(t *testing.T) {
	c, _ := parse([]string{"tap-text", "--main", "^图片$"})
	if !c.main || c.match.String() != "^图片$" {
		t.Errorf("tap-text --main: %+v", c)
	}
	if c, _ := parse([]string{"nodes", "^--main$"}); c.main {
		t.Error("--main only counts as the first argument")
	}
	c1, err := parse([]string{"nodes", "--main", "--json", "^diff_"})
	if err != nil || !c1.main || !c1.json || c1.match.String() != "^diff_" {
		t.Errorf("nodes --main --json ^diff_: err=%v c=%+v", err, c1)
	}
	c2, err := parse([]string{"nodes", "--json", "--main"})
	if err != nil || !c2.main || !c2.json || c2.match.String() != "" {
		t.Errorf("nodes --json --main: err=%v c=%+v", err, c2)
	}
	if c3, _ := parse([]string{"nodes", "^--json$"}); c3.json {
		t.Error("--json only counts before the pattern")
	}
}

func TestNodesSnapshotParseAndFilter(t *testing.T) {
	raw := `{"display":2,"width":1220,"height":2656,"nodes":[` +
		`{"index":0,"window_id":12,"depth":4,"class_name":"android.widget.Button","tag":"diff_prev_file","text":"上一文件","desc":"","bounds":[142,2390,298,2486],"clickable":true,"scrollable":false,"editable":false,"enabled":true,"selected":false},` +
		`{"index":1,"window_id":12,"depth":3,"class_name":"android.widget.TextView","tag":"","text":"其他正文","desc":"说明文字","bounds":[20,100,400,160],"clickable":false,"scrollable":false,"editable":false,"enabled":true,"selected":true}` +
		`]}`
	snap, err := parseNodesSnapshot(raw)
	if err != nil {
		t.Fatalf("parseNodesSnapshot: %v", err)
	}
	if snap.Display != 2 || snap.Width != 1220 || snap.Height != 2656 || len(snap.Nodes) != 2 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	hit := matchingSnapshot(snap, regexp.MustCompile(`^diff_`))
	if hit.Display != 2 || hit.Width != 1220 || hit.Height != 2656 || len(hit.Nodes) != 1 || hit.Nodes[0].Tag != "diff_prev_file" {
		t.Fatalf("tag filter mismatch: %+v", hit)
	}
	descHit := matchingSnapshot(snap, regexp.MustCompile(`说明文字`))
	if len(descHit.Nodes) != 1 || !descHit.Nodes[0].Selected {
		t.Fatalf("desc filter mismatch: %+v", descHit)
	}
	empty := matchingSnapshot(snap, regexp.MustCompile(`does_not_exist`))
	encoded, err := encodeSnapshot(empty)
	if err != nil {
		t.Fatalf("encodeSnapshot: %v", err)
	}
	wantEmpty := `{"display":2,"width":1220,"height":2656,"nodes":[]}`
	if encoded != wantEmpty {
		t.Fatalf("empty encoded = %s, want %s", encoded, wantEmpty)
	}
	if _, err := parseNodesSnapshot(`not-json`); err == nil {
		t.Error("invalid json should fail")
	}
	nullNodes, err := parseNodesSnapshot(`{"display":0,"width":100,"height":200,"nodes":null}`)
	if err != nil || nullNodes.Nodes == nil {
		t.Fatalf("null nodes should normalize to empty slice: %+v err=%v", nullNodes, err)
	}
}

func TestHubPrefsSetAndFormat(t *testing.T) {
	orig := []byte(`{"backend":{"t":"s","v":"local"},"keep":{"t":"s","v":"ok"}}`)
	out, keys, err := applyHubPrefsSet(orig, []string{
		`remoteHosts=[{"id":"r-1","via":"direct"}]`,
		`backend=r-1`,
		`paneAll:b=false`,
		`updateNotified:i=905`,
		`updateCheckedAt:l=1795000300000`,
		`pinnedTags:set=["local/defaultHarness=agy","r-1/autoTitle=true"]`,
	})
	if err != nil {
		t.Fatalf("applyHubPrefsSet: %v", err)
	}
	wantKeys := []string{"remoteHosts", "backend", "paneAll", "updateNotified", "updateCheckedAt", "pinnedTags"}
	if !slices.Equal(keys, wantKeys) {
		t.Fatalf("keys = %v, want %v", keys, wantKeys)
	}

	checks := map[string]string{
		"remoteHosts":     "[{\"id\":\"r-1\",\"via\":\"direct\"}]\n",
		"backend":         "r-1\n",
		"paneAll":         "false\n",
		"updateNotified":  "905\n",
		"updateCheckedAt": "1795000300000\n",
		"pinnedTags":      "[\"local/defaultHarness=agy\",\"r-1/autoTitle=true\"]\n",
		"keep":            "ok\n",
		"missing":         "",
	}
	for k, want := range checks {
		got, err := formatHubPref(out, k)
		if err != nil || got != want {
			t.Errorf("formatHubPref(%s) = (%q, %v), want (%q, nil)", k, got, err, want)
		}
	}

	// 从空文件直接创建也应产出合法 JSON。
	fresh, _, err := applyHubPrefsSet(nil, []string{"dark:b=true"})
	if err != nil {
		t.Fatalf("fresh applyHubPrefsSet: %v", err)
	}
	if got, err := formatHubPref(fresh, "dark"); err != nil || got != "true\n" {
		t.Fatalf("fresh dark = (%q, %v)", got, err)
	}
	if got, err := formatHubPref(nil, "dark"); err != nil || got != "" {
		t.Fatalf("empty file formatHubPref = (%q, %v)", got, err)
	}
	// 验证输出结构确实是 {t,v} 格式。
	var raw map[string]hubJSONRawEntry
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if raw["paneAll"].T != "b" || raw["updateCheckedAt"].T != "l" || raw["pinnedTags"].T != "set" {
		t.Fatalf("entry types = %+v", raw)
	}
}

func TestMainAllowed(t *testing.T) {
	cases := []struct {
		argv    []string
		device  string
		allowed bool
		ok      bool
	}{
		{[]string{"launch", "--main"}, "phone", false, false},
		{[]string{"nodes", "--main"}, "phone", false, false},
		{[]string{"tap-text", "--main", "x"}, "phone", false, false},
		{[]string{"launch", "--main"}, "phone", true, true},
		{[]string{"nodes", "--main"}, "phone", true, true},
		{[]string{"tap-text", "--main", "x"}, "phone", true, true},
		{[]string{"launch", "--main"}, "emu", false, true},
		{[]string{"nodes", "--main"}, "emu", false, true},
		{[]string{"tap-text", "--main", "x"}, "emu", false, true},
		{[]string{"shot", "--main", "a.png"}, "phone", false, true},
	}
	for _, tc := range cases {
		c, err := parse(tc.argv)
		if err != nil || !c.main {
			t.Fatalf("%q: main=%v err=%v", tc.argv, c.main, err)
		}
		if err := mainAllowed(tc.device, c.mainAnywhere, tc.allowed); (err == nil) != tc.ok {
			t.Errorf("%q on %s allowed=%v: err=%v, want ok=%v", tc.argv, tc.device, tc.allowed, err, tc.ok)
		}
	}
	// 只读主屏、不碰用户在用的界面的只有截图
	for _, s := range commands {
		if s.mainAnywhere && s.name != "shot" {
			t.Errorf("%s 不该在手机主屏上免开关", s.name)
		}
	}
}

func TestPhoneMainAllowed(t *testing.T) {
	for value, want := range map[string]bool{"": false, "0": false, "yes": false, "true": false, "1": true} {
		t.Setenv(allowPhoneMain, value)
		if got := phoneMainAllowed(); got != want {
			t.Errorf("%s=%q: got %v, want %v", allowPhoneMain, value, got, want)
		}
	}
}

// phone-run 开跑前的核对：ZETA_DEVICE 选模拟器时都行，选真机时要开关。
func TestMainCheck(t *testing.T) {
	cases := []struct {
		want    string
		allowed bool
		ok      bool
	}{
		{"", false, true},
		{"emu", false, true},
		{"phone", false, false},
		{"phone", true, true},
		{"pixel", true, false},
	}
	for _, tc := range cases {
		if err := mainCheck(tc.want, tc.allowed); (err == nil) != tc.ok {
			t.Errorf("ZETA_DEVICE=%q allowed=%v: err=%v, want ok=%v", tc.want, tc.allowed, err, tc.ok)
		}
	}
}

func TestHubPrefsWriteCmdAvoidsRunAsForNonDebuggableR8Builds(t *testing.T) {
	cmd := hubPrefsWriteCmd("com.dzshzx.zeta.dev", "/data/user/0/com.dzshzx.zeta.dev/files/hub/zeta.json")
	for _, banned := range []string{"run-as", "--reference", "|| true"} {
		if strings.Contains(cmd, banned) {
			t.Fatalf("命令不得包含 %q：%s", banned, cmd)
		}
	}
	for _, want := range []string{
		"stat -c %u:%g /data/user/0/com.dzshzx.zeta.dev",
		"stat -c %C /data/user/0/com.dzshzx.zeta.dev",
		"mkdir -p /data/user/0/com.dzshzx.zeta.dev/files/hub",
		"chown -R",
		"chcon -R",
		"exit $rc",
	} {
		if !strings.Contains(cmd, want) {
			t.Fatalf("缺少权限/SELinux/退出码保持片段 %q：%s", want, cmd)
		}
	}
}
