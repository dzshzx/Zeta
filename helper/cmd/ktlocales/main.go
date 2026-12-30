// Command ktlocales 生成手机版的 Kotlin 取字代码（docs/i18n.md）：读 ARB 格式的文字表，每个键一个带类型的函数，
// 参数按 @键 的 placeholders 声明的类型（没声明的照 mygo 推断：复数、number 是 int，date、time 是 DateTime，别的是 String）。
// 两份文字表：核心的 helper/locales 生成 CoreStrings，手机版的 app/src/main/locales 生成 Strings，都写进 app 的
// com.dzshzx.zeta.i18n。手机版构建时由 Gradle 任务 :app:generateKtLocales 自动生成到
// app/build/generated/source/ktlocales/com/dzshzx/zeta/i18n/，生成文件不签入 Git。
//
// 用法：在仓根下 go run ./helper/cmd/ktlocales [-root 仓根] [-out 输出目录]（或在 helper/ 下 go run ./cmd/ktlocales）。
//
// 文字表对不对（消息能解析、英文的占位和复数、每句都有英文）由 mygo i18n check 核对，这里只读源语言（简体中文）那份的键、
// 说明和占位，消息解析不了时失败。
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/i18n"
)

const source = "zh-Hans"

type catalog struct {
	dir    string
	name   string // 打进包里的 Java 资源目录 locales/<name>/（app/build.gradle.kts 的 catalogResources）
	object string
	doc    string
}

const defaultOutDir = "app/src/main/kotlin/com/dzshzx/zeta/i18n"

var catalogs = []catalog{
	{
		dir: "helper/locales", name: "core", object: "CoreStrings",
		doc: "核心的文字表（helper/locales）：核心推来的种类码（提示条目的 code 等）按界面语言出的字。",
	},
	{
		dir: "app/src/main/locales", name: "app", object: "Strings",
		doc: "手机版界面的文字表（app/src/main/locales）。",
	},
}

func defaultRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	for {
		_, errMod := os.Stat(filepath.Join(dir, "go.mod"))
		stLoc, errLoc := os.Stat(filepath.Join(dir, "helper", "locales"))
		if errMod == nil && errLoc == nil && stLoc.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "."
		}
		dir = parent
	}
}

func main() {
	if err := runCLI(os.Args[1:], os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintf(os.Stderr, "ktlocales: %v\n", err)
		os.Exit(1)
	}
}

func runCLI(args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("ktlocales", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", defaultRoot(), "仓根")
	out := fs.String("out", "", "输出目录（未指定时默认写入 <root>/"+defaultOutDir+"）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("多余的位置参数：%s", strings.Join(fs.Args(), " "))
	}
	return run(*root, resolveOutDir(*root, *out))
}

func resolveOutDir(root, out string) string {
	if out != "" {
		return out
	}
	return filepath.Join(root, defaultOutDir)
}

func run(root, targetDir string) error {
	for _, c := range catalogs {
		if err := write(root, targetDir, c); err != nil {
			return fmt.Errorf("%s: %w", c.dir, err)
		}
	}
	return nil
}

func write(root, targetDir string, c catalog) error {
	data, err := os.ReadFile(filepath.Join(root, c.dir, source+".json"))
	if err != nil {
		return err
	}
	keys, err := parse(data)
	if err != nil {
		return err
	}
	out := filepath.Join(resolveOutDir(root, targetDir), c.object+".gen.kt")
	code := kotlin(c, keys)
	if old, err := os.ReadFile(out); err == nil && bytes.Equal(old, code) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, code, 0o644)
}

type key struct {
	name, message, description string
	params                     []param
}

type param struct{ name, typ string }

var arbTypes = map[string]string{
	"String":   "String",
	"int":      "Int",
	"double":   "Double",
	"num":      "Number",
	"DateTime": "java.util.Date",
	"Object":   "Any",
}

func parse(data []byte) ([]key, error) {
	names, values, err := orderedObject(data)
	if err != nil {
		return nil, err
	}
	var keys []key
	for _, name := range names {
		if strings.HasPrefix(name, "@") {
			continue
		}
		k := key{name: name}
		if err := json.Unmarshal(values[name], &k.message); err != nil {
			return nil, fmt.Errorf("%s 不是字符串：%v", name, err)
		}
		if err := k.readMeta(values["@"+name]); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, nil
}

func (k *key) readMeta(raw json.RawMessage) error {
	m, err := i18n.ParseMessage(k.message)
	if err != nil {
		return fmt.Errorf("%s 解析不了：%v", k.name, err)
	}
	var meta struct {
		Description  string          `json:"description"`
		Placeholders json.RawMessage `json:"placeholders"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &meta); err != nil {
			return fmt.Errorf("@%s：%v", k.name, err)
		}
	}
	k.description = meta.Description
	if len(meta.Placeholders) > 0 && string(meta.Placeholders) != "null" {
		names, values, err := orderedObject(meta.Placeholders)
		if err != nil {
			return fmt.Errorf("@%s.placeholders：%v", k.name, err)
		}
		for _, name := range names {
			var p struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(values[name], &p); err != nil {
				return fmt.Errorf("@%s.placeholders.%s：%v", k.name, name, err)
			}
			if _, ok := arbTypes[p.Type]; p.Type != "" && !ok {
				return fmt.Errorf("@%s.placeholders.%s：类型 %q 不是 String、int、double、num、DateTime、Object", k.name, name, p.Type)
			}
			k.params = append(k.params, param{name: name, typ: p.Type})
		}
	}
	for _, a := range m.Args() {
		i := slices.IndexFunc(k.params, func(p param) bool { return p.name == a.Name })
		if i < 0 {
			k.params = append(k.params, param{name: a.Name})
			i = len(k.params) - 1
		}
		if k.params[i].typ == "" {
			k.params[i].typ = inferType(a.Kind)
		}
	}
	return nil
}

// inferType 是没声明类型的参数的类型，同 mygo：复数、序数、number 是 int，date、time 是 DateTime，别的是 String。
func inferType(kind string) string {
	switch kind {
	case "plural", "selectordinal", "number":
		return "int"
	case "date", "time":
		return "DateTime"
	}
	return "String"
}

func orderedObject(data []byte) ([]string, map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, nil, errors.New("不是 JSON 对象")
	}
	var names []string
	values := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		name, _ := t.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		if _, dup := values[name]; dup {
			return nil, nil, fmt.Errorf("键 %s 出现了两次", name)
		}
		names = append(names, name)
		values[name] = v
	}
	if _, err := dec.Token(); err != nil {
		return nil, nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, nil, errors.New("对象后面还有内容")
	}
	return names, values, nil
}
