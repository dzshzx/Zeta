package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"
)

// 仓里登记的公钥读得出来：桌面版内置的那把与它相同由 windows/internal/update 的测试核对。
func TestRegisteredUpdateKey(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registeredUpdateKey(root); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateSigningKey(t *testing.T) {
	seed := base64.StdEncoding.EncodeToString(testUpdateKey.Seed())
	other := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, ed25519.SeedSize))
	cases := []struct{ name, value, want string }{
		{"unset", "", "没设"},
		{"not base64", "not base64!", "不是 32 字节种子"},
		{"too short", base64.StdEncoding.EncodeToString([]byte("short")), "不是 32 字节种子"},
		{"another key", other, "不是一对"},
	}
	for _, c := range cases {
		t.Setenv(updateKeyEnv, c.value)
		if _, err := updateSigningKey(testUpdatePub()); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	t.Setenv(updateKeyEnv, seed+"\n")
	if key, err := updateSigningKey(testUpdatePub()); err != nil || !key.Equal(testUpdateKey) {
		t.Errorf("the registered pair: %v", err)
	}
}
