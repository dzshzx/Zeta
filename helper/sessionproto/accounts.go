package sessionproto

// LoginSavedType 是推送 accounts.login_saved 的类型名。订阅用 accounts.watch，订阅时先补推各工具最近一次的。
const LoginSavedType = "accounts.login_saved"

// LoginSavedPush 是核心推给订阅了 accounts.watch 的客户端的一行：工具 Harness 最近一次收尾记下了新号的登录。
// 客户端看到自己开始的那次登录在这里，就知道登录已经完成，不必等用户贴码。
type LoginSavedPush struct {
	Type    string     `json:"type"`
	Harness string     `json:"harness"`
	Login   SavedLogin `json:"login"`
}

// SavedLogin 是一次收尾记下了新号的登录：ID 同 accounts.login_start 结果里的 id，Name 是记下的账号名。
type SavedLogin struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
