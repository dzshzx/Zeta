package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func (v *vd) prefsFile() string { return "/data/user/0/" + v.pkg + "/shared_prefs/zeta.xml" }

func (v *vd) hubPrefsFile() string { return "/data/user/0/" + v.pkg + "/files/hub/zeta.json" }

// prefsOrigFile 是 prefs-set 记下的原值：{键: 原来那一项的 XML，没有这一项时为 null}。
func (v *vd) prefsOrigFile() string { return "/data/local/tmp/" + v.pkg + "-prefs-orig.json" }

// hubPrefsOrigFile 是 hub-prefs-set 第一次改 files/hub/zeta.json 前记下的原文件内容。
func (v *vd) hubPrefsOrigFile() string { return "/data/local/tmp/" + v.pkg + "-hub-prefs-orig.json" }

// hubPrefsAbsentFile 标记 hub-prefs-set 第一次改动前 files/hub/zeta.json 尚不存在，供 stop 时删除。
func (v *vd) hubPrefsAbsentFile() string { return "/data/local/tmp/" + v.pkg + "-hub-prefs-absent" }

type hubJSONEntry struct {
	T string `json:"t"`
	V any    `json:"v"`
}

type hubJSONRawEntry struct {
	T string          `json:"t"`
	V json.RawMessage `json:"v"`
}

func parseHubAssignment(a string) (string, hubJSONEntry, error) {
	m := hubAssignment.FindStringSubmatch(a)
	if m == nil {
		return "", hubJSONEntry{}, fmt.Errorf("用法：vd hub-prefs-set 键[:s|i|l|b|set]=值…")
	}
	key, kind, val := m[1], m[2], m[3]
	switch kind {
	case "", "s":
		return key, hubJSONEntry{T: "s", V: val}, nil
	case "i":
		n, err := strconv.ParseInt(val, 10, 32)
		if err != nil {
			return "", hubJSONEntry{}, fmt.Errorf("%s 不是 32 位整数", a)
		}
		return key, hubJSONEntry{T: "i", V: int(n)}, nil
	case "l":
		n, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return "", hubJSONEntry{}, fmt.Errorf("%s 不是 64 位整数", a)
		}
		return key, hubJSONEntry{T: "l", V: n}, nil
	case "b":
		if val != "true" && val != "false" {
			return "", hubJSONEntry{}, fmt.Errorf("%s 不是布尔值（需 true 或 false）", a)
		}
		return key, hubJSONEntry{T: "b", V: val == "true"}, nil
	case "set":
		trimmed := strings.TrimSpace(val)
		if !strings.HasPrefix(trimmed, "[") {
			return "", hubJSONEntry{}, fmt.Errorf("%s 不是 JSON 字符串数组", a)
		}
		var arr []string
		if err := json.Unmarshal([]byte(trimmed), &arr); err != nil {
			return "", hubJSONEntry{}, fmt.Errorf("%s 不是合法的 JSON 字符串数组：%v", a, err)
		}
		if arr == nil {
			arr = []string{}
		}
		return key, hubJSONEntry{T: "set", V: arr}, nil
	default:
		return "", hubJSONEntry{}, fmt.Errorf("不支持的中枢设置类型：%s", kind)
	}
}

// applyHubPrefsSet 直接按显式赋值更新 files/hub/zeta.json 的顶层条目。
func applyHubPrefsSet(raw []byte, assignments []string) ([]byte, []string, error) {
	entries := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil, nil, err
		}
	}
	var keys []string
	for _, a := range assignments {
		key, entry, err := parseHubAssignment(a)
		if err != nil {
			return nil, nil, err
		}
		encoded, err := marshalNoEscape(entry)
		if err != nil {
			return nil, nil, err
		}
		entries[key] = encoded
		keys = append(keys, key)
	}
	out, err := marshalNoEscape(entries)
	return out, keys, err
}

// formatHubPref 从 files/hub/zeta.json 原始字节中读出指定键的解码文本（缺失时返回空串）。
func formatHubPref(raw []byte, key string) (string, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "", nil
	}
	entries := map[string]hubJSONRawEntry{}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return "", err
	}
	entry, ok := entries[key]
	if !ok {
		return "", nil
	}
	switch entry.T {
	case "s":
		var s string
		if err := json.Unmarshal(entry.V, &s); err != nil {
			return "", err
		}
		return s + "\n", nil
	case "b":
		var b bool
		if err := json.Unmarshal(entry.V, &b); err != nil {
			return "", err
		}
		return strconv.FormatBool(b) + "\n", nil
	case "i", "l", "f":
		return strings.TrimSpace(string(entry.V)) + "\n", nil
	case "set":
		var arr []string
		if err := json.Unmarshal(entry.V, &arr); err != nil {
			return "", err
		}
		if arr == nil {
			arr = []string{}
		}
		b, err := marshalNoEscape(arr)
		if err != nil {
			return "", err
		}
		return string(b) + "\n", nil
	default:
		return strings.TrimSpace(string(entry.V)) + "\n", nil
	}
}

