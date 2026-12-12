package com.dzshzx.zeta.ui.chat

import android.os.Looper
import androidx.activity.compose.BackHandler
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ElicitField
import com.dzshzx.zeta.core.ElicitationRequest
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.Question
import com.dzshzx.zeta.core.QuestionOption
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Shadows.shadowOf
import top.yukonga.miuix.kmp.basic.Scaffold

/** 聊天页上等用户回应的请求什么时候弹。 */
class PromptSheetTest : ComposeUiTest() {
    /** 侧栏开着时等用户回应的请求先不弹（聊天页被推开，对话框在侧栏上没有底），收起侧栏就弹出来。 */
    @Test
    fun promptWaitsForThePaneToClose() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat(
            "列文件",
            listOf(UserItem("u1", "列一下文件"), AnswerItem("a1", "我来看看。", streaming = false)),
        )
        runtime.conversations.current.core {
            it.copy(
                prompts =
                    listOf(
                        PermissionRequest(
                            "r3",
                            "Bash",
                            buildJsonObject { put("command", "ls") },
                            look = ToolLook("terminal", "ls"),
                        ),
                    ),
            )
        }
        val paneOpen = mutableStateOf(true)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                        paneOpen = paneOpen.value,
                    )
                }
            }
        }
        fun shown() =
            compose.onAllNodesWithText(Strings.composerDeny()).fetchSemanticsNodes().isNotEmpty()
        assertFalse("侧栏开着时不弹", shown())
        paneOpen.value = false
        compose.waitForIdle()
        assertTrue("收起侧栏后弹出来", shown())
    }

    /**
     * 工具确认的三种回答（对齐终端版）：点「允许」交 Allow；在框里写了理由，拒绝键换成「拒绝并告诉 Claude」，交的 Deny 带上理由； 不写理由直接「拒绝」交
     * Deny("")（同终端里按 Esc，核心据此停下这一轮）。答完一个弹下一个。
     */
    @Test
    fun toolSheetRepliesAllowDenyWithReasonAndDeny() {
        fun ask(id: String) =
            PermissionRequest(
                id,
                "Bash",
                buildJsonObject { put("command", "rm -rf build") },
                look = ToolLook("terminal", "rm -rf build"),
            )
        val replies = mutableListOf<Pair<String, PermissionReply>>()
        var prompt by mutableStateOf<PermissionRequest?>(ask("r1"))
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    PromptSheet(
                        prompt = prompt,
                        onReply = { request, reply -> replies += request.requestId to reply },
                        onElicit = { _, _, _, _ -> },
                    )
                }
            }
        }

        compose.tap(Strings.composerAllow())
        compose.runOnIdle { prompt = ask("r2") }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).performTextInput("use ls")
        compose.tap(Strings.composerDenyAndTell(Harnesses.shortTitle(Harnesses.DEFAULT)))
        compose.runOnIdle { prompt = ask("r3") }
        compose.waitForIdle()
        compose.tap(Strings.composerDeny())

        compose.runOnIdle {
            assertEquals(
                listOf(
                    "r1" to PermissionReply.Allow,
                    "r2" to PermissionReply.Deny("use ls"),
                    "r3" to PermissionReply.Deny(""),
                ),
                replies,
            )
        }
    }

    /** 单选题填了备注后改选「其他」：提交时不带隐藏备注；改回原选项时草稿仍在。 */
    @Test
    fun questionSheetOmitsHiddenNotesWhenSwitchedToOther() {
        val question =
            Question(
                question = "选哪个方案？",
                header = "方案",
                options = listOf(QuestionOption("方案 A", "说明", preview = "preview A")),
                multiSelect = false,
                takesNotes = true,
            )
        val request =
            PermissionRequest(
                requestId = "q1",
                toolName = "AskUserQuestion",
                input = buildJsonObject {},
                questions = listOf(question),
            )
        val replies = mutableListOf<PermissionReply>()
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    PromptSheet(
                        prompt = request,
                        onReply = { _, reply -> replies += reply },
                        onElicit = { _, _, _, _ -> },
                    )
                }
            }
        }

        compose.tap("方案 A")
        compose.onNode(hasSetTextAction()).performTextInput("保留草稿")
        compose.tap(Strings.composerQuestionOther())
        compose.onNode(hasSetTextAction()).performTextInput("自定义回答")
        compose.tap(Strings.composerOk())
        compose.runOnIdle {
            assertEquals(
                PermissionReply.Answer(
                    answers = mapOf("选哪个方案？" to "自定义回答"),
                    notes = emptyMap(),
                ),
                replies.last(),
            )
        }

        // 切回原选项：草稿仍在，提交时带回备注
        compose.tap("方案 A")
        compose.tap(Strings.composerOk())
        compose.runOnIdle {
            assertEquals(
                PermissionReply.Answer(
                    answers = mapOf("选哪个方案？" to "方案 A"),
                    notes = mapOf("选哪个方案？" to "保留草稿"),
                ),
                replies.last(),
            )
        }
    }

    /** 侧栏打开时 ChatFindBar 不抢系统返回键；侧栏收起后按返回关闭查找栏。 */
    @Test
    fun chatFindBarDoesNotStealBackWhenPaneOpen() {
        val find = ChatFindState().apply { open() }
        var paneOpen by mutableStateOf(true)
        var outerBacks = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                BackHandler { outerBacks++ }
                Scaffold {
                    if (find.active) {
                        ChatFindBar(
                            find = find,
                            earlierLeft = 0,
                            earlierProblem = null,
                            backEnabled = !paneOpen,
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals("侧栏开着时返回键应落到外层", 1, outerBacks)
        assertTrue("侧栏开着时不应关掉查找栏", find.active)

        paneOpen = false
        compose.waitForIdle()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals("侧栏收起后由查找栏消费返回键", 1, outerBacks)
        assertFalse("侧栏收起后按返回应关闭查找栏", find.active)
    }

    @Test
    fun asyncQuestionKeepsComposerAndRecoversUnsentDraft() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.showChat(
            "验证问答",
            listOf(UserItem("u1", "检查构建"), AnswerItem("a1", "需要补充说明", streaming = false)),
        )
        val request =
            PermissionRequest(
                requestId = "async",
                toolName = "AskUserQuestion",
                input = buildJsonObject {},
                questions =
                    listOf(
                        Question(
                            "怎么处理？",
                            "",
                            listOf(QuestionOption("继续", "")),
                            false,
                            answerKey = "id-1",
                        ),
                    ),
                asyncQuestion = true,
                noClarify = true,
            )
        val conv = runtime.conversations.current
        conv.core { it.copy(prompts = listOf(request)) }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.composerAttach()).assertExists()
        compose.onNode(hasSetTextAction()).performTextInput("主草稿")
        compose.tap("怎么处理？")
        compose.tap(Strings.composerQuestionOther())
        compose.onNode(hasSetTextAction()).performTextInput("保留设置")
        compose.onNodeWithContentDescription(Strings.promptMinimize()).performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.composerAttach()).assertExists()
        compose.tap("怎么处理？")
        compose.onNodeWithText("保留设置").assertExists()
        conv.core { it.copy(prompts = emptyList()) }
        compose.waitForIdle()
        compose.onNodeWithText("主草稿\n\n> 怎么处理？\n\n保留设置").assertExists()
        assertTrue(transport.calls("answer").isEmpty())
    }

    /** 待回应弹层收起到原输入框位置：不触发拒绝、隐藏输入栏、保留已填草稿，点底栏卡片原样还原，新请求到来自动展开。 */
    @Test
    fun promptMinimizePreservesDraftAndReplacesComposer() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.showChat(
            "改构建命令",
            listOf(UserItem("u1", "看一下构建命令"), AnswerItem("a1", "需要你选一下。", streaming = false)),
        )
        val q1 =
            PermissionRequest(
                requestId = "q1",
                toolName = "AskUserQuestion",
                input = buildJsonObject {},
                questions =
                    listOf(
                        Question(
                            question = "要一起改吗？",
                            header = "构建命令",
                            options =
                                listOf(
                                    QuestionOption("一起改", "保持一致", preview = "tools/gradle"),
                                    QuestionOption("先不改", "只改一处"),
                                ),
                            multiSelect = false,
                            takesNotes = true,
                        ),
                    ),
            )
        runtime.conversations.current.core { it.copy(prompts = listOf(q1)) }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        // 选中选项并填备注，然后点右上角收起
        compose.tap("一起改")
        compose.onNode(hasSetTextAction()).performTextInput("顺便检查文档")
        compose.onNodeWithContentDescription(Strings.promptMinimize()).performClick()
        compose.waitForIdle()
        runtime.bridge.flush()

        assertTrue("收起绝不能触发拒绝或提交", transport.calls("answer").isEmpty())
        assertTrue(
            "收起后待回应弹层隐藏",
            compose.onAllNodesWithText(Strings.composerOk()).fetchSemanticsNodes().isEmpty(),
        )
        assertTrue(
            "等待回应期间不显示聊天输入框",
            compose
                .onAllNodesWithContentDescription(Strings.composerAttach())
                .fetchSemanticsNodes()
                .isEmpty(),
        )
        assertTrue(
            "底栏显示收起占位条",
            compose.onAllNodesWithText("要一起改吗？").fetchSemanticsNodes().isNotEmpty(),
        )

        // 点底栏占位条还原：选项和备注草稿均完好，提交后携带原草稿
        compose.onNodeWithText("要一起改吗？").performClick()
        compose.waitForIdle()
        compose.tap(Strings.composerOk())
        compose.waitForIdle()
        val answerCall = transport.awaitCall("answer")
        assertEquals("q1", answerCall.params.str("request_id"))
        val replyObj = answerCall.params["reply"]!!.jsonObject
        assertEquals("一起改", replyObj["answers"]!!.jsonObject["要一起改吗？"]!!.jsonPrimitive.content)
        assertEquals("顺便检查文档", replyObj["notes"]!!.jsonObject["要一起改吗？"]!!.jsonPrimitive.content)

        // 收起当前请求后若换成了新请求（requestId 变化），应自动重新展开
        val q2 = q1.copy(requestId = "q2")
        runtime.conversations.current.core { it.copy(prompts = listOf(q2)) }
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.promptMinimize()).performClick()
        compose.waitForIdle()
        assertTrue(
            "q2 已收起",
            compose.onAllNodesWithText(Strings.composerOk()).fetchSemanticsNodes().isEmpty(),
        )

        val q3 = q1.copy(requestId = "q3")
        runtime.conversations.current.core { it.copy(prompts = listOf(q3)) }
        compose.waitForIdle()
        assertTrue(
            "新请求 q3 到来应自动展开",
            compose.onAllNodesWithText(Strings.composerOk()).fetchSemanticsNodes().isNotEmpty(),
        )
    }

    /** 多题问答按步骤聚焦：优先展示 header 标签，未答完当前题时「下一题」置灰，noClarify 时隐藏讨论链接，全部答完后提交完整答案。 */
    @Test
    fun multiQuestionStepsAndNoClarify() {
        val request =
            PermissionRequest(
                requestId = "q-multi",
                toolName = "ask_question",
                input = buildJsonObject {},
                questions =
                    listOf(
                        Question(
                            question = "选哪个构建方案？",
                            header = "构建",
                            options =
                                listOf(
                                    QuestionOption(
                                        label = "(Recommended) 方案一：保留独立结构",
                                        description = "",
                                        title = "方案一",
                                        detail = "保留独立结构",
                                        recommended = true,
                                    ),
                                    QuestionOption(label = "方案二", description = ""),
                                ),
                            multiSelect = false,
                        ),
                        Question(
                            question = "需要同步哪些端？",
                            header = "",
                            options =
                                listOf(
                                    QuestionOption("Android", ""),
                                    QuestionOption("Windows", ""),
                                ),
                            multiSelect = true,
                        ),
                    ),
                noClarify = true,
            )
        val replies = mutableListOf<PermissionReply>()
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    PromptSheet(
                        prompt = request,
                        onReply = { _, reply -> replies += reply },
                        onElicit = { _, _, _, _ -> },
                    )
                }
            }
        }
        compose.waitForIdle()
        // noClarify=true 时隐藏讨论链接
        assertTrue(
            compose
                .onAllNodesWithText(
                    Strings.composerQuestionClarify(Harnesses.shortTitle(Harnesses.DEFAULT)),
                )
                .fetchSemanticsNodes()
                .isEmpty(),
        )
        // 有 header 显示 header，无 header 兜底「第 2 题」
        assertTrue(compose.onAllNodesWithText("构建").fetchSemanticsNodes().isNotEmpty())
        assertTrue(
            compose
                .onAllNodesWithText(Strings.composerQuestionStep(2))
                .fetchSemanticsNodes()
                .isNotEmpty(),
        )
        compose.onNodeWithText(Strings.composerQuestionNext()).assertIsNotEnabled()

        compose.onNodeWithText("方案一", substring = true).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.composerQuestionNext()).assertIsEnabled().performClick()
        compose.waitForIdle()

        compose.onNodeWithText(Strings.composerOk()).assertIsNotEnabled()
        compose.tap("Android")
        compose.tap("Windows")
        compose.onNodeWithText(Strings.composerOk()).assertIsEnabled().performClick()
        compose.runOnIdle {
            assertEquals(
                PermissionReply.Answer(
                    answers =
                        mapOf(
                            "选哪个构建方案？" to "(Recommended) 方案一：保留独立结构",
                            "需要同步哪些端？" to "Android, Windows",
                        ),
                    notes = emptyMap(),
                ),
                replies.single(),
            )
        }
    }

    /** MCP 表单必填项未填满时禁用「提交」，填完后启用并回传对应值。 */
    @Test
    fun elicitationDisablesSubmitUntilRequiredFilled() {
        val request =
            ElicitationRequest(
                requestId = "e-req",
                server = "deploy",
                message = "确认参数",
                fields =
                    listOf(
                        ElicitField(
                            "name",
                            "服务名",
                            "",
                            required = true,
                            kind = ElicitField.Kind.Text,
                        ),
                        ElicitField(
                            "region",
                            "地区",
                            "",
                            required = true,
                            kind = ElicitField.Kind.Single,
                            choices = listOf(ElicitField.Choice("cn", "中国")),
                        ),
                    ),
            )
        var submitted: Map<String, List<String>>? = null
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    PromptSheet(
                        prompt = request,
                        onReply = { _, _ -> },
                        onElicit = { _, action, values, _ ->
                            if (action == "accept") submitted = values
                        },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatSubmit()).assertIsNotEnabled()
        compose.onNode(hasSetTextAction()).performTextInput("api")
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatSubmit()).assertIsNotEnabled()
        compose.tap("中国")
        compose.onNodeWithText(Strings.chatSubmit()).assertIsEnabled().performClick()
        compose.runOnIdle {
            assertEquals(mapOf("name" to listOf("api"), "region" to listOf("cn")), submitted)
        }
    }

    /** 详情拉取失败的确认卡被收起或切走对话后停止轮询 `tool.detail`，不再向后端空转请求。 */
    @Test
    fun minimizedToolSheetStopsPollingDetail() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val detailCalls = AtomicInteger(0)
        transport.onCall("tool.detail") {
            detailCalls.incrementAndGet()
            throw IllegalStateException("offline")
        }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.conversations.current.ensureOpened()
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(runtime.conversations.current) != null }
        runtime.showChat(
            "工具确认",
            listOf(UserItem("u1", "跑命令"), AnswerItem("a1", "先确认。", streaming = false)),
        )
        runtime.conversations.current.core {
            it.copy(
                prompts =
                    listOf(
                        PermissionRequest(
                            requestId = "p-min",
                            toolName = "Bash",
                            input = buildJsonObject {},
                            look = ToolLook("terminal", "ls", hasDetail = true),
                        ),
                    ),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        awaitMain(5_000) { detailCalls.get() > 0 }

        // 收起后即使虚拟时间经过多个 2 秒退避窗口也不应再轮询 tool.detail
        compose.onNodeWithContentDescription(Strings.promptMinimize()).performClick()
        compose.waitForIdle()
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        val countAfterMinimize = detailCalls.get()
        compose.mainClock.advanceTimeBy(5_000L)
        compose.waitForIdle()
        shadowOf(Looper.getMainLooper()).idle()
        runtime.bridge.flush()
        assertEquals("收起后不应再发 tool.detail", countAfterMinimize, detailCalls.get())

        // 切换到新对话也不应因旧 rememberRetained 恢复或触发轮询
        compose.runOnIdle { runtime.conversations.startNew("/workspace/other") }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(5_000L)
        compose.waitForIdle()
        shadowOf(Looper.getMainLooper()).idle()
        runtime.bridge.flush()
        assertEquals("切换对话后不应再为旧请求轮询 tool.detail", countAfterMinimize, detailCalls.get())
    }

    /** ChatScreen 上弹出的 PlanSheet 应继承 `LocalOpenConversationLink`，可点击计划中的会话链接跳转到目标会话。 */
    @Test
    fun planSheetOpenedInChatScreenNavigatesConversationLink() {
        val targetId = "11112222-aaaa-bbbb-cccc-1234567890ab"
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.sessionList.listed(
            listOf(
                SessionSummary(
                    id = targetId,
                    file = "/home/dzshzx/.claude/projects/-w/$targetId.jsonl",
                    cwd = "/workspace/claude",
                    title = "目标会话",
                    preview = "",
                    updated = 100L,
                ),
            ),
        )
        runtime.showChat(
            "计划审批",
            listOf(UserItem("u1", "出个计划"), AnswerItem("a1", "看计划。", streaming = false)),
        )
        runtime.conversations.current.core {
            it.copy(
                prompts =
                    listOf(
                        PermissionRequest(
                            requestId = "p-plan-link",
                            toolName = "ExitPlanMode",
                            input =
                                buildJsonObject {
                                    put("plan", "[打开目标会话](conversation://$targetId)")
                                },
                            isPlan = true,
                            look = ToolLook("checklist", "计划"),
                        ),
                    ),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        awaitUi(5_000) {
            compose.onAllNodesWithText("打开目标会话").fetchSemanticsNodes().isNotEmpty()
        }
        compose.waitForIdle()
        compose.onNodeWithText("打开目标会话").performTouchInput { click(center) }
        compose.waitForIdle()
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(targetId, runtime.conversations.current.sessionId)
    }

    /** 权限说明或命令很长时内部限高滚动，确认与拒绝操作栏仍完整留在屏幕内。 */
    @Test
    fun longPermissionReasonAndCommandKeepActionButtonsDisplayed() {
        val longReason =
            PermissionRequest(
                "r-long-reason",
                "Bash",
                buildJsonObject {
                    put("command", "uname -a")
                    put("description", "看系统信息")
                },
                reason = (1..60).joinToString("\n") { "echo \"=== 第 $it 段 ===\"" },
                look = ToolLook("terminal", "看系统信息"),
            )
        val longCommand =
            PermissionRequest(
                "r-long-command",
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
            )

        var prompt by mutableStateOf<PermissionRequest?>(longReason)
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    PromptSheet(
                        prompt = prompt,
                        onReply = { _, _ -> },
                        onElicit = { _, _, _, _ -> },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.composerAllow()).assertIsDisplayed()
        compose.onNodeWithText(Strings.composerDeny()).assertIsDisplayed()

        compose.runOnIdle { prompt = longCommand }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.composerAllow()).assertIsDisplayed()
        compose.onNodeWithText(Strings.composerDeny()).assertIsDisplayed()
    }
}
