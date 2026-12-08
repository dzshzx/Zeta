# iOS 版

> 注：iOS 客户端目前仅存在代码，无任何可用性验证；开发与检查约定见 `AGENTS.md`「架构与产品红线」。

`ios/` 是基于 Swift + SwiftUI（iOS 27 SDK 原生组件，最低系统 iOS 27）的 iPhone 和 iPad 原生客户端，经 Zeta 自带的 SSH 直连远程 Linux 主机，覆盖多端共有的开发能力与灵动岛实时活动（多端职责分工见 `docs/architecture.md`，平台差异见文末「平台差异与限制」）。

## 结构

逻辑不在 Swift 里另写一份：和桌面版共用的 Go 中枢（仓根的 `hub/` 模块：中枢本身和它的 `chat`、`host`、`accounts`、`settings`）原样编进 App，Swift 只画界面。

```
hub/mobile/               Android 与 iOS 共用的移动端核心桥：起中枢、密钥认证与按方法名调用的 JSON 接口（下面「核心桥」），Go 测试在这里
hub/cmd/zeta-ios/         cgo 导出 ZetaStart、ZetaCall、ZetaFree，编成静态库（c-archive）
ios/project.yml           XcodeGen 的工程描述，构建时生成 Zeta.xcodeproj（不进 Git）
ios/scripts/core.sh       把核心编成真机、模拟器两份静态库，合成 ios/build/ZetaCore.xcframework
ios/scripts/build.sh      编核心、生成工程、交给 xcodebuild：ipa（不签名）、test（模拟器上的测试）、simulator（截图用）
ios/Zeta/Core/            Swift 一侧：Core（C 接口）、Models（JSON 的类型）、AppModel（界面读的状态）、KeyStore（钥匙串里的密钥）
ios/Zeta/Views/           SwiftUI 界面：会话列表与后台任务（Sidebar、Tasks）、聊天页（Chat）、输入栏（Composer）、设置（Settings）、Claude Code 配置（ClaudeConfig）
ios/ZetaActivity/         扩展：画灵动岛和锁屏上的实时活动（WidgetKit）
ios/Shared/               App 和扩展共用的：实时活动的定义 ZetaActivityAttributes
ios/ZetaTests/            模拟器上的冒烟测试：静态库链进来了、C 接口和 JSON 两头对得上
```

## 和别的客户端的约定

- 应用标识：版本管理沿用 `tools/version.sh` 与 `hub/appversion`；正式版为 Zeta（`com.dzshzx.zeta`），非干净 X.Y.Z 的构建为测试版 Zeta Dev（`com.dzshzx.zeta.dev`，橙色图标，在主机上使用 `zeta-dev` 包），两者可并存安装。
- 认证：Zeta 自己的一把 Ed25519 密钥，32 字节的种子存在钥匙串里（只在这台设备上、首次解锁后可读，不进备份），第一次打开时生成；公钥在设置「SSH 密钥」里查看、复制或分享，用户自己加进设备的 `~/.ssh/authorized_keys`。也可以导入多把自己的私钥（取名后粘贴或选文件，OpenSSH 或 PEM 格式，Ed25519、RSA、ECDSA，有密码时填上）：核心认得出才去掉密码返回 `key.import`，Swift 将元数据索引和每把私钥（`imported-key-<id>`）存进钥匙串，每次起核心后用 `key.load` 批量交回。添加设备和设备页支持按台选择登录密钥（自动 / Zeta 的密钥 / 已导入密钥）：选「自动」时依次尝试已导入密钥再尝试 Zeta 的密钥，试通后自动记住并绑定到该设备；删除密钥会断开正在使用它的直连并把相关设备改回「自动」。地址写成 `用户@主机[:端口]`，没有 `~/.ssh/config`。主机指纹在添加设备时记下，以后只认它。
- 设置存在 App 的 Application Support 下的 `Zeta/`，格式同桌面版（`hub/settings`）；Zeta 的运行日志在它的 `diag/` 下。
- 界面语言：系统首选语言是中文时简体中文，否则英文；Swift 一侧的字在 `ios/Zeta/Localizable.xcstrings`（源语言简体中文），核心说的话（出错、提示、工具结果）由 Go 按同一种语言出好再交过来。
- 圆角规范：`ios/Zeta/Views/ZetaCorner.swift` 统一定义语义档位 `ZetaCorner`（`micro` 4 / `control` 8 / `nested` 12 / `card` 16 / `surface` 20 / `panel` 24）与连续曲率封装 `.zetaRect(_:)`、`.zetaCapsule`，视图层不手写裸圆角或 `.circular`（由 `ShapeSourcesTest` 守卫）。

