package com.dzshzx.zeta.shots

import android.graphics.PixelFormat
import android.media.ImageReader
import android.os.Handler
import android.os.HandlerThread
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ChatUsage
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ElicitField
import com.dzshzx.zeta.core.ElicitationRequest
import com.dzshzx.zeta.core.HandoffCard
import com.dzshzx.zeta.core.Occupant
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.Question
import com.dzshzx.zeta.core.QuestionOption
import com.dzshzx.zeta.core.QuotaSeverity
import com.dzshzx.zeta.core.QuotaView
import com.dzshzx.zeta.core.QuotaWindow
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.chat.permissionModeLabel
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.io.InputStream
import java.io.OutputStream
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 聊天页上的零件：顶栏和输入栏的菜单、查找栏、输入栏上方的几种条、确认与提问、空对话、环境没就绪、会话在别处运行。 */
class ChatScreenPartsShots : ShotTest() {
    @Test
    fun overflowMenu() {
        val runtime = chatRuntime()
        shoot(
            "chat-overflow-menu",
            prepare = { onNodeWithContentDescription(Strings.componentsMore()).performClick() },
        ) {
            Chat(runtime)
        }
    }

    @Test
    fun modelMenu() {
        val runtime = chatRuntime()
        runtime.conversations.current.core { it.copy(composerModel = Fixtures.composerModelMenu) }
        shoot("chat-model-menu", prepare = { onNodeWithText(TITLE).performClick() }) {
            Chat(runtime)
        }
    }

    @Test
    fun attachMenu() {
        val runtime = chatRuntime()
        shoot(
            "chat-attach-menu",
            prepare = { onNodeWithContentDescription(Strings.composerAttach()).performClick() },
        ) {
            Chat(runtime)
        }
    }

    @Test
    fun permissionModeMenu() {
        val runtime = chatRuntime()
        runtime.conversations.current.core { it.copy(modeLabel = "默认权限") }
        shoot(
            "chat-permission-menu",
            prepare = {
                onNodeWithContentDescription(Strings.composerPermissionMode("默认权限")).performClick()
            },
        ) {
            Chat(runtime)
        }
    }

    /** 在对话中查找：查找栏顶替输入栏，命中处高亮。 */
    @Test
    fun find() {
        val runtime = chatRuntime()
        shoot(
            "chat-find",
            prepare = {
                onNodeWithContentDescription(Strings.componentsMore()).performClick()
                settle()
                onNodeWithText(Strings.chatFindInChat()).performClick()
                settle()
                onNode(androidx.compose.ui.test.hasSetTextAction()).performTextInput("gradle")
            },
        ) {
            Chat(runtime)
        }
    }

    /** 进行中：任务清单（展开）和两条排队消息（展开）叠在输入栏上方，发送键换成停止。 */
    @Test
    fun strips() {
        val runtime = chatRuntime()
        val conversation = runtime.conversations.current
        conversation.core {
            it.copy(
                lastActivity = ShotNow,
                busy = true,
                todos = todos,
                queued =
                    listOf(
                        ConvMessage("q1", "顺便把 CLAUDE.md 里的构建命令也核对一遍"),
                        ConvMessage(
                            "q2",
                            "改完跑一下 tools/shots Chat",
                            files = listOf("/workspace/claude/zeta/README.md"),
                        ),
                    ),
            )
        }
        shoot(
            "chat-strips",
            prepare = {
                onNodeWithText(Strings.chatQueuedCount(2)).performClick()
                onNode(
                        hasContentDescription(
                            Strings.chatTodoA11y(
                                todos.done,
                                todos.total,
                                todos.current!!.activeFormSaid(),
                            ),
                        ),
                    )
                    .performClick()
            },
        ) {
            Chat(runtime)
        }
    }

