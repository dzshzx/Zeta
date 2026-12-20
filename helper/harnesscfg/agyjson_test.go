package harnesscfg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/locales"
)

func assertInvalidJSONError(t *testing.T, err error, wantPath string) {
	t.Helper()
	if err == nil {
		t.Fatalf("期望返回 cfgSettingsInvalid 错误，实际为 nil")
	}
	var coded *locales.Error
	if !errors.As(err, &coded) || coded.Code() != "cfgSettingsInvalid" {
		t.Fatalf("期望 *locales.Error(cfgSettingsInvalid)，实际：%T %v", err, err)
	}
	zh := coded.In("zh-Hans")
	if !strings.Contains(zh, "不是有效的 JSON") || !strings.Contains(zh, wantPath) {
		t.Fatalf("中文报错不符合预期：%q（期望包含 %q 与「不是有效的 JSON」）", zh, wantPath)
	}
	en := coded.In("en")
	if !strings.Contains(en, "isn't valid JSON") || !strings.Contains(en, wantPath) {
		t.Fatalf("英文报错不符合预期：%q（期望包含 %q 与「isn't valid JSON」）", en, wantPath)
	}
}

func TestAgyInvalidJSONNotTouched(t *testing.T) {
	for _, content := range []string{"{broken", `["不是对象"]`} {
		home := t.TempDir()
		path := agyparse.SettingsPath(home)
		write(t, path, content)
		store := mustHarness(New(home), "agy")

		ctx := context.Background()
		_, err := store.ReadAgySettings(ctx)
		assertInvalidJSONError(t, err, "~/.gemini/antigravity-cli/settings.json")

		policy := "agent-decides"
		_, err = store.UpdateAgySettings(ctx, AgySettingsPatch{ArtifactReviewPolicy: &policy})
		assertInvalidJSONError(t, err, "~/.gemini/antigravity-cli/settings.json")

		if got := read(t, path); got != content {
			t.Errorf("%s：被改写成 %s", content, got)
		}
	}
}

func TestAgySidecarsAndHooksInvalidJSON(t *testing.T) {
	home := t.TempDir()
	store := mustHarness(New(home), "agy")

	write(t, agyGlobalConfigPath(home), "{broken")
	_, err := store.ListSidecars()
	assertInvalidJSONError(t, err, "~/.gemini/config/config.json")

	write(t, agyUserHooksPath(home), "{broken")
	_, err = store.ReadHooks("")
	assertInvalidJSONError(t, err, "~/.gemini/config/hooks.json")
}

func TestAgyNullJSONTreatedAsEmpty(t *testing.T) {
	home := t.TempDir()
	path := agyparse.SettingsPath(home)
	write(t, path, "null\n")
	policy := "agent-decides"
	got, err := mustHarness(New(home), "agy").UpdateAgySettings(context.Background(), AgySettingsPatch{ArtifactReviewPolicy: &policy})
	if err != nil || got.ArtifactReviewPolicy != policy {
		t.Fatalf("返回 %+v，err=%v", got, err)
	}
	raw, err := readJSONMap(path)
	if err != nil || raw["artifactReviewPolicy"] != policy {
		t.Fatalf("写回的：%v，err=%v", raw, err)
	}
}

func readJSONMap(path string) (map[string]any, error) { return readJSONMapFor(path, path) }

func TestMutateJSONMapRetriesOnConcurrentWrite(t *testing.T) {
	home := t.TempDir()
	store := mustHarness(New(home), "agy")
	path := filepath.Join(home, "cfg", "settings.json")
	calls := 0
	err := store.mutateJSONMap(store.fileEditor(path), func(m map[string]any) error {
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

func TestMutateJSONMapGivesUpOnPersistentConflict(t *testing.T) {
	home := t.TempDir()
	store := mustHarness(New(home), "agy")
	path := filepath.Join(home, "cfg", "settings.json")
	write(t, path, `{}`)
	calls := 0
	err := store.mutateJSONMap(store.fileEditor(path), func(m map[string]any) error {
		calls++
		write(t, path, `{"other":`+strconv.Itoa(calls)+`}`)
		m["mine"] = true
		return nil
	})
	var said *locales.Error
	if !errors.As(err, &said) || said.Msg.Key != "cfgSettingsBusy" || calls != 3 {
		t.Fatalf("err=%v，改了 %d 遍", err, calls)
	}
	if got := read(t, path); got != `{"other":3}` {
		t.Fatalf("别人最后写的被覆盖了：%s", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("留下了临时文件：%v", entries)
	}
}
