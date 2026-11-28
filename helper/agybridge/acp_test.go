package agybridge

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
)

func TestAgyVersionAtLeast(t *testing.T) {
	for _, c := range []struct {
		version string
		want    bool
	}{
		{"1.5.1", true},
		{"1.5.19", true},
		{"1.6.0", true},
		{"2.0.0-beta", true},
		{"agy version 1.5.19", true},
		{"1.5.0", false},
		{"1.4.99", false},
		{"0.9.9", false},
		{"1.5", false},
		{"", false},
	} {
		if got := agyVersionAtLeast(c.version, minAgyVersion); got != c.want {
			t.Errorf("agyVersionAtLeast(%q) = %v，应为 %v", c.version, got, c.want)
		}
	}
}

// fakeInitAgy 写一个只答 initialize 的假 agy：把收到的请求记进 req 文件，应答的 result 是 result。
func fakeInitAgy(t *testing.T, result string) (bin, req string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "fake-agy-init.sh")
	req = filepath.Join(dir, "init.json")
	script := `#!/usr/bin/env bash
IFS= read -r line
printf '%s\n' "$line" > ` + req + `
id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
printf '{"jsonrpc":"2.0","id":%s,"result":` + result + `}\n' "$id"
cat > /dev/null
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, req
}

func TestInitializeReportsZetaAndChecksVersion(t *testing.T) {
	for _, c := range []struct {
		name, result, code string
	}{
		{"够新", `{"protocolVersion":1,"agentInfo":{"name":"agy","version":"1.5.19"}}`, ""},
		{"太旧", `{"protocolVersion":1,"agentInfo":{"name":"agy","version":"1.5.0"}}`, "errAgyTooOld"},
		{"没报版本", `{"protocolVersion":1}`, "errAgyVersionUnknown"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin, req := fakeInitAgy(t, c.result)
			acp, err := startACP(bin, "", t.TempDir(), nil, "", false, io.Discard, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer acp.close()
			_, err = acp.initialize(map[string]any{"terminal": false})
			var le *locales.Error
			switch {
			case c.code == "" && err != nil:
				t.Fatalf("应握手成功，却出错：%v", err)
			case c.code != "" && (!errors.As(err, &le) || le.Code() != c.code):
				t.Fatalf("应出错 %s，实际：%v", c.code, err)
			}
			sent, err := os.ReadFile(req)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(sent), `"clientInfo":{"name":"Zeta"`) {
				t.Fatalf("握手没报 Zeta 的名字：%s", sent)
			}
		})
	}
}
