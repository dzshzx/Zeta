# 真机手动验证清单

本清单收录查实过的澎湃系统（HyperOS）与原生 Android 差异项（分层原则、新增条件与汇报流程见 `docs/testing.md`「测试分层」「完工标准」）。

- **复查时机**：手机系统升级后整份重新验证一遍。
- **怎么验**：只验证澎湃系统是否仍表现为预期行为、Zeta 能否正确应对，无需走完整个功能流程；涉及个人数据的项只看条数和是否报错，不查内容。

## 系统结束与拉起进程

### swipe-away
对话进行中（最好有远程主机上的对话在跑）从最近任务划掉 Zeta，等 10 秒 → 不再冒出 Zeta 的通知和超级岛。要读系统状态：`dumpsys activity exit-info com.dzshzx.zeta | head -40` 里最近一条是 `reason=13 (OTHER)`、`description=SwipeUpClean`；Zeta 诊断页的运行日志里有「上次是从最近任务划掉的：先不启动中枢」。再打开 Zeta，对话照常接回。

## 通知与超级岛

### island-waiting
用正式版（测试版这个渠道重要度低，岛不一定自己展开）。让 Zeta 执行一条要确认的命令或问一道单选题（前台期间不弹窗不响铃），然后上滑切到桌面 → 应用窗口直接上岛并展开，带「允许」「拒绝」或各个选项的按钮；点按钮后这一轮接着跑完。要读系统状态：`dumpsys notification --noredact | grep -A60 'pkg=com.dzshzx.zeta ' | grep -E 'id=1|miui.focus.pics|actions'`。

### notice-card
有对话在跑、Zeta 在前台时下拉通知栏 → Zeta 的常驻焦点卡片有图标和标题，不是空白，且顶部状态栏不出现重复胶囊（HyperOS 应用态）。要读系统状态：`dumpsys notification --noredact | grep -A20 'pkg=com.dzshzx.zeta ' | grep flags=` 里没有 `PROMOTED_ONGOING`。

### island-progress
让 Zeta 跑一条耗时几秒的命令（可带任务清单），期间在 Zeta 前台无顶部岛胶囊遮挡，上滑切到桌面 → 应用窗口直接收进超级岛胶囊（而非先缩回桌面图标再由通知转岛），岛上正常显示当前步骤（不退回普通通知）；从岛点回 Zeta 再上滑回桌面仍直接上岛；这一轮结束后前台服务通知撤掉，通知栏只留 1 条普通的「已完成」通知。

### capsule-island
让 Zeta 在后台屏幕上用手机工具，顶部出现胶囊时 → 同一个对话没有超级岛，前台服务退回普通保活通知；胶囊收起后超级岛回来。再把胶囊推到屏幕侧边停靠 → 超级岛回来、这一轮结束时有「已完成」通知；点停靠的小标记能展开，从它上面往里拖不会触发系统的返回手势。

## 默认助理与语音识别

### assistant-reboot
设 Zeta 为默认助理，重启手机，长按电源键 → 弹出的是 Zeta 的浮窗；系统设置 › 默认应用 › 数字助理仍是 Zeta；Zeta 诊断 › 数字助理里「系统语音识别」是本包、不标红，「长按电源键接管」是「已装上」。要读系统状态：`settings get secure assistant`、`settings get secure voice_interaction_service` 都指向 Zeta；`settings get secure voice_recognition_service` 为 `com.dzshzx.zeta/com.dzshzx.zeta.assistant.ZetaRecognitionService`（测试版是 `com.dzshzx.zeta.dev/…`）。

### voice-input
用手机自带的识别：在新对话里按住麦克风说一句，停 4–5 秒再说一句，松手 → 两句一起发出去；轻点麦克风说一句，点「完成」→ 文字进输入框；运行日志里没有「语音识别：…（数字）」这样的报错。

填过云端识别的密钥时，再在设置 › 语音输入里点「试一试」说一句中英混说的话 → 百炼边说边出字，说完文字完整。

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