func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// prefSpan 找设置文件里键 key 那一项（含前面的缩进和后面的换行；值可以跨行）：
// 自闭合的 <int name="k" value="1" />，或 <string name="k">…</string>。找不到时 ok 为 false。
func prefSpan(text, key string) (start, end int, ok bool) {
	head := regexp.MustCompile(`[ \t]*<(\w+) name="` + regexp.QuoteMeta(key) + `"`)
	for off := 0; off < len(text); {
		m := head.FindStringSubmatchIndex(text[off:])
		if m == nil {
			return 0, 0, false
		}
		start, tag, after := off+m[0], text[off+m[2]:off+m[3]], off+m[1]
		if end, ok := elementEnd(text, after, tag); ok {
			if end < len(text) && text[end] == '\n' {
				end++
			}
			return start, end, true
		}
		off = after
	}
	return 0, 0, false
}

// elementEnd：元素名和 name 属性之后从 p 起，到元素结束的位置。
func elementEnd(text string, p int, tag string) (int, bool) {
	rest := text[p:]
	gt := strings.IndexByte(rest, '>')
	switch {
	case gt > 0 && rest[gt-1] == '/':
		return p + gt + 1, true
	case gt == 0:
		closing := "</" + tag + ">"
		if i := strings.Index(rest[1:], closing); i >= 0 {
			return p + 1 + i + len(closing), true
		}
	}
	return 0, false
}

// prefPut 去掉键 key 原来的那一项；element 不为 nil 时放到 </map> 前。
func prefPut(text, key string, element *string) string {
	for {
		s, e, ok := prefSpan(text, key)
		if !ok {
			break
		}
		text = text[:s] + text[e:]
	}
	if element == nil {
		return text
	}
	return strings.Replace(text, "</map>", "    "+strings.TrimSpace(*element)+"\n</map>", 1)
}

// prefElement 是 prefs-set 一项赋值写进设置文件的样子。
func prefElement(key, kind, value string) string {
	if kind == "int" {
		n, _ := strconv.Atoi(value)
		return fmt.Sprintf(`<int name="%s" value="%d" />`, key, n)
	}
	escaped := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(value)
	return fmt.Sprintf(`<string name="%s">%s</string>`, key, escaped)
}

// applyPrefs 在设置文件 text 上做这些赋值；orig 里还没有的键先记下原值。返回改后的文件和改了的键。
func applyPrefs(text string, assignments []string, orig map[string]*string) (string, []string) {
	var keys []string
	for _, a := range assignments {
		m := assignment.FindStringSubmatch(a)
		key := m[1]
		if _, seen := orig[key]; !seen {
			orig[key] = nil
			if s, e, ok := prefSpan(text, key); ok {
				old := text[s:e]
				orig[key] = &old
			}
		}
		element := prefElement(key, m[2], m[3])
		text = prefPut(text, key, &element)
		keys = append(keys, key)
	}
	return text, keys
}

// restorePrefs 把 orig 记下的键改回原值。phoneDisplay 指着刚关掉的屏，一律删掉：它在 orig 里补成「原来没有」，调用方打印键名时也带上它。
func restorePrefs(text string, orig map[string]*string) string {
	orig["phoneDisplay"] = nil
	for _, key := range slices.Sorted(maps.Keys(orig)) {
		text = prefPut(text, key, orig[key])
	}
	return text
}

func (v *vd) readOrig() map[string]*string {
	orig := map[string]*string{}
	raw := strings.TrimSpace(v.try("cat " + v.prefsOrigFile() + " 2>/dev/null"))
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &orig); err != nil {
			die("%s 不是 JSON：%v", v.prefsOrigFile(), err)
		}
	}
	return orig
}

// writePrefs 写回测试版的设置文件。测试版被 force-stop 后会马上被系统拉起来（通知监听重新绑定），拉起来的进程要是先读了旧设置，
// 之后自己保存时会把这次写的冲掉；所以停、写、再停放在同一条命令里，下次启动读到的一定是新文件。
// 原地写（不换文件）：所有者和 SELinux 标签不变。
func (v *vd) writePrefs(text string) {
	v.androidIn(fmt.Sprintf("am force-stop %[1]s; cat > %[2]s; am force-stop %[1]s", v.pkg, v.prefsFile()), []byte(text))
}

