package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.QuotaSeverity
import com.dzshzx.zeta.core.QuotaView
import com.dzshzx.zeta.core.QuotaWindow
import com.dzshzx.zeta.core.RemoteImage
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.AnswerBlock
import com.dzshzx.zeta.ui.chat.AttachPathDialogs
import com.dzshzx.zeta.ui.chat.BarButton
import com.dzshzx.zeta.ui.chat.ChatImage
import com.dzshzx.zeta.ui.chat.EffortChip
import com.dzshzx.zeta.ui.chat.FileChip
import com.dzshzx.zeta.ui.chat.HostCpuButton
import com.dzshzx.zeta.ui.chat.NoticeRow
import com.dzshzx.zeta.ui.chat.PathAttach
import com.dzshzx.zeta.ui.chat.PermissionModeChip
import com.dzshzx.zeta.ui.chat.PermissionModes
import com.dzshzx.zeta.ui.chat.QuotaDialogSection
import com.dzshzx.zeta.ui.chat.UsageButton
import com.dzshzx.zeta.ui.chat.UsageDialog
import com.dzshzx.zeta.ui.chat.UserBubble
import com.dzshzx.zeta.ui.chat.WorkGroup
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.TypingIndicator
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 截图里思考强度按钮列的几档（同 Claude Code 工具描述的思考强度菜单）。 */
private val ShotEffortLevels = listOf("low", "medium", "high", "xhigh", "max")

/**
 * 聊天页里的部件单独画：消息气泡、通知、图片、附件标签、折叠的工作组和文件改动卡片、输入栏右边的用量控件、用量弹窗、 引用文件夹和路径的对话框。部件里的对话框和菜单要在 Miuix 的
 * Scaffold 里才显示，这里外面包一层。
 */
class ChatPartsShots : ShotTest() {
    @Composable
    private fun Host(content: @Composable ColumnScope.() -> Unit) {
        Scaffold(containerColor = MiuixTheme.colorScheme.surface) { padding ->
            Column(
                Modifier.fillMaxSize().padding(padding).verticalScroll(rememberScrollState()),
                content = content,
            )
        }
    }

    private fun ZetaRuntime.fakeQuota(backend: String = Backends.LOCAL) {
        accounts
            .quota(backend)
            .received(
                QuotaView(
                    plan = "Max",
                    windows =
                        listOf(
                            QuotaWindow("5 小时", "12%", 0.12, QuotaSeverity.Normal, "3 小时 20 分钟后重置"),
                            QuotaWindow(
                                "每周 · 全部模型",
                                "86%",
                                0.86,
                                QuotaSeverity.Warning,
                                "周六 01:00 重置",
                            ),
                        ),
                    footnote = "1 分钟前更新",
                    headline =
                        QuotaWindow("每周 · 全部模型", "86%", 0.86, QuotaSeverity.Warning, "周六 01:00 重置"),
                ),
            )
    }

    private val usage =
        UsageView(
            fraction = 214_300f / 400_000,
            level = ContextLevel.Warning,
            context = "214K / 400K · 53.6%",
            contextKnown = true,
            compactAt = "266K",
            compactPercent = 66,
            compactions = 1,
            model = "Opus 5.5",
            appliedEffort = "high",
            showTotals = true,
            showCacheRead = true,
            showCacheWrite = true,
            cacheHitRate = "97.3%",
            input = "1.5K",
            cacheRead = "395K",
            cacheWrite = "9.3K",
            output = "2K",
            cost = "≈$0.4878",
            earlier = true,
            turnCount = 2,
            turns =
                listOf(
                    UsageTurnView(
                        n = 2,
                        duration = "6 秒",
                        cost = "≈$0.0778",
                        detail = "输入 300 · 缓存读 190K (98.8%) · 缓存写 2.1K · 输出 1.1K",
                    ),
                    UsageTurnView(
                        n = 1,
                        duration = "18 秒",
                        cost = "$0.4100",
                        detail = "输入 1.2K · 缓存读 205K (95.6%) · 缓存写 7.2K · 输出 860",
                    ),
                ),
        )

