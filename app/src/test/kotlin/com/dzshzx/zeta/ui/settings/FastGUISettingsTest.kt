package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextReplacement
import com.dzshzx.zeta.core.FASTGUI_TEST_TIMEOUT_MS
import com.dzshzx.zeta.core.FastGuiEffortLevels
import com.dzshzx.zeta.core.FastGuiEndpointSaveParams
import com.dzshzx.zeta.core.FastGuiSettingsPatch
import com.dzshzx.zeta.core.deleteFastGuiEndpoint
import com.dzshzx.zeta.core.harness.PhoneMcpHarnessStatus
import com.dzshzx.zeta.core.harness.PhoneMcpStatus
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.HubFastGuiEndpoint
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.saveFastGuiEndpoint
import com.dzshzx.zeta.core.setFastGuiSettings
import com.dzshzx.zeta.core.testFastGui
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.SaverJson
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class FastGUISettingsTest : ComposeUiTest() {
    private fun scrollTopListTo(text: String): SemanticsNodeInteraction {
        val prev = compose.mainClock.autoAdvance
        compose.mainClock.autoAdvance = true
        try {
            compose.onAllNodes(hasScrollToNodeAction()).onLast().performScrollToNode(hasText(text))
        } finally {
            compose.mainClock.autoAdvance = prev
        }
        return compose.onNodeWithText(text)
    }

    private fun scrollTopListToTag(tag: String): SemanticsNodeInteraction {
        val prev = compose.mainClock.autoAdvance
        compose.mainClock.autoAdvance = true
        try {
            compose
                .onAllNodes(hasScrollToNodeAction())
                .onLast()
                .performScrollToNode(hasTestTag(tag))
        } finally {
            compose.mainClock.autoAdvance = prev
        }
        return compose.onNodeWithTag(tag)
    }

    private fun replaceTaggedField(tag: String, text: String) {
        scrollTopListToTag(tag)
        compose
            .onNode(hasSetTextAction() and hasAnyAncestor(hasTestTag(tag)))
            .performTextReplacement(text)
        compose.waitForIdle()
    }

    private fun testBridge(transport: InMemoryHubTransport): HubBridge =
        HubBridge(clientProvider = { transport }).also { it.bindClient(transport) }

    @Test
    fun draftsValidateMaxTurnsUrlEffortOriginGuardAndSummary() {
        // MaxTurns: blank => 0, 1..200 valid, 0 / 201 / non-digits invalid.
        assertEquals(0, FastGuiGeneralDraft(maxTurnsText = "").parsedMaxTurns())
        assertEquals(0, FastGuiGeneralDraft(maxTurnsText = "   ").parsedMaxTurns())
        assertEquals(1, FastGuiGeneralDraft(maxTurnsText = "1").parsedMaxTurns())
        assertEquals(200, FastGuiGeneralDraft(maxTurnsText = "200").parsedMaxTurns())
        assertNull(FastGuiGeneralDraft(maxTurnsText = "0").parsedMaxTurns())
        assertNull(FastGuiGeneralDraft(maxTurnsText = "201").parsedMaxTurns())
        assertNull(FastGuiGeneralDraft(maxTurnsText = "-1").parsedMaxTurns())
        assertNull(FastGuiGeneralDraft(maxTurnsText = "abc").parsedMaxTurns())
        assertNotNull(FastGuiGeneralDraft(maxTurnsText = "0").problem())
        assertNull(FastGuiGeneralDraft(maxTurnsText = "45").problem())

        // Effort levels exclude "max".
        assertFalse(FastGuiEffortLevels.any { it.first == "max" })
        assertEquals(
            listOf("none", "low", "medium", "high", "xhigh"),
            FastGuiEffortLevels.map { it.first },
        )
        assertTrue(FastGuiEndpointDraft.validReasoningEffort(""))
        assertTrue(FastGuiEndpointDraft.validReasoningEffort("low"))
        assertFalse(FastGuiEndpointDraft.validReasoningEffort("max"))

        // Endpoint draft rejects query and fragment in Base URL, validates name & origin change.
        val base =
            FastGuiEndpointDraft(
                name = "Primary Vision",
                baseUrl = "https://vision.example.com/v1",
                model = "vision-35b",
                reasoningEffort = "low",
            )
        assertNull(base.problem(savedBaseUrl = "", savedHasKey = false))
        assertTrue(base.canTest(savedBaseUrl = "", savedHasKey = false))

        assertEquals(
            Strings.settingsFastGuiErrBaseUrlInvalid(),
            base.copy(baseUrl = "https://vision.example.com/v1?api_key=leak").problem("", false),
        )
        assertEquals(
            Strings.settingsFastGuiErrBaseUrlInvalid(),
            base.copy(baseUrl = "https://vision.example.com/v1#frag").problem("", false),
        )
        assertFalse(
            base.copy(baseUrl = "https://vision.example.com/v1?").canTest("", false),
        )
        assertEquals(
            Strings.settingsFastGuiErrNameInvalid(),
            base.copy(name = "a".repeat(81)).problem("", false),
        )
        assertEquals(
            Strings.settingsFastGuiErrEffortInvalid(),
            base.copy(reasoningEffort = "max").problem("", false),
        )

        // Origin change with saved key blocks save & test until new key or explicit clear.
        val changedOrigin = base.copy(baseUrl = "https://other.example.com/v1")
        assertTrue(
            changedOrigin.needsOriginKeyAction("https://vision.example.com/v1", savedHasKey = true),
        )
        assertEquals(
            Strings.settingsFastGuiOriginChangedWarning(),
            changedOrigin.problem("https://vision.example.com/v1", savedHasKey = true),
        )
        assertFalse(changedOrigin.canTest("https://vision.example.com/v1", savedHasKey = true))
        assertNull(
            changedOrigin
                .copy(clearApiKey = true)
                .problem("https://vision.example.com/v1", savedHasKey = true),
        )
        assertEquals("", changedOrigin.copy(clearApiKey = true).toApiKeyParam())
        assertEquals("sk-new", changedOrigin.copy(apiKey = "sk-new").toApiKeyParam())
        assertNull(base.toApiKeyParam())

        // Status summaries cover Off / Incomplete / On · {name}.
        val ep =
            HubFastGuiEndpoint(
                id = "ep-1",
                name = "Primary",
                baseUrl = "https://vision.example.com/v1",
                model = "vision-35b",
                reasoningEffort = "low",
                hasKey = true,
                keyRev = 1L,
            )
        assertEquals(
            Strings.settingsFastGuiOff(),
            fastGuiStatusSummary(HubDeviceCoreSettings(fastguiEnabled = false)),
        )
        assertEquals(
            Strings.settingsFastGuiIncomplete(),
            fastGuiStatusSummary(
                HubDeviceCoreSettings(
                    fastguiEnabled = true,
                    fastguiActiveId = "",
                    fastguiEndpoints = listOf(ep),
                ),
            ),
        )
        assertEquals(
            Strings.settingsFastGuiOnSummary("Primary"),
            fastGuiStatusSummary(
                HubDeviceCoreSettings(
                    fastguiEnabled = true,
                    fastguiActiveId = "ep-1",
                    fastguiEndpoints = listOf(ep),
                ),
            ),
        )
        assertEquals(
            "https://vision.example.com/v1 · vision-35b · ${CoreStrings.effortLow()}",
            fastGuiEndpointSummary(ep),
        )
        assertEquals(
            "https://vision.example.com/v1 · vision-35b · ${Strings.settingsFastGuiEffortDefault()}",
            fastGuiEndpointSummary(ep.copy(reasoningEffort = "")),
        )
        assertEquals(
            "https://vision.example.com/v1 · vision-35b · ${CoreStrings.effortLow()} · ${Strings.settingsFastGuiAllowFailoverBadge()}",
            fastGuiEndpointSummary(ep.copy(allowFailover = true)),
        )

        // copyOf copies non-secret fields including allowFailover and appends copy suffix.
        val copied = FastGuiEndpointDraft.copyOf(ep.copy(allowFailover = true))
        assertEquals(Strings.settingsFastGuiCopyName("Primary"), copied.name)
        assertEquals(ep.baseUrl, copied.baseUrl)
        assertEquals(ep.model, copied.model)
        assertEquals(ep.reasoningEffort, copied.reasoningEffort)
        assertTrue(copied.allowFailover)
        assertEquals("", copied.apiKey)
        assertFalse(copied.clearApiKey)

        // phoneMcpRepairTargets picks only installed CLIs that are unconfigured or outdated.
        val mcp =
            PhoneMcpStatus(
                command = "zeta-phone-use",
                binaryReady = true,
                cachedTools = 10,
                harnesses =
                    listOf(
                        PhoneMcpHarnessStatus(
                            "codex",
                            cliInstalled = true,
                            configured = true,
                            upToDate = false,
                        ),
                        PhoneMcpHarnessStatus(
                            "agy",
                            cliInstalled = true,
                            configured = true,
                            upToDate = true,
                        ),
                        PhoneMcpHarnessStatus(
                            "claude",
                            cliInstalled = false,
                            configured = false,
                            upToDate = false,
                        ),
                    ),
            )
        assertEquals(listOf("codex"), phoneMcpRepairTargets(mcp).map { it.harness })
    }

    @Test
    fun coreCallsUseEndpointIdNeverTopLevelIdAnd50sTestTimeout() {
        val seenSaveCreate = AtomicReference<JsonObject?>(null)
        val seenSaveEdit = AtomicReference<JsonObject?>(null)
        val seenDelete = AtomicReference<JsonObject?>(null)
        val seenTest = AtomicReference<JsonObject?>(null)
        val seenSet = AtomicReference<JsonObject?>(null)
        val transport =
            InMemoryHubTransport()
                .onCore("system.set_settings") { params ->
                    seenSet.set(params)
                    buildJsonObject {
                        put("fastgui_enabled", true)
                        put("fastgui_active_id", "ep-1")
                        put("fastgui_max_turns", 60)
                    }
                }
                .onCore("system.save_fastgui_endpoint") { params ->
                    if (params.containsKey("endpoint_id")) seenSaveEdit.set(params)
                    else seenSaveCreate.set(params)
                    buildJsonObject {
                        put("fastgui_enabled", true)
                        put("fastgui_active_id", "ep-1")
                        put(
                            "fastgui_endpoints",
                            buildJsonArray {
                                add(
                                    buildJsonObject {
                                        put("id", "ep-1")
                                        put("name", "Primary")
                                        put("base_url", "https://vision.example.com/v1")
                                        put("model", "vision-35b")
                                        put("reasoning_effort", "low")
                                        put("has_key", true)
                                        put("key_rev", 1L)
                                    },
                                )
                            },
                        )
                    }
                }
                .onCore("system.delete_fastgui_endpoint") { params ->
                    seenDelete.set(params)
                    buildJsonObject {
                        put("fastgui_enabled", true)
                        put("fastgui_active_id", "")
                        put("fastgui_endpoints", buildJsonArray {})
                    }
                }
                .onCore("system.test_fastgui") { params ->
                    seenTest.set(params)
                    buildJsonObject {
                        put("ok", true)
                        put("latency_ms", 142L)
                    }
                }
        val bridge = testBridge(transport)

        val setRes =
            bridge.setFastGuiSettings(
                "host-a",
                FastGuiSettingsPatch(enabled = true, activeId = "ep-1", maxTurns = 60),
            )
        assertTrue(setRes.fastguiEnabled)
        assertEquals(60, setRes.fastguiMaxTurns)
        assertEquals("true", (seenSet.get()!!["fastgui_enabled"] as JsonPrimitive).content)
        assertEquals("ep-1", (seenSet.get()!!["fastgui_active_id"] as JsonPrimitive).content)
        assertEquals("60", (seenSet.get()!!["fastgui_max_turns"] as JsonPrimitive).content)

        bridge.saveFastGuiEndpoint(
            "host-a",
            FastGuiEndpointSaveParams(
                endpointId = null,
                name = "Primary",
                baseUrl = "https://vision.example.com/v1",
                model = "vision-35b",
                reasoningEffort = "low",
                apiKey = "sk-1",
                allowFailover = true,
            ),
        )
        val created = checkNotNull(seenSaveCreate.get())
        assertFalse(created.containsKey("id"))
        assertFalse(created.containsKey("endpoint_id"))
        assertEquals("Primary", (created["name"] as JsonPrimitive).content)
        assertEquals("low", (created["reasoning_effort"] as JsonPrimitive).content)
        assertEquals("true", (created["allow_failover"] as JsonPrimitive).content)

        bridge.saveFastGuiEndpoint(
            "host-a",
            FastGuiEndpointSaveParams(
                endpointId = "ep-1",
                name = "Primary Renamed",
                baseUrl = "https://vision.example.com/v1",
                model = "vision-35b",
                reasoningEffort = "",
                apiKey = null,
                allowFailover = false,
            ),
        )
        val edited = checkNotNull(seenSaveEdit.get())
        assertFalse(edited.containsKey("id"))
        assertEquals("ep-1", (edited["endpoint_id"] as JsonPrimitive).content)
        assertEquals("", (edited["reasoning_effort"] as JsonPrimitive).content)
        assertEquals("false", (edited["allow_failover"] as JsonPrimitive).content)
        assertFalse(edited.containsKey("api_key"))

        val deleted = bridge.deleteFastGuiEndpoint("host-a", "ep-1")
        assertEquals("", deleted.fastguiActiveId)
        val delParams = checkNotNull(seenDelete.get())
        assertFalse(delParams.containsKey("id"))
        assertEquals("ep-1", (delParams["endpoint_id"] as JsonPrimitive).content)

        val testReply =
            bridge.testFastGui(
                backend = "host-a",
                endpointId = "ep-1",
                baseUrl = "https://vision.example.com/v1",
                apiKey = null,
                model = "vision-35b",
                reasoningEffort = "low",
            )
        assertTrue(testReply.ok)
        assertEquals(142L, testReply.latencyMs)
        val testParams = checkNotNull(seenTest.get())
        assertFalse(testParams.containsKey("id"))
        assertEquals("ep-1", (testParams["endpoint_id"] as JsonPrimitive).content)
        assertEquals("low", (testParams["reasoning_effort"] as JsonPrimitive).content)
        assertFalse(testParams.containsKey("api_key"))

        val testCall =
            transport.calls("core").first {
                (it.params["method"] as JsonPrimitive).content == "system.test_fastgui"
            }
        assertEquals(FASTGUI_TEST_TIMEOUT_MS, testCall.timeoutMs)
        assertEquals(50_000L, FASTGUI_TEST_TIMEOUT_MS)
    }

    @Test
    fun hostSettingsEntrySwitchesEndpointEditsMaxTurnsAndSaves() {
        val lastSetParams = AtomicReference<JsonObject?>(null)
        val ep1 =
            HubFastGuiEndpoint(
                id = "ep-1",
                name = "Primary Plan",
                baseUrl = "https://primary.example.com/v1",
                model = "vision-a",
                reasoningEffort = "low",
                hasKey = true,
                keyRev = 1L,
            )
        val ep2 =
            HubFastGuiEndpoint(
                id = "ep-2",
                name = "Backup PayG",
                baseUrl = "https://backup.example.com/v1",
                model = "vision-b",
                reasoningEffort = "",
                hasKey = true,
                keyRev = 2L,
            )
        var activeId = "ep-1"
        var enabled = true
        var maxTurns = 0
        fun serverJson(): JsonObject = buildJsonObject {
            put("auto_title", true)
            put("idle_minutes", 10)
            put("fastgui_enabled", enabled)
            put("fastgui_active_id", activeId)
            put("fastgui_max_turns", maxTurns)
            put(
                "fastgui_endpoints",
                buildJsonArray {
                    for (ep in listOf(ep1, ep2)) {
                        add(
                            buildJsonObject {
                                put("id", ep.id)
                                put("name", ep.name)
                                put("base_url", ep.baseUrl)
                                put("model", ep.model)
                                put("reasoning_effort", ep.reasoningEffort)
                                put("has_key", ep.hasKey)
                                put("key_rev", ep.keyRev)
                            },
                        )
                    }
                },
            )
        }
        val transport =
            InMemoryHubTransport()
                .onCore("system.settings") { serverJson() }
                .onCore("system.set_settings") { params ->
                    lastSetParams.set(params)
                    params["fastgui_active_id"]?.let { activeId = (it as JsonPrimitive).content }
                    params["fastgui_enabled"]?.let {
                        enabled = (it as JsonPrimitive).content.toBoolean()
                    }
                    params["fastgui_max_turns"]?.let {
                        maxTurns = (it as JsonPrimitive).content.toInt()
                    }
                    serverJson()
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                fastguiEnabled = true,
                                fastguiActiveId = "ep-1",
                                fastguiEndpoints = listOf(ep1, ep2),
                                fastguiMaxTurns = 0,
                            ),
                    ),
            ),
        )

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HostSettingsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onShowChat = {},
                    )
                }
            }
        }

        // Entry row shows On · Primary Plan
        compose.scrollListTo(Strings.settingsFastGuiTitle()).assertExists()
        compose.scrollListTo(Strings.settingsFastGuiOnSummary("Primary Plan")).assertExists()

        // Navigate into FastGUIScreen
        compose.onNodeWithText(Strings.settingsFastGuiTitle()).performClick()
        advanceUi(500)
        awaitNodes(hasText(Strings.settingsFastGuiEnable()))

        // Endpoints render summary with effort and Current badge on ep-1
        scrollTopListTo("Primary Plan").assertExists()
        scrollTopListTo("Backup PayG").assertExists()
        compose.onNodeWithText(Strings.commonCurrent()).assertExists()

        // One-tap switch to Backup PayG calls system.set_settings(fastgui_active_id = "ep-2")
        compose.onNodeWithText("Backup PayG").performClick()
        awaitUi {
            runtime.deviceSettings.coreSettings(Fixtures.workstation.id)?.fastguiActiveId == "ep-2"
        }
        assertEquals("ep-2", (lastSetParams.get()!!["fastgui_active_id"] as JsonPrimitive).content)

        // Invalid MaxTurns disables Save; valid MaxTurns enables Save and persists WITHOUT leaving
        // page.
        replaceTaggedField(FastGuiTestTags.MAX_TURNS_FIELD, "201")
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsNotEnabled()

        replaceTaggedField(FastGuiTestTags.MAX_TURNS_FIELD, "60")
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsEnabled()
        compose.onNode(hasContentDescription(Strings.commonSave())).performClick()
        awaitUi {
            runtime.deviceSettings.coreSettings(Fixtures.workstation.id)?.fastguiMaxTurns == 60
        }
        assertEquals("60", (lastSetParams.get()!!["fastgui_max_turns"] as JsonPrimitive).content)
        // Must stay on FastGUIScreen with Save now disabled (clean).
        compose.onNodeWithText(Strings.settingsFastGuiEnable()).assertExists()
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsNotEnabled()

        // Toggling enable switch saves immediately without needing Save button.
        scrollTopListToTag(FastGuiTestTags.ENABLE_SWITCH).performClick()
        awaitUi {
            runtime.deviceSettings.coreSettings(Fixtures.workstation.id)?.fastguiEnabled == false
        }
        assertEquals("false", (lastSetParams.get()!!["fastgui_enabled"] as JsonPrimitive).content)
    }

    @Test
    fun endpointEditorTestBusyMutexDiscardsLateReplyOriginGuardAndActiveDelete() {
        val testStarted = CountDownLatch(1)
        val releaseTest = CountDownLatch(1)
        val deleteParams = AtomicReference<JsonObject?>(null)
        val ep1 =
            HubFastGuiEndpoint(
                id = "ep-1",
                name = "Primary",
                baseUrl = "https://primary.example.com/v1",
                model = "vision-a",
                reasoningEffort = "low",
                hasKey = true,
                keyRev = 1L,
            )
        val ep2 =
            HubFastGuiEndpoint(
                id = "ep-2",
                name = "Standby",
                baseUrl = "https://standby.example.com/v1",
                model = "vision-b",
                reasoningEffort = "none",
                hasKey = false,
                keyRev = 0L,
            )
        val transport =
            InMemoryHubTransport()
                .onCore("system.test_fastgui") {
                    testStarted.countDown()
                    assertTrue(releaseTest.await(5, TimeUnit.SECONDS))
                    buildJsonObject { put("ok", true) }
                }
                .onCore("system.delete_fastgui_endpoint") { params ->
                    deleteParams.set(params)
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 10)
                        put("fastgui_enabled", true)
                        put("fastgui_active_id", "")
                        put(
                            "fastgui_endpoints",
                            buildJsonArray {
                                add(
                                    buildJsonObject {
                                        put("id", ep2.id)
                                        put("name", ep2.name)
                                        put("base_url", ep2.baseUrl)
                                        put("model", ep2.model)
                                        put("reasoning_effort", ep2.reasoningEffort)
                                        put("has_key", false)
                                        put("key_rev", 0L)
                                    },
                                )
                            },
                        )
                    }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                fastguiEnabled = true,
                                fastguiActiveId = "ep-1",
                                fastguiEndpoints = listOf(ep1, ep2),
                            ),
                    ),
            ),
        )

        var backed = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    FastGuiEndpointEditorScreen(
                        backend = Fixtures.workstation.id,
                        original = ep1,
                        isActive = true,
                        onBack = { backed = true },
                    )
                }
            }
        }
        compose.waitForIdle()

        // Make form dirty so Save is enabled before Test starts
        replaceTaggedField(FastGuiTestTags.NAME_FIELD, "Primary Edited")
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsEnabled()

        // Start Test Connection => busy mutex disables Save while test is in flight
        scrollTopListTo(Strings.settingsFastGuiTest()).performClick()
        assertTrue(testStarted.await(5, TimeUnit.SECONDS))
        compose.waitForIdle()
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsNotEnabled()

        // Edit a field mid-test => clears testing busy state and discards late test reply
        replaceTaggedField(FastGuiTestTags.MODEL_FIELD, "vision-a-v2")
        releaseTest.countDown()
        advanceUi(300)
        assertTrue(
            compose
                .onAllNodes(hasText(Strings.settingsFastGuiTestSuccess()))
                .fetchSemanticsNodes()
                .isEmpty(),
        )
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsEnabled()

        // Change Base URL origin while savedHasKey => warning shown and Save disabled
        replaceTaggedField(FastGuiTestTags.BASE_URL_FIELD, "https://other.example.com/v1")
        scrollTopListTo(Strings.settingsFastGuiOriginChangedWarning()).assertExists()
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsNotEnabled()

        // Effort dropdown excludes "max" and includes "Default"
        scrollTopListTo(Strings.settingsFastGuiReasoningEffort()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsFastGuiEffortDefault()).assertExists()
        assertTrue(
            compose.onAllNodes(hasText(CoreStrings.effortMax())).fetchSemanticsNodes().isEmpty(),
        )
        compose.onNodeWithText(Strings.settingsFastGuiEffortDefault()).performClick()
        compose.waitForIdle()

        // Delete active endpoint requires 2nd confirmation and clears activeId without silent
        // switch
        scrollTopListTo(Strings.settingsFastGuiDeleteEndpoint()).performClick()
        awaitNodes(hasText(Strings.settingsFastGuiDeleteActiveSummary()))
        compose.onNodeWithText(Strings.commonDelete()).performClick()
        awaitUi { backed }
        assertTrue(backed)

        val del = checkNotNull(deleteParams.get())
        assertEquals("ep-1", (del["endpoint_id"] as JsonPrimitive).content)
        assertFalse(del.containsKey("id"))
        val updated = runtime.deviceSettings.coreSettings(Fixtures.workstation.id)!!
        assertEquals("", updated.fastguiActiveId)
        assertEquals(listOf(ep2), updated.fastguiEndpoints)
        assertFalse(updated.fastguiReady)
    }

    @Test
    fun createEndpointTestsConnectionClearsStaleOutcomeOnEditAndSavesWithoutTopLevelId() {
        val lastSaveParams = AtomicReference<JsonObject?>(null)
        val lastTestParams = AtomicReference<JsonObject?>(null)
        val transport =
            InMemoryHubTransport()
                .onCore("system.settings") {
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 10)
                        put("fastgui_enabled", false)
                        put("fastgui_active_id", "")
                        put("fastgui_max_turns", 0)
                        put("fastgui_endpoints", buildJsonArray {})
                    }
                }
                .onCore("system.test_fastgui") { params ->
                    lastTestParams.set(params)
                    buildJsonObject { put("ok", true) }
                }
                .onCore("system.save_fastgui_endpoint") { params ->
                    lastSaveParams.set(params)
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 10)
                        put("fastgui_enabled", false)
                        put("fastgui_active_id", "ep-new")
                        put("fastgui_max_turns", 0)
                        put(
                            "fastgui_endpoints",
                            buildJsonArray {
                                add(
                                    buildJsonObject {
                                        put("id", "ep-new")
                                        put("name", (params["name"] as JsonPrimitive).content)
                                        put(
                                            "base_url",
                                            (params["base_url"] as JsonPrimitive).content,
                                        )
                                        put("model", (params["model"] as JsonPrimitive).content)
                                        put(
                                            "reasoning_effort",
                                            (params["reasoning_effort"] as JsonPrimitive).content,
                                        )
                                        put("has_key", true)
                                        put("key_rev", 1L)
                                    },
                                )
                            },
                        )
                    }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                fastguiEnabled = false,
                                fastguiActiveId = "",
                                fastguiEndpoints = emptyList(),
                            ),
                    ),
            ),
        )

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    FastGUIScreen(backend = Fixtures.workstation.id, onBack = {})
                }
            }
        }
        compose.waitForIdle()

        scrollTopListTo(Strings.settingsFastGuiAddEndpoint()).performClick()
        advanceUi(500)
        awaitNodes(hasText(Strings.settingsFastGuiEndpointName()))

        replaceTaggedField(FastGuiTestTags.NAME_FIELD, "Fast Vision")
        replaceTaggedField(FastGuiTestTags.BASE_URL_FIELD, "https://vision.example.com/v1")
        replaceTaggedField(FastGuiTestTags.API_KEY_FIELD, "sk-test-secret")
        replaceTaggedField(FastGuiTestTags.MODEL_FIELD, "vision-model")

        scrollTopListTo(Strings.settingsFastGuiTest()).performClick()
        awaitNodes(hasText(Strings.settingsFastGuiTestSuccess()))
        val tested = checkNotNull(lastTestParams.get())
        assertFalse(tested.containsKey("id"))
        assertFalse(tested.containsKey("endpoint_id"))
        assertEquals("sk-test-secret", (tested["api_key"] as JsonPrimitive).content)

        // Editing a field clears old test success banner immediately
        replaceTaggedField(FastGuiTestTags.MODEL_FIELD, "vision-model-v2")
        assertTrue(
            compose
                .onAllNodes(hasText(Strings.settingsFastGuiTestSuccess()))
                .fetchSemanticsNodes()
                .isEmpty(),
        )

        // Save creates endpoint without endpoint_id or top-level id and returns to list
        compose.onAllNodes(hasContentDescription(Strings.commonSave())).onLast().performClick()
        advanceUi(500)
        awaitNodes(hasText("Fast Vision"))
        val saved = checkNotNull(lastSaveParams.get())
        assertFalse(saved.containsKey("id"))
        assertFalse(saved.containsKey("endpoint_id"))
        assertEquals("Fast Vision", (saved["name"] as JsonPrimitive).content)
        assertEquals("vision-model-v2", (saved["model"] as JsonPrimitive).content)
        assertEquals("sk-test-secret", (saved["api_key"] as JsonPrimitive).content)
        assertEquals(
            "ep-new",
            runtime.deviceSettings.coreSettings(Fixtures.workstation.id)?.fastguiActiveId,
        )
    }

    @Test
    fun missingKeyFileWithPositiveKeyRevEnforcesOriginGuardAndAllowsClearSelfHeal() {
        val lastSaveParams = AtomicReference<JsonObject?>(null)
        val brokenKeyEndpoint =
            HubFastGuiEndpoint(
                id = "ep-broken",
                name = "Missing Key Host",
                baseUrl = "https://primary.example.com/v1",
                model = "vision-a",
                reasoningEffort = "low",
                hasKey = false,
                keyRev = 3L,
            )
        val transport =
            InMemoryHubTransport().onCore("system.save_fastgui_endpoint") { params ->
                lastSaveParams.set(params)
                buildJsonObject {
                    put("auto_title", true)
                    put("idle_minutes", 10)
                    put("fastgui_enabled", true)
                    put("fastgui_active_id", "ep-broken")
                    put(
                        "fastgui_endpoints",
                        buildJsonArray {
                            add(
                                buildJsonObject {
                                    put("id", "ep-broken")
                                    put("name", (params["name"] as JsonPrimitive).content)
                                    put("base_url", (params["base_url"] as JsonPrimitive).content)
                                    put("model", (params["model"] as JsonPrimitive).content)
                                    put("reasoning_effort", "low")
                                    put("has_key", false)
                                    put("key_rev", 0L)
                                },
                            )
                        },
                    )
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                fastguiEnabled = true,
                                fastguiActiveId = "ep-broken",
                                fastguiEndpoints = listOf(brokenKeyEndpoint),
                            ),
                    ),
            ),
        )

        var backed = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    FastGuiEndpointEditorScreen(
                        backend = Fixtures.workstation.id,
                        original = brokenKeyEndpoint,
                        isActive = true,
                        onBack = { backed = true },
                    )
                }
            }
        }
        compose.waitForIdle()

        // Shows missing-key placeholder and Clear saved key self-heal action when hasKey=false &&
        // keyRev>0
        scrollTopListTo(Strings.settingsFastGuiKeyUnavailableHint()).assertExists()
        scrollTopListTo(Strings.settingsFastGuiKeyClear()).assertExists()

        // Changing Base URL origin enforces origin guard just like Go oldEp.KeyRev > 0
        replaceTaggedField(FastGuiTestTags.BASE_URL_FIELD, "https://other.example.com/v1")
        scrollTopListTo(Strings.settingsFastGuiOriginChangedWarning()).assertExists()
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsNotEnabled()

        // Tapping Clear saved key resolves warning, omits Keep action (no empty card), and saves
        // api_key=""
        scrollTopListTo(Strings.settingsFastGuiKeyClear()).performClick()
        compose.waitForIdle()
        assertTrue(
            compose
                .onAllNodes(hasText(Strings.settingsFastGuiKeyKeepAction()))
                .fetchSemanticsNodes()
                .isEmpty(),
        )
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsEnabled()
        compose.onNode(hasContentDescription(Strings.commonSave())).performClick()
        awaitUi { backed }
        assertTrue(backed)

        val saved = checkNotNull(lastSaveParams.get())
        assertEquals("ep-broken", (saved["endpoint_id"] as JsonPrimitive).content)
        assertEquals("", (saved["api_key"] as JsonPrimitive).content)
        assertFalse(saved.containsKey("id"))
    }

    @Test
    fun coldRestoredEndpointEditorWaitsForSettingsKeepsDraftAndHandlesMissingEndpoint() {
        val lastSaveParams = AtomicReference<JsonObject?>(null)
        val ep =
            HubFastGuiEndpoint(
                id = "ep-1",
                name = "Primary",
                baseUrl = "https://primary.example.com/v1",
                model = "vision-a",
                reasoningEffort = "low",
                hasKey = true,
                keyRev = 1L,
            )
        val transport =
            InMemoryHubTransport().onCore("system.save_fastgui_endpoint") { params ->
                lastSaveParams.set(params)
                buildJsonObject {
                    put("auto_title", true)
                    put("idle_minutes", 10)
                    put("fastgui_enabled", true)
                    put("fastgui_active_id", "ep-1")
                    put(
                        "fastgui_endpoints",
                        buildJsonArray {
                            add(
                                buildJsonObject {
                                    put("id", "ep-1")
                                    put("name", (params["name"] as JsonPrimitive).content)
                                    put("base_url", (params["base_url"] as JsonPrimitive).content)
                                    put("model", (params["model"] as JsonPrimitive).content)
                                    put("reasoning_effort", "low")
                                    put("has_key", true)
                                    put("key_rev", 1L)
                                },
                            )
                        },
                    )
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                fastguiEnabled = true,
                                fastguiActiveId = "ep-1",
                                fastguiEndpoints = listOf(ep),
                            ),
                    ),
            ),
        )

        var currentOriginal by mutableStateOf<HubFastGuiEndpoint?>(ep)
        var settingsLoaded by mutableStateOf(true)
        var backed = false
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    FastGuiEndpointEditorScreen(
                        backend = Fixtures.workstation.id,
                        endpointId = "ep-1",
                        original = currentOriginal,
                        settingsLoaded = settingsLoaded,
                        isActive = true,
                        onBack = { backed = true },
                    )
                }
            }
        }
        compose.waitForIdle()

        // Edit Name, then simulate cold process restore where settings haven't arrived yet.
        replaceTaggedField(FastGuiTestTags.NAME_FIELD, "Restored Draft Name")
        compose.runOnIdle {
            currentOriginal = null
            settingsLoaded = false
        }
        restoration.emulateSavedInstanceStateRestore()
        compose.waitForIdle()

        // Title stays "Edit endpoint" (NOT "Add endpoint"), Save is disabled while waiting.
        compose.onNodeWithText(Strings.settingsFastGuiEditEndpointTitle()).assertExists()
        assertTrue(
            compose
                .onAllNodes(hasText(Strings.settingsFastGuiAddEndpoint()))
                .fetchSemanticsNodes()
                .isEmpty(),
        )
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsNotEnabled()

        // Settings arrive: restored draft is preserved and Save sends endpoint_id="ep-1".
        compose.runOnIdle {
            currentOriginal = ep
            settingsLoaded = true
        }
        compose.waitForIdle()
        compose.onNodeWithText("Restored Draft Name").assertExists()
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsEnabled()
        compose.onNode(hasContentDescription(Strings.commonSave())).performClick()
        awaitUi { backed }
        assertTrue(backed)

        val saved = checkNotNull(lastSaveParams.get())
        assertEquals("ep-1", (saved["endpoint_id"] as JsonPrimitive).content)
        assertEquals("Restored Draft Name", (saved["name"] as JsonPrimitive).content)

        // If settings finish loading and endpoint is gone, show UnavailablePage without Save
        // button.
        compose.runOnIdle {
            currentOriginal = null
            settingsLoaded = true
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsFastGuiEndpointMissing()).assertExists()
        assertTrue(
            compose
                .onAllNodes(hasContentDescription(Strings.commonSave()))
                .fetchSemanticsNodes()
                .isEmpty(),
        )
    }

    @Test
    fun fastGuiScreenColdRestoreWithOpenEndpointWaitsForSavedSettingsAndPreservesDraft() {
        val ep =
            HubFastGuiEndpoint(
                id = "ep-1",
                name = "Primary",
                baseUrl = "https://primary.example.com/v1",
                model = "vision-a",
                reasoningEffort = "low",
                hasKey = true,
                keyRev = 1L,
            )
        val settingsRequested = CountDownLatch(1)
        val releaseSettings = CountDownLatch(1)
        val lastSaveParams = AtomicReference<JsonObject?>(null)
        fun serverJson(name: String = ep.name): JsonObject = buildJsonObject {
            put("auto_title", true)
            put("idle_minutes", 10)
            put("fastgui_enabled", true)
            put("fastgui_active_id", "ep-1")
            put("fastgui_max_turns", 0)
            put(
                "fastgui_endpoints",
                buildJsonArray {
                    add(
                        buildJsonObject {
                            put("id", ep.id)
                            put("name", name)
                            put("base_url", ep.baseUrl)
                            put("model", ep.model)
                            put("reasoning_effort", ep.reasoningEffort)
                            put("has_key", true)
                            put("key_rev", 1L)
                        },
                    )
                },
            )
        }

        val initialRuntime =
            Fixtures.readyRuntime(
                app,
                transport = InMemoryHubTransport().onCore("system.settings") { serverJson() },
            )
        initialRuntime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                fastguiEnabled = true,
                                fastguiActiveId = "ep-1",
                                fastguiEndpoints = listOf(ep),
                            ),
                    ),
            ),
        )

        val coldTransport =
            InMemoryHubTransport()
                .onCore("system.settings") {
                    settingsRequested.countDown()
                    assertTrue(releaseSettings.await(5, TimeUnit.SECONDS))
                    serverJson()
                }
                .onCore("system.save_fastgui_endpoint") { params ->
                    lastSaveParams.set(params)
                    serverJson((params["name"] as JsonPrimitive).content)
                }
        val coldRuntime = Fixtures.readyRuntime(app, transport = coldTransport)
        coldRuntime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend = emptyMap(),
            ),
        )

        var activeRuntime by mutableStateOf(initialRuntime)
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            ProvideAppModules(activeRuntime) {
                ZetaTheme { FastGUIScreen(backend = Fixtures.workstation.id, onBack = {}) }
            }
        }
        compose.waitForIdle()

        // Open endpoint editor via FastGUIScreen and edit Name.
        compose
            .onNode(hasContentDescription(Strings.settingsFastGuiEditEndpoint("Primary")))
            .performClick()
        advanceUi(500)
        awaitNodes(hasText(Strings.settingsFastGuiEditEndpointTitle()))
        replaceTaggedField(FastGuiTestTags.NAME_FIELD, "Cold Restored Via Main")

        // Simulate real process restart: saved == null while savedInstanceState restores
        // initialized=true, editing=OpenTarget(id="ep-1"), and unsaved draft.
        compose.runOnIdle { activeRuntime = coldRuntime }
        restoration.emulateSavedInstanceStateRestore()
        assertTrue(settingsRequested.await(5, TimeUnit.SECONDS))
        compose.waitForIdle()

        // Must NOT falsely show UnavailablePage("endpoint missing") before saved arrives.
        assertTrue(
            compose
                .onAllNodes(hasText(Strings.settingsFastGuiEndpointMissing()))
                .fetchSemanticsNodes()
                .isEmpty(),
        )
        compose.onNodeWithText(Strings.settingsFastGuiEditEndpointTitle()).assertExists()
        compose
            .onAllNodes(hasContentDescription(Strings.commonSave()))
            .onLast()
            .assertIsNotEnabled()

        // Release system.settings response: restored draft stays intact and saves with endpoint_id.
        releaseSettings.countDown()
        awaitNodes(hasText("Cold Restored Via Main"))
        compose.onAllNodes(hasContentDescription(Strings.commonSave())).onLast().assertIsEnabled()
        compose.onAllNodes(hasContentDescription(Strings.commonSave())).onLast().performClick()
        advanceUi(500)
        awaitUi { lastSaveParams.get() != null }
        val saved = checkNotNull(lastSaveParams.get())
        assertEquals("ep-1", (saved["endpoint_id"] as JsonPrimitive).content)
        assertEquals("Cold Restored Via Main", (saved["name"] as JsonPrimitive).content)
    }

    @Test
    fun endpointDraftDoesNotSerializeApiKeyIntoSavedInstanceStateBundle() {
        val secret = "sk-secret-bundle-test"
        val draft =
            FastGuiEndpointDraft(
                name = "Primary",
                baseUrl = "https://primary.example.com/v1",
                model = "vision-a",
                reasoningEffort = "low",
                apiKey = secret,
                clearApiKey = true,
            )
        val encoded = SaverJson.encodeToString(draft)
        assertFalse("savedInstanceState 序列化结果不得包含明文 apiKey：$encoded", encoded.contains(secret))
        assertFalse("savedInstanceState 序列化结果不得包含 apiKey 字段：$encoded", encoded.contains("apiKey"))
        val decoded = SaverJson.decodeFromString<FastGuiEndpointDraft>(encoded)
        assertEquals("", decoded.apiKey)
        assertEquals("Primary", decoded.name)
        assertEquals("https://primary.example.com/v1", decoded.baseUrl)
        assertEquals("vision-a", decoded.model)
        assertEquals("low", decoded.reasoningEffort)
        assertTrue(decoded.clearApiKey)

        // End-to-end StateRestorationTester: secret typed after changing origin must NOT survive
        // restore, and origin-changed guard must re-engage and disable Save.
        val ep =
            HubFastGuiEndpoint(
                id = "ep-1",
                name = "Primary",
                baseUrl = "https://primary.example.com/v1",
                model = "vision-a",
                reasoningEffort = "low",
                hasKey = true,
                keyRev = 1L,
            )
        val runtime = Fixtures.readyRuntime(app, transport = InMemoryHubTransport())
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                fastguiEnabled = true,
                                fastguiActiveId = "ep-1",
                                fastguiEndpoints = listOf(ep),
                            ),
                    ),
            ),
        )
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    FastGuiEndpointEditorScreen(
                        backend = Fixtures.workstation.id,
                        endpointId = "ep-1",
                        original = ep,
                        isActive = true,
                        onBack = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        replaceTaggedField(FastGuiTestTags.BASE_URL_FIELD, "https://other.example.com/v1")
        replaceTaggedField(FastGuiTestTags.API_KEY_FIELD, secret)
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsEnabled()

        restoration.emulateSavedInstanceStateRestore()
        compose.waitForIdle()

        // Secret must not be echoed back, origin warning must re-appear, Save must be disabled.
        assertTrue(
            compose.onAllNodes(hasText(secret)).fetchSemanticsNodes().isEmpty(),
        )
        scrollTopListTo(Strings.settingsFastGuiOriginChangedWarning()).assertExists()
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsNotEnabled()
    }

    @Test
    fun cleanEndpointEditorResyncsRemoteUpdatesWithoutFalseOriginWarning() {
        val lastSaveParams = AtomicReference<JsonObject?>(null)
        val epInitial =
            HubFastGuiEndpoint(
                id = "ep-1",
                name = "Primary",
                baseUrl = "https://primary.example.com/v1",
                model = "vision-a",
                reasoningEffort = "low",
                hasKey = true,
                keyRev = 1L,
            )
        val epRemoteUpdated =
            epInitial.copy(
                baseUrl = "https://updated.example.com/v1",
                model = "vision-b",
                reasoningEffort = "high",
            )
        val transport =
            InMemoryHubTransport().onCore("system.save_fastgui_endpoint") { params ->
                lastSaveParams.set(params)
                buildJsonObject {
                    put("auto_title", true)
                    put("idle_minutes", 10)
                    put("fastgui_enabled", true)
                    put("fastgui_active_id", "ep-1")
                    put(
                        "fastgui_endpoints",
                        buildJsonArray {
                            add(
                                buildJsonObject {
                                    put("id", "ep-1")
                                    put("name", (params["name"] as JsonPrimitive).content)
                                    put("base_url", (params["base_url"] as JsonPrimitive).content)
                                    put("model", (params["model"] as JsonPrimitive).content)
                                    put(
                                        "reasoning_effort",
                                        (params["reasoning_effort"] as JsonPrimitive).content,
                                    )
                                    put("has_key", true)
                                    put("key_rev", 1L)
                                },
                            )
                        },
                    )
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                fastguiEnabled = true,
                                fastguiActiveId = "ep-1",
                                fastguiEndpoints = listOf(epInitial),
                            ),
                    ),
            ),
        )

        var currentOriginal by mutableStateOf(epInitial)
        var backed = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    FastGuiEndpointEditorScreen(
                        backend = Fixtures.workstation.id,
                        endpointId = "ep-1",
                        original = currentOriginal,
                        isActive = true,
                        onBack = { backed = true },
                    )
                }
            }
        }
        compose.waitForIdle()

        // Remote pushes updated baseUrl / model / reasoningEffort while form is still clean.
        compose.runOnIdle { currentOriginal = epRemoteUpdated }
        compose.waitForIdle()

        scrollTopListTo("https://updated.example.com/v1").assertExists()
        scrollTopListTo("vision-b").assertExists()
        scrollTopListTo(CoreStrings.effortHigh()).assertExists()
        assertTrue(
            compose
                .onAllNodes(hasText(Strings.settingsFastGuiOriginChangedWarning()))
                .fetchSemanticsNodes()
                .isEmpty(),
        )
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsNotEnabled()

        // Edit only name and save: must submit latest remote baseUrl / model / reasoningEffort.
        replaceTaggedField(FastGuiTestTags.NAME_FIELD, "Primary Renamed")
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsEnabled()
        compose.onNode(hasContentDescription(Strings.commonSave())).performClick()
        awaitUi { backed }

        val saved = checkNotNull(lastSaveParams.get())
        assertEquals("ep-1", (saved["endpoint_id"] as JsonPrimitive).content)
        assertEquals("Primary Renamed", (saved["name"] as JsonPrimitive).content)
        assertEquals("https://updated.example.com/v1", (saved["base_url"] as JsonPrimitive).content)
        assertEquals("vision-b", (saved["model"] as JsonPrimitive).content)
        assertEquals("high", (saved["reasoning_effort"] as JsonPrimitive).content)
    }

    @Test
    fun mcpRepairNoticeDuplicateEndpointLatencyAndAllowFailoverSwitchWorkEndToEnd() {
        val repaired = AtomicReference<JsonObject?>(null)
        val savedEndpoint = AtomicReference<JsonObject?>(null)
        var mcpUpToDate = false
        val ep =
            HubFastGuiEndpoint(
                id = "ep-1",
                name = "Primary",
                baseUrl = "https://primary.example.com/v1",
                model = "vision-a",
                reasoningEffort = "low",
                hasKey = true,
                keyRev = 1L,
                allowFailover = false,
            )
        fun mcpJson(): JsonObject = buildJsonObject {
            put("command", "zeta-phone-use")
            put("binaryReady", true)
            put("cachedTools", 12)
            put(
                "harnesses",
                buildJsonArray {
                    add(
                        buildJsonObject {
                            put("harness", "codex")
                            put("cliInstalled", true)
                            put("configured", true)
                            put("upToDate", mcpUpToDate)
                        },
                    )
                },
            )
        }
        val transport =
            InMemoryHubTransport()
                .onCore("system.settings") {
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 10)
                        put("fastgui_enabled", true)
                        put("fastgui_active_id", "ep-1")
                        put("fastgui_max_turns", 45)
                        put(
                            "fastgui_endpoints",
                            buildJsonArray {
                                add(
                                    buildJsonObject {
                                        put("id", ep.id)
                                        put("name", ep.name)
                                        put("base_url", ep.baseUrl)
                                        put("model", ep.model)
                                        put("reasoning_effort", ep.reasoningEffort)
                                        put("has_key", true)
                                        put("key_rev", 1L)
                                        put("allow_failover", false)
                                    },
                                )
                            },
                        )
                    }
                }
                .onCore("config.phone_mcp.status") { mcpJson() }
                .onCore("config.phone_mcp.install") { params ->
                    repaired.set(params)
                    mcpUpToDate = true
                    mcpJson()
                }
                .onCore("system.test_fastgui") {
                    buildJsonObject {
                        put("ok", true)
                        put("latency_ms", 235L)
                    }
                }
                .onCore("system.save_fastgui_endpoint") { params ->
                    savedEndpoint.set(params)
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 10)
                        put("fastgui_enabled", true)
                        put("fastgui_active_id", "ep-1")
                        put("fastgui_endpoints", buildJsonArray {})
                    }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                fastguiEnabled = true,
                                fastguiActiveId = "ep-1",
                                fastguiEndpoints = listOf(ep),
                                fastguiMaxTurns = 45,
                            ),
                    ),
            ),
        )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    FastGUIScreen(backend = Fixtures.workstation.id, onBack = {})
                }
            }
        }
        compose.waitForIdle()

        // MCP warning appears and one-click Repair calls config.phone_mcp.install and clears it.
        awaitNodes(hasTestTag(FastGuiTestTags.MCP_REPAIR_BUTTON))
        scrollTopListToTag(FastGuiTestTags.MCP_REPAIR_BUTTON).performClick()
        awaitUi { repaired.get() != null }
        awaitUi {
            compose
                .onAllNodes(hasTestTag(FastGuiTestTags.MCP_REPAIR_BUTTON))
                .fetchSemanticsNodes()
                .isEmpty()
        }

        // Duplicate endpoint prefills name copy, baseUrl, model, effort without copying key.
        scrollTopListTo(Strings.settingsFastGuiEndpointsGroup())
        compose
            .onNode(hasContentDescription(Strings.settingsFastGuiDuplicateEndpoint("Primary")))
            .performClick()
        advanceUi(500)
        awaitNodes(hasText(Strings.settingsFastGuiCopyName("Primary")))

        // Enable allowFailover switch, test connection shows latency 235 ms, and save sends
        // allow_failover=true.
        scrollTopListToTag(FastGuiTestTags.ALLOW_FAILOVER_SWITCH).performClick()
        compose.waitForIdle()
        scrollTopListTo(Strings.settingsFastGuiTest()).performClick()
        awaitNodes(hasText(Strings.settingsFastGuiTestSuccessLatency("235")))
        compose.onAllNodes(hasContentDescription(Strings.commonSave())).onLast().performClick()
        awaitUi { savedEndpoint.get() != null }
        val saved = checkNotNull(savedEndpoint.get())
        assertFalse(saved.containsKey("endpoint_id"))
        assertEquals(
            Strings.settingsFastGuiCopyName("Primary"),
            (saved["name"] as JsonPrimitive).content,
        )
        assertEquals("true", (saved["allow_failover"] as JsonPrimitive).content)
        assertFalse(saved.containsKey("api_key"))
    }
}
