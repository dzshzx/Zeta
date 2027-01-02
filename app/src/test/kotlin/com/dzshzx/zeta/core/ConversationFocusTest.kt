package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.snapshots.Snapshot
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.ToolLookWire
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.chat.titleSaid
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ConversationFocusTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private var activeRuntime: ZetaRuntime? = null

    @After
    fun tearDown() {
        activeRuntime?.host?.shutdown()
        activeRuntime = null
    }

    private fun newRuntime(): ZetaRuntime =
        testRuntime(
                app,
                transport = InMemoryHubTransport(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
            .also {
                it.deviceSettings.useHost(Fixtures.workstation)
                it.conversations.renewBlank()
                activeRuntime = it
            }

    private fun idleMain() = shadowOf(Looper.getMainLooper()).idle()

    @Test
    fun runGuiTaskShowsLiveSubstepAndFallsBackToLocalizedStepTitleInGap() {
        val rt = newRuntime()
        val conv = rt.conversations.current
        val focus = conv.overlay!!
        val phone = conv.phone

        val runGuiStep =
            ToolStep(
                id = "toolu-fg-1",
                name = "mcp__${PhoneTools.SERVER}__run_gui_task",
                input = buildJsonObject { put("task", "打开设置并查看版本") },
                status = ToolStatus.Running,
                result = null,
                look =
                    ToolLook(
                        icon = "sparkle",
                        title = "手机操作：打开设置并查看版本",
                        phoneTool = "run_gui_task",
                    ),
            )
        conv.coreItems(listOf(WorkItem("w-fg", listOf(runGuiStep))))

        // 首次子步尚未到达（phone.currentCall == null）：回退 step.titleSaid()，杜绝裸英文 "run_gui_task"
        assertNull(phone.currentCall)
        assertEquals(Step("手机操作：打开设置并查看版本", StepKind.PHONE), focus.stepInfo)
        assertNotEquals("run_gui_task", focus.step)

        // 执行内部子步 1（无 toolUseId）：优先展示 phone.currentCall.text
        phone.reportCall(null, "open_app", buildJsonObject { put("app", "设置") })
        idleMain()
        val openCall = phone.currentCall
        assertNotNull(openCall)
        assertTrue("子步描述应包含目标应用：${openCall!!.text}", openCall.text.contains("设置"))
        assertEquals(Step(openCall.text, StepKind.PHONE), focus.stepInfo)

        // 执行内部子步 2（带不同 toolUseId）：仍优先展示最新子步 phone.currentCall.text
        phone.reportCall("sub-step-2", "tap", buildJsonObject { put("match", "关于手机") })
        idleMain()
        val tapCall = phone.currentCall
        assertNotNull(tapCall)
        assertTrue("子步描述应包含点击目标：${tapCall!!.text}", tapCall.text.contains("关于手机"))
        assertEquals(Step(tapCall.text, StepKind.PHONE), focus.stepInfo)

        // 子步结束后思考间隙（phone.currentCall == null）：回退 step.titleSaid()
        phone.onTurnEnded()
        idleMain()
        assertNull(phone.currentCall)
        assertEquals(Step("手机操作：打开设置并查看版本", StepKind.PHONE), focus.stepInfo)
        assertNotEquals("run_gui_task", focus.step)
    }

    @Test
    fun runGuiTaskWithoutCoreTitleNeverDegradesToRawToolName() {
        val rt = newRuntime()
        val conv = rt.conversations.current
        val focus = conv.overlay!!

        val runGuiStep =
            ToolStep(
                id = "toolu-fg-blank",
                name = "mcp__${PhoneTools.SERVER}__run_gui_task",
                input = JsonObject(emptyMap()),
                status = ToolStatus.Running,
                result = null,
                look = ToolLook(icon = "sparkle", title = "", phoneTool = "run_gui_task"),
            )
        conv.coreItems(listOf(WorkItem("w-fg-blank", listOf(runGuiStep))))

        assertEquals(Step(CoreStrings.chatToolGeneric(), StepKind.PHONE), focus.stepInfo)
        assertEquals(runGuiStep.titleSaid(), focus.step)
        assertNotEquals("run_gui_task", focus.step)
    }

    @Test
    fun runGuiTaskRemainsActiveWhenTrailingThinkingStepIsRunning() {
        val rt = newRuntime()
        val conv = rt.conversations.current
        val focus = conv.overlay!!
        val phone = conv.phone

        val runGuiStep =
            ToolStep(
                id = "toolu-fg-2",
                name = "mcp__${PhoneTools.SERVER}__run_gui_task",
                input = buildJsonObject { put("task", "查看天气") },
                status = ToolStatus.Running,
                result = null,
                look = ToolLook(icon = "sparkle", title = "手机操作：查看天气", phoneTool = "run_gui_task"),
            )
        val trailingThinking = ThinkingStep("th-1", "分析页面", running = true, seconds = null)
        conv.coreItems(listOf(WorkItem("w-fg-mix", listOf(runGuiStep, trailingThinking))))

        phone.reportCall(null, "screen", JsonObject(emptyMap()))
        idleMain()
        val screenCall = phone.currentCall!!
        assertEquals(Step(screenCall.text, StepKind.PHONE), focus.stepInfo)
    }

    @Test
    fun directPhoneToolMatchesOwnCallAndFallsBackToDescribeCallWhenUnmatched() {
        val rt = newRuntime()
        val conv = rt.conversations.current
        val focus = conv.overlay!!
        val phone = conv.phone

        val tapStep =
            ToolStep(
                id = "toolu-tap-1",
                name = "mcp__${PhoneTools.SERVER}__tap",
                input = buildJsonObject { put("match", "确认") },
                status = ToolStatus.Running,
                result = null,
                look = ToolLook(icon = "tap", title = "点按", phoneTool = "tap"),
            )
        conv.coreItems(listOf(WorkItem("w-tap", listOf(tapStep))))

        // 无 currentCall 时按 phone.describeCall 生成步骤文案
        assertNull(phone.currentCall)
        assertEquals(
            Step(phone.describeCall("tap", tapStep.input), StepKind.PHONE),
            focus.stepInfo,
        )

        // currentCall 匹配当前工具时采用 currentCall.text
        phone.reportCall("toolu-tap-1", "tap", buildJsonObject { put("match", "确认") })
        idleMain()
        assertEquals(Step(phone.currentCall!!.text, StepKind.PHONE), focus.stepInfo)
    }

    @Test
    fun thinkingTextAppendWithoutPreviewChangeDoesNotRecomputeFocusSnapshots() {
        val rt = newRuntime()
        val conv = rt.conversations.current
        val focus = conv.overlay!!

        var stepEvals = 0
        var thoughtEvals = 0
        val observedStep = derivedStateOf {
            stepEvals++
            focus.stepInfo
        }
        val observedThought = derivedStateOf {
            thoughtEvals++
            focus.thought
        }

        val initial =
            ThinkingStep(
                id = "th-iso-1",
                text = "第一段思考内容",
                running = true,
                seconds = null,
                preview = "分析问题",
            )
        conv.coreItems(listOf(WorkItem("w-iso", listOf(initial))))
        Snapshot.sendApplyNotifications()

        assertEquals(StepKind.THINKING, observedStep.value.kind)
        assertEquals("分析问题", observedThought.value)
        assertEquals("分析问题", conv.activeThinkingPreview)
        assertEquals(1, stepEvals)
        assertEquals(1, thoughtEvals)

        // 思考正文持续追加但 preview 未变化：focus.stepInfo 与 focus.thought 均不重算
        conv.coreItems(
            listOf(WorkItem("w-iso", listOf(initial.copy(text = "第一段思考内容，继续追加细节")))),
        )
        Snapshot.sendApplyNotifications()
        assertEquals(StepKind.THINKING, observedStep.value.kind)
        assertEquals("分析问题", observedThought.value)
        assertEquals(1, stepEvals)
        assertEquals(1, thoughtEvals)

        // preview 变化时：currentThought 实时更新，而 currentStep 仍不重算
        conv.coreItems(
            listOf(
                WorkItem(
                    "w-iso",
                    listOf(initial.copy(text = "第一段思考内容，继续追加细节，准备修复", preview = "定位根因")),
                ),
            ),
        )
        Snapshot.sendApplyNotifications()
        assertEquals("定位根因", conv.activeThinkingPreview)
        assertEquals("定位根因", observedThought.value)
        assertEquals(StepKind.THINKING, observedStep.value.kind)
        assertEquals(2, thoughtEvals)
        assertEquals(1, stepEvals)
    }

    @Test
    fun runGuiTaskPrioritizesLiveTurnHintAndCombinesSubstepWhenExecuting() {
        val rt = newRuntime()
        val conv = rt.conversations.current
        val focus = conv.overlay!!
        val phone = conv.phone

        val thinkingHint = "第 3/45 轮 · 视觉模型思考中"
        val stepThinking =
            ToolStep(
                id = "toolu-fg-hint",
                name = "mcp__${PhoneTools.SERVER}__run_gui_task",
                input = buildJsonObject { put("task", "查天气") },
                status = ToolStatus.Running,
                result = null,
                look =
                    ToolLook(
                        icon = "sparkle",
                        title = "手机操作：查天气",
                        phoneTool = "run_gui_task",
                        hint = thinkingHint,
                    ),
            )
        conv.coreItems(listOf(WorkItem("w-hint", listOf(stepThinking))))
        assertEquals(Step(thinkingHint, StepKind.PHONE), focus.stepInfo)

        // Even if a stale substep lingers during HTTP thinking phase, hint wins.
        phone.reportCall("stale-1", "tap", buildJsonObject { put("match", "旧按钮") })
        idleMain()
        assertEquals(Step(thinkingHint, StepKind.PHONE), focus.stepInfo)

        // When hint indicates a tool phase (not thinking) and currentCall is live, combine turn
        // prefix + call text.
        conv.coreItems(
            listOf(
                WorkItem(
                    "w-hint",
                    listOf(
                        stepThinking.copy(
                            look = stepThinking.look.copy(hint = "第 4/45 轮 · 点按"),
                        ),
                    ),
                ),
            ),
        )
        phone.reportCall("live-2", "tap", buildJsonObject { put("match", "搜索") })
        idleMain()
        val liveCallText = phone.currentCall!!.text
        assertEquals(Step("第 4/45 轮 · $liveCallText", StepKind.PHONE), focus.stepInfo)
    }

    @Test
    fun needsUserDetectionAndQuickContinueSendResumeMessage() {
        assertTrue(isRunGuiTaskNeedsUser("status: needs_user\nturns: 3\nreply:\n请输入验证码"))
        assertTrue(!isRunGuiTaskNeedsUser("status: completed\nreply:\nstatus: needs_user"))
        assertTrue(!isRunGuiTaskNeedsUser("status: error\nerror: boom"))
        assertTrue(!isRunGuiTaskNeedsUser(null))

        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val rt =
            testRuntime(
                app,
                transport = transport,
                attachHubBridge = true,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        rt.deviceSettings.useHost(Fixtures.workstation)
        rt.conversations.renewBlank()
        activeRuntime = rt
        val conv = rt.conversations.current
        val focus = conv.overlay!!

        val needsUserStep =
            ToolStep(
                id = "toolu-fg-nu",
                name = "mcp__${PhoneTools.SERVER}__run_gui_task",
                input = JsonObject(emptyMap()),
                status = ToolStatus.Success,
                result = "status: needs_user\nturns: 2\nreply:\n请输入短信验证码",
                look = ToolLook(icon = "sparkle", title = "手机操作", phoneTool = "run_gui_task"),
            )
        conv.coreItems(
            listOf(
                UserItem("u-1", "登录应用"),
                WorkItem("w-nu", listOf(needsUserStep)),
                AnswerItem("a-nu", "请先输入验证码。", streaming = false),
            ),
        )
        assertTrue(focus.needsUserResume)

        // Adding a new user turn clears needsUserResume.
        conv.coreItems(
            listOf(
                UserItem("u-1", "登录应用"),
                WorkItem("w-nu", listOf(needsUserStep)),
                AnswerItem("a-nu", "请先输入验证码。", streaming = false),
                UserItem("u-2", "已输入"),
            ),
        )
        assertTrue(!focus.needsUserResume)

        // Restore needs_user and verify resumeAfterNeedsUser sends expected prompt.
        conv.coreItems(
            listOf(
                UserItem("u-1", "登录应用"),
                WorkItem("w-nu", listOf(needsUserStep)),
            ),
        )
        assertTrue(focus.needsUserResume)
        focus.resumeAfterNeedsUser()
        val deadline = System.currentTimeMillis() + 5_000L
        while (transport.calls("chat.send").isEmpty() && System.currentTimeMillis() < deadline) {
            idleMain()
            Thread.sleep(20L)
        }
        val sent = transport.calls("chat.send")
        assertTrue("应发出 chat.send，实际调用：${transport.calls("chat.send")}", sent.isNotEmpty())
        assertTrue(
            sent.last().params.toString().contains("我已完成手动操作，请继续"),
        )
    }

    @Test
    fun supplementDuringActiveRunGuiTaskForwardsMessageToConversationSend() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val rt =
            testRuntime(
                app,
                transport = transport,
                attachHubBridge = true,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        rt.deviceSettings.useHost(Fixtures.workstation)
        rt.conversations.renewBlank()
        activeRuntime = rt
        val conv = rt.conversations.current
        val focus = conv.overlay!!

        val runGuiStep =
            ToolStep(
                id = "toolu-fg-sup",
                name = "mcp__${PhoneTools.SERVER}__run_gui_task",
                input = buildJsonObject { put("task", "打开商城") },
                status = ToolStatus.Running,
                result = null,
                look = ToolLook(icon = "sparkle", title = "手机操作", phoneTool = "run_gui_task"),
            )
        conv.coreItems(listOf(WorkItem("w-sup", listOf(runGuiStep))))
        focus.supplement("改买红色的")
        val deadline = System.currentTimeMillis() + 5_000L
        while (transport.calls("chat.send").isEmpty() && System.currentTimeMillis() < deadline) {
            idleMain()
            Thread.sleep(20L)
        }
        val sent = transport.calls("chat.send")
        assertTrue("应发出 chat.send，实际调用：${transport.calls("chat.send")}", sent.isNotEmpty())
        assertTrue(sent.last().params.toString().contains("改买红色的"))
    }

    @Test
    fun leanStepsToolLookGuiFieldsDriveNeedsUserResumeWithEmptyResult() {
        val parsed =
            HubWireJson.decode(
                    ToolLookWire.serializer(),
                    buildJsonObject {
                        put("icon", "sparkle")
                        put("title", "手机操作")
                        put("phone_tool", "run_gui_task")
                        put("gui_needs_user", true)
                        put("gui_standby_id", "ep-bak-9")
                        put("gui_standby_name", "备用视觉端点")
                    },
                    "tool_look",
                )
                .toToolLook()
        assertTrue(parsed.guiNeedsUser)
        assertEquals("ep-bak-9", parsed.guiStandbyId)
        assertEquals("备用视觉端点", parsed.guiStandbyName)

        val defaultLook =
            HubWireJson.decode(
                    ToolLookWire.serializer(),
                    buildJsonObject { put("icon", "sparkle") },
                    "tool_look",
                )
                .toToolLook()
        assertTrue(!defaultLook.guiNeedsUser)
        assertEquals("", defaultLook.guiStandbyId)
        assertEquals("", defaultLook.guiStandbyName)

        val rt = newRuntime()
        val conv = rt.conversations.current
        val focus = conv.overlay!!
        val leanNeedsUserStep =
            ToolStep(
                id = "toolu-fg-lean-nu",
                name = "mcp__${PhoneTools.SERVER}__run_gui_task",
                input = JsonObject(emptyMap()),
                status = ToolStatus.Success,
                result = "",
                look = parsed,
            )
        conv.coreItems(
            listOf(
                UserItem("u-lean-1", "登录应用"),
                WorkItem("w-lean-nu", listOf(leanNeedsUserStep)),
            ),
        )
        assertTrue("result 为空时 look.guiNeedsUser=true 仍须激活胶囊续跑", focus.latestRunGuiTaskNeedsUser)
        assertTrue(focus.needsUserResume)
    }
}