    /** 用户消息（正在编辑的描边、附件）、回答、通知、图片占位、附件标签、打字中。 */
    @Test
    fun items() {
        Fixtures.readyRuntime(app)
        shoot("chat-parts-items") {
            Host {
                UserBubble(
                    UserItem(
                        "u1",
                        "把 README 里的构建命令改成 tools/gradle，顺便看看 CLAUDE.md",
                        files = listOf("/workspace/claude/zeta/README.md"),
                    ),
                    editing = true,
                    onEdit = {},
                    onDelete = {},
                    onSave = {},
                )
                AnswerBlock(
                    AnswerItem(
                        "a1",
                        "改好了：`README.md` 第 12 行换成了 `tools/gradle :app:assembleDebug`。",
                        streaming = false,
                    ),
                    cache = remember { StreamingMarkdownStateCache() },
                )
                NoticeRow(NoticeItem("n1", "已中断", error = false))
                NoticeRow(
                    NoticeItem(
                        "n2",
                        "Claude Code 退出了（code 1）：API Error: 529 overloaded",
                        error = true,
                    ),
                )
                Column(
                    Modifier.padding(horizontal = 20.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    ChatImage(RemoteImage("https://images.example.invalid/diagram.png"))
                    ChatImage(FileImage("/workspace/claude/zeta/missing.png"))
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        FileChip(name = "README.md")
                        FileChip(name = "app/src", folder = true)
                    }
                    TypingIndicator()
                }
            }
        }
    }

    /** 长按自己的消息弹出的菜单。 */
    @Test
    fun userMenu() {
        Fixtures.readyRuntime(app)
        shoot(
            "chat-parts-user-menu",
            prepare = {
                onNodeWithText("看看磁盘还剩多少", substring = true).performTouchInput { longClick() }
            },
        ) {
            Host {
                UserBubble(UserItem("u1", "看看磁盘还剩多少空间"), onEdit = {}, onDelete = {}, onSave = {})
            }
        }
    }

    /** 折叠着的工作组：摘要下面露出前三处文件改动，每处收成一行（文件名、改动方式、增删行数），多的提示展开。 */
    @Test
    fun workCollapsed() {
        Fixtures.readyRuntime(app)
        shoot("chat-parts-work") {
            Host { WorkGroup(WorkItem("w1", fileSteps)) }
        }
    }

    /** 同上，点了第一处的文件名：它的对比展开，别的还是一行。 */
    @Test
    fun workCollapsedCardOpen() {
        Fixtures.readyRuntime(app)
        shoot("chat-parts-work-open", prepare = { onNodeWithText("hello.sh").performClick() }) {
            Host { WorkGroup(WorkItem("w1", fileSteps)) }
        }
    }

    /** 同上，点开的是一处长改动：对比只露前几行，卡片末尾是「展开全部」那一行。 */
    @Test
    fun workCollapsedLongCardOpen() {
        Fixtures.readyRuntime(app)
        shoot(
            "chat-parts-work-long-open",
            prepare = { onNodeWithText("build.gradle.kts").performClick() },
        ) {
            Host { WorkGroup(WorkItem("w1", fileSteps)) }
        }
    }

    /** 展开的工作组里点开三步：思考的正文、命令的详情块、改文件的对比，都和标题行同宽（左缘对行首图标，右缘对箭头）。 */
    @Test
    fun workStepsOpen() {
        Fixtures.readyRuntime(app)
        shoot(
            "chat-parts-work-steps-open",
            prepare = {
                onNodeWithText("看看磁盘").performClick()
                onNodeWithText("写入 hello.sh").performClick()
                onNodeWithText(Strings.chatThinkingDoneIn(3)).performClick()
            },
        ) {
            Host { WorkGroup(WorkItem("w1", openSteps), expandedByDefault = true) }
        }
    }

    private val openSteps by lazy {
        listOf(
            ThinkingStep("t1", "先看看磁盘还剩多少，再决定**往哪个目录**写脚本。", running = false, seconds = 3),
            ToolStep(
                "b1",
                "Bash",
                buildJsonObject { put("command", "df -h /workspace") },
                ToolStatus.Success,
                "Filesystem  Size  Used Avail Use% Mounted on\n/dev/block  221G  140G   81G  64% /workspace",
                look = ToolLook("bash", "看看磁盘"),
            ),
            fileSteps.first(),
        )
    }

