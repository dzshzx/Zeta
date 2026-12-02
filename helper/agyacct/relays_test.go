package agyacct

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/accounts"
)

func writeAgySettings(t *testing.T, home, content string) {
	t.Helper()
	p := agySettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readAgySettings(t *testing.T, home string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(agySettingsPath(home))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("settings.json 不是 JSON：%s", data)
	}
	return m
}

func saveRelays(t *testing.T, h *Host, relays ...accounts.RelayInput) {
	t.Helper()
	for _, r := range relays {
		r.BaseURL, r.Key, r.Create = "https://relay.example.com", "k-"+r.Name, true
		if err := h.SaveRelay(context.Background(), r); err != nil {
			t.Fatalf("SaveRelay %s: %v", r.Name, err)
		}
	}
}

func switchTo(t *testing.T, h *Host, name string) {
	t.Helper()
	if err := h.Switch(context.Background(), name); err != nil {
		t.Fatalf("Switch %s: %v", name, err)
	}
}

// 换到带模型的中转时改写 settings.json 的 model，中转之间换来换去也记着用户原来的；换回账号时放回用户原来的 model、
// 去掉 modelProvider，别的设置不动。不带模型的中转不碰 model。
func TestRelaySwitchRestoresUserModel(t *testing.T) {
	home, h := loggedInAsAgy(t)
	writeAgySettings(t, home, `{"model":"user-model","ui":{"theme":"dark"}}`)
	saveRelays(t, h,
		accounts.RelayInput{Name: "r1", Model: "gemini-2.5-pro"},
		accounts.RelayInput{Name: "r2", Model: "gemini-2.5-flash"},
		accounts.RelayInput{Name: "r3"})
	user := map[string]any{"model": "user-model", "ui": map[string]any{"theme": "dark"}}
	onRelay := func(model string) map[string]any {
		return map[string]any{"model": model, "modelProvider": "gemini", "ui": map[string]any{"theme": "dark"}}
	}
	for _, step := range []struct {
		to   string
		want map[string]any
	}{
		{"r1", onRelay("gemini-2.5-pro")},
		{"r2", onRelay("gemini-2.5-flash")},
		{"agy", user},
		{"r3", onRelay("user-model")},
		{"agy", user},
	} {
		switchTo(t, h, step.to)
		if got := readAgySettings(t, home); !reflect.DeepEqual(got, step.want) {
			t.Fatalf("换到 %s 后 settings.json：%v\nwant %v", step.to, got, step.want)
		}
	}
}

// 用户原来没设 model：换回账号时把中转写上的 model 去掉。
func TestRelaySwitchBackRemovesModelUserNeverSet(t *testing.T) {
	home, h := loggedInAsAgy(t)
	writeAgySettings(t, home, `{"ui":{"theme":"dark"}}`)
	saveRelays(t, h, accounts.RelayInput{Name: "r1", Model: "gemini-2.5-pro"})
	switchTo(t, h, "r1")
	switchTo(t, h, "agy")
	if got := readAgySettings(t, home); !reflect.DeepEqual(got, map[string]any{"ui": map[string]any{"theme": "dark"}}) {
		t.Fatalf("settings.json：%v", got)
	}
}
