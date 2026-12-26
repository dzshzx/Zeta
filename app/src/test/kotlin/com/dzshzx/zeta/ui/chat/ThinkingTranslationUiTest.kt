package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

class ThinkingTranslationUiTest : ComposeUiTest() {
    @After
    fun restoreLanguage() {
        UiLanguage.current = UiLanguage.SOURCE
    }

    private fun readySettings(
        enabled: Boolean = true,
        baseUrl: String = "https://api.example.com/v1",
        model: String = "gpt-4o-mini",
        hasKey: Boolean = true,
        keyRev: Long = 1L,
    ) =
        HubDeviceCoreSettings(
            autoTitle = true,
            idleMinutes = 10,
            thinkingTranslateEnabled = enabled,
            thinkingTranslateBaseUrl = baseUrl,
            thinkingTranslateModel = model,
            thinkingTranslateHasKey = hasKey,
            thinkingTranslateKeyRev = keyRev,
        )

    private fun pushCoreSettings(
        runtime: com.dzshzx.zeta.core.ZetaRuntime,
        cs: HubDeviceCoreSettings,
    ) {
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend = mapOf(Fixtures.workstation.id to cs),
            ),
        )
    }

    @Test
    fun singleFinishedLiveThinkingAutoTranslatesOnExpandTogglesAndHitsCache() {
        val calls = AtomicInteger(0)
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") { params ->
                calls.incrementAndGet()
                assertEquals("false", (params["manual"] as JsonPrimitive).content)
                buildJsonObject {
                    put("status", "translated")
                    put("translation", "这是自动翻译后的中文思维链内容。")
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings())

        val step =
            ThinkingStep(
                id = "th-single-live",
                text = "First inspect the request pipeline and verify timeout propagation.",
                running = false,
                seconds = 4,
                live = true,
            )

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ZetaTheme {
                        Scaffold { WorkGroup(item = WorkItem("w-single", listOf(step))) }
                    }
                }
            }
        }
        compose.waitForIdle()
        // Collapsed => 0 translation RPCs
        assertEquals(0, calls.get())

        // Expand => auto lazy translate (manual = false)
        compose.onNodeWithText(Strings.chatThinkingDoneIn(4)).performClick()
        awaitNodes(hasText("这是自动翻译后的中文思维链内容。", substring = true))
        assertEquals(1, calls.get())
        compose.onNodeWithText(Strings.chatThinkingShowOriginal()).assertExists()

        // Single tap toggle => original
        compose.onNodeWithText(Strings.chatThinkingShowOriginal()).performClick()
        compose.waitForIdle()
        compose
            .onNodeWithText("First inspect the request pipeline", substring = true)
            .assertExists()
        compose.onNodeWithText(Strings.chatThinkingShowTranslation()).assertExists()

        // Toggle back => translation
        compose.onNodeWithText(Strings.chatThinkingShowTranslation()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("这是自动翻译后的中文思维链内容。", substring = true).assertExists()

        // Collapse and re-expand => cache hit, zero extra RPCs
        compose.onNodeWithText(Strings.chatThinkingDoneIn(4)).performClick()
        advanceUi(400)
        compose.onNodeWithText(Strings.chatThinkingDoneIn(4)).performClick()
        advanceUi(400)
        compose.onNodeWithText("这是自动翻译后的中文思维链内容。", substring = true).assertExists()
        assertEquals(1, calls.get())
    }

    @Test
    fun multiStepWorkTimelineSeparatesLiveAutoAndHistoryManualTranslation() {
        val manualFlags = mutableListOf<Boolean>()
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") { params ->
                val manual = (params["manual"] as JsonPrimitive).content == "true"
                synchronized(manualFlags) { manualFlags.add(manual) }
                val text = (params["text"] as JsonPrimitive).content
                val translated = if (text.contains("LIVE_MULTI")) "实时多步译文内容" else "历史多步译文内容"
                buildJsonObject {
                    put("status", "translated")
                    put("translation", translated)
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings())

        val liveStep =
            ThinkingStep(
                id = "th-multi-live",
                text = "LIVE_MULTI reasoning block for testing auto lazy translate.",
                running = false,
                seconds = 2,
                live = true,
            )
        val historyStep =
            ThinkingStep(
                id = "th-multi-hist",
                text = "HIST_MULTI reasoning block that must not auto translate.",
                running = false,
                seconds = 6,
                live = false,
            )
        val toolStep =
            ToolStep(
                id = "tool-1",
                name = "Read",
                input = null,
                status = ToolStatus.Success,
                result = "ok",
                look = ToolLook("file", "Read main.go"),
            )
        val item = WorkItem("w-multi", listOf(liveStep, historyStep, toolStep))

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ZetaTheme { Scaffold { WorkGroup(item = item) } }
                }
            }
        }
        compose.waitForIdle()
        assertEquals(0, manualFlags.size)

        // Expand work group timeline (steps still collapsed => 0 requests)
        compose.onNodeWithText(workSummarySaid(item.steps)).performClick()
        advanceUi(400)
        assertEquals(0, manualFlags.size)

        // Expand history thinking step => 0 auto requests, shows manual Translate button
        compose.onNodeWithText(Strings.chatThinkingDoneIn(6)).performClick()
        advanceUi(400)
        compose.onNodeWithText("HIST_MULTI reasoning block", substring = true).assertExists()
        compose.onNodeWithText(Strings.chatThinkingTranslate()).assertExists()
        assertEquals(0, manualFlags.size)

        // Click manual Translate => manual = true
        compose.onNodeWithText(Strings.chatThinkingTranslate()).performClick()
        awaitNodes(hasText("历史多步译文内容", substring = true))
        assertEquals(listOf(true), manualFlags)

        // Expand live thinking step => auto lazy translate (manual = false)
        compose.onNodeWithText(Strings.chatThinkingDoneIn(2)).performClick()
        awaitNodes(hasText("实时多步译文内容", substring = true))
        assertEquals(listOf(true, false), manualFlags)
    }

    @Test
    fun failureFallsBackSilentlyAndAllowsManualRetryAndKeyRevInvalidation() {
        val attempts = AtomicInteger(0)
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") {
                val n = attempts.incrementAndGet()
                if (n == 1) {
                    buildJsonObject {
                        put("status", "error")
                        put("reason", "upstream 401")
                    }
                } else {
                    buildJsonObject {
                        put("status", "translated")
                        put("translation", "重试成功后的译文")
                    }
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings(keyRev = 1L))

        val step =
            ThinkingStep(
                id = "th-fail",
                text = "Original English thinking text that fails on first try.",
                running = false,
                seconds = 3,
                live = true,
            )

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ZetaTheme {
                        Scaffold { WorkGroup(item = WorkItem("w-fail", listOf(step))) }
                    }
                }
            }
        }
        compose.onNodeWithText(Strings.chatThinkingDoneIn(3)).performClick()
        awaitNodes(hasText(Strings.chatThinkingRetryTranslate()))
        compose.onNodeWithText("Original English thinking text", substring = true).assertExists()
        assertEquals(1, attempts.get())

        // Manual retry succeeds
        compose.onNodeWithText(Strings.chatThinkingRetryTranslate()).performClick()
        awaitNodes(hasText("重试成功后的译文", substring = true))
        assertEquals(2, attempts.get())

        // Rotating keyRev invalidates cached entry and triggers fresh auto translate on expanded
        // live step
        compose.runOnIdle { pushCoreSettings(runtime, readySettings(keyRev = 2L)) }
        awaitNodes(hasText("重试成功后的译文", substring = true))
        assertEquals(3, attempts.get())
    }

    @Test
    fun runningStreamingThinkingStaysOriginalAndMakesZeroRequests() {
        val calls = AtomicInteger(0)
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") {
                calls.incrementAndGet()
                buildJsonObject {
                    put("status", "translated")
                    put("translation", "不应该出现")
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings())

        val runningStep =
            ThinkingStep(
                id = "th-running",
                text = "Streaming live thought tail content",
                running = true,
                seconds = null,
                live = true,
            )

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ZetaTheme {
                        Scaffold {
                            WorkGroup(
                                item = WorkItem("w-run", listOf(runningStep)),
                                live = { true },
                            )
                        }
                    }
                }
            }
        }
        advanceUi(300)
        assertEquals(0, calls.get())
        compose.onNodeWithText("不应该出现", substring = true).assertDoesNotExist()
    }

    @Test
    fun disabledStateShowsManualTranslateControlWhenReady() {
        val calls = AtomicInteger(0)
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") { params ->
                val n = calls.incrementAndGet()
                if (n == 1) {
                    assertEquals("false", (params["manual"] as JsonPrimitive).content)
                    buildJsonObject { put("status", "disabled") }
                } else {
                    assertEquals("true", (params["manual"] as JsonPrimitive).content)
                    buildJsonObject {
                        put("status", "translated")
                        put("translation", "手动恢复翻译成功")
                    }
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings())

        val step =
            ThinkingStep(
                id = "th-disabled",
                text = "Original text when server initially replies disabled.",
                running = false,
                seconds = 2,
                live = true,
            )

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ZetaTheme {
                        Scaffold { WorkGroup(item = WorkItem("w-disabled", listOf(step))) }
                    }
                }
            }
        }
        compose.onNodeWithText(Strings.chatThinkingDoneIn(2)).performClick()
        awaitNodes(hasText(Strings.chatThinkingTranslate()))
        assertEquals(1, calls.get())

        compose.onNodeWithText(Strings.chatThinkingTranslate()).performClick()
        awaitNodes(hasText("手动恢复翻译成功", substring = true))
        assertEquals(2, calls.get())
    }

    @Test
    fun autoTranslateRespectsPageOcclusionAndLifecycleStarted() {
        val calls = AtomicInteger(0)
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") {
                val n = calls.incrementAndGet()
                buildJsonObject {
                    put("status", "translated")
                    put("translation", "自动翻译结果-$n")
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings(keyRev = 1L))

        val step =
            ThinkingStep(
                id = "th-gated",
                text = "Live thought gated by occlusion and lifecycle.",
                running = false,
                seconds = 3,
                live = true,
            )

        var occluded by mutableStateOf(true)
        val owner =
            object : LifecycleOwner {
                val registry = LifecycleRegistry(this)
                override val lifecycle: Lifecycle
                    get() = registry
            }
        owner.registry.currentState = Lifecycle.State.CREATED

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(
                    LocalBackend provides Fixtures.workstation.id,
                    LocalPageOccluded provides occluded,
                    LocalLifecycleOwner provides owner,
                ) {
                    ZetaTheme {
                        Scaffold { WorkGroup(item = WorkItem("w-gated", listOf(step))) }
                    }
                }
            }
        }

        // Expand while both occluded and CREATED => zero requests
        compose.onNodeWithText(Strings.chatThinkingDoneIn(3)).performClick()
        advanceUi(300)
        assertEquals(0, calls.get())

        // Un-occlude while still CREATED => still zero requests
        compose.runOnIdle { occluded = false }
        advanceUi(300)
        assertEquals(0, calls.get())

        // Move to STARTED => auto translates immediately
        compose.runOnIdle { owner.registry.currentState = Lifecycle.State.STARTED }
        awaitNodes(hasText("自动翻译结果-1", substring = true))
        assertEquals(1, calls.get())

        // Occlude again and rotate keyRev => zero new requests while occluded
        compose.runOnIdle {
            occluded = true
            pushCoreSettings(runtime, readySettings(keyRev = 2L))
        }
        advanceUi(300)
        assertEquals(1, calls.get())

        // Un-occlude => auto translates immediately with fresh keyRev
        compose.runOnIdle { occluded = false }
        awaitNodes(hasText("自动翻译结果-2", substring = true))
        assertEquals(2, calls.get())
    }

    @Test
    fun translateControlSitsInlineAfterHeaderChevronAndHidesWhenCollapsed() {
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") {
                buildJsonObject {
                    put("status", "translated")
                    put("translation", "同行内嵌布局译文内容。")
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings())

        val step =
            ThinkingStep(
                id = "th-inline-b-prime",
                text = "Inspect fold header geometry for inline translation toggle.",
                running = false,
                seconds = 4,
                live = true,
            )

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ZetaTheme {
                        Scaffold { WorkGroup(item = WorkItem("w-inline", listOf(step))) }
                    }
                }
            }
        }
        compose.waitForIdle()
        // Collapsed => control never rendered
        compose.onNodeWithText(Strings.chatThinkingShowOriginal()).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatThinkingTranslate()).assertDoesNotExist()

        // Expand => control shares the header row right after header title/chevron, above body
        val headerText = Strings.chatThinkingDoneIn(4)
        compose.onNodeWithText(headerText).performClick()
        awaitNodes(hasText("同行内嵌布局译文内容。", substring = true))

        val headerBounds = compose.onNodeWithText(headerText).getUnclippedBoundsInRoot()
        val controlBounds =
            compose.onNodeWithText(Strings.chatThinkingShowOriginal()).getUnclippedBoundsInRoot()
        val bodyBounds =
            compose.onNodeWithText("同行内嵌布局译文内容。", substring = true).getUnclippedBoundsInRoot()

        // Same horizontal header band (not dropped onto a separate row below header)
        assertTrue(
            "翻译按钮应与思考标题处于同一行：header=$headerBounds, control=$controlBounds",
            controlBounds.top < headerBounds.bottom && headerBounds.top < controlBounds.bottom,
        )
        // Positioned right after header title + chevron (not flush-right across empty gap)
        assertTrue(
            "翻译按钮应紧邻标题行右侧：header=$headerBounds, control=$controlBounds",
            controlBounds.left >= headerBounds.right &&
                (controlBounds.left - headerBounds.right) < 64.dp,
        )
        // Body sits directly below the header row
        assertTrue(
            "思考正文应位于标题行下方：control=$controlBounds, body=$bodyBounds",
            bodyBounds.top >= headerBounds.bottom,
        )

        // Collapse => control disappears cleanly
        compose.onNodeWithText(headerText).performClick()
        advanceUi(400)
        compose.onNodeWithText(Strings.chatThinkingShowOriginal()).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatThinkingShowTranslation()).assertDoesNotExist()
    }

    @Test
    fun longEnglishHeaderWithTokensKeepsInlineTranslationToggleVisibleAndClickable() {
        UiLanguage.current = "en"
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") {
                buildJsonObject {
                    put("status", "translated")
                    put("translation", "Translated long header thinking block.")
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings())

        val step =
            ThinkingStep(
                id = "th-long-en",
                text = "Original long English reasoning text.",
                running = false,
                seconds = 14,
                thoughtTokens = 2400L,
                live = true,
            )

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ZetaTheme {
                        Scaffold { WorkGroup(item = WorkItem("w-long-en", listOf(step))) }
                    }
                }
            }
        }
        val titlePrefix = Strings.chatThinkingDoneIn(14)
        compose.onNodeWithText(titlePrefix, substring = true).performClick()
        awaitNodes(hasText("Translated long header thinking block.", substring = true))

        // Switch to Original so the longer "Translation" label is displayed
        compose.onNodeWithText(Strings.chatThinkingShowOriginal()).performClick()
        compose.waitForIdle()
        val toggleNode = compose.onNodeWithText(Strings.chatThinkingShowTranslation())
        val toggleBounds = toggleNode.getUnclippedBoundsInRoot()
        val headerBounds =
            compose.onNodeWithText(titlePrefix, substring = true).getUnclippedBoundsInRoot()
        assertTrue(
            "英文长标题下 Translation 按钮必须保持可见宽度且与标题同行：header=$headerBounds, toggle=$toggleBounds",
            toggleBounds.right > toggleBounds.left &&
                toggleBounds.top < headerBounds.bottom &&
                headerBounds.top < toggleBounds.bottom,
        )
        toggleNode.performClick()
        compose.waitForIdle()
        compose
            .onNodeWithText("Translated long header thinking block.", substring = true)
            .assertExists()
    }
}
