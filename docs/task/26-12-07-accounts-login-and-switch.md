# Codex 远程设备码登录与 Antigravity 切号缓存核实

目标：补齐 Codex 远程 OAuth（`--device-auth`）设备码登录协议与三端弹窗，并在实测确认后修补 Antigravity 切换账号时可能残留的磁盘缓存。

## 进度

- [ ] 补齐 Codex 远程 OAuth（`--device-auth`）设备码登录协议与三端弹窗（见「Codex 远程设备码登录」）
- [ ] 实测核对切换 Antigravity 账号后 `agy` 是否使用新账号信息并清理残留缓存（见「Antigravity 切号缓存核实」）

## Codex 远程设备码登录

- **现状**：`helper/accounts/codex/login.go` 的 `defaultLoginCommand` 启动 `codex login --device-auth` 并在后台轮询授权，不从 `stdin` 读回调 URL；目前 `helper/clilogin/flow.go` 仅提取验证网址而丢弃一次性设备码，且 `helper/harnessdef/info.go` 标为 `code_or_url`，三端引导粘贴授权码无法完成 OAuth 登录（当前仅 `sk-` API Key 登录与本机已有登录态可用）。
- **做法**：实测确认 `codex login --device-auth` 的设备码输出格式与退出行为，扩展核心登录协议返回设备码并在后台等待轮询结束，三端登录弹窗同步支持展示设备码与打开验证链接。
- **验收**：单测覆盖设备码解析、轮询成功/失败/取消路径；三端登录弹窗可完整走通 Codex 设备码远程 OAuth 登录。

## Antigravity 切号缓存核实

- **现状**：Zeta 切换 Antigravity 账号只替换令牌文件 `antigravity-oauth-token`（`helper/accounts/slotstore/store.go` 的 `activateAccountLocked`），不经过 `agy` 自身切换流程。agy 1.5.21 启动时会复用磁盘缓存的账号信息，其之前修复的「切换账号后残留上一个账号授权范围与账号缓存」只覆盖 `agy` 自身切换路径。本机可见缓存 `~/.gemini/antigravity-cli/cache/onboarding.json` 只含两个布尔值、不按账号区分，授权范围（scope）存储位置尚未找到。目前仅通过读更新日志与代码推断，尚未实测。
- **做法**：经维护者同意后实测切换一次账号，重点核对三项：（1）`session/new` 返回的套餐名（`SaveCurrentPlan` 按令牌保存）是否为新账号的；（2）MCP 与插件的登录态是否沿用了上一账号；（3）切到未完成首次引导的新账号时是否跳过引导流程。若发现不一致，在切换账号时同步清理对应缓存。
- **验收**：形成实测结论；若需清理缓存，切号后上述三项均与新账号一致并通过单测。