    /** 输入栏底栏的控件：权限模式按钮（没指定和五种模式各自的字母、颜色）；思考强度（默认、指定）； 用量按钮：上下文圆环，够用、快满、马上要压缩三档各一个颜色。 */
    @Test
    fun usageChips() {
        Fixtures.readyRuntime(app)
        shoot("chat-parts-chips") {
            Host {
                Row(Modifier.padding(16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    (listOf(null) + PermissionModes.map { it.first }).forEach {
                        PermissionModeChip(harness = Harnesses.CLAUDE, mode = it, onChange = {})
                    }
                }
                Row(
                    Modifier.padding(16.dp),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    EffortChip(
                        effort = null,
                        applied = "high",
                        allowed = ShotEffortLevels,
                        onChange = {},
                    )
                    EffortChip(
                        effort = "max",
                        applied = "max",
                        allowed = ShotEffortLevels,
                        onChange = {},
                    )
                }
                Row(
                    Modifier.padding(16.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    UsageButton(usage.copy(fraction = 120_000f / 400_000), onClick = {})
                    UsageButton(usage, onClick = {})
                    UsageButton(usage.copy(fraction = 260_000f / 400_000), onClick = {})
                }
                // 负载标识：闲、忙、满载（只放得下两位，写 99）；还不知道时不画，这一排里少一个
                Row(
                    Modifier.padding(16.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    HostCpuButton({ null }, onClick = {})
                    HostCpuButton({ HostCpu(7, 8) }, onClick = {})
                    HostCpuButton({ HostCpu(76, 8) }, onClick = {})
                    HostCpuButton({ HostCpu(100, 8) }, onClick = {})
                    UsageButton(usage, onClick = {})
                }
                // 底栏上真实的一排：附件、权限模式、思考强度、负载、上下文，图形一样大、都在圆的正中
                Row(
                    Modifier.padding(16.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    BarButton("添加附件", onClick = {}) {
                        Icon(ZetaIcons.Plus, contentDescription = null)
                    }
                    PermissionModeChip(harness = Harnesses.CLAUDE, mode = "auto", onChange = {})
                    EffortChip(
                        effort = "high",
                        applied = "high",
                        allowed = ShotEffortLevels,
                        onChange = {},
                    )
                    HostCpuButton({ HostCpu(23, 8) }, onClick = {})
                    UsageButton(usage.copy(fraction = 60_000f / 400_000), onClick = {})
                }
            }
        }
    }

    /** 点思考强度弹出的档位菜单。 */
    @Test
    fun effortMenu() {
        Fixtures.readyRuntime(app)
        shoot(
            "chat-parts-effort-menu",
            prepare = {
                onNode(hasContentDescription(Strings.chatEffort(), substring = true)).performClick()
            },
        ) {
            Host {
                Row(Modifier.padding(16.dp)) {
                    EffortChip(
                        effort = "xhigh",
                        applied = "xhigh",
                        allowed = ShotEffortLevels,
                        onChange = {},
                    )
                }
            }
        }
    }

    /** 用量弹窗：订阅额度、上下文、本对话累计、各轮。 */
    @Test
    fun usageDialog() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.fakeQuota()
        shoot("chat-parts-usage") {
            ProvideAppModules(runtime) {
                Host {
                    UsageDialog(
                        visible = true,
                        usage = usage,
                        canCompact = true,
                        onCompact = {},
                        onDismissRequest = {},
                        quota = { QuotaDialogSection(Backends.LOCAL, visible = true) },
                    )
                }
            }
        }
    }

    /** 用量弹窗（隐式缓存无 cacheWrite）：隐藏缓存写入、展示缓存率、单轮无缓存读不带率、0-token 轮次隐藏明细行。 */
    @Test
    fun usageDialogNoCacheWrite() {
        Fixtures.readyRuntime(app)
        val implicitCacheUsage =
            UsageView(
                fraction = 49_320f / 200_000,
                level = ContextLevel.Normal,
                context = "49.3K / 200K · 24.7%",
                contextKnown = true,
                model = "Gemini 3 Pro",
                showTotals = true,
                showCacheRead = true,
                showCacheWrite = false,
                cacheHitRate = "96.8%",
                input = "1.6K",
                cacheRead = "48K",
                output = "1.6K",
                cost = "—",
                turnCount = 3,
                turns =
                    listOf(
                        UsageTurnView(n = 3, duration = "1 秒", cost = "—", detail = ""),
                        UsageTurnView(
                            n = 2,
                            duration = "7 秒",
                            cost = "—",
                            detail = "输入 400 · 缓存读 48K (99.2%) · 输出 920",
                        ),
                        UsageTurnView(
                            n = 1,
                            duration = "4 秒",
                            cost = "—",
                            detail = "输入 1.2K · 缓存读 0 · 输出 640",
                        ),
                    ),
            )
        shoot("chat-parts-usage-no-cache-write") {
            Host {
                UsageDialog(
                    visible = true,
                    usage = implicitCacheUsage,
                    canCompact = true,
                    onCompact = {},
                    onDismissRequest = {},
                )
            }
        }
    }

    /** 引用文件夹：JVM 上没有 root，列不出子目录：只报打不开（不再说怎么共享），按钮是不能点的「引用」。 */
    @Test
    fun attachFolder() {
        val runtime = Fixtures.readyRuntime(app)
        // 列目录在后台线程上跑，等它的结果落到界面上
        shoot(
            "chat-parts-attach-folder",
            prepare = { waitForText(Strings.composerBrowseFailed()) },
        ) {
            ProvideAppModules(runtime) {
                Host {
                    val state = remember { PathAttach().apply { openFolder() } }
                    AttachPathDialogs(state, runtime.conversations.current, onAttach = {})
                }
            }
        }
    }

    /** 引用 Linux 路径：输入后去查，JVM 上进不了 Linux 环境，显示查不了。 */
    @Test
    fun attachPath() {
        val runtime = Fixtures.readyRuntime(app)
        shoot(
            "chat-parts-attach-path",
            prepare = {
                onNode(hasSetTextAction()).performTextInput("/workspace/claude/zeta/docs")
            },
        ) {
            ProvideAppModules(runtime) {
                Host {
                    val state = remember { PathAttach().apply { openPath() } }
                    AttachPathDialogs(state, runtime.conversations.current, onAttach = {})
                }
            }
        }
    }

    /** 等后台线程的结果显示出来：每轮时钟走一帧，5 秒内等不到就失败。 */
    private fun AndroidComposeTestRule<*, *>.waitForText(text: String, substring: Boolean = false) =
        awaitMain(5_000) {
            mainClock.advanceTimeByFrame()
            waitForIdle()
            onAllNodesWithText(text, substring = substring).fetchSemanticsNodes().isNotEmpty()
        }

    private val fileSteps =
        listOf(
            ToolStep(
                "e1",
                "Write",
                buildJsonObject {
                    put("file_path", "/workspace/claude/zeta/tools/hello.sh")
                    put("content", "#!/bin/sh\nset -eu\necho hello\n")
                },
                ToolStatus.Success,
                "File created successfully",
                look = ToolLook("edit", "写入 hello.sh"),
                diff =
                    FileDiff(
                        created = true,
                        hunks =
                            listOf(
                                DiffHunk(
                                    listOf("#!/bin/sh", "set -eu", "echo hello").mapIndexed {
                                        index,
                                        text ->
                                        DiffLine(DiffKind.Added, text, newLine = index + 1)
                                    },
                                ),
                            ),
                        path = "/workspace/claude/zeta/tools/hello.sh",
                        numbered = true,
                    ),
            ),
            ToolStep(
                "e2",
                "Edit",
                buildJsonObject {
                    put("file_path", "/workspace/claude/zeta/app/build.gradle.kts")
                    put("old_string", "x")
                    put("new_string", "y")
                },
                ToolStatus.Success,
                "The file has been updated.",
                look = ToolLook("edit", "编辑 build.gradle.kts"),
                diff =
                    FileDiff(
                        created = false,
                        path = "/workspace/claude/zeta/app/build.gradle.kts",
                        numbered = true,
                        hunks =
                            listOf(
                                DiffHunk(
                                    (1..9).map {
                                        DiffLine(
                                            DiffKind.Context,
                                            "    implementation(libs.dep$it)",
                                            40 + it,
                                            40 + it,
                                        )
                                    },
                                ),
                                DiffHunk(
                                    listOf(
                                        DiffLine(
                                            DiffKind.Removed,
                                            "    versionName = \"0.6.32\"",
                                            oldLine = 88,
                                        ),
                                        DiffLine(
                                            DiffKind.Added,
                                            "    versionName = \"0.6.33\"",
                                            newLine = 88,
                                        ),
                                        DiffLine(DiffKind.Context, "    versionCode = 63", 89, 89),
                                        DiffLine(DiffKind.Context, "}", 90, 90),
                                        DiffLine(DiffKind.Context, "", 91, 91),
                                    ),
                                ),
                            ),
                    ),
            ),
            ToolStep(
                "e3",
                "Edit",
                buildJsonObject {
                    put("file_path", "/workspace/claude/zeta/README.md")
                    put("old_string", "./gradlew :app:assembleDebug")
                    put("new_string", "tools/gradle :app:assembleDebug")
                    put("replace_all", true)
                },
                ToolStatus.Success,
                "The file has been updated.",
                look = ToolLook("edit", "编辑 README.md"),
                diff =
                    replacement(
                        "/workspace/claude/zeta/README.md",
                        "./gradlew :app:assembleDebug",
                        "tools/gradle :app:assembleDebug",
                        replaceAll = true,
                    ),
            ),
            ToolStep(
                "e4",
                "Edit",
                buildJsonObject {
                    put("file_path", "/workspace/claude/zeta/CLAUDE.md")
                    put("old_string", "a")
                    put("new_string", "b")
                },
                ToolStatus.Success,
                "The file has been updated.",
                look = ToolLook("edit", "编辑 CLAUDE.md"),
                diff = replacement("/workspace/claude/zeta/CLAUDE.md", "a", "b"),
            ),
        )

    /** 核心按新旧字符串对比出来的一处改动：行号只是两段文字里的，不显示。 */
    private fun replacement(path: String, old: String, new: String, replaceAll: Boolean = false) =
        FileDiff(
            created = false,
            hunks =
                listOf(
                    DiffHunk(
                        listOf(
                            DiffLine(DiffKind.Removed, old, oldLine = 1),
                            DiffLine(DiffKind.Added, new, newLine = 1),
                        ),
                    ),
                ),
            path = path,
            replaceAll = replaceAll,
        )
}
