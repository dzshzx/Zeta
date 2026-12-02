package claudecfg

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// agy 那侧的 JSON 配置文件不是有效的 JSON 对象时报错，原样留着不覆盖。
func TestAgyInvalidJSONNotTouched(t *testing.T) {
	for _, content := range []string{"{broken", `["不是对象"]`} {
		home := t.TempDir()
		path := agySettingsPath(home)
		write(t, path, content)
		policy := "agent-decides"
		if _, err := New(home).ForHarness("agy").UpdateAgySettings(AgySettingsPatch{ArtifactReviewPolicy: &policy}); err == nil {
			t.Errorf("%s：应报错", content)
		}
		if got := read(t, path); got != content {
			t.Errorf("%s：被改写成 %s", content, got)
		}
	}
}

// 内容是 null 时当空对象，和读的时候一样。
func TestAgyNullJSONTreatedAsEmpty(t *testing.T) {
	home := t.TempDir()
	path := agySettingsPath(home)
	write(t, path, "null\n")
	policy := "agent-decides"
	got, err := New(home).ForHarness("agy").UpdateAgySettings(AgySettingsPatch{ArtifactReviewPolicy: &policy})
	if err != nil || got.ArtifactReviewPolicy != policy {
		t.Fatalf("返回 %+v，err=%v", got, err)
	}
	raw, err := readJSONMap(path)
	if err != nil || raw["artifactReviewPolicy"] != policy {
		t.Fatalf("写回的：%v，err=%v", raw, err)
	}
}

// 读出来到写回去之间别人改了文件：照新内容重做一遍，别人的改动和这次的都在。
func TestMutateJSONMapRetriesOnConcurrentWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	calls := 0
	err := mutateJSONMap(path, func(m map[string]any) error {
		calls++
		if calls == 1 {
			write(t, path, `{"other":"别人写的"}`)
		}
		m["mine"] = "这次写的"
		return nil
	})
	if err != nil || calls != 2 {
		t.Fatalf("err=%v，改了 %d 遍", err, calls)
	}
	raw, err := readJSONMap(path)
	if err != nil || raw["other"] != "别人写的" || raw["mine"] != "这次写的" {
		t.Fatalf("写回的：%v，err=%v", raw, err)
	}
}

// 一直有人在改：试几遍都对不上就放弃，报冲突，不覆盖别人最后写的。
func TestMutateJSONMapGivesUpOnPersistentConflict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	write(t, path, `{}`)
	calls := 0
	err := mutateJSONMap(path, func(m map[string]any) error {
		calls++
		write(t, path, `{"other":`+strconv.Itoa(calls)+`}`)
		m["mine"] = true
		return nil
	})
	if !errors.Is(err, ErrConflict) || calls != 3 {
		t.Fatalf("err=%v，改了 %d 遍", err, calls)
	}
	if got := read(t, path); got != `{"other":3}` {
		t.Fatalf("别人最后写的被覆盖了：%s", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("留下了临时文件：%v", entries)
	}
}
