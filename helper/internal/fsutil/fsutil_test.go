package fsutil

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

func TestFixUTF8ReplacesMaximalSubparts(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"ok 中文":                 "ok 中文",
		"a\xe4\xb8b":            "a\ufffdb",
		"\xff\xfe":              "\ufffd\ufffd",
		"\xed\xa0\x80":          "\ufffd\ufffd\ufffd",
		"\xf0\x9f\x98":          "\ufffd",
		"\xf0\x9f\x98\x80":      "😀",
		"\xc0\xaf":              "\ufffd\ufffd",
		"x\xf4\x90\x80\x80y":    "x\ufffd\ufffd\ufffd\ufffdy",
		"\xe0\x9f\x80 \xc3\x28": "\ufffd\ufffd\ufffd \ufffd(",
	}
	for in, want := range cases {
		if got := string(FixUTF8([]byte(in))); got != want {
			t.Errorf("FixUTF8(%q) = %q, want %q", in, got, want)
		}
	}
	if got := FirstInvalidUTF8([]byte("中文\xe4\xb8")); got != 6 {
		t.Errorf("FirstInvalidUTF8 = %d", got)
	}
}

func TestSessionIDPatternVectors(t *testing.T) {
	t.Parallel()
	valid := []string{
		"12345678",                               // 最小长度 8
		"a1b2c3d4",                               // 字母+数字
		"0195f1a2-3b4c-7d8e-9f01-23456789abcd",   // UUID v7
		"550e8400-e29b-41d4-a716-446655440000",   // UUID v4
		"thread_01ABC-def_99",                    // 含下划线与连字符
		"A" + strings.Repeat("b0_-", 31) + "xyz", // 最大长度 128
	}
	for _, id := range valid {
		if !IsSessionID(id) {
			t.Errorf("IsSessionID(%q) (len=%d) = false, want true", id, len(id))
		}
	}

	invalid := []string{
		"",                             // 空串
		"1234567",                      // 长度 7（< 8）
		"A" + strings.Repeat("x", 128), // 长度 129（> 128）
		"-12345678",                    // 首字符连字符
		"_12345678",                    // 首字符下划线
		"../etc/passwd",                // 路径穿越 .. 与 /
		"abc..def123",                  // 含 ..
		"abc/def12345",                 // 含 /
		`abc\def12345`,                 // 含 \
		"abc:def12345",                 // 含 :
		"abc def12345",                 // 含空格
		"abc\tdef1234",                 // 含 tab
		"abc\ndef1234",                 // 含换行
		"abc\x00def12",                 // 含 NUL
		"会话编号1234",                     // 非 ASCII
		"abc.def12345",                 // 含点号
	}
	for _, id := range invalid {
		if IsSessionID(id) {
			t.Errorf("IsSessionID(%q) (len=%d) = true, want false", id, len(id))
		}
	}
}

func TestRuneHelpersCountCharacters(t *testing.T) {
	t.Parallel()
	s := strings.Repeat("长", MaxText+5)
	clipped := ClipText(s)
	if !strings.HasSuffix(clipped, TruncMark) || RuneLen(strings.TrimSuffix(clipped, TruncMark)) != MaxText {
		t.Errorf("ClipText kept %d characters", RuneLen(strings.TrimSuffix(clipped, TruncMark)))
	}
	if ClipText(strings.Repeat("长", MaxText)) != strings.Repeat("长", MaxText) {
		t.Error("ClipText cut a text of exactly MaxText characters")
	}
	if got := RunePrefix("中文abc", 3); got != "中文a" {
		t.Errorf("RunePrefix = %q", got)
	}
	if got := DropRunes("会话😀.jsonl", 6); got != "会话😀" {
		t.Errorf("DropRunes = %q", got)
	}
	if got := DropRunes("abc", 6); got != "" {
		t.Errorf("DropRunes short = %q", got)
	}
	if got := OneLine("  a \n b\t c  ", 3); got != "a b…" {
		t.Errorf("OneLine = %q", got)
	}
}

