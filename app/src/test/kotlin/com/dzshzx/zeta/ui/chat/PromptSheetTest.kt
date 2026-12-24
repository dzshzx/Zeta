package com.dzshzx.zeta.ui.chat

import android.os.Looper
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.click
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ElicitField
import com.dzshzx.zeta.core.ElicitationRequest
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionOption
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.Question
import com.dzshzx.zeta.core.QuestionOption
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.conv.replyJson
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.buildJsonArray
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

class PromptSheetTest : ComposeUiTest() {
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
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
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
            ZetaTheme {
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
            ZetaTheme {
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

    @Test
    fun chatFindBarDoesNotStealBackWhenPaneOpen() {
        val find = ChatFindState().apply { open() }
        var paneOpen by mutableStateOf(true)
        var outerBacks = 0
        compose.setContent {
            ZetaTheme {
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
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.composerAttach()).assertExists()
        compose.onNode(hasSetTextAction()).performTextInput("主草稿")
        compose.tap("怎么处理？")
        compose.tap(Strings.composerQuestionOther())
        compose
            .onNode(hasSetTextAction() and hasText(Strings.composerQuestionOtherHint()))
            .performTextInput("保留设置")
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

    @Test
    fun promptMinimizePreservesDraftAndKeepsComposerMounted() {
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
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        compose.tap("一起改")
        compose
            .onNode(hasSetTextAction() and hasText(Strings.composerQuestionNotesHint()))
            .performTextInput("顺便检查文档")
        compose.onNodeWithContentDescription(Strings.promptMinimize()).performClick()
        compose.waitForIdle()
        runtime.bridge.flush()

        assertTrue("收起绝不能触发拒绝或提交", transport.calls("answer").isEmpty())
        assertTrue(
            "收起后待回应弹层隐藏",
            compose.onAllNodesWithText(Strings.composerOk()).fetchSemanticsNodes().isEmpty(),
        )
        assertTrue(
            "非破坏停靠：审批期间底栏 Composer 必须始终保持挂载（P0-05）",
            compose
                .onAllNodesWithContentDescription(Strings.composerAttach())
                .fetchSemanticsNodes()
                .isNotEmpty(),
        )
        assertTrue(
            "底栏上方显示置顶审批条",
            compose.onAllNodesWithText("要一起改吗？").fetchSemanticsNodes().isNotEmpty(),
        )

        compose.onNodeWithText("要一起改吗？").performClick()
        compose.waitForIdle()
        compose.tap(Strings.composerOk())
        compose.waitForIdle()
        val answerCall = transport.awaitCall("answer")
        assertEquals("q1", answerCall.params.str("request_id"))
        val replyObj = answerCall.params["reply"]!!.jsonObject
        assertEquals("一起改", replyObj["answers"]!!.jsonObject["要一起改吗？"]!!.jsonPrimitive.content)
        assertEquals("顺便检查文档", replyObj["notes"]!!.jsonObject["要一起改吗？"]!!.jsonPrimitive.content)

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
            ZetaTheme {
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
        assertTrue(
            compose
                .onAllNodesWithText(
                    Strings.composerQuestionClarify(Harnesses.shortTitle(Harnesses.DEFAULT)),
                )
                .fetchSemanticsNodes()
                .isEmpty(),
        )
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
            ZetaTheme {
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
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        awaitMain(5_000) { detailCalls.get() > 0 }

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

        compose.runOnIdle { runtime.conversations.startNew("/workspace/other") }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(5_000L)
        compose.waitForIdle()
        shadowOf(Looper.getMainLooper()).idle()
        runtime.bridge.flush()
        assertEquals("切换对话后不应再为旧请求轮询 tool.detail", countAfterMinimize, detailCalls.get())
    }

    @Test
    fun planSheetOpenedInChatScreenNavigatesConversationLink() {
        val targetId = "11112222-aaaa-bbbb-cccc-1234567890ab"
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.sessionList.listed(
            listOf(
                SessionSummary(
                    id = targetId,
                    file = "/home/dzshzx/.codex/sessions/2026/12/05/$targetId.jsonl",
                    cwd = "/workspace/zeta",
                    title = "目标会话",
                    preview = "",
                    updated = 100L,
                    backend = Fixtures.workstation.id,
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
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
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
            ZetaTheme {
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

    @Test
    fun deferredDiffShowsCountsCollapsedAndHydratesOnExpand() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val detailCalls = AtomicInteger(0)
        transport.onCall("tool.detail") {
            detailCalls.incrementAndGet()
            buildJsonObject {
                put("text", "/w/big.kt\n\ncode")
                put(
                    "diff",
                    buildJsonObject {
                        put("path", "/w/big.kt")
                        put("numbered", true)
                        put(
                            "hunks",
                            buildJsonArray {
                                add(
                                    buildJsonObject {
                                        put(
                                            "lines",
                                            buildJsonArray {
                                                add(
                                                    buildJsonObject {
                                                        put("kind", "added")
                                                        put("text", "val hydrated = true")
                                                        put("new", 1)
                                                    },
                                                )
                                            },
                                        )
                                    },
                                )
                            },
                        )
                    },
                )
            }
        }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.conversations.current.ensureOpened()
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(runtime.conversations.current) != null }
        val deferred =
            FileDiff(
                created = false,
                hunks = emptyList(),
                path = "/w/big.kt",
                numbered = true,
                deferred = true,
                addedCount = 17,
                removedCount = 9,
                totalLineCount = 26,
            )
        runtime.showChat(
            "延迟 Diff",
            listOf(
                UserItem("u1", "改文件"),
                WorkItem(
                    id = "w-defer",
                    steps =
                        listOf(
                            ToolStep(
                                id = "edit-defer",
                                name = "Edit",
                                input = null,
                                status = ToolStatus.Success,
                                result = "",
                                look =
                                    ToolLook(
                                        icon = "edit",
                                        title = "修改 big.kt",
                                        path = "/w/big.kt",
                                        hasDetail = true,
                                    ),
                                diff = deferred,
                            ),
                        ),
                ),
            ),
        )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(CoreStrings.chatSummaryTools(1)).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("+17").assertIsDisplayed()
        compose.onNodeWithText("−9").assertIsDisplayed()
        assertEquals("折叠时不应请求 tool.detail", 0, detailCalls.get())

        compose.onNodeWithText("big.kt", substring = true).performClick()
        awaitUi(5_000) { detailCalls.get() == 1 }
        awaitUi(5_000) {
            compose.onAllNodesWithText("val hydrated = true").fetchSemanticsNodes().isNotEmpty()
        }
    }

    @Test
    fun longPlanMarkdownScrollsWithinMaxHeightAndKeepsButtonsDisplayed() {
        val longPlan =
            (1..60).joinToString("\n\n") { "### Step $it\n\nDetailed plan instruction number $it." }
        val request =
            PermissionRequest(
                requestId = "p-long-plan",
                toolName = "ExitPlanMode",
                input = buildJsonObject { put("plan", longPlan) },
                isPlan = true,
                look = ToolLook("checklist", "长计划"),
            )
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    PromptSheet(
                        prompt = request,
                        onReply = { _, _ -> },
                        onElicit = { _, _, _, _ -> },
                    )
                }
            }
        }
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("Step 1", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        val listNode = compose.onNode(hasScrollToIndexAction())
        val height = listNode.getBoundsInRoot().height
        assertTrue("计划正文区应限制在 260dp 内，实际=$height", height <= 265.dp)
        compose.onNodeWithText(Strings.composerApprove()).assertIsDisplayed()
        compose.onNodeWithText(Strings.composerPlanKeepRefining()).assertIsDisplayed()
        compose.onNodeWithText("Step 60", substring = true).assertDoesNotExist()

        listNode.performScrollToNode(hasText("Step 60", substring = true))
        compose.waitForIdle()
        compose.onNodeWithText("Step 60", substring = true).assertIsDisplayed()
        compose.onNodeWithText(Strings.composerApprove()).assertIsDisplayed()
        compose.onNodeWithText(Strings.composerPlanKeepRefining()).assertIsDisplayed()
    }

    @Test
    fun dynamicPermissionSheetRendersFeedbackFieldForRejectOptionsAndSendsDenyWithFeedback() {
        val cardOptions =
            listOf(
                PermissionOption("allow_once", "允许一次", "allow_once", description = "仅本次执行"),
                PermissionOption("allow_always", "始终允许", "allow_always", description = "记住本次选择"),
                PermissionOption("reject_once", "拒绝一次", "reject_once", description = "拒绝并继续"),
            )
        val inlineOptions =
            listOf(
                PermissionOption("allow_once", "允许", "allow_once"),
                PermissionOption("reject_once", "拒绝", "reject_once"),
            )
        val allowOnlyOptions =
            listOf(
                PermissionOption("allow_once", "允许", "allow_once"),
            )
        fun ask(id: String, opts: List<PermissionOption>) =
            PermissionRequest(
                requestId = id,
                toolName = "run_command",
                input = buildJsonObject { put("command", "ls") },
                options = opts,
                look = ToolLook("terminal", "ls"),
            )
        val replies = mutableListOf<Pair<String, PermissionReply>>()
        var prompt by mutableStateOf<PermissionRequest?>(ask("d-card", cardOptions))
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    PromptSheet(
                        prompt = prompt,
                        onReply = { request, reply -> replies += request.requestId to reply },
                        onElicit = { _, _, _, _ -> },
                        harness = Harnesses.AGY,
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).assertIsDisplayed().performTextInput(" 改用 ls -la ")
        compose.tap("拒绝一次")

        compose.runOnIdle { prompt = ask("d-inline", inlineOptions) }
        compose.waitForIdle()
        val rejectBounds = compose.onNodeWithText("拒绝").getBoundsInRoot()
        val allowBounds = compose.onNodeWithText("允许").getBoundsInRoot()
        assertTrue(
            "ACP 双按钮必须强制左拒右允：reject=${rejectBounds.left} allow=${allowBounds.left}",
            rejectBounds.left < allowBounds.left,
        )
        compose.onNode(hasSetTextAction()).assertIsDisplayed().performTextInput("不要执行")
        compose.tap("拒绝")

        compose.runOnIdle { prompt = ask("d-empty", inlineOptions) }
        compose.waitForIdle()
        compose.tap("拒绝")

        compose.runOnIdle { prompt = ask("d-allow", allowOnlyOptions) }
        compose.waitForIdle()
        assertTrue(
            "无拒绝选项时不渲染反馈输入框",
            compose.onAllNodes(hasSetTextAction()).fetchSemanticsNodes().isEmpty(),
        )
        // 切项瞬间防误点守卫应短暂禁用允许按钮，满守卫窗后自动恢复可点（P2-04）
        compose.onNodeWithText("允许").assertIsNotEnabled()
        advanceUi(300)
        compose.onNodeWithText("允许").assertIsEnabled()
        compose.tap("允许")

        compose.runOnIdle {
            assertEquals(
                listOf(
                    "d-card" to PermissionReply.Deny("改用 ls -la", "reject_once"),
                    "d-inline" to PermissionReply.Deny("不要执行", "reject_once"),
                    "d-empty" to PermissionReply.SelectOption("reject_once"),
                    "d-allow" to PermissionReply.SelectOption("allow_once"),
                ),
                replies,
            )
            val encoded = replyJson(PermissionReply.Deny("改用 ls -la", "reject_once"))
            assertEquals("deny", encoded.str("kind"))
            assertEquals("改用 ls -la", encoded.str("feedback"))
            assertEquals("reject_once", encoded.str("option_id"))
        }
    }

    @Test
    fun promptWaitsForPagesFullScreenPreviewAndFindBarToClose() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat(
            "检查预览与查找",
            listOf(UserItem("u1", "查一下文件"), AnswerItem("a1", "好的。", streaming = false)),
        )
        runtime.conversations.current.core {
            it.copy(
                prompts =
                    listOf(
                        PermissionRequest(
                            "r-guard",
                            "Bash",
                            buildJsonObject { put("command", "ls") },
                            look = ToolLook("terminal", "ls"),
                        ),
                    ),
            )
        }
        var pagesOpen by mutableStateOf(true)
        var hasPreview by mutableStateOf(false)
        var findBarOpen by mutableStateOf(false)
        val flow = ChatFlowState()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold {
                        ChatScreenSheets(
                            conversation = runtime.conversations.current,
                            paneOpen = false,
                            flow = flow,
                            usable = true,
                            pagesOpen = pagesOpen,
                            hasFullScreenPreview = hasPreview,
                            findBarOpen = findBarOpen,
                        )
                    }
                }
            }
        }
        fun shown() =
            compose.onAllNodesWithText(Strings.composerDeny()).fetchSemanticsNodes().isNotEmpty()

        assertFalse("存在上层页面栈（pages.any）时审批弹层不应弹出", shown())

        pagesOpen = false
        hasPreview = true
        compose.waitForIdle()
        assertFalse("全屏预览打开时审批弹层不应穿透弹出", shown())

        hasPreview = false
        findBarOpen = true
        compose.waitForIdle()
        assertFalse("页内查找栏打开时审批弹层不应叠加弹出", shown())

        findBarOpen = false
        compose.waitForIdle()
        assertTrue("全部遮挡条件解除后审批弹层应立即弹出", shown())
    }

    @Test
    fun nonDestructivePinnedBarPreservesComposerDraftAndEnforcesLeftDenyRightAllow() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.showChat(
            "非破坏审批条",
            listOf(UserItem("u1", "准备改动"), AnswerItem("a1", "需要确认", streaming = false)),
        )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).performTextInput("语音转写草稿不能丢")
        compose.waitForIdle()

        val req =
            PermissionRequest(
                requestId = "pin-1",
                toolName = "Bash",
                input = buildJsonObject { put("command", "git status") },
                look = ToolLook("terminal", "git status"),
            )
        runtime.conversations.current.core { it.copy(prompts = listOf(req)) }
        compose.waitForIdle()

        // 最小化审批弹层：Composer 保持挂载、草稿完整保留，置顶条上拒绝在左、允许在右
        compose.onNodeWithContentDescription(Strings.promptMinimize()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("语音转写草稿不能丢").assertExists()
        val denyBounds = compose.onNodeWithText(Strings.composerDeny()).getBoundsInRoot()
        val allowBounds = compose.onNodeWithText(Strings.composerAllow()).getBoundsInRoot()
        assertTrue(
            "置顶审批条必须严格左拒右允：deny=${denyBounds.left} allow=${allowBounds.left}",
            denyBounds.left < allowBounds.left,
        )
        compose.tap(Strings.composerAllow())
        val answerCall = transport.awaitCall("answer")
        assertEquals("pin-1", answerCall.params.str("request_id"))
        assertEquals("allow", answerCall.params["reply"]!!.jsonObject.str("kind"))
        compose.onNodeWithText("语音转写草稿不能丢").assertExists()
    }

    @Test
    fun approvalQueueShowsBadgeSourceAgentColoredDiffHighRiskAndSwitchGuard() {
        val editReq =
            PermissionRequest(
                requestId = "q-edit",
                toolName = "Edit",
                input =
                    buildJsonObject {
                        put("file_path", "app/Main.kt")
                        put("old_string", "val mode = 1")
                        put("new_string", "val mode = 2")
                    },
                agentId = "sub-1",
                agentLabel = "核查代理",
                look = ToolLook("edit", "修改 app/Main.kt"),
            )
        val dangerReq =
            PermissionRequest(
                requestId = "q-danger",
                toolName = "Bash",
                input = buildJsonObject { put("command", "rm -rf /tmp/cache") },
                look = ToolLook("terminal", "rm -rf /tmp/cache"),
            )
        var active by mutableStateOf<PermissionRequest?>(editReq)
        var total by mutableStateOf(2)
        val replies = mutableListOf<Pair<String, PermissionReply>>()
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    PromptSheet(
                        prompt = active,
                        onReply = { req, reply -> replies += req.requestId to reply },
                        onElicit = { _, _, _, _ -> },
                        queueIndex = 0,
                        queueCount = total,
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.promptQueueBadge(1, 2)).assertIsDisplayed()
        compose.onNodeWithText(Strings.composerFromSubagent("核查代理")).assertIsDisplayed()
        compose.onNodeWithText("+1").assertIsDisplayed()
        compose.onNodeWithText("−1").assertIsDisplayed()

        // 切到下一条高危命令：显示红色警示，且允许按钮处于 250ms/150ms 防误点禁用窗口，拒绝仍立即可点
        compose.runOnIdle {
            active = dangerReq
            total = 1
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.promptHighRiskWarning("rm -rf")).assertIsDisplayed()
        compose.onNodeWithText(Strings.composerAllow()).assertIsNotEnabled()
        compose.onNodeWithText(Strings.composerDeny()).assertIsEnabled()

        advanceUi(300)
        compose.onNodeWithText(Strings.composerAllow()).assertIsEnabled()
        compose.tap(Strings.composerAllow())
        compose.runOnIdle {
            assertEquals(listOf("q-danger" to PermissionReply.Allow), replies)
        }
    }

    @Test
    fun toolSheetDeduplicatesIdenticalCommandTitleAndDetail() {
        val request =
            PermissionRequest(
                requestId = "dup-1",
                toolName = "Bash",
                input = buildJsonObject { put("command", "git status -sb") },
                look = ToolLook("terminal", "git status -sb", hasDetail = false),
            )
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    PromptSheet(
                        prompt = request,
                        onReply = { _, _ -> },
                        onElicit = { _, _, _, _ -> },
                    )
                }
            }
        }
        compose.waitForIdle()
        assertEquals(
            "标题与详情完全一致时只应展示一次命令（P2-07）",
            1,
            compose.onAllNodesWithText("git status -sb").fetchSemanticsNodes().size,
        )
    }

    @Test
    fun questionOtherInputScrollsFullFieldAboveBottomBarInTightSheet() {
        val question =
            Question(
                question = "请选择下一步修复方案？",
                header = "方案",
                options =
                    (1..5).map { idx ->
                        QuestionOption(
                            label = "方案 $idx",
                            description = "第 $idx 个候选方案的详细说明文字，用于撑出纵向滚动视口并模拟软键盘收紧高度。",
                        )
                    },
                multiSelect = false,
            )
        val request =
            PermissionRequest(
                requestId = "q-other-tight",
                toolName = "AskUserQuestion",
                input = buildJsonObject {},
                questions = listOf(question),
            )
        compose.setContent {
            ZetaTheme {
                Box(modifier = androidx.compose.ui.Modifier.size(width = 360.dp, height = 340.dp)) {
                    Scaffold {
                        PromptSheet(
                            prompt = request,
                            onReply = { _, _ -> },
                            onElicit = { _, _, _, _ -> },
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.composerQuestionOther()).performScrollTo().performClick()
        advanceUi(400)
        val inputNode = compose.onNode(hasSetTextAction())
        inputNode.performTextInput("方案1+报BUG")
        advanceUi(400)
        val node = inputNode.assertIsDisplayed().fetchSemanticsNode()
        val unclippedHeight = with(compose.density) { node.size.height.toDp() }
        val fieldBounds = inputNode.getBoundsInRoot()
        val okBounds =
            compose.onNodeWithText(Strings.composerOk()).assertIsDisplayed().getBoundsInRoot()
        assertTrue(
            "展开并输入「其他」时，输入框高度 (${fieldBounds.height}) 不得被滚动视口裁切（完整高 $unclippedHeight，fieldBounds=$fieldBounds，okBounds=$okBounds）",
            fieldBounds.height >= unclippedHeight - 1.dp,
        )
        assertTrue(
            "展开并输入「其他」时，输入框底边 (${fieldBounds.bottom}) 必须完整露出在底部按钮栏 (${okBounds.top}) 与 16dp 渐隐带上方",
            fieldBounds.bottom <= okBounds.top - 24.dp,
        )
    }
}

class PromptSheetMotionTest : ComposeUiTest(motionScale = 1f) {
    @Test
    fun questionOtherInputScrollsFullFieldIntoViewOnFirstClickWithoutFocus() {
        val question =
            Question(
                question = "请选择下一步修复方案？",
                header = "方案",
                options =
                    (1..5).map { idx ->
                        QuestionOption(
                            label = "方案 $idx",
                            description = "第 $idx 个候选方案的详细说明文字，用于撑出纵向滚动视口。",
                        )
                    },
                multiSelect = false,
            )
        val request =
            PermissionRequest(
                requestId = "q-other-first-click",
                toolName = "AskUserQuestion",
                input = buildJsonObject {},
                questions = listOf(question),
            )
        compose.setContent {
            ZetaTheme {
                Box(modifier = androidx.compose.ui.Modifier.size(width = 360.dp, height = 340.dp)) {
                    Scaffold {
                        PromptSheet(
                            prompt = request,
                            onReply = { _, _ -> },
                            onElicit = { _, _, _, _ -> },
                        )
                    }
                }
            }
        }
        advanceUi(600)
        // 首次点击底部「其他」且不聚焦/不输入：等 foldEnter 展开完成后输入框必须完整滚入安全区
        compose.onNodeWithText(Strings.composerQuestionOther()).performScrollTo().performClick()
        advanceUi(1_200)
        val inputNode = compose.onNode(hasSetTextAction())
        val node = inputNode.assertIsDisplayed().fetchSemanticsNode()
        val unclippedHeight = with(compose.density) { node.size.height.toDp() }
        val fieldBounds = inputNode.getBoundsInRoot()
        val okBounds =
            compose.onNodeWithText(Strings.composerOk()).assertIsDisplayed().getBoundsInRoot()
        assertTrue(
            "首次点击「其他」未输入时，输入框高度 (${fieldBounds.height}) 不得被滚动视口裁切（完整高 $unclippedHeight，fieldBounds=$fieldBounds，okBounds=$okBounds）",
            fieldBounds.height >= unclippedHeight - 1.dp,
        )
        assertTrue(
            "首次点击「其他」未输入时，输入框底边 (${fieldBounds.bottom}) 必须完整露出在底部按钮栏 (${okBounds.top}) 与 16dp 渐隐带上方",
            fieldBounds.bottom <= okBounds.top - 24.dp,
        )
    }

    @Test
    fun questionPreviewOptionScrollsFullPreviewIntoViewWithoutInputFocus() {
        val previewBody = (1..6).joinToString("\n") { "preview line $it" }
        val question =
            Question(
                question = "请选择带预览的方案？",
                header = "方案",
                options =
                    (1..5).map { idx ->
                        QuestionOption(
                            label = "方案 $idx",
                            description = "第 $idx 个候选方案的详细说明文字，用于撑出纵向滚动视口。",
                            preview = if (idx == 5) previewBody else null,
                        )
                    },
                multiSelect = false,
            )
        val request =
            PermissionRequest(
                requestId = "q-preview-tight",
                toolName = "AskUserQuestion",
                input = buildJsonObject {},
                questions = listOf(question),
            )
        compose.setContent {
            ZetaTheme {
                Box(modifier = androidx.compose.ui.Modifier.size(width = 360.dp, height = 340.dp)) {
                    Scaffold {
                        PromptSheet(
                            prompt = request,
                            onReply = { _, _ -> },
                            onElicit = { _, _, _, _ -> },
                        )
                    }
                }
            }
        }
        advanceUi(600)
        compose.onNodeWithText("方案 5").performScrollTo().performClick()
        advanceUi(1_200)
        val previewNode = compose.onNodeWithText("preview line 6", substring = true)
        val node = previewNode.assertIsDisplayed().fetchSemanticsNode()
        val unclippedHeight = with(compose.density) { node.size.height.toDp() }
        val previewBounds = previewNode.getBoundsInRoot()
        val okBounds =
            compose.onNodeWithText(Strings.composerOk()).assertIsDisplayed().getBoundsInRoot()
        assertTrue(
            "选中带预览选项后，预览块高度 (${previewBounds.height}) 不得被滚动视口裁切（完整高 $unclippedHeight，previewBounds=$previewBounds，okBounds=$okBounds）",
            previewBounds.height >= unclippedHeight - 1.dp,
        )
        assertTrue(
            "选中带预览选项后，预览块底边 (${previewBounds.bottom}) 必须完整露出在底部按钮栏 (${okBounds.top}) 与 16dp 渐隐带上方",
            previewBounds.bottom <= okBounds.top - 24.dp,
        )
    }

    @Test
    fun questionOtherInputScrollsIntoViewWithoutTypingAndOnMidExitReselect() {
        val question =
            Question(
                question = "请选择下一步修复方案？",
                header = "方案",
                options =
                    (1..5).map { idx ->
                        QuestionOption(
                            label = "方案 $idx",
                            description = "第 $idx 个候选方案的详细说明文字，用于撑出纵向滚动视口。",
                        )
                    },
                multiSelect = false,
            )
        val request =
            PermissionRequest(
                requestId = "q-other-no-focus",
                toolName = "AskUserQuestion",
                input = buildJsonObject {},
                questions = listOf(question),
            )
        compose.setContent {
            ZetaTheme {
                Box(modifier = androidx.compose.ui.Modifier.size(width = 360.dp, height = 340.dp)) {
                    Scaffold {
                        PromptSheet(
                            prompt = request,
                            onReply = { _, _ -> },
                            onElicit = { _, _, _, _ -> },
                        )
                    }
                }
            }
        }
        advanceUi(600)
        // 展开「其他」后不聚焦不输入，中途切走再立即重新勾选（测试退场中途复选仍能完整滚入视口）
        compose.onNodeWithText(Strings.composerQuestionOther()).performScrollTo().performClick()
        advanceUi(80)
        compose.onNodeWithText("方案 5").performClick()
        advanceUi(80)
        compose.onNodeWithText(Strings.composerQuestionOther()).performClick()
        advanceUi(1_200)
        val inputNode = compose.onNode(hasSetTextAction())
        val node = inputNode.assertIsDisplayed().fetchSemanticsNode()
        val unclippedHeight = with(compose.density) { node.size.height.toDp() }
        val fieldBounds = inputNode.getBoundsInRoot()
        val okBounds =
            compose.onNodeWithText(Strings.composerOk()).assertIsDisplayed().getBoundsInRoot()
        assertTrue(
            "展开「其他」（含中途复选、未聚焦输入）时，输入框高度 (${fieldBounds.height}) 不得被裁切（完整高 $unclippedHeight，fieldBounds=$fieldBounds，okBounds=$okBounds）",
            fieldBounds.height >= unclippedHeight - 1.dp,
        )
        assertTrue(
            "展开「其他」（含中途复选、未聚焦输入）时，输入框底边 (${fieldBounds.bottom}) 必须完整露出在底部按钮栏 (${okBounds.top}) 与 16dp 渐隐带上方",
            fieldBounds.bottom <= okBounds.top - 24.dp,
        )
    }
}