## 核心桥

Swift 经三个 C 函数调核心（`hub/cmd/zeta-ios`）：

- `ZetaStart(dir, seed, seedLen, lang, device, tz, changed)`：起核心，成功返回 NULL，否则是原因。`changed` 在状态有变化时调（在 Go 的线程上），Swift 攒 50 毫秒取一次 `state`。界面语言和设备 IANA 时区在这里设一次（进程里全局的）。
- `ZetaCall(method, params, n)`：参数和结果都是 JSON；出错时结果是 `{"error": "原因"}`。
- `ZetaFree(p)`：释放上面两个返回的字符串。

`ZetaCall` 调用的全部路由与状态增量协议与 Android 共用，完整注册见 `hub/mobile/routes.go`，主要共用路由与调度规则见 `docs/core.md`「移动端共用中枢（hub/mobile）」。中枢方法在 Go 侧单 goroutine 顺序执行，网络阻塞方法由 Swift 经 `AppModel.request` 在后台线程调用；读取类方法（如 `state.delta`）不触发 `changed` 回调。

## 聊天

聊天页位于 `ios/Zeta/Views/Chat/`，展示规则与交互逻辑由中枢统一提供（见 `docs/core.md`），SwiftUI 侧实现如下：

- Markdown：`MarkdownView` 按块拆分（标题、列表、引用、表格、代码块、公式、分隔线、图片），行内样式交由 `AttributedString(markdown:)`，每块为 `Equatable` 视图；当前 `MarkdownBlock.parse` 在 `body` 主线程执行。表格与代码块支持横向滚动，代码块支持复制。
- 公式（`Views/Chat/MathView.swift`）：经中枢 `math.source` 与 `math` 排版后，Swift 使用 Core Text 直接加载 `math.fonts` 返回的 KaTeX 字体（不注册到系统）绘制；未指定 `\color` 的公式渲染为模板图以跟随前景色。字号为块公式 17/16、行内 1.06 倍。
- 条目与图片：图片经 `image` 按 `cacheKey` 缓存加载；点图进入全屏查看器，支持缩放、拖动、双击复原、保存到相册与系统分享。
- 交互与面板：消息长按提供复制、收藏常用指令、改写、还原代码、删除、重新生成与分支；改写框上方列出原消息图片供按需移除。工具栏提供对话内查找与 MCP 底部弹层（`Views/Chat/McpPanel.swift`，OAuth 登录经 `openURL` 打开并在弹层内粘贴回调 URL）；滚动到顶部自动载入更早历史，离开底部显示回到底部按钮。

## 会话列表、后台任务与通知

- 会话列表（`Views/Sidebar/`）：固定分「置顶 / 对话」两组按全局手动顺序排列，支持右滑置顶、左滑归档/删除、长按菜单、List `EditMode` 多选批量操作与拖拽排序、`.searchable` 搜索，导出 Markdown 写入临时目录后经系统分享面板交出。
- 后台任务面板（`Views/Tasks/`）：展示后台对话与当前对话后台任务，聊天页输入栏上方挂载 `ChatTaskBar`；打开任务详情或子代理页时启动 `watch`，离开时停看。
- 通知（`Core/Notifier.swift`）：App 不在前台或当前打开的不是目标会话时，按会话编号 `zeta-<设备>/<会话>` 发送通知（新通知覆盖旧通知，请求处理后撤回）。当前聊天页的工具确认附带「允许」「拒绝」动作（「允许」需先解锁），后台静默响应并申请 `beginBackgroundTask`；事件同步派发至 `Notifier.onEvent`。

## 输入栏