func TestAttachedNames(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"[Attached file: /home/u/a.txt]":         "a.txt",
		`[Attached folder: @"/srv/data/"]`:       "data",
		`[Attached file: @"/"]`:                  "/",
		`[Attached file: @"a"b"]`:                `a"b`,
		"[Attached folder: plain/dir///]":        "dir",
		"not [Attached file: x]":                 "",
		"[Attached file: x] trailing":            "",
		"[Attached thing: x]":                    "",
		`[Attached file: @"/a b/c d.txt"]`:       "c d.txt",
		"[Attached file: /tmp/x.txt]\nnext line": "",
	}
	for line, want := range cases {
		got, ok := AttachedName(line)
		if ok != (want != "") || got != want {
			t.Errorf("AttachedName(%q) = %q, %v", line, got, ok)
		}
	}
}

func TestParseJSONKeepsNumbersAndRejectsTrailingData(t *testing.T) {
	t.Parallel()
	v, ok := ParseObject([]byte(`{"a":1e6,"b":12345678901234567890,"c":1.50,"d":-0}` + "\r\n"))
	if !ok {
		t.Fatal("not parsed")
	}
	var buf bytes.Buffer
	o := NewEmitter(&buf)
	o.Out(v)
	o.Flush()
	for _, want := range []string{`"a":1e6`, `"b":12345678901234567890`, `"c":1.50`, `"d":-0`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("output %s lost %s", buf.String(), want)
		}
	}
	for _, bad := range []string{`{"a":1} x`, `{"a":1}{}`, `[1]`, ``, `{"a":NaN}`, "\ufeff{}"} {
		if _, ok := ParseObject([]byte(bad)); ok {
			t.Errorf("ParseObject(%q) accepted", bad)
		}
	}
	if m, ok := ParseObject([]byte(`{"t":"a` + "\xff" + `b"}`)); !ok || m["t"] != "a\ufffdb" {
		t.Errorf("invalid UTF-8 inside a string: %#v", m)
	}
	if m, ok := ParseObject([]byte(`{"s":"\ud800x"}`)); !ok || m["s"] != "\ufffdx" {
		t.Errorf("lone surrogate escape: %#v", m)
	}
	m, ok := ParseObject([]byte(`{"a":{"x":1},"a":{"y":2},"b":1,"b":"s"}`))
	if a := AsObj(m["a"]); !ok || len(a) != 1 || a["y"] == nil || m["b"] != "s" {
		t.Errorf("duplicate keys: %#v", m)
	}
}

func TestTruthyFollowsJSONEmptiness(t *testing.T) {
	t.Parallel()
	falsy := []any{nil, false, "", json.Number("0"), json.Number("-0.0"), json.Number("0e5"), []any{}, Obj{}}
	truthyList := []any{true, "x", json.Number("1e-3"), json.Number("1e400"), []any{nil}, Obj{"a": nil}}
	for _, v := range falsy {
		if Truthy(v) {
			t.Errorf("Truthy(%#v)", v)
		}
	}
	for _, v := range truthyList {
		if !Truthy(v) {
			t.Errorf("!Truthy(%#v)", v)
		}
	}
	if !SameValue(json.Number("1.0"), json.Number("1")) || SameValue("1", json.Number("1")) || !SameValue(nil, nil) {
		t.Error("SameValue")
	}
}

func TestSpacedJSONKeepsKeyOrder(t *testing.T) {
	t.Parallel()
	got, ok := SpacedJSON([]byte(`{"b":1,"a":{"z":[1,2.5,"x\"y\\z\u0001"],"y":null},"c":true,"d":"中文\t","e":[],"f":{}}`))
	want := `{"b": 1, "a": {"z": [1, 2.5, "x\"y\\z\u0001"], "y": null}, "c": true, "d": "中文\t", "e": [], "f": {}}`
	if !ok || got != want {
		t.Errorf("SpacedJSON = %s", got)
	}
	if q := string(AppendQuoted(nil, "a\"\\\n\r\t\b\f\x1f\u2028é")); q != `"a\"\\\n\r\t\b\f\u001f`+"\u2028é\"" {
		t.Errorf("AppendQuoted = %s", q)
	}
}

