# Antigravity 切换账号磁盘缓存核实

目标：在实测确认后修补 Zeta 切换 Antigravity 账号时 `agy` 可能残留的上一账号缓存。

## 进度

- [x] 经维护者同意后实测切换 Antigravity 账号并按需清理缓存（见「Antigravity 切号缓存核实」）

## Antigravity 切号缓存核实

- **实测结论**：在隔离临时 `HOME` 中用两个 Google 账号（一为无资格/未完成引导账号，一为 Google AI Ultra 账号）经 Zeta `slotstore` 完整登录、建槽并往返切换测试三项核对点：
  1. `session/new` 套餐与配额：`agy` 每次进程启动都会基于活跃 `antigravity-oauth-token` 重新拉取模型列表、套餐层级与配额，且 `SaveCurrentPlan` 按令牌 SHA-256 指纹保存，切号往返均立即对齐新账号，未残留上一账号套餐或配额。
  2. 凭据作用域与扩展缓存：日志显示 `agy` 把扩展凭据存放在 `$XDG_CONFIG_HOME/antigravity/plugin-secrets.json`（不落进 `.gemini/antigravity-cli/`），并将用户作用域标记写在 `~/.config/antigravity/credential-user-scope`（或 `$XDG_CONFIG_HOME/antigravity/credential-user-scope`）、ACP 认证模式缓存写在 `~/.gemini/antigravity-cli/cache/acp-auth-state.json`；独立测试目录未配置第三方 MCP 或插件（两者列表均为空）。
  3. 首次引导缓存：`agy acp --process-per-session` 本身不受 `onboarding.json` 阻断；但将 `~/.gemini/antigravity-cli/cache/onboarding.json` 设为完成态后切回未完成引导账号，`agy` 不会按新账号重置该文件，交互启动会沿用完成标记；删除上述三个状态/缓存文件后 `agy acp --process-per-session` 与 `agy usage --json` 均能正常按当前令牌重新鉴权。
- **改动**：在 `helper/accounts/agy/agy.go` 注册 `onAuthChanged` 钩子，除清理模型目录缓存外，调用 `clearAccountCaches(home)` 在账号/中转切换、登录与退出时同步移除 `~/.gemini/antigravity-cli/cache/onboarding.json`、`~/.gemini/antigravity-cli/cache/acp-auth-state.json` 及受管配置目录下的 `credential-user-scope`（仅当传入家目录与当前 `HOME` 一致时附加清理 `$XDG_CONFIG_HOME/antigravity/credential-user-scope`），保留 `plugin-secrets.json` 与会话记录；在 `helper/accounts/agy/agy_test.go` 新增 `TestAuthChangesClearAccountCachesAndKeepSecrets` 覆盖四条认证变更路径与 `XDG_CONFIG_HOME` 边界。
- **验收**：`go test -race -count=1 ./helper/accounts/agy/...` 全数通过；在隔离临时 `HOME` 预置三项缓存及 `plugin-secrets.json` 对照文件后往返切号复测，目标缓存均被清理而凭据与会话文件保留，`session/new` 与 `agy usage --json` 均按目标账号正常返回。
