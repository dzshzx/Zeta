# Antigravity 切换账号磁盘缓存核实

目标：在实测确认后修补 Zeta 切换 Antigravity 账号时 `agy` 可能残留的上一账号缓存。

## 进度

- [ ] 经维护者同意后实测切换 Antigravity 账号并按需清理缓存（见「Antigravity 切号缓存核实」）

## Antigravity 切号缓存核实

- **现状**：Zeta 切换 Antigravity 账号只替换令牌文件 `antigravity-oauth-token`（`helper/accounts/slotstore/store.go` 的 `activateAccountLocked`），不经过 `agy` 自身切换流程。agy 1.5.21 启动时会复用磁盘缓存的账号信息，其之前修复的「切换账号后残留上一个账号授权范围与账号缓存」只覆盖 `agy` 自身切换路径。本机可见缓存 `~/.gemini/antigravity-cli/cache/onboarding.json` 只含两个布尔值、不按账号区分，授权范围（scope）存储位置尚未找到。目前仅通过读更新日志与代码推断，尚未实测。
- **做法**：经维护者同意后实测切换一次账号，重点核对三项：（1）`session/new` 返回的套餐名（`SaveCurrentPlan` 按令牌保存）是否为新账号的；（2）MCP 与插件的登录态是否沿用了上一账号；（3）切到未完成首次引导的新账号时是否跳过引导流程。若发现不一致，在切换账号时同步清理对应缓存。
- **验收**：形成实测结论；若需清理缓存，切号后上述三项均与新账号一致并通过单测。
