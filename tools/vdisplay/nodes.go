package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type node struct {
	x, y       int
	text, desc string
}

func (n node) String() string {
	return fmt.Sprintf("%d\t%d\t%s\t%s", n.x, n.y, n.text, n.desc)
}

type uiNodeJSON struct {
	Index      int    `json:"index"`
	WindowID   int    `json:"window_id"`
	Depth      int    `json:"depth"`
	ClassName  string `json:"class_name"`
	Tag        string `json:"tag"`
	Text       string `json:"text"`
	Desc       string `json:"desc"`
	Bounds     [4]int `json:"bounds"`
	Clickable  bool   `json:"clickable"`
	Scrollable bool   `json:"scrollable"`
	Editable   bool   `json:"editable"`
	Enabled    bool   `json:"enabled"`
	Selected   bool   `json:"selected"`
}

type uiNodesSnapshot struct {
	Display int          `json:"display"`
	Width   int          `json:"width"`
	Height  int          `json:"height"`
	Nodes   []uiNodeJSON `json:"nodes"`
}

// uiNodes 是测试版里列控件的组件（app/src/debug 登记，见 core/diag/UiNodes.kt）。经 Zeta 自己的无障碍服务读，
// 含 Zeta 自己的悬浮层：那是无障碍服务画的窗口，系统不报给别的读取方，uiautomator 读不到。清单在广播的结果里交回。
const uiNodes = "com.dzshzx.zeta.core.diag.UiNodes"

const completed = "Broadcast completed: result="

func parseBroadcast(out string) (code int, data string, err error) {
	_, rest, ok := strings.Cut(out, completed)
	if !ok {
		return 0, "", fmt.Errorf("am broadcast 没有等到结果：%s", strings.TrimSpace(out))
	}
	num, rest, _ := strings.Cut(rest, ",")
	if code, err = strconv.Atoi(strings.TrimSpace(num)); err != nil {
		return 0, "", fmt.Errorf("am broadcast 的结果码不是整数：%q", num)
	}
	if _, quoted, ok := strings.Cut(rest, ` data="`); ok {
		data = strings.TrimSuffix(strings.TrimRight(quoted, "\r\n"), `"`)
	}
	return code, data, nil
}

func parseNodes(data string) ([]node, error) {
	var out []node
	for line := range strings.Lines(data) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			return nil, fmt.Errorf("控件清单的这一行不是四列：%q", line)
		}
		x, errX := strconv.Atoi(f[0])
		y, errY := strconv.Atoi(f[1])
		if errX != nil || errY != nil {
			return nil, fmt.Errorf("控件清单的这一行坐标不是整数：%q", line)
		}
		out = append(out, node{x, y, f[2], f[3]})
	}
	return out, nil
}

func parseNodesSnapshot(data string) (uiNodesSnapshot, error) {
	var snap uiNodesSnapshot
	if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &snap); err != nil {
		return uiNodesSnapshot{}, fmt.Errorf("控件 JSON 解析失败：%w", err)
	}
	if snap.Nodes == nil {
		snap.Nodes = []uiNodeJSON{}
	}
	return snap, nil
}

func matching(nodes []node, re *regexp.Regexp) []node {
	var out []node
	for _, n := range nodes {
		if re.MatchString(n.text) || re.MatchString(n.desc) {
			out = append(out, n)
		}
	}
	return out
}

func matchingSnapshot(snap uiNodesSnapshot, re *regexp.Regexp) uiNodesSnapshot {
	filtered := make([]uiNodeJSON, 0, len(snap.Nodes))
	for _, n := range snap.Nodes {
		if re.MatchString(n.Text) || re.MatchString(n.Desc) || re.MatchString(n.Tag) {
			filtered = append(filtered, n)
		}
	}
	return uiNodesSnapshot{
		Display: snap.Display,
		Width:   snap.Width,
		Height:  snap.Height,
		Nodes:   filtered,
	}
}

func encodeSnapshot(snap uiNodesSnapshot) (string, error) {
	if snap.Nodes == nil {
		snap.Nodes = []uiNodeJSON{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(snap); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

func (v *vd) screenNodes(main bool) (string, []node) {
	display, out, _ := strings.Cut(v.onScreen(main, fmt.Sprintf(`echo "$d"; am broadcast -n %s/%s --ei display "$d"`, v.pkg, uiNodes)), "\n")
	code, data, err := parseBroadcast(out)
	if err == nil && code != 0 {
		err = fmt.Errorf("测试版读不到控件：%s", data)
	}
	var nodes []node
	if err == nil {
		nodes, err = parseNodes(data)
	}
	if err != nil {
		die("%s", err)
	}
	return strings.TrimSpace(display), nodes
}

func (v *vd) screenNodesJSON(main bool) uiNodesSnapshot {
	_, out, _ := strings.Cut(v.onScreen(main, fmt.Sprintf(`echo "$d"; am broadcast -n %s/%s --ei display "$d" --ez json true`, v.pkg, uiNodes)), "\n")
	code, data, err := parseBroadcast(out)
	if err == nil && code != 0 {
		err = fmt.Errorf("测试版读不到控件：%s", data)
	}
	var snap uiNodesSnapshot
	if err == nil {
		snap, err = parseNodesSnapshot(data)
	}
	if err != nil {
		die("%s", err)
	}
	return snap
}

func (v *vd) nodes(re *regexp.Regexp, main bool) {
	_, nodes := v.screenNodes(main)
	for _, n := range matching(nodes, re) {
		fmt.Println(n)
	}
}

func (v *vd) nodesJSON(re *regexp.Regexp, main bool) {
	snap := matchingSnapshot(v.screenNodesJSON(main), re)
	out, err := encodeSnapshot(snap)
	if err != nil {
		die("%s", err)
	}
	fmt.Println(out)
}

func (v *vd) tapText(re *regexp.Regexp, main bool) {
	display, nodes := v.screenNodes(main)
	found := matching(nodes, re)
	if len(found) == 0 {
		die("屏上没有文字或说明对得上 %s 的控件", re)
	}
	n := found[0]
	v.android(fmt.Sprintf("input -d %s tap %d %d", display, n.x, n.y))
	fmt.Printf("点了 %d %d：%s\n", n.x, n.y, strings.TrimSpace(n.text+" "+n.desc))
}