func TestRealPathResolvesLikeTheOldHelper(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	real := RealPath(dir)
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "a/b"), 0o755))
	must(os.Symlink("a/b", filepath.Join(dir, "rel")))
	must(os.Symlink(filepath.Join(dir, "a"), filepath.Join(dir, "abs")))
	must(os.Symlink("loop2", filepath.Join(dir, "loop1")))
	must(os.Symlink("loop1", filepath.Join(dir, "loop2")))
	cases := map[string]string{
		dir + "/rel/c":           real + "/a/b/c",
		dir + "/abs/b/../x":      real + "/a/x",
		dir + "/rel/../../a":     real + "/a",
		dir + "/missing/../a/./": real + "/a",
		dir + "/loop1/x":         real + "/loop1/x",
		dir + "//a///b":          real + "/a/b",
		"/../..":                 "/",
	}
	for in, want := range cases {
		if got := RealPath(in); got != want {
			t.Errorf("RealPath(%q) = %q, want %q", in, got, want)
		}
	}
	if NormPath("//a/./b/../c/") != "//a/c" || NormPath("///a") != "/a" || NormPath("/a/..") != "/" {
		t.Error("NormPath")
	}
}

func TestTextTruncationAndFirstLine(t *testing.T) {
	t.Parallel()
	if got := TruncateRunes("中文测试", 4); got != "中文测试" {
		t.Fatalf("TruncateRunes exact = %q", got)
	}
	if got := TruncateRunes("中文测试啊", 4); got != "中文测试…" {
		t.Fatalf("TruncateRunes clipped = %q", got)
	}
	if got, trunc := ClipPreview("abc", 3); got != "abc" || trunc {
		t.Fatalf("ClipPreview exact = (%q, %v)", got, trunc)
	}
	if got, trunc := ClipPreview("abcd", 3); got != "abc…" || !trunc {
		t.Fatalf("ClipPreview clipped = (%q, %v)", got, trunc)
	}
	if got, trunc := ClipPreview("abcd", 0); got != "abcd" || trunc {
		t.Fatalf("ClipPreview non-positive = (%q, %v)", got, trunc)
	}
	if got := FirstLine("  第一行 \n第二行\n第三行"); got != "第一行" {
		t.Fatalf("FirstLine = %q", got)
	}
}

func TestSafePathSegmentAndResolveContainedPath(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, "a\x00b"} {
		if IsSafePathSegment(bad) {
			t.Errorf("IsSafePathSegment(%q) = true, want false", bad)
		}
	}
	for _, ok := range []string{"abc-123", "msg.v1", "a..b"} {
		if !IsSafePathSegment(ok) {
			t.Errorf("IsSafePathSegment(%q) = false, want true", ok)
		}
	}

	root := t.TempDir()
	base := filepath.Join(root, "base")
	outside := filepath.Join(root, "outside.txt")
	inside := filepath.Join(base, "sub", "ok.txt")
	if err := os.MkdirAll(filepath.Dir(inside), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inside, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkOut := filepath.Join(base, "escape.txt")
	if err := os.Symlink(outside, linkOut); err != nil {
		t.Fatal(err)
	}

	got, err := ResolveContainedPath(base, inside)
	if err != nil || !strings.HasSuffix(got, filepath.Join("sub", "ok.txt")) {
		t.Fatalf("ResolveContainedPath(inside) = (%q, %v)", got, err)
	}
	if _, err := ResolveContainedPath(base, filepath.Join(base, "missing.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ResolveContainedPath(missing) err = %v, want os.ErrNotExist", err)
	}
	if _, err := ResolveContainedPath(base, linkOut); !errors.Is(err, ErrPathOutsideBase) {
		t.Fatalf("ResolveContainedPath(symlink escape) err = %v, want ErrPathOutsideBase", err)
	}
	if _, err := ResolveContainedPath(base, base); !errors.Is(err, ErrPathOutsideBase) {
		t.Fatalf("ResolveContainedPath(base itself) err = %v, want ErrPathOutsideBase", err)
	}
}

