# 钩子保存数据安全与并发锁

目标：补齐 Claude Code 与 Antigravity 钩子编辑、重命名和并发写入时的数据完整性保护。

## 进度

- [ ] 钩子保存补齐多命令保留、重命名碰撞校验与并发保护（见「钩子保存数据安全与并发锁」）

## 钩子保存数据安全与并发锁

- **现状**：`helper/claudecfg/claudehooks.go` 的 `claudeSaveHook` 编辑已有钩子时用单命令整条替换 `origList[origIdx]`，会丢弃同匹配组第 2 条起的命令与额外字段，且 `Event#idx` 位置编号无版本校验、外部增删时易错位误改；`helper/claudecfg/agyhooks.go` 的 `agySaveHook` 重命名钩子时不检查目标名是否已存在，可能静默覆盖已有同名钩子；`helper/claudecfg/agysettings.go` 的 `mutateJSONMapFor` 缺少进程内互斥锁。
- **做法**：编辑 Claude 钩子时保留同组其余命令与未知字段，并在下标失效或版本不匹配时报错；重命名 Antigravity 钩子时校验原名存在且目标名不冲突；为钩子与 JSON 配置改写补上进程内互斥锁。
- **验收**：单元测试覆盖多命令与未知字段保留、外部修改后版本错配报错、同名重命名拒绝及并发改写不丢数据。
