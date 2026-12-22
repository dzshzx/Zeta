package com.dzshzx.zeta.assistant

import android.Manifest
import android.animation.ValueAnimator
import android.app.Application
import android.app.SearchManager
import android.content.ComponentName
import android.content.Intent
import android.content.pm.PackageManager
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.lifecycle.Lifecycle
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.AnswerImages
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.ImageStore
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.coreItems
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.testRuntime
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.MainActivity
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AssistantEntryTest {
    @get:Rule val compose = createEmptyComposeRule()
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun component(cls: Class<*>) = ComponentName(app, cls)

    @Test
    fun manifestRegistersTheAssistant() {
        val pm = app.packageManager
        val voice =
            pm.queryIntentServices(
                    Intent("android.service.voice.VoiceInteractionService")
                        .setPackage(app.packageName),
                    PackageManager.GET_META_DATA,
                )
                .single()
                .serviceInfo
        assertEquals(ZetaVoiceInteractionService::class.java.name, voice.name)
        assertEquals(Manifest.permission.BIND_VOICE_INTERACTION, voice.permission)
        assertNotNull(voice.metaData?.getInt("android.voice_interaction")?.takeIf { it != 0 })
        assertEquals(
            Manifest.permission.BIND_VOICE_INTERACTION,
            pm.getServiceInfo(component(ZetaVoiceInteractionSessionService::class.java), 0)
                .permission,
        )

        val recognition =
            pm.queryIntentServices(
                    Intent("android.speech.RecognitionService").setPackage(app.packageName),
                    PackageManager.GET_META_DATA,
                )
                .single()
                .serviceInfo
        assertEquals(ZetaRecognitionService::class.java.name, recognition.name)
        assertNotNull(recognition.metaData?.getInt("android.speech")?.takeIf { it != 0 })

        val assist =
            pm.queryIntentActivities(
                    Intent(Intent.ACTION_ASSIST).setPackage(app.packageName),
                    0,
                )
                .single()
                .activityInfo
        assertEquals(AssistantActivity::class.java.name, assist.name)
        assertTrue("别的应用和系统要能打开它", assist.exported)
    }

    private fun askHello(block: (ZetaRuntime, InMemoryHubTransport) -> Unit) {
        Settings.of(app).apply {
            assistantBackend = Fixtures.workstation.id
            assistantModel = "haiku"
            assistantEffort = "low"
        }
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .setSnapshot(
                    com.dzshzx.zeta.core.hub.wire.StateWire(
                        seq = 1L,
                        backend = Fixtures.workstation.id,
                        devices =
                            listOf(
                                com.dzshzx.zeta.core.hub.wire.DeviceWire(
                                    id = Fixtures.workstation.id,
                                    customName = Fixtures.workstation.name,
                                    target = Fixtures.workstation.target,
                                    home = Fixtures.workstation.home,
                                    defaultCwd = Fixtures.workstation.defaultCwd,
                                ),
                            ),
                    ),
                )
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                registerProcess = true,
            )
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
        try {
            val launch =
                Intent(app, AssistantActivity::class.java)
                    .setAction(Intent.ACTION_ASSIST)
                    .putExtra(SearchManager.QUERY, "hello")
            ActivityScenario.launch<AssistantActivity>(launch).use { _ ->
                compose.mainClock.autoAdvance = false
                compose.onNodeWithText("hello").assertExists()
                compose.onNode(hasContentDescription("发送")).performClick()
                compose.mainClock.advanceTimeBy(500)
                block(runtime, transport)
            }
        } finally {
            runtime.host.shutdown()
            ZetaRuntime.setForTest(null)
            ImageStore.clearMemory()
        }
    }

    @Test
    fun answerCodeBlockFollowsGlobalWrap() = askHello { runtime, transport ->
        transport.awaitCall("bg.open_and_send")
        runtime.deviceSettings.setWrapLines(false)
        asking(runtime)
            .coreItems(listOf(AnswerItem("a1", "```kotlin\nval x = 1\n```", streaming = false)))
        awaits(hasContentDescription(Strings.markdownCopyCode()), "代码块")
        compose.onNode(hasContentDescription(Strings.markdownWrapLines())).performClick()
        settle()
        assertTrue("点开关写回全局设置", runtime.deviceSettings.wrapLines)
        compose.onNode(hasContentDescription(Strings.markdownUnwrapLines())).assertExists()
    }

    @Test
    fun answerFileImageFetchesThroughHub() = askHello { runtime, transport ->
        transport.awaitCall("bg.open_and_send")
        val asked = asking(runtime)
        val path = "/workspace/assistant-entry/shot.png"
        asked.coreItems(
            listOf(
                AnswerItem(
                    "a1",
                    "截好了",
                    streaming = false,
                    answerImages = AnswerImages("截好了", listOf(listOf(FileImage(path)))),
                ),
            ),
        )
        awaits("取图请求") { transport.calls("image").isNotEmpty() }
        val call = transport.calls("image").first().params
        assertEquals(path, call.str("path"))
        assertEquals(runtime.bridge.convIdOf(asked), call.str("conv_id"))
    }

    @Test
    fun askStreamStopAndContinueInZeta() = askHello { runtime, transport ->
        val sent = transport.awaitCall("bg.open_and_send")
        assertEquals("haiku", sent.params.str("model"))
        assertEquals("low", sent.params.str("effort"))
        assertEquals("hello", sent.params.str("text")?.substringBefore('\n'))
        val asked = asking(runtime)
        val convId = checkNotNull(runtime.bridge.convIdOf(asked))
        asked.core { it.copy(busy = true) }

        asked.coreItems(listOf(AnswerItem("a1", "assistant-thi", streaming = true)))
        shows("assistant-thi")
        val tool =
            ToolStep(
                "t1",
                "Bash",
                buildJsonObject { put("command", "echo hi") },
                ToolStatus.Running,
                null,
                look = ToolLook(icon = "terminal", title = "echo hi"),
            )
        asked.coreItems(
            listOf(
                WorkItem("w1", listOf(tool)),
                AnswerItem("a1", "assistant-thinking", streaming = true),
            ),
        )
        shows("assistant-thinking")
        shows("第 1 步")

        compose.onNode(hasContentDescription("停止")).performClick()
        assertEquals(convId, transport.awaitCall("interrupt").params.str("conv_id"))

        compose.onNodeWithText("在 Zeta 中继续").performClick()
        val next = shadowOf(app).nextStartedActivity
        assertEquals(component(MainActivity::class.java), next.component)
        assertEquals(
            asked.openKey,
            next.getStringExtra("com.dzshzx.zeta.extra.CONVERSATION"),
        )
    }

    @Test
    fun askingMicHomeDoesNotLeaveZombieShowingOrDropNewQuery() {
        val runtime =
            testRuntime(
                app,
                transport = InMemoryHubTransport().installDefaultConvHandlers(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                registerProcess = true,
            )
        try {
            val launch =
                Intent(app, AssistantActivity::class.java)
                    .setAction(Intent.ACTION_ASSIST)
                    .putExtra(SearchManager.QUERY, "first")
            ActivityScenario.launch<AssistantActivity>(launch).use { scenario ->
                compose.mainClock.autoAdvance = false
                compose.onNodeWithText("first").assertExists()
                assertTrue(AssistantActivity.showing)

                scenario.onActivity { it.setAskingMicForTest(true) }
                scenario.moveToState(Lifecycle.State.CREATED)
                assertFalse(
                    "权限弹窗期间切 Home 进 onStop 后，showing 必须立刻清零防阻塞后续唤起",
                    AssistantActivity.showing,
                )

                // 模拟 singleTask 再唤起先清掉 GrantPermissionsActivity 触发 ActivityResult(RESULT_CANCELED)
                // -> onAsking(false)
                scenario.onActivity { it.setAskingMicForTest(false) }
                assertFalse(
                    "后台滞留态收到 onAsking(false) 时 showing 仍须保持 false",
                    AssistantActivity.showing,
                )

                val reinvoke =
                    Intent(app, AssistantActivity::class.java)
                        .setAction(Intent.ACTION_ASSIST)
                        .putExtra(SearchManager.QUERY, "reinvoke-after-home")
                scenario.onActivity { activity ->
                    val onNewIntent =
                        AssistantActivity::class
                            .java
                            .getDeclaredMethod(
                                "onNewIntent",
                                Intent::class.java,
                            )
                    onNewIntent.isAccessible = true
                    onNewIntent.invoke(activity, reinvoke)
                }
                scenario.moveToState(Lifecycle.State.RESUMED)
                settle()
                assertTrue(AssistantActivity.showing)
                compose.onNodeWithText("reinvoke-after-home").assertExists()

                scenario.moveToState(Lifecycle.State.CREATED)
                var finished = false
                scenario.onActivity { finished = it.isFinishing }
                assertTrue("僵尸 askingMic 清除后，再次切后台应正常关闭浮窗", finished)
                assertFalse(AssistantActivity.showing)
            }
        } finally {
            runtime.host.shutdown()
            ZetaRuntime.setForTest(null)
            ImageStore.clearMemory()
        }
    }

    @Test
    fun dismissAtZeroAnimationScaleClosesImmediatelyWithout200msDeadWindow() {
        val runtime =
            testRuntime(
                app,
                transport = InMemoryHubTransport().installDefaultConvHandlers(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                registerProcess = true,
            )
        val setDurationScale =
            ValueAnimator::class.java.getMethod("setDurationScale", Float::class.javaPrimitiveType)
        val previousScale = ValueAnimator.getDurationScale()
        setDurationScale.invoke(null, 0f)
        try {
            val launch = Intent(app, AssistantActivity::class.java).setAction(Intent.ACTION_ASSIST)
            ActivityScenario.launch<AssistantActivity>(launch).use { scenario ->
                compose.mainClock.autoAdvance = false
                var finishedImmediately = false
                scenario.onActivity { activity ->
                    activity.dismissForTest()
                    finishedImmediately = activity.isFinishing
                }
                assertTrue("0x 动画缩放下 dismiss() 必须立即 finish，不留 200ms 死窗", finishedImmediately)
                assertFalse("0x 关窗后 showing 立刻归零", AssistantActivity.showing)
            }
        } finally {
            setDurationScale.invoke(null, previousScale)
            runtime.host.shutdown()
            ZetaRuntime.setForTest(null)
            ImageStore.clearMemory()
        }
    }

    @Test
    fun onNewIntentAppliesNewAssistQuery() {
        Settings.of(app).apply { assistantBackend = Fixtures.workstation.id }
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                registerProcess = true,
            )
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
        try {
            val launch =
                Intent(app, AssistantActivity::class.java)
                    .setAction(Intent.ACTION_ASSIST)
                    .putExtra(SearchManager.QUERY, "first query")
            ActivityScenario.launch<AssistantActivity>(launch).use { scenario ->
                compose.mainClock.autoAdvance = false
                compose.onNodeWithText("first query").assertExists()
                scenario.onActivity { activity ->
                    val method =
                        AssistantActivity::class
                            .java
                            .getDeclaredMethod(
                                "onNewIntent",
                                Intent::class.java,
                            )
                    method.isAccessible = true
                    method.invoke(
                        activity,
                        Intent(app, AssistantActivity::class.java)
                            .setAction(Intent.ACTION_ASSIST)
                            .putExtra(SearchManager.QUERY, "updated query"),
                    )
                }
                compose.waitForIdle()
                compose.onNodeWithText("updated query").assertExists()
            }
        } finally {
            runtime.host.shutdown()
            ZetaRuntime.setForTest(null)
            ImageStore.clearMemory()
        }
    }

    private fun asking(runtime: ZetaRuntime): Conversation {
        val deadline = System.currentTimeMillis() + 5_000
        while (true) {
            settle()
            runtime.conversations.liveConversations
                .firstOrNull { it !== runtime.conversations.current }
                ?.let {
                    return it
                }
            check(System.currentTimeMillis() < deadline) { "5 秒内数字助理没开成对话" }
        }
    }

    private fun shows(text: String) = awaits(hasText(text, substring = true), "「$text」")

    private fun awaits(matcher: SemanticsMatcher, what: String) =
        awaits("面板上出现$what") { compose.onAllNodes(matcher).fetchSemanticsNodes().isNotEmpty() }

    /** 等到 [done] 成立。解析回答的 Markdown、取图都在后台线程上，不算在 Compose 的空闲判断里，所以按真实时间设截止，边等边拨时钟。 */
    private fun awaits(what: String, done: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 10_000
        while (!done()) {
            check(System.currentTimeMillis() < deadline) { "10 秒内没等到$what" }
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
            Thread.sleep(5)
        }
    }

    private fun settle() {
        compose.mainClock.advanceTimeBy(300)
        compose.waitForIdle()
    }
}
