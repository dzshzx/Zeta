package diagbundle

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

func TestFileSubdir(t *testing.T) {
	for _, c := range []struct {
		f    coreapi.DiagFile
		want string
	}{
		{coreapi.DiagFile{Kind: coreapi.DiagRunning}, "running"},
		{coreapi.DiagFile{Kind: coreapi.DiagFinished}, "finished"},
		{coreapi.DiagFile{Kind: coreapi.DiagDebug}, "debug"},
		{coreapi.DiagFile{Kind: coreapi.DiagDebug, Harness: "claude"}, "claude-debug"},
		{coreapi.DiagFile{Kind: coreapi.DiagDebug, Harness: "agy"}, "agy-debug"},
		{coreapi.DiagFile{Kind: coreapi.DiagDebug, Harness: "a/b"}, "a_b-debug"},
		{coreapi.DiagFile{Kind: coreapi.DiagDebug, Harness: " . "}, "debug"},
	} {
		if got := fileSubdir(c.f); got != c.want {
			t.Errorf("fileSubdir(%+v) = %q，要 %q", c.f, got, c.want)
		}
	}
}

func TestUniqueDir(t *testing.T) {
	used := map[string]bool{}
	for _, c := range []struct{ name, want string }{
		{"box", "box"},
		{"box", "box (2)"},
		{`a/b:c*?"<>|`, "a_b_c______"},
		{" . ", "设备"},
		{"", "设备 (2)"},
	} {
		if got := uniqueDir(used, c.name); got != c.want {
			t.Errorf("uniqueDir(%q) = %q，要 %q", c.name, got, c.want)
		}
	}
}

func TestUTF16LE(t *testing.T) {
	if got := utf16le([]byte{0xFF, 0xFE, 'o', 0, 'k', 0, 0x3D, 0xD8, 0x00, 0xDE}, 0); got != "ok😀" {
		t.Errorf("从头读：%q", got)
	}
	if got := utf16le([]byte{0x00, 'o', 0, 0x3D, 0xD8}, 3); got != "o�" {
		t.Errorf("截断的：%q", got)
	}
}
