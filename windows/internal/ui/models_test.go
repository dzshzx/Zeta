package ui

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestDefaultModelUsesTheDevicesModels(t *testing.T) {
	f := newSettingsFixture(t)
	var mu sync.Mutex
	var modelReads int
	f.devices.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			switch c.Method {
			case "config.defaults.read":
				return json.RawMessage(`{"model":"gemini-4-neon","permissionMode":"default","toolPermission":"always-proceed","efforts":[],"effort":"high","compactWindow":0}`), nil
			case "config.models.read":
				mu.Lock()
				modelReads++
				mu.Unlock()
				return json.RawMessage(`{"relay":"","model":"gemini-4-neon","models":[` +
					`{"id":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},` +
					`{"id":"claude-sonnet-4-6","displayName":"Claude Sonnet 4.6","supportsEffort":false,"supportedEffortLevels":[]}` +
					`]}`), nil
			}
			return f.answer(c)
		})
	}
	f.withHosts(t, "box")
	f.tt.Resize(1280, 1600)
	f.click(t, "设置")
	f.clickButton(t, "box", 0)
	f.clickButton(t, "Antigravity", 0)
	f.until(t, "读到目录和默认模型", func() bool { return f.shows("Neon") })
	f.press(t, "默认模型")
	f.see(t, "Antigravity 内置默认", "Neon", "Sonnet 4.6")

	f.click(t, "常规")
	f.clickButton(t, "box", 0)
	f.clickButton(t, "Antigravity", 0)
	f.until(t, "复用缓存模型目录", func() bool { return f.shows("Neon") })
	mu.Lock()
	reads := modelReads
	mu.Unlock()
	if reads != 1 {
		t.Fatalf("重复进入工具页不应重拉未过期的模型目录：%d 次", reads)
	}
}

func TestDefaultModelWhenTheDeviceCannotReport(t *testing.T) {
	f := newSettingsFixture(t)
	f.devices.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			switch c.Method {
			case "config.defaults.read":
				return json.RawMessage(`{"model":"","permissionMode":"default","efforts":[],"effort":"","compactWindow":0}`), nil
			case "config.models.read":
				return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
			}
			return f.answer(c)
		})
	}
	f.withHosts(t, "box")
	f.tt.Resize(1280, 1600)
	f.click(t, "设置")
	f.clickButton(t, "box", 0)
	f.clickButton(t, "Antigravity", 0)
	f.until(t, "读到新对话默认、无模型目录", func() bool {
		return f.shows("Antigravity 内置默认") && !f.tt.HasText("正在读取该设备的模型清单。")
	})
}

func TestDefaultModelUsesActiveRelay(t *testing.T) {
	f := newSettingsFixture(t)
	var mu sync.Mutex
	var methods []string
	relayModel := "custom-a"
	f.devices.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			mu.Lock()
			methods = append(methods, c.Method)
			cur := relayModel
			mu.Unlock()
			switch c.Method {
			case "config.defaults.read":
				return json.RawMessage(`{"model":"` + cur + `","permissionMode":"default","efforts":[],"effort":"","compactWindow":0}`), nil
			case "config.defaults.setModel":
				mu.Lock()
				relayModel = c.Str("value")
				cur = relayModel
				mu.Unlock()
				return json.RawMessage(`{"model":"` + cur + `","permissionMode":"default","efforts":[],"effort":"","compactWindow":0}`), nil
			case "config.models.read":
				return json.RawMessage(`{"relay":"gw","model":"` + cur + `","models":[{"id":"custom-a","displayName":"Custom A"},{"id":"custom-b","displayName":"Custom B"}]}`), nil
			}
			return f.answer(c)
		})
	}
	f.withHosts(t, "box")
	f.tt.Resize(1280, 1600)
	f.click(t, "设置")
	f.clickButton(t, "box", 0)
	f.clickButton(t, "Codex", 0)
	f.until(t, "读到中转列表和默认模型", func() bool { return f.shows("Custom A") })
	f.press(t, "默认模型")
	f.see(t, "Custom B")
	f.notSee(t, "Codex 内置默认")
	f.click(t, "Custom B")
	f.until(t, "中转默认模型已更新", func() bool { return f.shows("Custom B") })
	mu.Lock()
	called := slices.Clone(methods)
	mu.Unlock()
	if slices.Contains(called, "conv.prepare") {
		t.Fatal("在用中转时不该启动对话进程探清单")
	}
}
