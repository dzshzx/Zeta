package codex

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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
	AccountID   string
	Email       string
	LastRefresh string
}

// CodexDir 返回家目录 home 下的 Codex CLI 配置目录（~/.codex）。
func CodexDir(home string) string {
	return filepath.Join(home, ".codex")
}

func authFilePath(home string) string {
	return filepath.Join(CodexDir(home), "auth.json")
}

// ReadAuthStatus 安全读取 ~/.codex/auth.json 的登录状态：仅判断键是否存在、认证模式与稳定账号标识，绝不保留或输出任何密钥或令牌原文。
func ReadAuthStatus(home string) AuthStatus {
	data, err := os.ReadFile(authFilePath(home))
	if err != nil {
		return AuthStatus{}
	}
	return ParseAuthStatus(data)
}

// ParseAuthStatus 从 auth.json 字节内容解析登录状态与稳定账号标识（OAuth 取 tokens.account_id，API Key 取密钥哈希，绝不保留密钥或令牌原文）。
func ParseAuthStatus(data []byte) AuthStatus {
	if len(bytes.TrimSpace(data)) == 0 {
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
	accountID := parseAccountID(mode, raw.Tokens, raw.APIKey)
	email := parseTokenEmail(mode, raw.Tokens)
	return AuthStatus{
		LoggedIn:    mode != AuthNone,
		Mode:        mode,
		HasAPIKey:   hasKey,
		HasTokens:   hasTokens,
		AccountID:   accountID,
		Email:       email,
		LastRefresh: strings.TrimSpace(raw.LastRefresh),
	}
}

func parseTokenEmail(mode AuthMode, rawTokens json.RawMessage) string {
	if mode != AuthChatGPT {
		return ""
	}
	var tokens struct {
		IDToken string `json:"id_token"`
	}
	if json.Unmarshal(rawTokens, &tokens) != nil {
		return ""
	}
	return parseJWTEmail(tokens.IDToken)
}

// parseJWTEmail 只读解码 JWT payload 中的 email 声明，不校验签名，也不保留或输出任何令牌原文。
func parseJWTEmail(token string) string {
	first := strings.IndexByte(token, '.')
	if first < 0 {
		return ""
	}
	rest := token[first+1:]
	second := strings.IndexByte(rest, '.')
	if second <= 0 {
		return ""
	}
	seg := strings.TrimRight(rest[:second], "=")
	payload, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		return ""
	}
	var claims struct {
		Email string `json:"email"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return ""
	}
	return strings.TrimSpace(claims.Email)
}

func parseAccountID(mode AuthMode, rawTokens, rawAPIKey json.RawMessage) string {
	switch mode {
	case AuthChatGPT:
		var tokens struct {
			AccountID string `json:"account_id"`
		}
		if json.Unmarshal(rawTokens, &tokens) == nil {
			return strings.TrimSpace(tokens.AccountID)
		}
	case AuthAPIKey:
		var key string
		if json.Unmarshal(rawAPIKey, &key) == nil {
			if key = strings.TrimSpace(key); key != "" {
				sum := sha256.Sum256([]byte(key))
				return "apikey:" + hex.EncodeToString(sum[:])
			}
		}
	}
	return ""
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
