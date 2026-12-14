package tester

import (
	"bytes"
	"testing"
)

// fonts.conf 的 <dir> 由 notoDir 填入：模板里写死目录时，改了 notoDir 后字体检查查的目录与 fontconfig 扫的目录会悄悄不一致。
func TestConfScansNotoDir(t *testing.T) {
	if !bytes.Contains(confTemplate, []byte("<dir>@NOTO_DIR@</dir>")) {
		t.Fatalf("fonts.conf 的 <dir> 要写 @NOTO_DIR@，由 notoDir 填入：\n%s", confTemplate)
	}
	if conf := renderConf(); !bytes.Contains(conf, []byte("<dir>"+notoDir+"</dir>")) {
		t.Fatalf("没把 notoDir 填进 <dir>：\n%s", conf)
	}
}

func TestClosedWindowDropsBackgroundResult(t *testing.T) {
	tt := New(t, func() {}, 320, 200)
	tt.Close()
	if Post(tt, func() { t.Error("已关闭的窗口处理了后台结果") }) {
		t.Fatal("已关闭的窗口仍接受后台回调")
	}
}
