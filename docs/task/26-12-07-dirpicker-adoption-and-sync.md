# 远程目录选择器全面接入与竞态修正

目标：将启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录统一接入远程目录选择器，并消除 `dirpicker.set` 与 `dirpicker.go` 的竞态覆盖及 Android 同步失败不重发的问题。

## 进度

- [ ] 启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器（见「工作目录全面接入远程目录选择器」）
- [ ] 目录选择器 `dirpicker.set` 与 `dirpicker.go` 增加顺序隔离，并修正 Android 同步失败后不再重发（见「目录选择器顺序隔离与同步修正」）

## 工作目录全面接入远程目录选择器

- **现状**：两端已具备远程主机目录选择器，但启动项中的 `--add-dir` 仍为多行文本框，Android 定时任务和通知触发器的工作目录输入也尚未接入（两者已共用 `UnattendedRunGroup` 的 `cwdRow`）。
- **做法**：复用已有两端远程目录选择器，将启动项 `--add-dir` 改为路径列表加浏览添加；同步替换 Android `UnattendedRunGroup` 中的 `cwdRow` 入口以接入远程目录选择器。
- **验收**：两端启动项 `--add-dir` 可通过目录选择器浏览增删目录，Android 定时任务与通知触发器工作目录均通过选择器选填，相关单元测试通过。

## 目录选择器顺序隔离与同步修正

- **现状**：用户编辑路径栏后紧接着进入子目录时，慢到的 `dirpicker.set` 可能在 `hub/mobile/dirs.go` 执行 `dirpicker.go` 释放锁查远端期间覆写 `Input` 并置 `dirty=true`，导致 `ApplyList` 跳过更新路径栏；此外 Android `app/src/main/kotlin/com/dzshzx/zeta/ui/setup/RemoteDirPickerScreen.kt` 的 `markSyncing` 在发 RPC 前就推进了 `syncedShowHidden`，同步失败后不会重发。
- **做法**：为 `dirpicker.set` 带上基准状态序号（或将客户端 `dirpicker.set` 与 `dirpicker.go` 串行化），拒绝早于 `BeginLoad` 的旧 `set` 覆盖新目录路径栏；Android 侧改为仅在 `dirpicker.set` 成功后推进 `syncedShowHidden`。
- **验收**：单元测试覆盖慢到 `dirpicker.set` 不覆盖新目录路径栏，以及 Android `dirpicker.set` 失败后重试切换仍会重新发送。
