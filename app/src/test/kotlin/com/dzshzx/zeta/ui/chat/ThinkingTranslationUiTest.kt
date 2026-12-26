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
import com.dzshzx.zeta.core.ThinkingTranslationState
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
        reasoningEffort: String = "",
        hasKey: Boolean = true,
        keyRev: Long = 1L,
    ) =
        HubDeviceCoreSettings(
            autoTitle = true,
            idleMinutes = 10,
            thinkingTranslateEnabled = enabled,
            thinkingTranslateBaseUrl = baseUrl,
            thinkingTranslateModel = model,
            thinkingTranslateReasoningEffort = reasoningEffort,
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
    fun collapsedRunningStreamingThinkingMakesZeroRequestsAndExpandedTranslatesClosedPrefix() {
        val requestedTexts = mutableListOf<String>()
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") { params ->
                val text = (params["text"] as JsonPrimitive).content
                synchronized(requestedTexts) { requestedTexts.add(text) }
                buildJsonObject {
                    put("status", "translated")
                    put("translation", "已闭合首段译文")
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings())

        val closedPrefix =
            "Component inspection reveals that ThinkingStepDetail utilizes StreamingMarkdown nested within FoldBlock inside TimelineNode, invalidating the initial alignment proposal."
        val runningText = "$closedPrefix\n\nSecond paragraph still streaming"
        var runningStep by
            mutableStateOf(
                ThinkingStep(
                    id = "th-running",
                    text = runningText,
                    running = true,
                    seconds = null,
                    live = true,
                ),
            )

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ZetaTheme {
                        Scaffold {
                            WorkGroup(
                                item = WorkItem("w-run", listOf(runningStep)),
                                live = { runningStep.running },
                                liveThinking = { runningStep },
                            )
                        }
                    }
                }
            }
        }
        // Collapsed live preview (ThinkingTailPreview) MUST keep original text & zero requests.
        advanceUi(300)
        assertEquals(0, requestedTexts.size)
        compose.onNodeWithText("已闭合首段译文", substring = true).assertDoesNotExist()

        // Expand while still running => closed prefix translates immediately, open tail stays
        // original.
        compose.onNodeWithText(Strings.chatThinking()).performClick()
        awaitNodes(hasText("已闭合首段译文", substring = true))
        compose.onNodeWithText("Second paragraph still streaming", substring = true).assertExists()
        assertEquals(listOf(closedPrefix), requestedTexts)

        // Transition running -> finished => closed prefix hits LRU (zero re-translate); only tail
        // translates.
        compose.runOnIdle {
            runningStep = runningStep.copy(running = false, seconds = 5)
        }
        compose.waitForIdle()
        awaitUi { synchronized(requestedTexts) { requestedTexts.size >= 2 } }
        assertEquals(listOf(closedPrefix, "Second paragraph still streaming"), requestedTexts)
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

    @Test
    fun selectThinkingControlKindFollowsStrictFiveLevelPriority() {
        val tr = ThinkingTranslationState.Translated("译文")
        val fail = ThinkingTranslationState.Failed(manual = false)
        val load = ThinkingTranslationState.Loading
        val idle = ThinkingTranslationState.Idle

        // 1. Any loading wins over failed, over-budget, and translated.
        assertEquals(
            ThinkingControlKind.Translating,
            selectThinkingControlKind(
                states = listOf(tr, fail, load, idle),
                withinAutoBudget = listOf(true, true, true, false),
                showOriginal = false,
                canManualRequest = true,
                autoEligible = true,
            ),
        )
        // 2. No loading + any failed wins over over-budget and translated.
        assertEquals(
            ThinkingControlKind.Retry,
            selectThinkingControlKind(
                states = listOf(tr, fail, idle),
                withinAutoBudget = listOf(true, true, false),
                showOriginal = false,
                canManualRequest = true,
                autoEligible = true,
            ),
        )
        // 3. No loading/failed + over-budget idle on autoEligible wins over translated toggle.
        assertEquals(
            ThinkingControlKind.Continue,
            selectThinkingControlKind(
                states = listOf(tr, idle),
                withinAutoBudget = listOf(true, false),
                showOriginal = false,
                canManualRequest = true,
                autoEligible = true,
            ),
        )
        // History replay (not autoEligible, nothing attempted) still shows Translate first.
        assertEquals(
            ThinkingControlKind.Translate,
            selectThinkingControlKind(
                states = listOf(idle, idle),
                withinAutoBudget = listOf(true, false),
                showOriginal = false,
                canManualRequest = true,
                autoEligible = false,
            ),
        )
        // Interrupted historical multi-segment translation with remaining in-budget Idle segments
        // MUST offer Continue instead of trapping the user on ShowOriginal.
        assertEquals(
            ThinkingControlKind.Continue,
            selectThinkingControlKind(
                states = listOf(tr, tr, idle, idle),
                withinAutoBudget = listOf(true, true, true, true),
                showOriginal = false,
                canManualRequest = true,
                autoEligible = false,
            ),
        )
        assertEquals(
            ThinkingControlKind.Continue,
            selectThinkingControlKind(
                states = listOf(ThinkingTranslationState.Skipped, idle),
                withinAutoBudget = listOf(true, true),
                showOriginal = false,
                canManualRequest = true,
                autoEligible = false,
            ),
        )
        // Offline / disabled with cached partial translation still allows toggling cached portion.
        assertEquals(
            ThinkingControlKind.ShowOriginal,
            selectThinkingControlKind(
                states = listOf(tr, idle),
                withinAutoBudget = listOf(true, true),
                showOriginal = false,
                canManualRequest = false,
                autoEligible = false,
            ),
        )
        // Live autoEligible step with in-budget Idle segments does NOT flash Continue before
        // auto driver launches.
        assertEquals(
            ThinkingControlKind.ShowOriginal,
            selectThinkingControlKind(
                states = listOf(tr, idle),
                withinAutoBudget = listOf(true, true),
                showOriginal = false,
                canManualRequest = true,
                autoEligible = true,
            ),
        )
        // 4. Translated toggle when no loading/failed/over-budget idle.
        assertEquals(
            ThinkingControlKind.ShowOriginal,
            selectThinkingControlKind(
                states = listOf(tr, ThinkingTranslationState.Skipped),
                withinAutoBudget = listOf(true, true),
                showOriginal = false,
                canManualRequest = true,
                autoEligible = true,
            ),
        )
        assertEquals(
            ThinkingControlKind.ShowTranslation,
            selectThinkingControlKind(
                states = listOf(tr),
                withinAutoBudget = listOf(true),
                showOriginal = true,
                canManualRequest = false,
                autoEligible = false,
            ),
        )
        // 5. Fallback Translate for untouched / skipped / disabled.
        assertEquals(
            ThinkingControlKind.Translate,
            selectThinkingControlKind(
                states = listOf(ThinkingTranslationState.Skipped),
                withinAutoBudget = listOf(true),
                showOriginal = false,
                canManualRequest = true,
                autoEligible = true,
            ),
        )
    }

    @Test
    fun partialFailureWithFencePassthroughRetriesOnlyFailedSegment() {
        val calls = mutableListOf<String>()
        var failSecond = true
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") { params ->
                val text = (params["text"] as JsonPrimitive).content
                synchronized(calls) { calls.add(text) }
                if (text.contains("SEG_TWO") && failSecond) {
                    buildJsonObject {
                        put("status", "error")
                        put("reason", "timeout")
                    }
                } else {
                    val tr = if (text.contains("SEG_ONE")) "第一段译文" else "第二段补翻译文"
                    buildJsonObject {
                        put("status", "translated")
                        put("translation", tr)
                    }
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings())

        val step =
            ThinkingStep(
                id = "th-partial-fail",
                text =
                    "SEG_ONE inspect code.\n\n```kotlin\nval fenced = 42\n```\n\nSEG_TWO verify outcome.",
                running = false,
                seconds = 6,
                live = true,
            )

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ZetaTheme { Scaffold { WorkGroup(item = WorkItem("w-partial", listOf(step))) } }
                }
            }
        }
        compose.onNodeWithText(Strings.chatThinkingDoneIn(6)).performClick()
        awaitNodes(hasText(Strings.chatThinkingRetryTranslate()))
        compose.onNodeWithText("第一段译文", substring = true).assertExists()
        compose.onNodeWithText("val fenced = 42", substring = true).assertExists()
        compose.onNodeWithText("SEG_TWO verify outcome.", substring = true).assertExists()
        // Fenced code block MUST NOT trigger any translation RPC.
        assertEquals(2, calls.size)
        assertTrue(calls.none { it.contains("val fenced = 42") })

        // Retry only re-sends SEG_TWO (SEG_ONE hits cache).
        failSecond = false
        compose.onNodeWithText(Strings.chatThinkingRetryTranslate()).performClick()
        awaitNodes(hasText("第二段补翻译文", substring = true))
        compose.onNodeWithText(Strings.chatThinkingShowOriginal()).assertExists()
        assertEquals(3, calls.size)
        assertTrue(calls.last().contains("SEG_TWO"))
    }

    @Test
    fun over24kLiveThinkingShowsContinueButtonAndTranslatesRemainingManually() {
        val callRecords = mutableListOf<Pair<String, Boolean>>()
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") { params ->
                val text = (params["text"] as JsonPrimitive).content
                val manual = (params["manual"] as JsonPrimitive).content == "true"
                synchronized(callRecords) { callRecords.add(text to manual) }
                val label = if (text.contains("TAIL_OVER")) "超预算续翻译文" else "前序自动译文"
                buildJsonObject {
                    put("status", "translated")
                    put("translation", label)
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings())

        // 16 paragraphs * ~1550 chars ≈ 24,800 chars > 24,000 rune auto budget.
        val bodyParagraphs = (0 until 16).map { i -> "P$i " + "alpha beta gamma ".repeat(90) }
        val longText = bodyParagraphs.joinToString("\n\n") + "\n\nTAIL_OVER remaining block."
        val step =
            ThinkingStep(
                id = "th-over-24k",
                text = longText,
                running = false,
                seconds = 20,
                live = true,
            )

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ZetaTheme { Scaffold { WorkGroup(item = WorkItem("w-over24k", listOf(step))) } }
                }
            }
        }
        compose.onNodeWithText(Strings.chatThinkingDoneIn(20)).performClick()
        awaitNodes(hasText(Strings.chatThinkingContinueTranslate()))
        val autoCalls = synchronized(callRecords) { callRecords.toList() }
        assertTrue("expected auto calls within budget", autoCalls.isNotEmpty())
        assertTrue("auto calls must use manual=false", autoCalls.all { !it.second })
        assertTrue(
            "tail over 24k must not auto-translate",
            autoCalls.none { it.first.contains("TAIL_OVER") },
        )

        // Click "Continue" => manual=true translates remaining over-budget segments.
        compose.onNodeWithText(Strings.chatThinkingContinueTranslate()).performClick()
        awaitNodes(hasText(Strings.chatThinkingShowOriginal()))
        val allCalls = synchronized(callRecords) { callRecords.toList() }
        val manualTailCalls = allCalls.filter { it.first.contains("TAIL_OVER") }
        assertEquals(1, manualTailCalls.size)
        assertTrue("continue must use manual=true", manualTailCalls.single().second)
    }

    @Test
    fun interruptedHistoricalMultiSegmentTranslationShowsContinueAndResumesRemaining() {
        val requested = mutableListOf<String>()
        val firstTwoStarted = java.util.concurrent.CountDownLatch(2)
        val releaseFirstTwo = java.util.concurrent.CountDownLatch(1)
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") { params ->
                val text = (params["text"] as JsonPrimitive).content
                synchronized(requested) { requested.add(text) }
                if (text.contains("HIST_SEG_0") || text.contains("HIST_SEG_1")) {
                    firstTwoStarted.countDown()
                    releaseFirstTwo.await(5, java.util.concurrent.TimeUnit.SECONDS)
                }
                val label =
                    when {
                        text.contains("HIST_SEG_0") -> "历史段零译文"
                        text.contains("HIST_SEG_1") -> "历史段一译文"
                        text.contains("HIST_SEG_2") -> "历史段二译文"
                        else -> "历史段三译文"
                    }
                buildJsonObject {
                    put("status", "translated")
                    put("translation", label)
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings())

        val fence = "```txt\nsep\n```"
        val body =
            listOf(
                    "HIST_SEG_0 inspect protocol handling.",
                    fence,
                    "HIST_SEG_1 inspect cache invalidation.",
                    fence,
                    "HIST_SEG_2 inspect button priority.",
                    fence,
                    "HIST_SEG_3 inspect resume path.",
                )
                .joinToString("\n\n")
        val step =
            ThinkingStep(
                id = "th-hist-interrupt",
                text = body,
                running = false,
                seconds = 9,
                live = false,
            )
        var occluded by mutableStateOf(false)

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(
                    LocalBackend provides Fixtures.workstation.id,
                    LocalPageOccluded provides occluded,
                ) {
                    ZetaTheme {
                        Scaffold { WorkGroup(item = WorkItem("w-hist-int", listOf(step))) }
                    }
                }
            }
        }

        // Expand historical step -> click Translate -> max concurrency 2 starts SEG_0 & SEG_1.
        compose.onNodeWithText(Strings.chatThinkingDoneIn(9)).performClick()
        advanceUi(200)
        compose.onNodeWithText(Strings.chatThinkingTranslate()).performClick()
        awaitUi { firstTwoStarted.count == 0L }
        // Occlude BEFORE releasing first 2 so driveSegments cancels and clears manualRun while
        // SEG_2 & SEG_3 are guaranteed Idle.
        compose.runOnIdle { occluded = true }
        advanceUi(100)
        releaseFirstTwo.countDown()
        advanceUi(200)

        // Un-occlude -> first 2 are cached Translated, SEG_2 & SEG_3 remain Idle => MUST expose
        // Continue rather than trapping the user on ShowOriginal.
        compose.runOnIdle { occluded = false }
        awaitNodes(hasText("历史段零译文", substring = true))
        awaitNodes(hasText("历史段一译文", substring = true))
        assertEquals(2, synchronized(requested) { requested.size })
        compose.onNodeWithText(Strings.chatThinkingContinueTranslate()).assertExists()
        compose.onNodeWithText(Strings.chatThinkingShowOriginal()).assertDoesNotExist()

        // Click Continue -> translates ONLY remaining SEG_2 & SEG_3 (SEG_0 & SEG_1 hit cache).
        compose.onNodeWithText(Strings.chatThinkingContinueTranslate()).performClick()
        awaitNodes(hasText("历史段二译文", substring = true))
        awaitNodes(hasText("历史段三译文", substring = true))
        compose.onNodeWithText(Strings.chatThinkingShowOriginal()).assertExists()
        assertEquals(4, synchronized(requested) { requested.size })
    }

    @Test
    fun expandedRunningThinkingStreamingChunksDoNotRecomposeCallerScope() {
        val transport =
            InMemoryHubTransport().onCore("system.translate_thinking") {
                buildJsonObject {
                    put("status", "translated")
                    put("translation", "流式首段译文")
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        pushCoreSettings(runtime, readySettings())

        val closedPrefix =
            "Component inspection reveals that ThinkingStepDetail utilizes StreamingMarkdown nested within FoldBlock inside TimelineNode, invalidating the initial alignment proposal."
        val baseStep =
            ThinkingStep(
                id = "th-recompose-iso",
                text = "$closedPrefix\n\nTail chunk 0",
                running = true,
                seconds = null,
                live = true,
            )
        var liveStep by mutableStateOf(baseStep)
        val callerRecompositions = AtomicInteger(0)

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ZetaTheme {
                        Scaffold {
                            callerRecompositions.incrementAndGet()
                            val presentation =
                                rememberThinkingTranslationPresentation(
                                    step = baseStep,
                                    text = baseStep.text,
                                    expanded = true,
                                    liveThinking = { liveStep },
                                )
                            ThinkingStepDetail(
                                step = baseStep,
                                segments = presentation.segments,
                                hasOpenTail = presentation.hasOpenTail,
                                openTailIndex = presentation.openTailIndex,
                                openTailTextProvider = presentation.openTailTextProvider,
                                fallbackText = baseStep.text,
                            )
                        }
                    }
                }
            }
        }
        awaitNodes(hasText("流式首段译文", substring = true))
        awaitNodes(hasText("Tail chunk 0", substring = true))

        val baselineRecompositions = callerRecompositions.get()
        // Append 15 incremental chunks within the open tail (no new segment closes).
        for (i in 1..15) {
            compose.runOnIdle {
                liveStep = liveStep.copy(text = liveStep.text + " token-$i")
            }
            compose.waitForIdle()
        }
        awaitNodes(hasText("token-15", substring = true))

        val extraRecompositions = callerRecompositions.get() - baselineRecompositions
        assertTrue(
            "流式尾段增量不应令外层调用作用域（WorkStepRow）逐 chunk 重组：extraRecompositions=$extraRecompositions",
            extraRecompositions <= 1,
        )
    }
}