界面位于 `ios/Zeta/Views/Composer/`，数据来自中枢 `conversations` 中前台对话（`foreground_conv_id`）的 `composer`（共享的草稿、模型菜单、斜杠命令、排队与用量规则见 `docs/core.md`）：

- 文本与光标：输入框文本由 Swift 托管，每次修改经 `composer.draft` 同步给中枢（光标按 UTF-16 计算）；中枢回写文本时递增 `rev`，界面据此刷新。草稿约每秒自动保存，切换对话或退后台时立即写入磁盘。
- 附件与拍照：通过 `PhotosPicker`（进程外选择，无需相册权限，HEIC 等格式先转 JPEG）、`fileImporter` 与 `UIImagePickerController`（需相机权限）写入 App 临时目录后交给 `composer.attach`。
- 工具与启动项：新对话开始前在输入栏上方展示工具胶囊与「启动项」按钮（`LaunchButton`）。

## 灵动岛与实时活动

每个进行中或等待确认的对话在灵动岛和锁屏上对应一条实时活动（ActivityKit Live Activity），点击通过 App 包名对应的 URL scheme 打开该会话，结束后显示完成态并于 8 秒后收起。

- 定义位于 `ios/Shared/ZetaActivity.swift`，由 `ios/Zeta/Core/LiveActivities.swift` 在每次状态更新时对账，视图在 `ios/ZetaActivity/`；文案由主 App 按语言本地化后传入扩展。
- 扩展包名为 App 包名加 `.activity`，构建脚本 `ios/scripts/build.sh` 通过 `ZETA_BUNDLE_ID` 控制主 App 包名。
- 启动时先清理上次运行遗留的实时活动。

## 设置与工具配置

设置页位于 `ios/Zeta/Views/Settings/`，工具配置页位于 `ios/Zeta/Views/ClaudeConfig/`（由 `AppModel.revision` 驱动刷新；配置读写与工具描述规则见 `docs/core.md`「工具描述」与「Claude Code 配置」）：

- 首页包含常规、设备列表、SSH 密钥管理、诊断与关于；界面语言在常规页跳转至系统设置中的应用语言项，外观跟随系统。
- 设备页支持切换「连接」开关、工作目录核对、登录密钥、默认工具，并进入各工具的账号与额度（OAuth 在 Safari 打开）和配置页；诊断包经系统分享面板导出。
- 工具配置由 `AppModel.harness(_:on:)` 与 `ios/Zeta/Core/Harnesses.swift` 数据驱动（仅图标通过 `HarnessIcon` 按名称映射），记忆与规则文件使用 `MarkdownView` 预览；Skill 支持从系统「文件」导入 ZIP（上限 45 MB）。

## 构建与测试

本机和本机 runner 都没有 macOS，iOS 版只在 GitHub 托管的 macOS 上编（`xcode-27` 镜像，挑其中版本最高的正式版 Xcode），共用步骤在 `.github/workflows/ios.yml`：

- `ios-ci.yml`：手动触发（`gh workflow run ios-ci.yml --ref <分支>`），执行 `build.sh test` 完成编译与模拟器测试。
- `ios-build.yml`：手动触发（`gh workflow run ios-build.yml --ref <分支>`），执行 `build.sh simulator ipa` 产出未签名 ipa 与中英文首屏截图 artifacts；在 `master` 上触发时额外发布预发布版本 `ios-dev-<提交号>`（见 `https://github.com/dzshzx/Zeta/releases?q=ios-dev&expanded=true`）。
- Go 侧改动在本机用 `go test ./hub/mobile` 验证（先跑 `hub/scripts/assets.sh`）；Swift 侧在本机过 `scripts/format.sh --lint`（SwiftLint `--strict` 与圈复杂度）；未签名 ipa 需使用个人开发者账号重签后装机。

## 平台差异与限制

- 通知快捷审批（「允许」「拒绝」）仅覆盖当前聊天页对话的工具确认；其他会话等待确认时点击通知回到 App 处理。
- App 退到后台后，SSH 连接、通知响应与灵动岛实时活动仅在系统授予的短暂后台时间（`beginBackgroundTask`）内保持更新（未接入 APNs 推送）；连接断开后实时活动停留在最后状态，通知快捷操作会提示打开 App 处理，回到前台后自动重连并同步状态。
