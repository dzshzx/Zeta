package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.snapshots.Snapshot
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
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
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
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
}