func TestLinkExecutableAndFallbackCopy(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	dstExe := filepath.Join(dir, "self-bin")
	if err := LinkExecutable(dstExe); err != nil {
		t.Fatalf("LinkExecutable: %v", err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	selfInfo, err := os.Stat(self)
	if err != nil {
		t.Fatal(err)
	}
	dstInfo, err := os.Stat(dstExe)
	if err != nil {
		t.Fatal(err)
	}
	if dstInfo.Size() != selfInfo.Size() || dstInfo.Mode().Perm()&0o111 == 0 {
		t.Fatalf("dstExe stat mismatch: size=%d (want %d), mode=%v", dstInfo.Size(), selfInfo.Size(), dstInfo.Mode())
	}

	src := filepath.Join(dir, "src-bin")
	if err := os.WriteFile(src, []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	srcInfo, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(dir, "linked-bin")
	if err := linkOrCopyExecutable(src, linked, os.Link); err != nil {
		t.Fatalf("linkOrCopyExecutable(os.Link): %v", err)
	}
	linkedInfo, err := os.Stat(linked)
	if err != nil || !os.SameFile(srcInfo, linkedInfo) {
		t.Fatalf("expected hardlink sharing inode: same=%v err=%v", os.SameFile(srcInfo, linkedInfo), err)
	}

	copied := filepath.Join(dir, "copied-bin")
	if err := linkOrCopyExecutable(src, copied, func(string, string) error { return syscall.EXDEV }); err != nil {
		t.Fatalf("linkOrCopyExecutable(EXDEV): %v", err)
	}
	copiedInfo, err := os.Stat(copied)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(srcInfo, copiedInfo) || copiedInfo.Mode().Perm() != 0o755 {
		t.Fatalf("expected independent 0755 copy: same=%v perm=%v", os.SameFile(srcInfo, copiedInfo), copiedInfo.Mode().Perm())
	}
	gotBytes, err := os.ReadFile(copied)
	if err != nil || string(gotBytes) != "#!/bin/sh\necho hi\n" {
		t.Fatalf("copied content = %q, err=%v", gotBytes, err)
	}
}

func TestClipBytesUTF8AndClipFullDetailSanitizeWithoutInflation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		in       string
		maxBytes int
		wantClip bool
	}{
		{"invalid fits after sanitize", "a\xffb", 10, false},
		{"invalid inflates past limit", "a\xffb\xffc", 6, true},
		{"single invalid byte smaller than replacement", "\xff", 2, true},
		{"valid multibyte boundary", "a\xf0\x9f\x98\x80", 4, true},
		{"continuation byte run", "a\x80\x80\x80\x80\x80", 4, true},
		{"invalid prefix longer than limit", "\xff\xfe\xfd\xfc\xfb", 4, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, trunc := ClipBytesUTF8(tc.in, tc.maxBytes)
			if !utf8.ValidString(got) {
				t.Fatalf("ClipBytesUTF8(%q, %d) produced invalid UTF-8: %q", tc.in, tc.maxBytes, got)
			}
			if tc.maxBytes > 0 && len(got) > tc.maxBytes {
				t.Fatalf("ClipBytesUTF8(%q, %d) inflated to %d bytes: %q", tc.in, tc.maxBytes, len(got), got)
			}
			if trunc != tc.wantClip {
				t.Fatalf("ClipBytesUTF8(%q, %d) trunc=%v, want %v (got=%q)", tc.in, tc.maxBytes, trunc, tc.wantClip, got)
			}

			gotFull, totalLines, totalBytes, truncFull := ClipFullDetail(tc.in, tc.maxBytes, 100)
			if !utf8.ValidString(gotFull) {
				t.Fatalf("ClipFullDetail(%q, %d) produced invalid UTF-8: %q", tc.in, tc.maxBytes, gotFull)
			}
			if tc.maxBytes > 0 && len(gotFull) > tc.maxBytes {
				t.Fatalf("ClipFullDetail(%q, %d) inflated to %d bytes: %q", tc.in, tc.maxBytes, len(gotFull), gotFull)
			}
			if totalBytes != len(tc.in) || totalLines != 1 || truncFull != tc.wantClip {
				t.Fatalf("ClipFullDetail(%q, %d) = (lines=%d bytes=%d trunc=%v)", tc.in, tc.maxBytes, totalLines, totalBytes, truncFull)
			}
		})
	}

	gotUnbounded, trunc := ClipBytesUTF8("ok\xffend", 0)
	if !utf8.ValidString(gotUnbounded) || trunc || gotUnbounded != "ok\uFFFDend" {
		t.Fatalf("unbounded ClipBytesUTF8 = (%q, %v)", gotUnbounded, trunc)
	}
}

