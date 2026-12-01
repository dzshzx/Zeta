package main

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	good := [][]string{
		{"build"}, {"start"}, {"start", "1220", "2656", "520"}, {"shot", "a.png"}, {"tap", "1", "2"},
		{"swipe", "1", "2", "3", "4"}, {"swipe", "1", "2", "3", "4", "300"}, {"text", "hi"}, {"key", "KEYCODE_BACK"},
		{"prefs", "a", "b_c"}, {"prefs-set", "cwd=/tmp", "phoneDisplay:int=3"},
		{"hub-prefs"}, {"hub-prefs", "backend"}, {"--release", "hub-prefs", "dark"},
		{"hub-prefs-set", "backend=local", "dark:b=true", "updateNotified:i=905", "updateCheckedAt:l=1795000300000", `remoteClaude:set=["a=1"]`},
		{"fake", "x.jsonl"}, {"fake", "--off"}, {"fake", "--mark", "paused"},
		{"status"}, {"stop"}, {"--release", "stop"}, {"sh", "ls"}, {"sh", "--stdin", "cat"}, {"debian", "--stdin", "cat"},
		{"nodes"}, {"nodes", "^继续$"}, {"nodes", "--main"}, {"nodes", "--main", "^图片$"}, {"tap-text", "结束"}, {"tap-text", "--main", "结束"}, {"launch", "--main"}, {"shot", "--main", "a.png"}, {"main-check"},
	}
	for _, argv := range good {
		if _, err := parse(argv); err != nil {
			t.Errorf("%q: %v", argv, err)
		}
	}
	bad := [][]string{
		{}, {"nope"}, {"start", "1"}, {"start", "1", "2"}, {"tap", "1"}, {"tap", "1", "x"}, {"swipe", "1", "2", "3"},
		{"key", "3; reboot"}, {"prefs"}, {"prefs", "a=b"}, {"prefs-set", "a b=c"}, {"prefs-set", "n:int=x"},
		{"hub-prefs", "a", "b"}, {"hub-prefs", "a=b"}, {"hub-prefs-set"}, {"--release", "hub-prefs-set", "backend=local"},
		{"hub-prefs-set", "dark:b=1"}, {"hub-prefs-set", "n:i=x"}, {"hub-prefs-set", "n:l=x"},
		{"hub-prefs-set", "x:set=notjson"}, {"hub-prefs-set", "x:set=null"}, {"hub-prefs-set", "x:int=1"},
		{"--release", "prefs-set", "a=b"}, {"--release", "fake", "x"}, {"fake", "--mark"}, {"fake", "x.jsonl", "y"}, {"fake", "--mark", "a b"}, {"sh"}, {"sh", "--stdin"}, {"sh", "a", "b"},
		{"tap-text"}, {"tap-text", "--main"}, {"nodes", "--main", "a", "b"}, {"nodes", "("}, {"--release", "nodes"}, {"status", "extra"}, {"main-check", "x"},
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

func TestScenario(t *testing.T) {
	lines, err := scenario([]byte("{\"steps\":[]}\n\n  \n{\"title\":\"t\",\"steps\":[{\"text\":\"a\"}]}\r\n"), "s.jsonl")
	if err != nil || len(lines) != 2 || lines[1] != `{"title":"t","steps":[{"text":"a"}]}` {
		t.Errorf("%q %v", lines, err)
	}
	for in, want := range map[string]string{
		"{\"steps\":[]}\nnot json\n": "第 2 行不是 JSON",
		"[1]\n":                      "第 1 行不是 JSON",
		"{\"steps\":{}}\n":           "第 1 行没有 steps",
		"{\"steps\":null}\n":         "第 1 行没有 steps",
		"{}\n":                       "第 1 行没有 steps",
	} {
		if _, err := scenario([]byte(in), "s.jsonl"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", in, err)
		}
	}
}

func TestFakeArchive(t *testing.T) {
	data := fakeArchive([]byte("#!/bin/sh\n"), []string{"a", "b"}, time.Unix(1000, 0))
	tr := tar.NewReader(bytes.NewReader(data))
	var got []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(tr)
		got = append(got, hdr.Name+" "+string(rune('0'+hdr.Mode&0o7))+" "+string(body))
	}
	want := []string{"fake-claude.sh 5 #!/bin/sh\n", "scenario.jsonl 4 a\nb\n"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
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

// 表里每条命令都要有说明和执行，名字不重复。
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
}

func TestHubPrefsSetAndFormat(t *testing.T) {
	orig := []byte(`{"backend":{"t":"s","v":"local"},"keep":{"t":"s","v":"ok"}}`)
	out, keys, err := applyHubPrefsSet(orig, []string{
		`remoteHosts=[{"id":"r-1","via":"direct"}]`,
		`backend=r-1`,
		`paneAll:b=false`,
		`updateNotified:i=905`,
		`updateCheckedAt:l=1795000300000`,
		`remoteClaude:set=["local/defaultHarness=agy","r-1/autoCompact=false"]`,
	})
	if err != nil {
		t.Fatalf("applyHubPrefsSet: %v", err)
	}
	wantKeys := []string{"remoteHosts", "backend", "paneAll", "updateNotified", "updateCheckedAt", "remoteClaude"}
	if !slices.Equal(keys, wantKeys) {
		t.Fatalf("keys = %v, want %v", keys, wantKeys)
	}

	checks := map[string]string{
		"remoteHosts":     "[{\"id\":\"r-1\",\"via\":\"direct\"}]\n",
		"backend":         "r-1\n",
		"paneAll":         "false\n",
		"updateNotified":  "905\n",
		"updateCheckedAt": "1795000300000\n",
		"remoteClaude":    "[\"local/defaultHarness=agy\",\"r-1/autoCompact=false\"]\n",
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
	if raw["paneAll"].T != "b" || raw["updateCheckedAt"].T != "l" || raw["remoteClaude"].T != "set" {
		t.Fatalf("entry types = %+v", raw)
	}
}

// 手机上带 --main 的命令要显式给开关才放行，只截图的不用；模拟器上都不用。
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

// 开关只认 ZETA_ALLOW_PHONE_MAIN=1：没设、空、别的值都当没给。
func TestPhoneMainAllowed(t *testing.T) {
	for value, want := range map[string]bool{"": false, "0": false, "yes": false, "true": false, "1": true} {
		t.Setenv(allowPhoneMain, value)
		if got := phoneMainAllowed(); got != want {
			t.Errorf("%s=%q: got %v, want %v", allowPhoneMain, value, got, want)
		}
	}
}

// phone-run 开跑前的核对：ZETA_DEVICE 选模拟器时都行，选手机时要开关；手机 Debian 里跑时设备就是这台手机。
func TestMainCheck(t *testing.T) {
	cases := []struct {
		onPhone bool
		want    string
		allowed bool
		ok      bool
	}{
		{false, "", false, true},
		{false, "emu", false, true},
		{false, "phone", false, false},
		{false, "phone", true, true},
		{true, "", false, false},
		{true, "", true, true},
		{false, "pixel", true, false},
	}
	for _, tc := range cases {
		if err := mainCheck(tc.onPhone, tc.want, tc.allowed); (err == nil) != tc.ok {
			t.Errorf("onPhone=%v ZETA_DEVICE=%q allowed=%v: err=%v, want ok=%v", tc.onPhone, tc.want, tc.allowed, err, tc.ok)
		}
	}
}