// writeHubPrefs 写回测试版的中枢设置文件：文件已存在时原地写以保留属主与 SELinux 标签；
// 尚不存在时以 run-as 创建 files/hub/zeta.json，确保属主与应用一致。
func (v *vd) writeHubPrefs(data []byte) {
	cmd := fmt.Sprintf(
		`am force-stop %[1]s; if [ -f %[2]s ]; then cat > %[2]s; else run-as %[1]s sh -c 'mkdir -p files/hub && cat > files/hub/zeta.json'; fi; am force-stop %[1]s`,
		v.pkg, v.hubPrefsFile(),
	)
	v.androidIn(cmd, data)
}

func (v *vd) prefsSet(assignments []string) {
	text := v.android("cat " + v.prefsFile())
	if !strings.Contains(text, "</map>") {
		die("设置文件不完整：%s", v.prefsFile())
	}
	orig := v.readOrig()
	text, keys := applyPrefs(text, assignments, orig)
	v.writePrefs(text)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(orig); err != nil {
		die("%v", err)
	}
	v.androidIn("cat > "+v.prefsOrigFile(), buf.Bytes())
	fmt.Println("改了 " + strings.Join(keys, "、"))
}

func (v *vd) hubPrefs(args []string) {
	raw := v.try("cat " + v.hubPrefsFile() + " 2>/dev/null")
	if len(args) == 0 {
		if strings.TrimSpace(raw) == "" {
			return
		}
		if !strings.HasSuffix(raw, "\n") {
			raw += "\n"
		}
		fmt.Print(raw)
		return
	}
	out, err := formatHubPref([]byte(raw), args[0])
	if err != nil {
		die("%s 不是 JSON：%v", v.hubPrefsFile(), err)
	}
	fmt.Print(out)
}

func (v *vd) hubPrefsSet(assignments []string) {
	existed := strings.TrimSpace(v.try("[ -f "+v.hubPrefsFile()+" ] && echo yes")) == "yes"
	raw := ""
	if existed {
		raw = v.android("cat " + v.hubPrefsFile())
	}
	updated, keys, err := applyHubPrefsSet([]byte(raw), assignments)
	if err != nil {
		die("写中枢设置失败（%s）：%v", v.hubPrefsFile(), err)
	}
	hasBackup := strings.TrimSpace(v.try(fmt.Sprintf("{ [ -f %s ] || [ -f %s ]; } && echo yes", v.hubPrefsOrigFile(), v.hubPrefsAbsentFile()))) == "yes"
	if !hasBackup {
		if existed {
			v.android(fmt.Sprintf("cp %s %s", v.hubPrefsFile(), v.hubPrefsOrigFile()))
		} else {
			v.android("touch " + v.hubPrefsAbsentFile())
		}
	}
	v.writeHubPrefs(updated)
	fmt.Println("改了中枢设置 " + strings.Join(keys, "、"))
}

// prefsRestore 改回 prefs-set 与 hub-prefs-set 改过的设置，在 force-stop 之后调。
func (v *vd) prefsRestore() {
	orig := v.readOrig()
	text := v.try("cat " + v.prefsFile() + " 2>/dev/null")
	if strings.Contains(text, "</map>") {
		if changed := restorePrefs(text, orig); changed != text {
			v.writePrefs(changed)
			fmt.Println("设置改回测试前：" + strings.Join(slices.Sorted(maps.Keys(orig)), "、"))
		}
	}
	if strings.TrimSpace(v.try("[ -f "+v.hubPrefsOrigFile()+" ] && echo yes")) == "yes" {
		hubOrig := v.try("cat " + v.hubPrefsOrigFile() + " 2>/dev/null")
		v.writeHubPrefs([]byte(hubOrig))
	} else if strings.TrimSpace(v.try("[ -f "+v.hubPrefsAbsentFile()+" ] && echo yes")) == "yes" {
		v.try(fmt.Sprintf("am force-stop %[1]s; rm -f %[2]s; am force-stop %[1]s", v.pkg, v.hubPrefsFile()))
	}
	v.try("rm -f " + v.prefsOrigFile() + " " + v.hubPrefsOrigFile() + " " + v.hubPrefsAbsentFile())
}

func (v *vd) prefs(keys []string) {
	fmt.Print(v.try(fmt.Sprintf(`grep -E 'name="(%s)"' %s`, strings.Join(keys, "|"), v.prefsFile())))
}