func TestReadBoundedLine(t *testing.T) {
	t.Parallel()
	r := bufio.NewReaderSize(strings.NewReader("hello\nworld\r\nlast"), 16)
	line, err := ReadBoundedLine(r, 10)
	if err != nil || string(line) != "hello\n" {
		t.Fatalf("line1 = (%q, %v)", line, err)
	}
	line, err = ReadBoundedLine(r, 10)
	if err != nil || string(line) != "world\r\n" {
		t.Fatalf("line2 = (%q, %v)", line, err)
	}
	line, err = ReadBoundedLine(r, 10)
	if !errors.Is(err, io.EOF) || string(line) != "last" {
		t.Fatalf("last = (%q, %v)", line, err)
	}
	line, err = ReadBoundedLine(r, 10)
	if !errors.Is(err, io.EOF) || len(line) != 0 {
		t.Fatalf("eof = (%q, %v)", line, err)
	}

	// 跨多次 ReadSlice 缓冲累加，恰好等于上限成功，超出上限报错。
	exact := strings.Repeat("a", 31) + "\n"
	line, err = ReadBoundedLine(bufio.NewReaderSize(strings.NewReader(exact), 8), 32)
	if err != nil || string(line) != exact {
		t.Fatalf("exact = (len=%d, %v)", len(line), err)
	}
	if _, err := ReadBoundedLine(bufio.NewReaderSize(strings.NewReader(exact), 8), 31); err == nil {
		t.Fatal("expected error when line exceeds maxBytes")
	}
	// 无换行但超过上限也必须立即报错。
	if _, err := ReadBoundedLine(bufio.NewReaderSize(strings.NewReader(strings.Repeat("b", 40)), 8), 32); err == nil {
		t.Fatal("expected error for oversized unterminated line")
	}
	// maxBytes <= 0 时不限制长度。
	if line, err := ReadBoundedLine(bufio.NewReaderSize(strings.NewReader(exact), 8), 0); err != nil || string(line) != exact {
		t.Fatalf("unbounded = (len=%d, %v)", len(line), err)
	}
}

func TestIsLoopbackHostAndAddr(t *testing.T) {
	t.Parallel()
	loopbackHosts := []string{"localhost", "LOCALHOST", " Localhost ", "127.0.0.1", "127.0.0.2", "::1", "[::1]", " [::1] ", "0:0:0:0:0:0:0:1"}
	for _, h := range loopbackHosts {
		if !IsLoopbackHost(h) {
			t.Errorf("IsLoopbackHost(%q) = false, want true", h)
		}
	}
	nonLoopbackHosts := []string{"", "0.0.0.0", "192.168.1.1", "example.com", "localhost.localdomain", "[::1", "::1]", "[127.0.0.1]"}
	for _, h := range nonLoopbackHosts {
		if IsLoopbackHost(h) {
			t.Errorf("IsLoopbackHost(%q) = true, want false", h)
		}
	}
	loopbackAddrs := []string{"127.0.0.1:19877", "[::1]:19877", "localhost:80", " LOCALHOST:8080 "}
	for _, a := range loopbackAddrs {
		if !IsLoopbackAddr(a) {
			t.Errorf("IsLoopbackAddr(%q) = false, want true", a)
		}
	}
	nonLoopbackAddrs := []string{"", "127.0.0.1", "0.0.0.0:19877", "192.168.1.2:19877", "[::]:19877", "example.com:80"}
	for _, a := range nonLoopbackAddrs {
		if IsLoopbackAddr(a) {
			t.Errorf("IsLoopbackAddr(%q) = true, want false", a)
		}
	}
}

func TestReplaceEnv(t *testing.T) {
	t.Parallel()
	base := []string{"FOO=1", "foo=keep", "BAR=old", "BAR_OTHER=keep2", "BAZ=3"}
	got := ReplaceEnv(base, "FOO=2", "BAR=new", "NEW=4")
	want := []string{"foo=keep", "BAR_OTHER=keep2", "BAZ=3", "FOO=2", "BAR=new", "NEW=4"}
	if !slices.Equal(got, want) {
		t.Fatalf("ReplaceEnv = %v, want %v", got, want)
	}
	// 无覆盖时返回独立副本，不共享底层数组。
	dup := ReplaceEnv(base)
	dup[0] = "MUTATED=1"
	if base[0] != "FOO=1" {
		t.Fatalf("ReplaceEnv mutated base: %v", base)
	}
}