    /**
     * 窄屏（约 375dp）上输入栏底栏最挤的时候：本周额度用了 95%、对话正在运行（发送键换成停止）、上下文用量已知（底栏有上下文圆环），
     * 权限是“自动判断”、思考是“超高”。底栏只有图标按钮，停止键要按原尺寸整个露在屏内。
     */
    @Test
    fun crowdedComposerBar() {
        val transport =
            InMemoryHubTransport().onCore("system.cpu") {
                buildJsonObject {
                    put("percent", 50)
                    put("cores", 8)
                }
            }
        val runtime =
            Fixtures.readyRuntime(app, transport = transport).also { it.showChat(TITLE, chat) }
        val now = ShotNow
        runtime.accounts
            .quota(Backends.LOCAL)
            .received(
                QuotaView(
                    plan = "Max",
                    windows =
                        listOf(
                            QuotaWindow("5 小时", 31, 0.31, QuotaSeverity.Normal, "3 小时后重置"),
                            QuotaWindow(
                                "每周 · 全部模型",
                                95,
                                0.95,
                                QuotaSeverity.Critical,
                                "周六 01:00 重置",
                            ),
                        ),
                    footnote = "1 分钟前更新",
                    headline =
                        QuotaWindow("每周 · 全部模型", 95, 0.95, QuotaSeverity.Critical, "周六 01:00 重置"),
                ),
            )
        val conversation = runtime.conversations.current
        conversation.core {
            it.copy(
                lastActivity = now,
                busy = true,
                mode = ConvMode(user = "auto", shown = "auto"),
                effort = "xhigh",
                // 核心算好的比例和档位：压缩点 26.6 万，过了它的八成要提醒
                usage =
                    ChatUsage(
                        contextTokens = 214_300,
                        contextWindow = 400_000,
                        autoCompact = true,
                        compactAt = 266_000,
                        fraction = 214_300f / 400_000,
                        compactFraction = 266_000f / 400_000,
                        level = ContextLevel.Warning,
                    ),
            )
        }
        shoot("chat-composer-crowded") { Chat(runtime) }

        val screen = compose.onRoot().getBoundsInRoot()
        val stop = compose.onNodeWithContentDescription(Strings.composerStop()).getBoundsInRoot()
        assertTrue("停止键被挤小了：宽 ${stop.width}", stop.width >= 35.5.dp)
        assertTrue(
            "停止键露出了屏幕：$stop，屏幕 $screen",
            stop.left >= screen.left && stop.right <= screen.right,
        )
        compose.onNodeWithContentDescription(Strings.composerContextUsagePercent(53)).assertExists()
        compose
            .onNodeWithContentDescription(
                Strings.composerPermissionMode(permissionModeLabel("auto")),
            )
            .assertExists()
    }

