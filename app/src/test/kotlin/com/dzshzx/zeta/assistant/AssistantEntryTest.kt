package com.dzshzx.zeta.assistant

import android.Manifest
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
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.AnswerImages
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.ImageStore
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SetupState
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
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.MainActivity
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 数字助理的入口和浮窗，原先由设备脚本 assistant.sh、assistant-chat-window.sh 在模拟器上点着核对（现为 devicetest 的
 * AssistantTest、AssistantChatWindowTest）：
 * - 清单里注册了语音交互服务（带 BIND_VOICE_INTERACTION 和 voice_interaction 元数据）、它的会话服务、识别服务、ASSIST 入口；
 * - ASSIST 带来的问题预填进输入框，发出去新开对话，设置里单独定的模型和思考强度随这个对话一起交给核心；
 * - 面板跟着对话的条目流式出字、显示工具步骤，回答中点停止键打断的是这个对话；
 * - 点「在 Zeta 中继续」打开 MainActivity 并带上这个对话。
 *
 * 系统真的把 ASSIST 交给 Zeta、长按电源键唤起由 devicetest 的 AssistantTest 在模拟器上和手动核对管。
 */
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

    /** 带着输入框里的「hello」打开数字助理面板并点发送，[block] 里核对之后的事；结束时关掉运行时。 */
    private fun askHello(block: (ZetaRuntime, InMemoryHubTransport) -> Unit) {
        Settings.of(app).apply {
            env = Fixtures.env
            assistantModel = "haiku"
            assistantEffort = "low"
        }
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                registerProcess = true,
            )
        runtime.platform.environment.setup = SetupState.Ready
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
            // 取不到的图记在全局的 ImageStore 里，不清掉的话同一进程里再跑会直接判失败、不再发请求
            ImageStore.clearMemory()
        }
    }

    /** 浮窗不在主界面的应用壳里：回答里的代码块照样跟着全局折行设置，点开关写回设置。 */
    @Test
    fun answerCodeBlockFollowsGlobalWrap() = askHello { runtime, transport ->
        transport.awaitCall("bg.open_and_send")
        // 中枢连上时会推来设置（默认折行），等它到了再关掉
        runtime.deviceSettings.setWrapLines(false)
        asking(runtime)
            .coreItems(listOf(AnswerItem("a1", "```kotlin\nval x = 1\n```", streaming = false)))
        // 解析完以前显示的是原文占位，等代码块画出来（有了「复制代码」按钮）
        awaits(hasContentDescription(Strings.markdownCopyCode()), "代码块")
        // 全局关着折行，按钮是「自动折行」；漏接设置时会退回默认的折行，按钮变成「取消折行」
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
        // 浮窗漏接中枢桥接时取图悄悄失败、一直显示取不到，不会发这个请求
        awaits("取图请求") { transport.calls("image").isNotEmpty() }
        val call = transport.calls("image").first().params
        assertEquals(path, call.str("path"))
        assertEquals(runtime.bridge.convIdOf(asked), call.str("conv_id"))
    }

    @Test
    fun askStreamStopAndContinueInZeta() = askHello { runtime, transport ->
        // 新开的对话，模型和思考强度随打开一起交给中枢
        val sent = transport.awaitCall("bg.open_and_send")
        assertEquals("haiku", sent.params.str("model"))
        assertEquals("low", sent.params.str("effort"))
        assertEquals("hello", sent.params.str("text")?.substringBefore('\n'))
        val asked = asking(runtime)
        val convId = checkNotNull(runtime.bridge.convIdOf(asked))
        // 核心推来：这一轮在进行
        asked.core { it.copy(busy = true) }

        // 面板跟着条目流式出字、显示工具步骤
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

        // 回答中的停止键打断的是这个对话
        compose.onNode(hasContentDescription("停止")).performClick()
        assertEquals(convId, transport.awaitCall("interrupt").params.str("conv_id"))

        // 「在 Zeta 中继续」：打开 Zeta，切到这个对话
        compose.onNodeWithText("在 Zeta 中继续").performClick()
        val next = shadowOf(app).nextStartedActivity
        assertEquals(component(MainActivity::class.java), next.component)
        assertEquals(
            asked.openKey,
            next.getStringExtra("com.dzshzx.zeta.extra.CONVERSATION"),
        )
    }

    /** 数字助理开的那个对话：发出去以后放在后台跑（不是聊天页上的当前对话）。 */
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

    /** 等面板上出现含 [text] 的字。 */
    private fun shows(text: String) = awaits(hasText(text, substring = true), "「$text」")

    /** 等面板上出现符合 [matcher] 的节点。 */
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