func TestSetProcessGroupKill(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix process group test")
	}
	SetProcessGroupKill(nil, time.Second) // nil 安全
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", "sleep 30 & wait")
	SetProcessGroupKill(cmd, 500*time.Millisecond)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setpgid || cmd.Cancel == nil || cmd.WaitDelay != 500*time.Millisecond {
		t.Fatalf("SetProcessGroupKill did not configure cmd properly")
	}
	// 未启动时调用 Cancel 应安全返回 nil。
	if err := cmd.Cancel(); err != nil {
		t.Fatalf("Cancel before start err = %v", err)
	}
	start := time.Now()
	_ = cmd.Run()
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("process group was not killed promptly: %v", elapsed)
	}
	// 进程退出后再调 Cancel 应忽略 ESRCH。
	if err := cmd.Cancel(); err != nil {
		t.Fatalf("Cancel after exit err = %v, want nil", err)
	}
}

func TestSetDetachedSessionKill(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix detached session test")
	}
	SetDetachedSessionKill(nil, time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", "sleep 30 & wait")
	SetDetachedSessionKill(cmd, 500*time.Millisecond)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid || cmd.Cancel == nil || cmd.WaitDelay != 500*time.Millisecond {
		t.Fatalf("SetDetachedSessionKill did not configure cmd properly")
	}
	if err := cmd.Cancel(); err != nil {
		t.Fatalf("Cancel before start err = %v", err)
	}
	start := time.Now()
	_ = cmd.Run()
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("detached session process group was not killed promptly: %v", elapsed)
	}
	if err := cmd.Cancel(); err != nil {
		t.Fatalf("Cancel after exit err = %v, want nil", err)
	}

	ttyCtx, ttyCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer ttyCancel()
	ttyCmd := exec.CommandContext(ttyCtx, "sh", "-c", ": </dev/tty")
	SetDetachedSessionKill(ttyCmd, 500*time.Millisecond)
	ttyStart := time.Now()
	err := ttyCmd.Run()
	if err == nil {
		t.Fatal("expected : </dev/tty to fail in detached session")
	}
	if elapsed := time.Since(ttyStart); elapsed > time.Second {
		t.Fatalf(": </dev/tty took too long: %v", elapsed)
	}
}

func TestReadRegularFileLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	// 正常文件：小于和恰好等于上限均可读取。
	small := filepath.Join(dir, "small.txt")
	if err := os.WriteFile(small, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadRegularFileLimit(small, 10)
	if err != nil || string(got) != "hello" {
		t.Fatalf("ReadRegularFileLimit(small, 10) = (%q, %v)", got, err)
	}
	got, err = ReadRegularFileLimit(small, 5)
	if err != nil || string(got) != "hello" {
		t.Fatalf("ReadRegularFileLimit(small, 5) = (%q, %v)", got, err)
	}

	// 超过上限拒绝读取并返回 ErrFileTooLarge。
	if _, err := ReadRegularFileLimit(small, 4); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("ReadRegularFileLimit(small, 4) err = %v, want ErrFileTooLarge", err)
	}

	// 空文件上限为 0 可读；负上限返回 os.ErrInvalid。
	empty := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadRegularFileLimit(empty, 0); err != nil || len(got) != 0 {
		t.Fatalf("ReadRegularFileLimit(empty, 0) = (%q, %v)", got, err)
	}
	if _, err := ReadRegularFileLimit(small, -1); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("ReadRegularFileLimit(small, -1) err = %v, want os.ErrInvalid", err)
	}

	// 不存在的文件返回 os.ErrNotExist。
	if _, err := ReadRegularFileLimit(filepath.Join(dir, "missing"), 64); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ReadRegularFileLimit(missing) err = %v, want os.ErrNotExist", err)
	}

	// 目录拒绝读取。
	if _, err := ReadRegularFileLimit(dir, 64); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("ReadRegularFileLimit(dir) err = %v, want os.ErrInvalid", err)
	}

	// 命名管道（FIFO）非阻塞立即拒绝。
	if runtime.GOOS != "windows" {
		fifo := filepath.Join(dir, "pipe")
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := ReadRegularFileLimit(fifo, 64)
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, os.ErrInvalid) {
				t.Fatalf("ReadRegularFileLimit(fifo) err = %v, want os.ErrInvalid", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("ReadRegularFileLimit(fifo) blocked")
		}
	}
}