    /** 长对话向上翻离底部：输入栏右上方浮出与底栏圆钮同尺寸（36dp）的「回到底部」玻璃圆钮。 */
    @Test
    fun backToBottom() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("长对话", chatTurns("b", 0 until 8))
        shoot(
            "chat-back-to-bottom",
            prepare = {
                mainClock.autoAdvance = true
                try {
                    onAllNodes(hasScrollToIndexAction()).onFirst().performTouchInput { swipeDown() }
                } finally {
                    mainClock.autoAdvance = false
                }
            },
        ) {
            Chat(runtime)
        }
        val down =
            compose.onNodeWithContentDescription(Strings.chatScrollToBottom()).getBoundsInRoot()
        val attach =
            compose.onNodeWithContentDescription(Strings.composerAttach()).getBoundsInRoot()
        assertEquals("回到底部按钮宽度应与底栏圆钮一致", attach.width.value, down.width.value, 0.5f)
        assertEquals("回到底部按钮高度应与底栏圆钮一致", attach.height.value, down.height.value, 0.5f)
    }

    /** 这个对话开着后台屏幕：输入栏上方的缩略图条。 */
    @Test
    fun agentDisplay() {
        val runtime = chatRuntime()
        val phone = runtime.conversations.current.phone
        phone.slot.agentDisplay = fakeScreen()
        phone.slot.agentDisplayApp = "设置"
        shoot("chat-agent-display") { Chat(runtime) }
    }

    /** 点开后台屏幕条：全屏查看。 */
    @Test
    fun agentDisplayViewer() {
        val runtime = chatRuntime()
        val phone = runtime.conversations.current.phone
        phone.slot.agentDisplay = fakeScreen()
        phone.slot.agentDisplayApp = "设置"
        shoot(
            "chat-agent-display-viewer",
            target = isDialog(),
            prepare = { onNodeWithText(Strings.chatAgentDisplay()).performClick() },
        ) {
            Chat(runtime)
        }
    }

    /** 批准一次工具调用：Claude Code 给了“以后不再问”的建议，还说明了为什么要问。 */
    @Test
    fun permission() {
        val runtime = chatRuntimeWithToolDetail()
        runtime.conversations.current.showPrompts(
            listOf(
                PermissionRequest(
                    "r1",
                    "Bash",
                    buildJsonObject {
                        put("command", "tools/gradle :app:assembleDebug")
                        put("description", "构建 debug 包")
                    },
                    suggestionLines = listOf("允许 Bash(tools/gradle:*)"),
                    look = ToolLook("terminal", "构建 debug 包"),
                ),
            ),
        )
        shoot("chat-permission") { Chat(runtime) }
    }

    /** 说明很长（几十行）时说明跟着内容一起滚动，按钮栏仍在屏幕里、点得到。 */
    @Test
    fun permissionLongReason() {
        val runtime = chatRuntimeWithToolDetail()
        runtime.conversations.current.showPrompts(
            listOf(
                PermissionRequest(
                    "r1",
                    "Bash",
                    buildJsonObject {
                        put("command", "uname -a")
                        put("description", "看系统信息")
                    },
                    reason = (1..60).joinToString("\n") { "echo \"=== 第 $it 段 ===\"" },
                    look = ToolLook("terminal", "看系统信息"),
                ),
            ),
        )
        shoot(
            "chat-permission-long-reason",
            prepare = { onNodeWithText(Strings.composerAllow()).assertIsDisplayed() },
        ) {
            Chat(runtime)
        }
    }

    /** 命令和说明都很长：命令块自己限高、双向滚动，整块内容交给对话框滚动，按钮栏仍在屏幕里。 */
    @Test
    fun permissionLongCommand() {
        val runtime = chatRuntimeWithToolDetail()
        runtime.conversations.current.showPrompts(
            listOf(
                PermissionRequest(
                    "r1",
                    "Bash",
                    buildJsonObject {
                        put(
                            "command",
                            (1..80).joinToString("\n") {
                                "echo \"第 $it 行：" + "很长的参数".repeat(8) + "\""
                            },
                        )
                        put("description", "跑一段很长的脚本")
                    },
                    reason = (1..20).joinToString("\n") { "第 $it 条理由" },
                    suggestionLines = (1..6).map { "允许 Bash(echo $it:*)" },
                    look = ToolLook("terminal", "跑一段很长的脚本"),
                ),
            ),
        )
        shoot(
            "chat-permission-long-command",
            prepare = { onNodeWithText(Strings.composerAllow()).assertIsDisplayed() },
        ) {
            Chat(runtime)
        }
    }

    /** 计划审批：计划正文，批准后用哪种模式，不批准时写要改什么。 */
    @Test
    fun plan() {
        val runtime = chatRuntimeWithToolDetail()
        runtime.conversations.current.showPrompts(
            listOf(
                PermissionRequest(
                    "p1",
                    "ExitPlanMode",
                    buildJsonObject {
                        put("plan", "# 改构建命令\n\n1. 改 README\n2. 改 CLAUDE.md\n3. 跑一遍检查")
                    },
                    isPlan = true,
                    look = ToolLook("checklist", "提交计划"),
                ),
            ),
        )
        shoot("chat-plan") { Chat(runtime) }
    }

    /** Claude 提问：选了一个带预览的选项，可以写备注；最后一行是自己写。 */
    @Test
    fun question() {
        val runtime = chatRuntime()
        runtime.conversations.current.showPrompts(listOf(sampleQuestion()))
        shoot("chat-question", prepare = { onNodeWithText("一起改").performClick() }) { Chat(runtime) }
    }

    /** 提问卡片收起到底部输入框位置：聊天正文完整可滑动，底部只留待回应收起条。 */
    @Test
    fun questionMinimized() {
        val runtime = chatRuntime()
        runtime.conversations.current.showPrompts(listOf(sampleQuestion()))
        shoot(
            "chat-question-minimized",
            prepare = {
                onNodeWithText("一起改").performClick()
                settle()
                onNodeWithContentDescription(Strings.promptMinimize()).performClick()
            },
        ) {
            Chat(runtime)
        }
    }

    private fun sampleQuestion(): PermissionRequest =
        PermissionRequest(
            "r2",
            "AskUserQuestion",
            buildJsonObject {},
            listOf(
                Question(
                    "CLAUDE.md 里的构建命令要一起改吗？",
                    "构建命令",
                    listOf(
                        QuestionOption(
                            "一起改",
                            "两处保持一致",
                            preview = "tools/gradle :app:assembleDebug",
                        ),
                        QuestionOption("先不改", "只改 README"),
                    ),
                    multiSelect = false,
                    takesNotes = true,
                ),
            ),
        )

    /** Antigravity 多题长选项问答：刚打开（未选态）。 */
    @Test
    fun questionMultiUnanswered() {
        val runtime = chatRuntime()
        runtime.conversations.current.showPrompts(listOf(sampleMultiLongQuestion()))
        shoot("chat-question-multi-unanswered") { Chat(runtime) }
    }

    /** Antigravity 多题长选项问答：第 1 题选中推荐项后，步骤条打勾、「下一题」亮起。 */
    @Test
    fun questionMultiSelected() {
        val runtime = chatRuntime()
        runtime.conversations.current.showPrompts(listOf(sampleMultiLongQuestion()))
        shoot(
            "chat-question-multi-selected",
            prepare = {
                onNodeWithText("下沉共享握手原语、不强揉迁移 DTO", substring = true).performClick()
            },
        ) {
            Chat(runtime)
        }
    }

    /** Antigravity 多题长选项问答：点选卡片内「其他」展开自定义输入框。 */
    @Test
    fun questionMultiOtherExpanded() {
        val runtime = chatRuntime()
        runtime.conversations.current.showPrompts(listOf(sampleMultiLongQuestion()))
        shoot(
            "chat-question-multi-other",
            prepare = {
                onNodeWithText(Strings.composerQuestionOther()).performClick()
            },
        ) {
            Chat(runtime)
        }
    }

    /** Antigravity 多题长选项问答：切到第 2 题且全部答完，「确定」亮起可提交。 */
    @Test
    fun questionMultiReadyToSubmit() {
        val runtime = chatRuntime()
        runtime.conversations.current.showPrompts(listOf(sampleMultiLongQuestion()))
        shoot(
            "chat-question-multi-ready",
            prepare = {
                onNodeWithText("下沉共享握手原语、不强揉迁移 DTO", substring = true).performClick()
                settle()
                onNodeWithText(Strings.composerQuestionNext()).performClick()
                settle()
                onNodeWithText("聚焦 Go 核心收口、UI 独立交付", substring = true).performClick()
            },
        ) {
            Chat(runtime)
        }
    }

    /** Claude Code 多题问答：带 header 短标签与可多选提示。 */
    @Test
    fun questionClaudeMulti() {
        val runtime = chatRuntime()
        runtime.conversations.current.showPrompts(
            listOf(
                PermissionRequest(
                    "r-claude-multi",
                    "AskUserQuestion",
                    buildJsonObject {},
                    listOf(
                        Question(
                            question = "需要同步修改哪些客户端的构建说明？",
                            header = "影响范围",
                            options =
                                listOf(
                                    QuestionOption(
                                        "Android 端",
                                        "更新 README.md 与 CLAUDE.md",
                                        recommended = true,
                                    ),
                                    QuestionOption("Windows 桌面端", "同步构建与发版步骤"),
                                    QuestionOption("iOS 端", "仅更新源码注释与 SwiftLint 配置"),
                                ),
                            multiSelect = true,
                        ),
                        Question(
                            question = "校验脚本失败时如何处理？",
                            header = "失败策略",
                            options =
                                listOf(
                                    QuestionOption("直接阻断合入", "默认行为，防止带病进主干", recommended = true),
                                    QuestionOption("仅输出告警", "允许继续推进但记录在日志中"),
                                ),
                            multiSelect = false,
                        ),
                    ),
                ),
            ),
        )
        shoot("chat-question-claude-multi") { Chat(runtime) }
    }

    private fun sampleMultiLongQuestion(): PermissionRequest =
        PermissionRequest(
            "r-multi",
            "ask_question",
            buildJsonObject {},
            listOf(
                Question(
                    question = "探测路径收口边界：Debian 多候选外部私钥迁移（direct.go）要不要与三端常规探测强行合并为同一个结果结构？",
                    header = "",
                    options =
                        listOf(
                            QuestionOption(
                                label =
                                    "(Recommended) 下沉共享握手原语、不强揉迁移 DTO：在 client/sshlink 下沉通用的「仅握手取指纹」与「带预期 HostKey 认证探测」原语，在 hub/mobile 合并重复的 Probed 与 DeviceCheck；Debian 外部私钥迁移（ProbeWithCandidates）复用底层握手与信任校验，但保留其独立的迁移/口令返回结构，与 TODO L74 保持一致",
                                description = "",
                                title = "下沉共享握手原语、不强揉迁移 DTO",
                                detail =
                                    "在 client/sshlink 下沉通用的「仅握手取指纹」与「带预期 HostKey 认证探测」原语，在 hub/mobile 合并重复的 Probed 与 DeviceCheck；Debian 外部私钥迁移（ProbeWithCandidates）复用底层握手与信任校验，但保留其独立的迁移/口令返回结构，与 TODO L74 保持一致",
                                recommended = true,
                            ),
                            QuestionOption(
                                label =
                                    "彻底合并 ProbeWithKey 与 ProbeWithCandidates 为单一探测入口，三端常规探测与 Debian 私钥迁移共用同一套参数与返回结构",
                                description = "",
                            ),
                        ),
                    multiSelect = false,
                ),
                Question(
                    question = "与 TODO L74（两步 TOFU 弹窗）和 L66（本机目录保存）的范围切分：L74 的三端 UI 弹窗要不要打包进 #7？",
                    header = "",
                    options =
                        listOf(
                            QuestionOption(
                                label =
                                    "(Recommended) 聚焦 Go 核心收口、UI 独立交付：#7 聚焦 Go 核心收口并顺手销掉 L66，下沉 L74 所需的两步 TOFU 底层原语；三端指纹确认弹窗留在下一步独立交付",
                                description = "",
                                title = "聚焦 Go 核心收口、UI 独立交付",
                                detail =
                                    "#7 聚焦 Go 核心收口并顺手销掉 L66，下沉 L74 所需的两步 TOFU 底层原语；三端指纹确认弹窗留在下一步独立交付",
                                recommended = true,
                            ),
                            QuestionOption(
                                label = "把 TODO L74 的三端指纹确认弹窗 UI 全部打包进 #7 一次做完",
                                description = "",
                            ),
                        ),
                    multiSelect = false,
                ),
            ),
            noClarify = true,
        )

    /** MCP 服务器要填一张表：文字、数字、开关、单选。 */
    @Test
    fun elicitation() {
        val runtime = chatRuntime()
        val request =
            ElicitationRequest(
                "e1",
                "deploy",
                "发布前确认几项",
                fields =
                    listOf(
                        ElicitField(
                            "name",
                            "服务名",
                            "小写字母和短横线",
                            required = true,
                            kind = ElicitField.Kind.Text,
                        ),
                        ElicitField(
                            "count",
                            "实例数",
                            "",
                            required = false,
                            kind = ElicitField.Kind.Integer,
                            default = listOf("2"),
                            min = 1.0,
                            max = 5.0,
                        ),
                        ElicitField(
                            "prod",
                            "发到生产环境",
                            "",
                            required = false,
                            kind = ElicitField.Kind.Toggle,
                            default = listOf("false"),
                        ),
                        ElicitField(
                            "region",
                            "地区",
                            "",
                            required = false,
                            kind = ElicitField.Kind.Single,
                            choices =
                                listOf(
                                    ElicitField.Choice("cn", "中国"),
                                    ElicitField.Choice("us", "美国"),
                                ),
                        ),
                    ),
                notice = "MCP 服务器 deploy 需要你填写信息",
            )
        runtime.conversations.current.showPrompts(listOf(request))
        shoot("chat-elicitation") { Chat(runtime) }
    }

    /** 新对话：建议和工作目录。 */
    @Test
    fun empty() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("chat-empty") { Chat(runtime) }
    }

    /** 新对话里点工作目录：改目录的对话框。 */
    @Test
    fun cwdDialog() {
        val runtime = Fixtures.readyRuntime(app)
        shoot(
            "chat-cwd-dialog",
            prepare = { onNodeWithText(Fixtures.env.defaultCwd).performClick() },
        ) {
            Chat(runtime)
        }
    }

    /** 还没有 Linux 环境。 */
    @Test
    fun noEnvironment() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.platform.environment.setup = SetupState.NoEnvironment
        shoot("chat-no-environment") { Chat(runtime) }
    }

    /** 会话正在别处运行：输入栏换成说明卡，还没查到那边闲不闲。 */
    @Test
    fun external() =
        external(
            "chat-external",
            null,
            HandoffCard(
                title = "对话正在别处运行",
                summary = "正在读取对方的状态…",
                button = "接管对话",
                enabled = false,
            ),
        )

    /** 另一台设备上的 Zeta 测试版闲着：能接过来。 */
    @Test
    fun externalIdle() =
        external(
            "chat-external-idle",
            Occupant(Occupant.IDLE, app = Occupant.ZETA_DEV, device = "Xiaomi 17"),
            HandoffCard(
                title = "对话正在 Xiaomi 17 的 Zeta 测试版中运行",
                summary = "当前空闲。接管后对方那边停下，对话在这里继续。",
                button = "接管对话",
                enabled = true,
                place = "Xiaomi 17 的 Zeta 测试版中",
            ),
        )

    /** 别的电脑经 SSH 开的终端里正在回答：等这一轮结束。 */
    @Test
    fun externalBusy() =
        external(
            "chat-external-busy",
            Occupant("busy", handsOver = false, app = Occupant.TERMINAL, device = "work-pc"),
            HandoffCard(
                title = "对话正在 work-pc 的终端中运行",
                summary = "正在回答，本轮结束后可以接管。",
                button = "等待对方空闲",
                enabled = false,
                place = "work-pc 的终端中",
            ),
        )

    /** 本机终端里在等确认：能接过来，那个确认作废。 */
    @Test
    fun externalWaiting() =
        external(
            "chat-external-waiting",
            Occupant(Occupant.WAITING, "Bash: rm -rf build", app = Occupant.TERMINAL, local = true),
            HandoffCard(
                title = "对话正在本机终端中运行",
                summary = "正在等待确认：Bash: rm -rf build。接管后该确认将失效，需要让 Zeta 重新执行这一步。",
                button = "接管对话",
                enabled = true,
                place = "本机终端中",
            ),
        )

    private fun external(name: String, occupant: Occupant?, handoff: HandoffCard) {
        val runtime = chatRuntime()
        runtime.conversations.current.core {
            it.copy(blocked = true, occupant = occupant, handoff = handoff)
        }
        shoot(name) { Chat(runtime) }
    }

    /** 摆出核心推来的、等用户回应的请求。 */
    private fun Conversation.showPrompts(prompts: List<UserPrompt>) = core {
        it.copy(prompts = prompts)
    }

    @androidx.compose.runtime.Composable
    private fun Chat(runtime: ZetaRuntime) {
        ProvideAppModules(runtime) {
            ChatScreen(
                onOpenPane = {},
                onOpenSettings = {},
                onOpenInstall = {},
                onOpenLogin = {},
            )
        }
    }

    private fun chatRuntime(): ZetaRuntime =
        Fixtures.readyRuntime(app).also { it.showChat(TITLE, chat) }

    /** 接上内存传输，照核心的写法答 tool.detail：命令行的详情是命令，计划的是计划正文。 */
    private fun chatRuntimeWithToolDetail(): ZetaRuntime {
        lateinit var runtime: ZetaRuntime
        val transport =
            InMemoryHubTransport().onCall("tool.detail") { params ->
                val promptId = params.str("prompt_id")
                val input =
                    (params["input"] as? JsonObject)
                        ?: (runtime.conversations.current.pending as? PermissionRequest)
                            ?.takeIf { it.requestId == promptId }
                            ?.input
                val text = input?.str("command") ?: input?.str("plan")
                buildJsonObject { if (text != null) put("text", text) }
            }
        runtime =
            Fixtures.readyRuntime(app, transport = transport).also { it.showChat(TITLE, chat) }
        return runtime
    }

    /** 不经 root 的后台屏幕：只有画面接收端，没有真的虚拟屏，缩略图是黑的。 */
    private fun fakeScreen(): VirtualScreen {
        val worker = HandlerThread("shots-screen").apply { start() }
        val reader = ImageReader.newInstance(1220, 2656, PixelFormat.RGBA_8888, 2)
        val process =
            object : Process() {
                override fun getOutputStream(): OutputStream = OutputStream.nullOutputStream()

                override fun getInputStream(): InputStream = InputStream.nullInputStream()

                override fun getErrorStream(): InputStream = InputStream.nullInputStream()

                override fun waitFor(): Int = 0

                override fun exitValue(): Int = 0

                override fun destroy() = Unit
            }
        val constructor =
            VirtualScreen::class.java.declaredConstructors.first { it.parameterCount == 7 }
        constructor.isAccessible = true
        return constructor.newInstance(
            7,
            1220,
            2656,
            reader,
            worker,
            Handler(worker.looper),
            process,
        ) as VirtualScreen
    }

    private val todos =
        TodoList(
            listOf(
                TodoEntry(
                    "todo-0",
                    "找出直接调用 gradlew 的地方",
                    "正在找直接调用 gradlew 的地方",
                    TodoStatus.Completed,
                ),
                TodoEntry(
                    "todo-1",
                    "改 README 的构建命令",
                    "正在改 README 的构建命令",
                    TodoStatus.InProgress,
                ),
                TodoEntry("todo-2", "核对 CLAUDE.md", "正在核对 CLAUDE.md", TodoStatus.Pending),
            ),
        )

    private val chat =
        listOf(
            UserItem("u1", "README 里的构建命令还是 ./gradlew，改成 tools/gradle"),
            AnswerItem(
                "a1",
                "改好了：README 第 12 行换成了 `tools/gradle :app:assembleDebug`，CLAUDE.md 里已经是 tools/gradle。",
                streaming = false,
            ),
        )

    private companion object {
        const val TITLE = "改 README 的构建命令"
    }
}
