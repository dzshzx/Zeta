package codex

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// AuthMode 表示 ~/.codex/auth.json 中的认证方式。
type AuthMode string

const (
	AuthNone    AuthMode = ""
	AuthChatGPT AuthMode = "chatgpt"
	AuthAPIKey  AuthMode = "apiKey"
)

// AuthStatus 是 ~/.codex/auth.json 的安全摘要（不含任何真实密钥或令牌值）。
type AuthStatus struct {
	LoggedIn    bool
	Mode        AuthMode
	HasAPIKey   bool
	HasTokens   bool
	LastRefresh string
}

// CodexDir 返回家目录 home 下的 Codex CLI 配置目录（~/.codex）。
func CodexDir(home string) string {
	return filepath.Join(home, ".codex")
}

func authFilePath(home string) string {
	return filepath.Join(CodexDir(home), "auth.json")
}

// ReadAuthStatus 安全读取 ~/.codex/auth.json 的登录状态：仅判断键是否存在与认证模式，绝不保留或输出任何密钥或令牌原文。
func ReadAuthStatus(home string) AuthStatus {
	data, err := os.ReadFile(authFilePath(home))
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return AuthStatus{}
	}
	var raw struct {
		AuthMode    string          `json:"auth_mode"`
		APIKey      json.RawMessage `json:"OPENAI_API_KEY"`
		Tokens      json.RawMessage `json:"tokens"`
		LastRefresh string          `json:"last_refresh"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return AuthStatus{}
	}
	hasKey := isNonEmptyJSONValue(raw.APIKey)
	hasTokens := isNonEmptyJSONValue(raw.Tokens)
	mode := parseAuthMode(raw.AuthMode, hasTokens, hasKey)
	return AuthStatus{
		LoggedIn:    mode != AuthNone,
		Mode:        mode,
		HasAPIKey:   hasKey,
		HasTokens:   hasTokens,
		LastRefresh: strings.TrimSpace(raw.LastRefresh),
	}
}

func parseAuthMode(raw string, hasTokens, hasKey bool) AuthMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "chatgpt", "oauth", "chatgpt_oauth":
		if hasTokens {
			return AuthChatGPT
		}
	case "apikey", "api_key", "api-key":
		if hasKey {
			return AuthAPIKey
		}
	}
	if hasTokens {
		return AuthChatGPT
	}
	if hasKey {
		return AuthAPIKey
	}
	return AuthNone
}

func isNonEmptyJSONValue(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false
	}
	if bytes.Equal(trimmed, []byte(`""`)) || bytes.Equal(trimmed, []byte("{}")) || bytes.Equal(trimmed, []byte("[]")) {
		return false
	}
	return true
}
