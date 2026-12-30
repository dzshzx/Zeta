package com.dzshzx.zeta.core

import androidx.compose.runtime.mutableStateOf
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.core.hub.HubDevicesDecoder
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import java.util.ArrayDeque
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ThinkingTranslationTest {
    private fun makeKey(
        backend: String = "host-a",
        locale: String = "zh-Hans",
        baseUrl: String = "https://api.example.com/v1",
        model: String = "gpt-4o-mini",
        keyRev: Long = 1L,
        text: String = "Let us think step by step about the architecture.",
        reasoningEffort: String = "",
    ): ThinkingTranslationKey =
        ThinkingTranslationKey(
            backend = backend,
            targetLocale = locale,
            baseUrl = baseUrl,
            model = model,
            keyRev = keyRev,
            contentHash = ThinkingTranslationStore.hashContent(text),
            reasoningEffort = reasoningEffort,
        )

    private fun testBridge(transport: InMemoryHubTransport): HubBridge =
        HubBridge(clientProvider = { transport }).also { it.bindClient(transport) }

    @Test
    fun lruEvictsByMaxEntriesAndMaxBytes() {
        val storeByEntries =
            ThinkingTranslationStore(
                maxEntries = 3,
                maxBytes = 4L * 1024L * 1024L,
                publish = { it() },
            )
        val keys = (1..4).map { i -> makeKey(text = "thought-$i") }
        keys.forEachIndexed { idx, k ->
            storeByEntries.putForTest(k, ThinkingTranslationState.Translated("translated-$idx"))
        }
        assertEquals(3, storeByEntries.entryCount)
        assertEquals(ThinkingTranslationState.Idle, storeByEntries.peekState(keys[0]))
        assertTrue(storeByEntries.peekState(keys[3]) is ThinkingTranslationState.Translated)

        val payload = "A".repeat(400)
        val oneBytes =
            ThinkingTranslationStore.estimateBytes(
                keys[0],
                ThinkingTranslationState.Translated(payload),
            )
        val storeByBytes =
            ThinkingTranslationStore(
                maxEntries = 256,
                maxBytes = oneBytes * 2 + 16,
                publish = { it() },
            )
        keys.forEach { k ->
            storeByBytes.putForTest(k, ThinkingTranslationState.Translated(payload))
        }
        assertTrue(storeByBytes.entryCount <= 2)
        assertTrue(storeByBytes.sizeBytes <= storeByBytes.maxBytes)
        assertEquals(ThinkingTranslationState.Idle, storeByBytes.peekState(keys[0]))
        assertTrue(storeByBytes.peekState(keys[3]) is ThinkingTranslationState.Translated)
    }

    @Test
    fun defaultBoundsMatchSpec() {
        val store = ThinkingTranslationStore(publish = { it() })
        assertEquals(2048, store.maxEntries)
        assertEquals(4L * 1024L * 1024L, store.maxBytes)
        assertEquals(2, ThinkingTranslationStore.DEFAULT_MAX_BLOCK_CONCURRENT)
        assertEquals(24_000, ThinkingTranslationStore.DEFAULT_MAX_AUTO_RUNES)
    }

    @Test
    fun singleflightDeduplicatesConcurrentSameKeyRequests() {
        val transport = InMemoryHubTransport()
        val bridge = testBridge(transport)
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val calls = AtomicInteger(0)
        val store =
            ThinkingTranslationStore(
                ioDispatcher = Dispatchers.IO,
                publish = { it() },
                translateCall = { _, _, _, _, _ ->
                    calls.incrementAndGet()
                    started.countDown()
                    assertTrue(release.await(5, TimeUnit.SECONDS))
                    ThinkingTranslateReply(status = "translated", translation = "译文结果")
                },
            )
        val key = makeKey(text = "Concurrent thinking step")
        store.requestAuto(key, "Concurrent thinking step", bridge)
        assertTrue(started.await(5, TimeUnit.SECONDS))
        assertEquals(ThinkingTranslationState.Loading, store.peekState(key))
        store.requestAuto(key, "Concurrent thinking step", bridge)
        store.requestManual(key, "Concurrent thinking step", bridge)
        assertEquals(1, store.inFlightCount)
        release.countDown()

        val deadline = System.currentTimeMillis() + 5_000L
        while (
            store.peekState(key) !is ThinkingTranslationState.Translated &&
                System.currentTimeMillis() < deadline
        ) {
            Thread.sleep(10)
        }
        assertEquals(1, calls.get())
        assertEquals(
            ThinkingTranslationState.Translated("译文结果", showOriginal = false),
            store.peekState(key),
        )

        store.toggleShowOriginal(key)
        assertEquals(
            ThinkingTranslationState.Translated("译文结果", showOriginal = true),
            store.peekState(key),
        )
        store.toggleShowOriginal(key)
        assertEquals(
            ThinkingTranslationState.Translated("译文结果", showOriginal = false),
            store.peekState(key),
        )
    }

    @Test
    fun hostSettingsReconciliationCancelsInFlightAndEvictsAppropriately() {
        val transport = InMemoryHubTransport()
        val bridge = testBridge(transport)
        val base =
            HubDeviceCoreSettings(
                thinkingTranslateEnabled = true,
                thinkingTranslateBaseUrl = "https://api.example.com/v1",
                thinkingTranslateModel = "gpt-4o-mini",
                thinkingTranslateHasKey = true,
                thinkingTranslateKeyRev = 1L,
            )
        val store =
            ThinkingTranslationStore(
                ioDispatcher = Dispatchers.IO,
                publish = { it() },
                translateCall = { _, _, _, _, _ ->
                    Thread.sleep(3_000)
                    ThinkingTranslateReply("translated", "late")
                },
            )
        store.reconcileHostSettings("host-a", base)

        val cachedKey = makeKey(backend = "host-a", text = "cached-step")
        store.putForTest(cachedKey, ThinkingTranslationState.Translated("已缓存译文"))
        val inFlightKey = makeKey(backend = "host-a", text = "inflight-step")
        store.requestAuto(inFlightKey, "inflight-step", bridge)
        assertEquals(1, store.inFlightCount)

        // Turning switch off cancels in-flight, preserves cached translations for same config.
        store.reconcileHostSettings("host-a", base.copy(thinkingTranslateEnabled = false))
        assertEquals(0, store.inFlightCount)
        assertTrue(store.peekState(cachedKey) is ThinkingTranslationState.Translated)

        // Re-enabling keeps cached translation, then changing model evicts backend entries.
        store.reconcileHostSettings("host-a", base)
        assertTrue(store.peekState(cachedKey) is ThinkingTranslationState.Translated)
        store.reconcileHostSettings("host-a", base.copy(thinkingTranslateModel = "gpt-4.1-mini"))
        assertEquals(0, store.entryCount)
        assertEquals(ThinkingTranslationState.Idle, store.peekState(cachedKey))

        // Rotating keyRev clears failed entry.
        val failedKey = makeKey(backend = "host-a", model = "gpt-4.1-mini", keyRev = 1L, text = "f")
        store.putForTest(failedKey, ThinkingTranslationState.Failed(manual = false))
        assertEquals(1, store.entryCount)
        store.reconcileHostSettings(
            "host-a",
            base.copy(thinkingTranslateModel = "gpt-4.1-mini", thinkingTranslateKeyRev = 2L),
        )
        assertEquals(0, store.entryCount)

        // Changing reasoningEffort cancels in-flight, clears cache and resets step showOriginal.
        val effortBase =
            base.copy(
                thinkingTranslateModel = "gpt-4.1-mini",
                thinkingTranslateKeyRev = 2L,
                thinkingTranslateReasoningEffort = "none",
            )
        store.reconcileHostSettings("host-a", effortBase)
        val effortCached =
            makeKey(
                backend = "host-a",
                model = "gpt-4.1-mini",
                keyRev = 2L,
                text = "effort-cached",
                reasoningEffort = "none",
            )
        store.putForTest(effortCached, ThinkingTranslationState.Translated("无思考译文"))
        store.toggleStepShowOriginal("host-a", "step-1")
        assertTrue(store.isStepShowingOriginal("host-a", "step-1"))
        val effortInFlight =
            makeKey(
                backend = "host-a",
                model = "gpt-4.1-mini",
                keyRev = 2L,
                text = "effort-inflight",
                reasoningEffort = "none",
            )
        store.requestAuto(effortInFlight, "effort-inflight", bridge)
        assertEquals(1, store.inFlightCount)

        store.reconcileHostSettings(
            "host-a",
            effortBase.copy(thinkingTranslateReasoningEffort = "low"),
        )
        assertEquals(0, store.inFlightCount)
        assertEquals(0, store.entryCount)
        assertFalse(store.isStepShowingOriginal("host-a", "step-1"))
    }

    @Test
    fun reEnablingHostClearsDisabledEntriesAndAllowsAutoRetry() {
        val transport = InMemoryHubTransport()
        val bridge = testBridge(transport)
        val calls = AtomicInteger(0)
        val base =
            HubDeviceCoreSettings(
                thinkingTranslateEnabled = true,
                thinkingTranslateBaseUrl = "https://api.example.com/v1",
                thinkingTranslateModel = "gpt-4o-mini",
                thinkingTranslateHasKey = true,
                thinkingTranslateKeyRev = 1L,
            )
        val store =
            ThinkingTranslationStore(
                ioDispatcher = Dispatchers.Unconfined,
                publish = { it() },
                translateCall = { _, _, _, _, _ ->
                    if (calls.incrementAndGet() == 1) {
                        ThinkingTranslateReply(status = "disabled")
                    } else {
                        ThinkingTranslateReply(status = "translated", translation = "重新开启后的译文")
                    }
                },
            )
        store.reconcileHostSettings("host-a", base)

        val disabledKey = makeKey(backend = "host-a", text = "disabled-step")
        val keptKey = makeKey(backend = "host-a", text = "kept-translated-step")
        store.putForTest(keptKey, ThinkingTranslationState.Translated("已缓存译文"))

        store.requestAuto(disabledKey, "disabled-step", bridge)
        assertEquals(ThinkingTranslationState.Disabled, store.peekState(disabledKey))
        assertEquals(1, calls.get())

        // While still disabled, auto request does not loop.
        store.requestAuto(disabledKey, "disabled-step", bridge)
        assertEquals(1, calls.get())

        // Toggling switch off -> on clears Disabled entries while preserving Translated cache.
        store.reconcileHostSettings("host-a", base.copy(thinkingTranslateEnabled = false))
        assertEquals(ThinkingTranslationState.Disabled, store.peekState(disabledKey))
        store.reconcileHostSettings("host-a", base.copy(thinkingTranslateEnabled = true))
        assertEquals(ThinkingTranslationState.Idle, store.peekState(disabledKey))
        assertTrue(store.peekState(keptKey) is ThinkingTranslationState.Translated)

        // Auto request can now retry and succeed.
        store.requestAuto(disabledKey, "disabled-step", bridge)
        assertEquals(2, calls.get())
        assertEquals(
            ThinkingTranslationState.Translated("重新开启后的译文", showOriginal = false),
            store.peekState(disabledKey),
        )
    }

    @Test
    fun originChangedReturnsTrueWhenSavedBaseUrlIsEmptyOrInvalidAndHasKey() {
        val draft =
            ThinkingTranslateDraft(
                enabled = true,
                baseUrl = "https://new.example/v1",
                model = "gpt-4o-mini",
                apiKey = "",
                clearApiKey = false,
            )

        // Empty saved base URL with stored key => origin changed
        assertTrue(draft.originChanged("", savedHasKey = true))
        assertTrue(draft.needsOriginKeyAction("", savedHasKey = true))
        assertEquals(
            Strings.settingsThinkingTranslateOriginChangedWarning(),
            draft.problem("", savedHasKey = true),
        )
        assertFalse(draft.canTest("", savedHasKey = true))

        // Invalid saved base URL with stored key => origin changed
        assertTrue(draft.originChanged("not-a-valid-url", savedHasKey = true))
        assertTrue(draft.needsOriginKeyAction("not-a-valid-url", savedHasKey = true))

        // No stored key => never blocks
        assertFalse(draft.originChanged("", savedHasKey = false))
        assertFalse(draft.needsOriginKeyAction("", savedHasKey = false))

        // Blank draft URL => false
        assertFalse(draft.copy(baseUrl = "").originChanged("", savedHasKey = true))
        // Invalid draft URL => false (reported by invalid URL error)
        assertFalse(
            draft.copy(baseUrl = "ftp://new.example/v1").originChanged("", savedHasKey = true),
        )
    }

    @Test
    fun coreCallsUseShortTimeoutAndExactWireContract() {
        val transport =
            InMemoryHubTransport()
                .onCore("system.translate_thinking") { params ->
                    assertEquals("Hello thinking", (params["text"] as JsonPrimitive).content)
                    assertEquals("zh-Hans", (params["lang"] as JsonPrimitive).content)
                    assertEquals("false", (params["manual"] as JsonPrimitive).content)
                    buildJsonObject {
                        put("status", "translated")
                        put("translation", "你好思考")
                    }
                }
                .onCore("system.test_thinking_translate") { params ->
                    assertEquals(
                        "https://api.example.com/v1",
                        (params["base_url"] as JsonPrimitive).content,
                    )
                    assertEquals("gpt-4o-mini", (params["model"] as JsonPrimitive).content)
                    assertFalse(params.containsKey("api_key"))
                    buildJsonObject { put("ok", true) }
                }
                .onCore("system.set_settings") { params ->
                    assertEquals(
                        "true",
                        (params["thinking_translate_enabled"] as JsonPrimitive).content,
                    )
                    assertEquals(
                        "https://api.example.com/v1",
                        (params["thinking_translate_base_url"] as JsonPrimitive).content,
                    )
                    assertEquals(
                        "gpt-4o-mini",
                        (params["thinking_translate_model"] as JsonPrimitive).content,
                    )
                    assertEquals(
                        "none",
                        (params["thinking_translate_reasoning_effort"] as JsonPrimitive).content,
                    )
                    assertEquals(
                        "",
                        (params["thinking_translate_api_key"] as JsonPrimitive).content,
                    )
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 15)
                        put("thinking_translate_enabled", true)
                        put("thinking_translate_base_url", "https://api.example.com/v1")
                        put("thinking_translate_model", "gpt-4o-mini")
                        put("thinking_translate_reasoning_effort", "none")
                        put("thinking_translate_has_key", false)
                        put("thinking_translate_key_rev", 3L)
                    }
                }
        val bridge = testBridge(transport)

        val tr = bridge.translateThinking("host-a", "Hello thinking", "zh-Hans", manual = false)
        assertEquals("translated", tr.status)
        assertEquals("你好思考", tr.translation)

        val testReplyOmitted =
            bridge.testThinkingTranslate(
                backend = "host-a",
                baseUrl = "https://api.example.com/v1",
                apiKey = null,
                model = "gpt-4o-mini",
                reasoningEffort = null,
            )
        assertTrue(testReplyOmitted.ok)

        val testReplyEmpty =
            bridge.testThinkingTranslate(
                backend = "host-a",
                baseUrl = "https://api.example.com/v1",
                apiKey = null,
                model = "gpt-4o-mini",
                reasoningEffort = "",
            )
        assertTrue(testReplyEmpty.ok)

        val testReplyNone =
            bridge.testThinkingTranslate(
                backend = "host-a",
                baseUrl = "https://api.example.com/v1",
                apiKey = null,
                model = "gpt-4o-mini",
                reasoningEffort = "none",
            )
        assertTrue(testReplyNone.ok)

        val updated =
            bridge.setThinkingTranslateSettings(
                "host-a",
                ThinkingTranslatePatch(
                    enabled = true,
                    baseUrl = "https://api.example.com/v1",
                    model = "gpt-4o-mini",
                    reasoningEffort = "none",
                    apiKey = "",
                ),
            )
        assertTrue(updated.thinkingTranslateReady)
        assertEquals("none", updated.thinkingTranslateReasoningEffort)
        assertFalse(updated.thinkingTranslateHasKey)
        assertEquals(3L, updated.thinkingTranslateKeyRev)

        val coreCalls = transport.calls("core")
        val translateCall = coreCalls.first {
            (it.params["method"] as JsonPrimitive).content == "system.translate_thinking"
        }
        val testCalls = coreCalls.filter {
            (it.params["method"] as JsonPrimitive).content == "system.test_thinking_translate"
        }
        assertEquals(3, testCalls.size)
        val firstTestParams = testCalls[0].params["params"]!!.jsonObject
        val secondTestParams = testCalls[1].params["params"]!!.jsonObject
        val thirdTestParams = testCalls[2].params["params"]!!.jsonObject
        assertFalse(firstTestParams.containsKey("reasoning_effort"))
        assertEquals("", (secondTestParams["reasoning_effort"] as JsonPrimitive).content)
        assertEquals("none", (thirdTestParams["reasoning_effort"] as JsonPrimitive).content)
        assertEquals(THINKING_TRANSLATE_TIMEOUT_MS, translateCall.timeoutMs)
        assertEquals(THINKING_TRANSLATE_TIMEOUT_MS, testCalls[0].timeoutMs)
        assertEquals(50_000L, THINKING_TRANSLATE_TIMEOUT_MS)
    }

    @Test
    fun draftValidationOriginGuardAndThreeStateKeySemantics() {
        assertEquals(
            "https://api.example.com",
            ThinkingTranslateDraft.normalizedOrigin("https://API.Example.com:443/v1"),
        )
        assertEquals(
            "http://localhost",
            ThinkingTranslateDraft.normalizedOrigin("http://LOCALHOST:80/v1"),
        )
        assertEquals(
            "http://127.0.0.1:11434",
            ThinkingTranslateDraft.normalizedOrigin("http://127.0.0.1:11434/v1"),
        )
        assertNull(ThinkingTranslateDraft.normalizedOrigin("https://user:pass@api.example.com/v1"))
        assertNull(ThinkingTranslateDraft.normalizedOrigin("ftp://api.example.com/v1"))
        assertFalse(ThinkingTranslateDraft.validBaseUrl("https://api.example.com/v1?key=secret"))
        assertFalse(ThinkingTranslateDraft.validBaseUrl("https://api.example.com/v1?"))
        assertFalse(ThinkingTranslateDraft.validBaseUrl("https://api.example.com/v1#frag"))
        assertFalse(ThinkingTranslateDraft.validBaseUrl("https://api.example.com/v1#"))
        assertNull(ThinkingTranslateDraft.normalizedOrigin("https://api.example.com/v1?foo=bar"))
        assertNull(ThinkingTranslateDraft.normalizedOrigin("https://api.example.com/v1#section"))
        assertTrue(ThinkingTranslateDraft.validBaseUrl("https://api.example.com/v1"))
        assertTrue(ThinkingTranslateDraft.validBaseUrl("http://127.0.0.1:11434/v1/"))
        assertNotEquals(
            ThinkingTranslateDraft.normalizedOrigin("https://a.example.com/v1"),
            ThinkingTranslateDraft.normalizedOrigin("https://b.example.com/v1"),
        )

        val savedBase = "https://a.example.com/v1"
        val changedOriginDraft =
            ThinkingTranslateDraft(
                enabled = true,
                baseUrl = "https://b.example.com/v1",
                model = "gpt-4o-mini",
                apiKey = "",
                clearApiKey = false,
            )
        assertTrue(changedOriginDraft.originChanged(savedBase, savedHasKey = true))
        assertEquals(
            Strings.settingsThinkingTranslateOriginChangedWarning(),
            changedOriginDraft.problem(savedBase, savedHasKey = true),
        )
        assertFalse(changedOriginDraft.canTest(savedBase, savedHasKey = true))

        val clearedDraft = changedOriginDraft.copy(clearApiKey = true)
        assertNull(clearedDraft.problem(savedBase, savedHasKey = true))
        assertTrue(clearedDraft.canTest(savedBase, savedHasKey = true))
        assertEquals("", clearedDraft.toSetPatch().apiKey)
        assertEquals("", clearedDraft.toTestApiKey())

        val newKeyDraft = changedOriginDraft.copy(apiKey = "sk-new-key")
        assertNull(newKeyDraft.problem(savedBase, savedHasKey = true))
        assertTrue(newKeyDraft.canTest(savedBase, savedHasKey = true))
        assertEquals("sk-new-key", newKeyDraft.toSetPatch().apiKey)
        assertEquals("sk-new-key", newKeyDraft.toTestApiKey())

        val sameOriginDraft =
            ThinkingTranslateDraft(
                enabled = true,
                baseUrl = "https://A.EXAMPLE.COM:443/v2",
                model = "gpt-4o-mini",
            )
        assertFalse(sameOriginDraft.originChanged(savedBase, savedHasKey = true))
        assertNull(sameOriginDraft.problem(savedBase, savedHasKey = true))
        assertTrue(sameOriginDraft.canTest(savedBase, savedHasKey = true))
        assertNull(sameOriginDraft.toSetPatch().apiKey)
        assertNull(sameOriginDraft.toTestApiKey())

        // Reasoning effort validation: allows "", none, low, medium, high, xhigh; rejects max.
        for (effort in listOf("", "none", "low", "medium", "high", "xhigh")) {
            assertTrue(
                "should allow effort=$effort",
                ThinkingTranslateDraft.validReasoningEffort(effort),
            )
            assertNull(
                sameOriginDraft
                    .copy(reasoningEffort = effort)
                    .problem(savedBase, savedHasKey = true),
            )
            assertTrue(
                sameOriginDraft
                    .copy(reasoningEffort = effort)
                    .canTest(savedBase, savedHasKey = true),
            )
        }
        assertFalse(ThinkingTranslateDraft.validReasoningEffort("max"))
        assertFalse(ThinkingTranslateDraft.validReasoningEffort("turbo"))
        assertEquals(
            Strings.settingsThinkingTranslateErrEffortInvalid(),
            sameOriginDraft.copy(reasoningEffort = "max").problem(savedBase, savedHasKey = true),
        )
        assertFalse(
            sameOriginDraft.copy(reasoningEffort = "max").canTest(savedBase, savedHasKey = true),
        )
    }

    @Test
    fun deviceWireDecodesFiveFieldsAndThinkingTranslateReadyAndBackupExcludesKeys() {
        val stateJson =
            Json.parseToJsonElement(
                    """
                    {
                      "seq": 2,
                      "backend": "dev-1",
                      "listed": "dev-1",
                      "devices": [
                        {
                          "id": "dev-1",
                          "name": "Box",
                          "target": "me@box",
                          "home": "/home/me",
                          "default_cwd": "/home/me",
                          "settings": {
                            "default_harness": "agy",
                            "auto_title": true,
                            "idle_minutes": 15,
                            "thinking_translate_enabled": true,
                            "thinking_translate_base_url": "https://api.example.com/v1",
                            "thinking_translate_model": "gpt-4o-mini",
                            "thinking_translate_reasoning_effort": "none",
                            "thinking_translate_has_key": true,
                            "thinking_translate_key_rev": 7
                          },
                          "settings_ready": true
                        }
                      ]
                    }
                    """
                        .trimIndent(),
                )
                .jsonObject
        val patch = HubDevicesDecoder.decodeSnapshot(stateJson)
        val cs = patch.coreSettingsByBackend["dev-1"]
        assertNotNull(cs)
        assertTrue(cs!!.thinkingTranslateEnabled)
        assertEquals("https://api.example.com/v1", cs.thinkingTranslateBaseUrl)
        assertEquals("gpt-4o-mini", cs.thinkingTranslateModel)
        assertEquals("none", cs.thinkingTranslateReasoningEffort)
        assertTrue(cs.thinkingTranslateHasKey)
        assertEquals(7L, cs.thinkingTranslateKeyRev)
        assertTrue(cs.thinkingTranslateReady)

        // Missing model or disabled => not ready
        assertFalse(cs.copy(thinkingTranslateEnabled = false).thinkingTranslateReady)
        assertFalse(cs.copy(thinkingTranslateModel = "   ").thinkingTranslateReady)
        assertFalse(cs.copy(thinkingTranslateBaseUrl = "").thinkingTranslateReady)
        // Missing API key is still ready (local Ollama endpoint)
        assertTrue(cs.copy(thinkingTranslateHasKey = false).thinkingTranslateReady)

        // Ensure SettingsBackupCore never backs up thinking translation / fastgui keys or secrets.
        assertFalse(SettingsBackupCore.HUB_KEYS.any { it.contains("thinking", ignoreCase = true) })
        assertFalse(SettingsBackupCore.HUB_KEYS.any { it.contains("fastgui", ignoreCase = true) })
        assertFalse(SettingsBackupCore.specs.any { it.key.contains("thinking", ignoreCase = true) })
        assertFalse(SettingsBackupCore.specs.any { it.key.contains("fastgui", ignoreCase = true) })
        assertFalse(SettingsBackupCore.specs.any { it.key.contains("api_key", ignoreCase = true) })
    }

    @Test
    fun mapReplyHandlesAllStatusesAndBlankTranslationFallback() {
        assertEquals(
            ThinkingTranslationState.Translated("译文", showOriginal = false),
            ThinkingTranslationStore.mapReply(
                ThinkingTranslateReply("translated", "译文"),
                manual = false,
            ),
        )
        assertEquals(
            ThinkingTranslationState.Failed(manual = false),
            ThinkingTranslationStore.mapReply(
                ThinkingTranslateReply("translated", "   "),
                manual = false,
            ),
        )
        assertEquals(
            ThinkingTranslationState.Skipped,
            ThinkingTranslationStore.mapReply(ThinkingTranslateReply("skipped"), manual = false),
        )
        assertEquals(
            ThinkingTranslationState.TooLong,
            ThinkingTranslationStore.mapReply(ThinkingTranslateReply("too_long"), manual = false),
        )
        assertEquals(
            ThinkingTranslationState.Disabled,
            ThinkingTranslationStore.mapReply(ThinkingTranslateReply("disabled"), manual = false),
        )
        assertEquals(
            ThinkingTranslationState.Failed(manual = true),
            ThinkingTranslationStore.mapReply(
                ThinkingTranslateReply("error", reason = "500"),
                manual = true,
            ),
        )
    }

    @Test
    fun unconfinedImmediateCompletionAndCancellationNeverRaceOrStickInLoading() {
        val transport = InMemoryHubTransport()
        val bridge = testBridge(transport)

        val immediateStore =
            ThinkingTranslationStore(
                ioDispatcher = Dispatchers.Unconfined,
                publish = { it() },
                translateCall = { _, _, _, _, _ ->
                    ThinkingTranslateReply(status = "translated", translation = "同步即刻译文")
                },
            )
        val okKey = makeKey(text = "immediate-success")
        immediateStore.requestAuto(okKey, "immediate-success", bridge)
        assertEquals(0, immediateStore.inFlightCount)
        assertEquals(
            ThinkingTranslationState.Translated("同步即刻译文", showOriginal = false),
            immediateStore.peekState(okKey),
        )

        val cancelStore =
            ThinkingTranslationStore(
                ioDispatcher = Dispatchers.Unconfined,
                publish = { it() },
                translateCall = { _, _, _, _, _ -> throw CancellationException("cancelled") },
            )
        val cancelKey = makeKey(text = "immediate-cancel")
        cancelStore.requestAuto(cancelKey, "immediate-cancel", bridge)
        assertEquals(0, cancelStore.inFlightCount)
        assertEquals(ThinkingTranslationState.Idle, cancelStore.peekState(cancelKey))
    }

    @Test
    fun delayedPublishNeverRevertsUiStateOverNewerMainThreadUpdate() {
        val queue = ArrayDeque<() -> Unit>()
        val isMain = AtomicBoolean(true)
        val publish: (() -> Unit) -> Unit = { action ->
            if (isMain.get()) {
                action()
            } else {
                synchronized(queue) { queue.addLast(action) }
            }
        }
        val base =
            HubDeviceCoreSettings(
                thinkingTranslateEnabled = true,
                thinkingTranslateBaseUrl = "https://api.example.com/v1",
                thinkingTranslateModel = "gpt-4o-mini",
                thinkingTranslateHasKey = true,
                thinkingTranslateKeyRev = 1L,
            )
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val transport = InMemoryHubTransport()
        val bridge = testBridge(transport)
        val store =
            ThinkingTranslationStore(
                ioDispatcher = Dispatchers.IO,
                publish = publish,
                translateCall = { _, _, _, _, _ ->
                    started.countDown()
                    assertTrue(release.await(5, TimeUnit.SECONDS))
                    ThinkingTranslateReply("translated", "old-translation")
                },
            )
        store.reconcileHostSettings("host-a", base)

        val key = makeKey(backend = "host-a", text = "race-step")
        val uiState = mutableStateOf<ThinkingTranslationState>(ThinkingTranslationState.Idle)
        uiState.value = store.registerObserver(key, uiState)

        // Start request on main thread, then simulate IO thread completing into delayed queue.
        store.requestAuto(key, "race-step", bridge)
        assertTrue(started.await(5, TimeUnit.SECONDS))
        assertEquals(ThinkingTranslationState.Loading, uiState.value)

        isMain.set(false)
        release.countDown()
        val deadline = System.currentTimeMillis() + 5_000L
        while (store.inFlightCount > 0 && System.currentTimeMillis() < deadline) {
            Thread.sleep(5)
        }
        while (synchronized(queue) { queue.isEmpty() } && System.currentTimeMillis() < deadline) {
            Thread.sleep(5)
        }
        assertTrue(synchronized(queue) { queue.isNotEmpty() })

        // Main thread synchronously toggles showOriginal before delayed IO runnable executes.
        isMain.set(true)
        store.toggleShowOriginal(key)
        assertEquals(
            ThinkingTranslationState.Translated("old-translation", showOriginal = true),
            uiState.value,
        )

        // Now drain the delayed IO runnable — UI state MUST stay at showOriginal = true.
        while (true) {
            val next = synchronized(queue) { queue.pollFirst() } ?: break
            next()
        }
        assertEquals(
            ThinkingTranslationState.Translated("old-translation", showOriginal = true),
            uiState.value,
        )

        // Also test eviction race: IO finishes a second key, main thread rotates keyRev (evicting),
        // then delayed IO runnable drains — UI state MUST stay Idle, NOT revert to Translated.
        val key2 = makeKey(backend = "host-a", text = "race-evict")
        val uiState2 = mutableStateOf<ThinkingTranslationState>(ThinkingTranslationState.Idle)
        uiState2.value = store.registerObserver(key2, uiState2)
        val started2 = CountDownLatch(1)
        val release2 = CountDownLatch(1)
        val store2 =
            ThinkingTranslationStore(
                ioDispatcher = Dispatchers.IO,
                publish = publish,
                translateCall = { _, _, _, _, _ ->
                    started2.countDown()
                    assertTrue(release2.await(5, TimeUnit.SECONDS))
                    ThinkingTranslateReply("translated", "stale-after-evict")
                },
            )
        store2.reconcileHostSettings("host-a", base)
        uiState2.value = store2.registerObserver(key2, uiState2)
        store2.requestAuto(key2, "race-evict", bridge)
        assertTrue(started2.await(5, TimeUnit.SECONDS))
        isMain.set(false)
        release2.countDown()
        val deadline2 = System.currentTimeMillis() + 5_000L
        while (synchronized(queue) { queue.isEmpty() } && System.currentTimeMillis() < deadline2) {
            Thread.sleep(5)
        }
        assertTrue(synchronized(queue) { queue.isNotEmpty() })

        isMain.set(true)
        store2.reconcileHostSettings("host-a", base.copy(thinkingTranslateKeyRev = 2L))
        assertEquals(ThinkingTranslationState.Idle, uiState2.value)
        while (true) {
            val next = synchronized(queue) { queue.pollFirst() } ?: break
            next()
        }
        assertEquals(ThinkingTranslationState.Idle, uiState2.value)
    }

    @Test
    fun driveSegmentsRespectsMaxConcurrencyAndStopsDispatchOnCancel() = runBlocking {
        val transport = InMemoryHubTransport()
        val bridge = testBridge(transport)
        val active = AtomicInteger(0)
        val maxActive = AtomicInteger(0)
        val startedTexts = mutableListOf<String>()
        val firstTwoStarted = CountDownLatch(2)
        val releaseFirstTwo = CountDownLatch(1)
        val store =
            ThinkingTranslationStore(
                ioDispatcher = Dispatchers.IO,
                publish = { it() },
                translateCall = { _, _, text, _, _ ->
                    synchronized(startedTexts) { startedTexts.add(text) }
                    val cur = active.incrementAndGet()
                    maxActive.accumulateAndGet(cur, ::maxOf)
                    if (text == "seg-0" || text == "seg-1") {
                        firstTwoStarted.countDown()
                        releaseFirstTwo.await(5, TimeUnit.SECONDS)
                    }
                    active.decrementAndGet()
                    ThinkingTranslateReply("translated", "tr-$text")
                },
            )
        val requests =
            (0 until 5).map { i -> ThinkingSegmentRequest(makeKey(text = "seg-$i"), "seg-$i") }

        val driver =
            launch(Dispatchers.Default) {
                store.driveSegments(requests, manual = false, bridge = bridge, maxConcurrent = 2)
            }
        assertTrue(firstTwoStarted.await(5, TimeUnit.SECONDS))
        Thread.sleep(100)
        assertEquals(2, maxActive.get())
        assertEquals(2, startedTexts.size)

        // Cancel the driver queue (simulating collapse / leaving / backgrounding).
        driver.cancel()
        driver.join()

        // Release the 2 in-flight singleflight requests; segments 2..4 must NEVER be dispatched.
        releaseFirstTwo.countDown()
        val deadline = System.currentTimeMillis() + 5_000L
        while (store.inFlightCount > 0 && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
        }
        assertEquals(2, startedTexts.size)
        assertEquals(
            ThinkingTranslationState.Translated("tr-seg-0"),
            store.peekState(requests[0].key),
        )
        assertEquals(
            ThinkingTranslationState.Translated("tr-seg-1"),
            store.peekState(requests[1].key),
        )
        assertEquals(ThinkingTranslationState.Idle, store.peekState(requests[2].key))
    }

    @Test
    fun driveSegmentsRetryOnlyFailedSkipsTranslatedSegments() = runBlocking {
        val transport = InMemoryHubTransport()
        val bridge = testBridge(transport)
        val called = mutableListOf<String>()
        val store =
            ThinkingTranslationStore(
                ioDispatcher = Dispatchers.Unconfined,
                publish = { it() },
                translateCall = { _, _, text, _, manual ->
                    assertTrue(manual)
                    called.add(text)
                    ThinkingTranslateReply("translated", "fixed-$text")
                },
            )
        val k0 = makeKey(text = "ok-seg")
        val k1 = makeKey(text = "failed-seg")
        val k2 = makeKey(text = "idle-seg")
        store.putForTest(k0, ThinkingTranslationState.Translated("already-ok"))
        store.putForTest(k1, ThinkingTranslationState.Failed(manual = false))

        store.driveSegments(
            requests =
                listOf(
                    ThinkingSegmentRequest(k0, "ok-seg"),
                    ThinkingSegmentRequest(k1, "failed-seg"),
                    ThinkingSegmentRequest(k2, "idle-seg"),
                ),
            manual = true,
            bridge = bridge,
            retryOnlyFailed = true,
        )
        assertEquals(listOf("failed-seg"), called)
        assertEquals(ThinkingTranslationState.Translated("already-ok"), store.peekState(k0))
        assertEquals(ThinkingTranslationState.Translated("fixed-failed-seg"), store.peekState(k1))
        assertEquals(ThinkingTranslationState.Idle, store.peekState(k2))
    }

    @Test
    fun assignThinkingAutoBudgetUsesUnicodeCodePointsAndCapsAt24k() {
        val segs =
            listOf(
                ThinkingSegment(
                    text = "😀".repeat(12_000),
                    separator = "\n\n",
                    passthrough = false,
                    open = false,
                ),
                ThinkingSegment(
                    text = "```go\nval a = 1\n```",
                    separator = "\n\n",
                    passthrough = true,
                    open = false,
                ),
                ThinkingSegment(
                    text = "😀".repeat(12_000),
                    separator = "\n\n",
                    passthrough = false,
                    open = false,
                ),
                ThinkingSegment(
                    text = "tail overflow segment",
                    separator = "\n\n",
                    passthrough = false,
                    open = false,
                ),
                ThinkingSegment(
                    text = "open streaming",
                    separator = "",
                    passthrough = false,
                    open = true,
                ),
            )
        val budgeted = assignThinkingAutoBudget(segs, maxAutoRunes = 24_000)
        assertEquals(3, budgeted.size)
        assertTrue(budgeted[0].withinAutoBudget)
        assertEquals(0, budgeted[0].segmentIndex)
        assertEquals(12_000, budgeted[0].runes)
        assertTrue(budgeted[1].withinAutoBudget)
        assertEquals(2, budgeted[1].segmentIndex)
        assertEquals(12_000, budgeted[1].runes)
        assertFalse(budgeted[2].withinAutoBudget)
        assertEquals(3, budgeted[2].segmentIndex)
    }
}
