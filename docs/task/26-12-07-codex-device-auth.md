# Codex 远程设备码 OAuth 登录

目标：补齐 Codex 远程 OAuth（`--device-auth`）设备码登录协议与三端登录弹窗支持。

## 进度

- [ ] 补齐 Codex 远程 OAuth 设备码协议与三端弹窗（见「Codex 远程设备码登录」）

## Codex 远程设备码登录

- **现状**：`helper/accounts/codex/login.go` 的 `defaultLoginCommand` 启动 `codex login --device-auth` 并在后台轮询授权，不从 `stdin` 读回调 URL；目前 `helper/clilogin/flow.go` 仅提取验证网址而丢弃一次性设备码，且 `helper/harnessdef/info.go` 标为 `code_or_url`，三端引导粘贴授权码无法完成 OAuth 登录（当前仅 `sk-` API Key 登录与本机已有登录态可用）。
- **做法**：实测确认 `codex login --device-auth` 的设备码输出格式与退出行为，扩展核心登录协议返回设备码并在后台等待轮询结束，三端登录弹窗同步支持展示设备码与打开验证链接。
- **验收**：单元测试覆盖设备码解析、轮询成功/失败/取消路径；三端登录弹窗可完整走通 Codex 设备码远程 OAuth 登录。
