# 真机手动验证清单

这里只放查实过澎湃系统（HyperOS）和原生 Android 行为不一样的四类：系统结束与拉起进程、通知与超级岛、默认助理与语音识别、小米自带应用与数据。模拟器上没有这些行为，测试也就不在手机上自动跑，由维护者在自己的手机上手动验。分层的规则见 `docs/testing.md`「测试分层」。

- **什么时候验**：改动碰到下面某一项对应的代码时，`tools/acceptance`（不带参数或 `--list`）会列出「要维护者在手机上手动验的项」，做完的人把这几项写进汇报，交维护者验；手机系统升级后整份过一遍。
- **对应关系**：哪些代码对应哪一项，写在 `tools/acceptance` 的 `manual_rules` 里。每一项的标识就是下面的三级标题，规则里引用的标识在这里找不到、或者这里的一项没有规则引用，`tools/acceptance` 都会报错。
- **怎么验**：只验「澎湃系统是不是仍然这样做、Zeta 是否应对得上」，不把整个功能流程走一遍。Zeta 自己的应对逻辑已经由单元测试模拟系统输入测过。涉及个人数据的项只看条数和有没有报错，不看内容。
- **新增一项的条件**：模拟器上测过、手机上却出了不一样的问题，查清是澎湃系统的行为差别（在提交说明里写明证据）。没查实的差别留在模拟器上测。

## 系统结束与拉起进程

### swipe-away
对话进行中（最好有远程主机上的对话在跑）从最近任务划掉 Zeta，等 10 秒 → 不再冒出 Zeta 的通知和超级岛。要读系统状态：`dumpsys activity exit-info com.dzshzx.zeta | head -40` 里最近一条是 `reason=13 (OTHER)`、`description=SwipeUpClean`；Zeta 诊断页的运行日志里有「上次是从最近任务划掉的：先不启动中枢」。再打开 Zeta，对话照常接回。

## 通知与超级岛

### island-waiting
用正式版（测试版这个渠道重要度低，岛不一定自己展开）。让 Claude 执行一条要确认的命令或问一道单选题，然后切到桌面 → 超级岛自己展开，带「允许」「拒绝」或各个选项的按钮；点按钮后这一轮接着跑完。要读系统状态：`dumpsys notification --noredact | grep -A60 'pkg=com.dzshzx.zeta ' | grep -E 'id=1|miui.focus.pics|actions'`。

### notice-card
有对话在跑、Zeta 在前台时下拉通知栏 → Zeta 的常驻卡片有图标和标题，不是空白。要读系统状态：`dumpsys notification --noredact | grep -A20 'pkg=com.dzshzx.zeta ' | grep flags=` 里没有 `PROMOTED_ONGOING`。

### island-progress
让 Claude 建一个 3 项的任务清单并逐项做完，期间切到桌面 → 超级岛上显示当前步骤和任务进度（不掉回普通通知），这一轮结束后前台服务通知撤掉，通知栏只留 1 条普通的「已完成」通知。

### capsule-island
让 Claude 在后台屏幕上用手机工具，顶部出现胶囊时 → 同一个对话没有超级岛，前台服务退回普通保活通知；胶囊收起后超级岛回来。

## 默认助理与语音识别

### assistant-reboot
设 Zeta 为默认助理，重启手机，长按电源键 → 弹出的是 Zeta 的浮窗；系统设置 › 默认应用 › 数字助理仍是 Zeta；Zeta 诊断 › 数字助理里「系统语音识别」是本包、不标红，「长按电源键接管」是「已装上」。要读系统状态：`settings get secure assistant`、`settings get secure voice_interaction_service` 都指向 Zeta；`settings get secure voice_recognition_service` 为 `com.dzshzx.zeta/com.dzshzx.zeta.assistant.ZetaRecognitionService`（测试版是 `com.dzshzx.zeta.dev/…`）。

### voice-input
在新对话里按住麦克风说一句，停 4–5 秒再说一句，松手 → 两句都进了输入框；运行日志里没有「语音识别：…（数字）」这样的报错。

## 小米自带应用与数据

### app-tools
让 Zeta 调 `app_tools`，再调 `app_tools`（app=com.miui.home），再调一个只读的 `app_tool` → 列出各应用和工具数，说明读得出，调用成功；`deskclock_add_alarm` 被拒并指向 `clock`。

### notes
让 Zeta 新建一条标题为「Zeta 测试」的便签、修改它、用 `search_personal`（notes）按标题查、再让 `edit_note` 删除它 → 前两步回「回读核对一致」，查得到编号，删除被拒「便签没有开放删除」。测完在便签应用里手动删掉这条。

### photo-content
让 Zeta 用 `search_personal`（photo_content）搜「猫」、一个图里出现的词、「市」，再用第一条的编号调 `view_media` → 各有结果、不报错，`view_media` 返回一张图。

### clipboard-chat-images
让 Zeta 用 `search_personal` 查 clipboard、wechat_images、qq_images（limit 5），各取一个微信、QQ 的编号调 `view_media` → 各列出条目、不报错；图是 image/jpeg（wxgf 原图会说「已转成 JPEG」）。

### personal-sources
让 Zeta 用 `search_personal` 查录音、文件、下载记录、健康数据 → 各回条数、不报错。健康数据要先在权限页授予健康权限。
