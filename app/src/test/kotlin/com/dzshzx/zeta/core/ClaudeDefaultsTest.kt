package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubConfigDecoder
import com.dzshzx.zeta.core.hub.HubDefaultsChange
import com.dzshzx.zeta.core.hub.HubEffortConfig
import com.dzshzx.zeta.core.hub.HubEffortRow
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.core.hub.HubOrchestratorModel
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.findOrchestratorModel
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.settings.assistantAllowedEfforts
import com.dzshzx.zeta.ui.settings.effortSummary
import com.dzshzx.zeta.ui.settings.hostDefaultsSummary
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
class ClaudeDefaultsTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private class ConvHarness(
        val settings: Settings,
        val deviceSettings: DeviceSettingsStore,
        val conversations: ConversationStore,
        val bridge: HubBridge,
        val transport: InMemoryHubTransport,
    ) : AutoCloseable {
        override fun close() {
            bridge.close()
            transport.shutdown()
        }
    }

    private val hostA = Fixtures.workstation
    private val hostB = Fixtures.vps
    private val backendA = hostA.id
    private val backendB = hostB.id

    private fun convHarness(
        transport: InMemoryHubTransport = InMemoryHubTransport().installDefaultConvHandlers(),
    ): ConvHarness {
        val settings = Settings.of(app)
        transport.setSnapshot(
            com.dzshzx.zeta.core.hub.wire.StateWire(
                seq = 1L,
                backend = backendA,
                devices =
                    listOf(
                        com.dzshzx.zeta.core.hub.wire.DeviceWire(
                            id = hostA.id,
                            customName = hostA.name,
                            target = hostA.target,
                            home = hostA.home,
                            defaultCwd = hostA.defaultCwd,
                        ),
                    ),
            ),
        )
        lateinit var conversations: ConversationStore
        lateinit var bridge: HubBridge
        val deviceSettings =
            DeviceSettingsStore(
                settings = settings,
                bridgeProvider = { bridge },
                onRenewBlank = { conversations.renewBlank() },
            )
        conversations =
            ConversationStore(
                deviceSettings = deviceSettings,
                bridgeProvider = { bridge },
            )
        bridge =
            HubBridge(deviceSettings = deviceSettings, conversations = conversations) { transport }
        bridge.bindClient(transport)
        deviceSettings.updateRemoteHosts(listOf(hostA))
        deviceSettings.selectBackend(backendA)
        conversations.renewBlank()
        bridge.flush()
        joinThreadsNamed("zeta-defaults")
        shadowOf(Looper.getMainLooper()).idle()
        return ConvHarness(settings, deviceSettings, conversations, bridge, transport)
    }

    private fun conversation(store: ConversationStore) =
        Conversation(store, hostA.defaultCwd, sessionId = null, title = "", backend = backendA)

    @Test
    fun newConversationLeavesDefaultsToClaudeCode() {
        convHarness().use { h ->
            h.deviceSettings.updateClaudeDefaults(
                backendA,
                ClaudeDefaults("opus", "auto", mapOf("claude-opus-5-5" to "xhigh"), null),
            )
            val chat = h.conversations.current
            assertNull(chat.permissionMode)
            assertEquals("auto", chat.shownPermissionMode)
            chat.send("你好")
            val open = h.transport.awaitCall("new")
            assertNull(open.params["model"])
            assertNull(open.params["effort"])
            assertNull(open.params["mode"])
            assertEquals("你好", h.transport.awaitCall("chat.send").params.str("text"))
        }
    }

    @Test
    fun choicesStayInTheirConversation() {
        convHarness().use { h ->
            val defaults = ClaudeDefaults("opus", "auto", emptyMap(), null)
            h.deviceSettings.updateClaudeDefaults(backendA, defaults)
            val chat = h.conversations.current
            chat.chooseModel("fable")
            chat.chooseEffort("low")
            chat.choosePermissionMode("plan")
            chat.chooseSpeed("priority")
            h.transport.awaitCall("new")
            val model = h.transport.awaitCall("composer.model")
            val convId = checkNotNull(h.bridge.convIdOf(chat))
            assertEquals(convId, model.params.str("conv_id"))
            assertEquals("fable", model.params.str("value"))
            assertEquals("low", h.transport.awaitCall("composer.effort").params.str("value"))
            assertEquals("plan", h.transport.awaitCall("composer.mode").params.str("value"))
            assertEquals("priority", h.transport.awaitCall("composer.speed").params.str("value"))
            h.transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", backendA)
                            put("connected", true)
                            putJsonObject("composer") { put("mode", "plan") }
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { chat.shownPermissionMode == "plan" }
            val other = conversation(h.conversations)
            assertNull(other.model)
            assertNull(other.effort)
            assertEquals("auto", other.shownPermissionMode)
            assertEquals(defaults, h.deviceSettings.claudeDefaults(backendA))
            assertEquals("auto", h.deviceSettings.defaultPermissionMode(backendA))
            h.deviceSettings.updateClaudeDefaults(
                backendA,
                defaults.copy(permissionMode = null),
            )
            assertEquals("default", other.shownPermissionMode)
        }
    }

    @Test
    fun defaultsArePerHost() {
        convHarness().use { h ->
            h.deviceSettings.updateRemoteHosts(listOf(hostA, hostB))
            h.deviceSettings.updateClaudeDefaults(
                backendA,
                ClaudeDefaults("opus", "auto", emptyMap(), null),
            )
            h.deviceSettings.updateClaudeDefaults(
                backendB,
                ClaudeDefaults("sonnet", "plan", emptyMap(), null),
            )
            val local = conversation(h.conversations)
            val there =
                Conversation(
                    h.conversations,
                    hostB.defaultCwd,
                    sessionId = null,
                    title = "",
                    backend = backendB,
                )
            assertEquals("auto", local.shownPermissionMode)
            assertEquals("plan", there.shownPermissionMode)
            assertEquals("sonnet", h.deviceSettings.claudeDefaults(backendB)?.model)
            h.deviceSettings.updateRemoteHosts(listOf(hostA))
            assertNull(h.deviceSettings.claudeDefaults(backendB))
            assertEquals("opus", h.deviceSettings.claudeDefaults(backendA)?.model)
        }
    }

    @Test
    fun relayModelsStayOnTheirDeviceAndIgnoreRemovedDeviceRequests() {
        val started = LinkedBlockingQueue<Thread>()
        val finishOld = CountDownLatch(1)
        val replyOld = AtomicBoolean(true)
        val transport =
            InMemoryHubTransport().onCall("claudecfg.models") { params ->
                if (params.str("backend") != backendB) {
                    throw com.dzshzx.zeta.core.hub.HubException("skip")
                }
                started.put(Thread.currentThread())
                if (replyOld.get()) {
                    check(finishOld.await(5, TimeUnit.SECONDS))
                    Json.parseToJsonElement(
                        """{"source":"relay","models":[{"value":"old-model","label":"Old Model","id":"old-model"}]}""",
                    )
                } else {
                    Json.parseToJsonElement(
                        """{"source":"relay","models":[{"value":"relay-v2","label":"Relay V2","id":"relay-v2"},{"value":"preset","label":"Preset","id":"preset"}]}""",
                    )
                }
            }
        testDeviceHarness(app, transport = transport).use { h ->
            h.bridge.start()
            h.flush()
            val remote = hostB
            val backend = remote.id
            h.deviceSettings.updateRemoteHosts(listOf(hostA, remote))
            joinThreadsNamed("zeta-defaults")
            joinThreadsNamed("zeta-models")
            h.flush()
            h.deviceSettings.updateModelChoices(backendA, Fixtures.modelChoices)
            h.deviceSettings.refreshModelChoices(backend)
            val oldWorker = checkNotNull(started.poll(5, TimeUnit.SECONDS))
            try {
                assertTrue(h.deviceSettings.modelChoices(backend).isUnknown)
                assertEquals(Fixtures.modelChoices, h.deviceSettings.modelChoices(backendA))
                h.deviceSettings.updateRemoteHosts(listOf(hostA))
                h.deviceSettings.updateRemoteHosts(listOf(hostA, remote))
                replyOld.set(false)
                h.deviceSettings.refreshModelChoices(backend)
                val newWorker = checkNotNull(started.poll(5, TimeUnit.SECONDS))
                newWorker.join(5_000)
                assertFalse(newWorker.isAlive)
                shadowOf(Looper.getMainLooper()).idle()
                assertTrue(h.deviceSettings.modelChoices(backend).isRelay)
            } finally {
                finishOld.countDown()
                oldWorker.join(5_000)
            }
            assertFalse(oldWorker.isAlive)
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(
                listOf("relay-v2", "preset"),
                h.deviceSettings.modelChoices(backend).models.map { it.value },
            )
            assertEquals("Relay V2", h.deviceSettings.modelChoices(backend).models.first().label)
            assertEquals(Fixtures.modelChoices, h.deviceSettings.modelChoices(backendA))
        }
    }

    @Test
    fun hostSummaryShowsModelAndItsEffort() {
        val choices = Fixtures.modelChoices
        val efforts = mapOf("claude-opus-5-5" to "xhigh")
        assertEquals(
            "Opus 5.5 · 超高",
            hostDefaultsSummary(ClaudeDefaults("opus", null, efforts, null), choices),
        )
        assertEquals(
            "内置默认",
            hostDefaultsSummary(ClaudeDefaults(null, null, efforts, null), choices),
        )
        assertEquals(
            "内置默认 · 中",
            hostDefaultsSummary(ClaudeDefaults(null, null, efforts, "medium"), choices),
        )
        assertEquals(
            "Sonnet 5.5 · 中",
            hostDefaultsSummary(ClaudeDefaults("sonnet", null, efforts, "medium"), choices),
        )
        assertEquals(
            "Sonnet 5.5",
            hostDefaultsSummary(ClaudeDefaults("sonnet", null, efforts, null), choices),
        )
        val fallback =
            HubModelChoices(
                source = HubModelChoices.SOURCE_HARNESS,
                models = listOf(HubModelChoice("opus", "Opus")),
            )
        assertEquals(
            "Opus",
            hostDefaultsSummary(ClaudeDefaults("opus", null, efforts, null), fallback),
        )
        assertEquals(
            "内置默认",
            hostDefaultsSummary(ClaudeDefaults(null, null, efforts, null), HubModelChoices.UNKNOWN),
        )
        assertEquals(
            "claude-opus-5-5 · 超高",
            hostDefaultsSummary(
                ClaudeDefaults("claude-opus-5-5", null, efforts, null),
                HubModelChoices.UNKNOWN,
            ),
        )
    }

    @Test
    fun effortSummaryReadsProjectedRows() {
        fun summary(vararg rows: HubEffortRow) =
            effortSummary(HubEffortConfig("fixed", rows.toList()), Harnesses.CLAUDE)
        val opus = HubEffortRow("claude-opus-5-5", "Opus 5.5", "xhigh")
        val fable = HubEffortRow("claude-fable-5-2", "Fable 5.2", "high")
        val sonnet = HubEffortRow("claude-sonnet-5-5", "Sonnet 5.5")
        assertEquals("未设置，使用 Claude Code 默认值", summary(sonnet, HubEffortRow("")))
        assertEquals("高", summary(sonnet, HubEffortRow("", value = "high")))
        assertEquals("Opus 5.5 超高，Fable 5.2 高", summary(opus, fable, HubEffortRow("")))
        assertEquals(
            "Opus 5.5 超高，其他模型 中",
            summary(opus, sonnet, HubEffortRow("", value = "medium")),
        )
    }

    @Test
    fun defaultsChangesEncodeOneFieldEach() {
        fun encode(change: HubDefaultsChange) =
            HubConfigDecoder.encodeDefaultsChange(backendA, Harnesses.AGY, change).toString()
        val target = """"backend":"$backendA","harness":"agy""""
        mapOf(
                HubDefaultsChange.Model(null) to """"model":""""",
                HubDefaultsChange.Effort("claude-opus-5-5", "max") to
                    """"effort":{"model":"claude-opus-5-5","level":"max"}""",
                HubDefaultsChange.Effort(null, null) to """"effort":{}""",
                HubDefaultsChange.Speed("priority") to """"speed":"priority"""",
                HubDefaultsChange.PermissionMode("plan") to """"permissionMode":"plan"""",
                HubDefaultsChange.PermissionField("sandbox_mode", "read-only") to
                    """"permissionField":{"key":"sandbox_mode","value":"read-only"}""",
                HubDefaultsChange.ToolPermission("strict") to """"toolPermission":"strict"""",
                HubDefaultsChange.CompactWindow(null) to """"compactWindow":0""",
                HubDefaultsChange.AutoCompactLimit(90) to """"autoCompactLimit":90""",
                HubDefaultsChange.AutoCompactLimit(null) to """"autoCompactLimit":0""",
                HubDefaultsChange.AutoCompactScope("") to """"autoCompactScope":""""",
            )
            .forEach { (change, field) -> assertEquals("{$target,$field}", encode(change)) }
    }

    @Test
    fun agyRelayModelDecodesEffortLevels() {
        val neon =
            relayModel(
                Json.parseToJsonElement(
                    """{"id":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]}""",
                ),
            )
        val orch =
            relayModel(
                Json.parseToJsonElement(
                    """{"id":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)","supportsEffort":false,"supportedEffortLevels":[]}""",
                ),
            )
        val plain =
            relayModel(Json.parseToJsonElement("""{"id":"custom","displayName":"Custom"}"""))
        assertEquals(listOf("low", "medium", "high", "xhigh"), neon?.effortLevels)
        assertEquals(emptyList<String>(), orch?.effortLevels)
        assertNull(plain?.effortLevels)
    }

    @Test
    fun restoreRefreshesObservedSettings() {
        convHarness().use { h ->
            val writes =
                mapOf<String, Any?>(
                    "dark" to true,
                    "autoLoadRemoteImages" to true,
                    "wrapLines" to false,
                )
            h.deviceSettings.applyImported(HubImportedSettings.fromWrites(writes))
            assertEquals(true, h.deviceSettings.darkTheme)
            assertTrue(h.deviceSettings.autoLoadRemoteImages)
            assertFalse(h.deviceSettings.wrapLines)
        }
    }

    @Test
    fun defaultsErrorRecordsFailureAndEnsureRetriesUntilLoaded() {
        val calls = AtomicInteger(0)
        val shouldFail = AtomicBoolean(true)
        val transport =
            InMemoryHubTransport()
                .onCall("claudecfg.models") {
                    Json.parseToJsonElement("""{"source":"harness","models":[]}""")
                }
                .onCall("claudecfg.defaults") {
                    calls.incrementAndGet()
                    if (shouldFail.get()) error("settings.json 损坏")
                    Json.parseToJsonElement(
                        """{"defaults":{"model":"sonnet","permissionMode":"default","efforts":[],"effort":"high","compactWindow":0},"local":{"autoCompact":true,"compactPercent":0,"compactPercents":[0,50,70,90],"autoTitle":true,"cwd":"/work"}}""",
                    )
                }
        testDeviceHarness(app, transport = transport).use { h ->
            h.bridge.start()
            h.flush()
            h.deviceSettings.updateRemoteHosts(listOf(hostA))
            h.deviceSettings.refreshClaudeDefaults(backendA, Harnesses.CLAUDE)
            awaitCore {
                h.deviceSettings.claudeDefaultsError(backendA, Harnesses.CLAUDE) != null
            }
            assertNull(h.deviceSettings.claudeDefaults(backendA, Harnesses.CLAUDE))
            assertTrue(
                h.deviceSettings
                    .claudeDefaultsError(backendA, Harnesses.CLAUDE)!!
                    .contains(
                        "settings.json 损坏",
                    ),
            )
            val afterFailCalls = calls.get()

            shouldFail.set(false)
            h.deviceSettings.ensureClaudeDefaults(backendA, Harnesses.CLAUDE)
            awaitCore { h.deviceSettings.claudeDefaults(backendA, Harnesses.CLAUDE) != null }
            assertNull(h.deviceSettings.claudeDefaultsError(backendA, Harnesses.CLAUDE))
            assertEquals(
                "sonnet",
                h.deviceSettings.claudeDefaults(backendA, Harnesses.CLAUDE)?.model,
            )
            val afterSuccessCalls = calls.get()
            assertTrue(afterSuccessCalls > afterFailCalls)

            h.deviceSettings.ensureClaudeDefaults(backendA, Harnesses.CLAUDE)
            h.flush()
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(afterSuccessCalls, calls.get())
        }
    }

    @Test
    fun deviceDefaultsDecodesEffortAndOrchestratorMatchesVariants() {
        val merged =
            HubConfigDecoder.decodeDeviceDefaults(
                Json.parseToJsonElement(
                        """
                        {
                          "defaults": {"model": "opus", "permissionMode": "default", "efforts": [{"model": "claude-legacy-1", "level": "high"}], "effort": "medium"},
                          "local": {
                            "autoCompact": true,
                            "compactPercent": 0,
                            "compactPercents": [50, 70],
                            "compactWindows": [200000, 400000],
                            "idleChoices": [5, 30, 0],
                            "autoTitle": true,
                            "cwd": "/work"
                          },
                          "effort": {
                            "mode": "fixed",
                            "rows": [
                              {"model": "claude-opus-5-5", "title": "Opus 5.5", "value": "", "levels": ["low", "medium", "high", "xhigh", "max"]},
                              {"model": "claude-legacy-1", "title": "Legacy 1", "value": "high", "levels": ["low", "medium", "high", "xhigh", "max"]},
                              {"model": "", "value": "medium", "levels": ["low", "medium", "high", "xhigh", "max"]}
                            ]
                          }
                        }
                        """,
                    )
                    .let { it as kotlinx.serialization.json.JsonObject },
            )
        assertEquals(listOf(50, 70), merged.local?.compactPercents)
        assertEquals(listOf(200_000L, 400_000L), merged.local?.compactWindows)
        assertEquals(listOf(5, 30, 0), merged.local?.idleChoices)
        val expectedClaude = listOf("low", "medium", "high", "xhigh", "max")
        val effort = checkNotNull(merged.effort)
        assertEquals(3, effort.rows.size)
        effort.rows.forEach { row -> assertEquals(expectedClaude, row.levels) }
        assertEquals(
            HubEffortConfig(
                mode = "fixed",
                rows =
                    listOf(
                        HubEffortRow("claude-opus-5-5", "Opus 5.5", "", expectedClaude),
                        HubEffortRow("claude-legacy-1", "Legacy 1", "high", expectedClaude),
                        HubEffortRow("", "", "medium", expectedClaude),
                    ),
            ),
            effort,
        )

        val candidates =
            listOf(
                HubOrchestratorModel(
                    value = "gemini-4-neon",
                    label = "Gemini 4 Neon",
                    id = "gemini-4-neon",
                    effortLevels = listOf("low", "medium", "high", "xhigh"),
                ),
                HubOrchestratorModel(
                    value = "gpt-oss-120b-medium",
                    label = "GPT-OSS 120B (Medium)",
                    id = "gpt-oss-120b-medium",
                ),
                HubOrchestratorModel(
                    value = "gpt-oss-120b",
                    label = "GPT-OSS 120B",
                    id = "gpt-oss-120b",
                    effortLevels = listOf("low", "high"),
                ),
            )
        assertEquals(
            "gemini-4-neon",
            findOrchestratorModel(candidates, "gemini-4-neon-xhigh")?.value,
        )
        assertEquals(
            "gpt-oss-120b-medium",
            findOrchestratorModel(candidates, "gpt-oss-120b-medium")?.value,
        )
        assertNull(findOrchestratorModel(candidates, ""))
    }

    @Test
    fun effortProjectionComesWithEveryReplyAndIgnoresStaleRevisions() {
        fun effort(vararg levels: String) =
            """{"mode":"per_model","rows":[],"inlineLevels":[${levels.joinToString { "\"$it\"" }}]}"""
        fun defaults(model: String, effort: String, rev: Long) =
            Json.parseToJsonElement(
                """{"defaults":{"model":"$model","permissionMode":"auto"},""" +
                    """"local":{"autoCompact":true,"cwd":"/w"},"effort":$effort,"rev":$rev}""",
            )
        fun models(rev: Long, effort: String) =
            Json.parseToJsonElement(
                """{"source":"harness","models":[{"value":"gemini-4-neon","label":"Neon"}],"effort":$effort,"rev":$rev}""",
            )
        val modelsReply = AtomicReference(models(12, effort("low", "high")))
        val defaultsReply = AtomicReference(defaults("gemini-4-neon", effort(), 11))
        val transport =
            InMemoryHubTransport()
                .onCall("claudecfg.models") { modelsReply.get() }
                .onCall("claudecfg.defaults") { defaultsReply.get() }
                .onCall("claudecfg.setdefaults") { defaults("orchestrator", effort(), 20) }
        testDeviceHarness(app, transport = transport).use { h ->
            val store = h.deviceSettings
            fun levels() = store.effortConfig(backendA, Harnesses.AGY)?.inlineLevels
            h.bridge.start()
            h.flush()
            store.updateRemoteHosts(listOf(hostA))
            store.refreshClaudeDefaults(backendA, Harnesses.AGY)
            awaitCore {
                store.claudeDefaults(backendA, Harnesses.AGY) != null &&
                    levels() == listOf("low", "high")
            }
            assertEquals("gemini-4-neon", store.claudeDefaults(backendA, Harnesses.AGY)?.model)

            val written =
                h.bridge.config.setDefaults(
                    backendA,
                    Harnesses.AGY,
                    HubDefaultsChange.Model("orchestrator"),
                )
            store.acceptDefaults(backendA, Harnesses.AGY, written)
            assertEquals("orchestrator", store.claudeDefaults(backendA, Harnesses.AGY)?.model)
            assertEquals(emptyList<String>(), levels())
            val reads = transport.calls("claudecfg.defaults").size

            // 写入之前算出的清单回包晚到：清单照收，旧投影不采用
            modelsReply.set(models(15, effort("low", "high")))
            store.refreshModelChoices(backendA, Harnesses.AGY)
            awaitCore { transport.calls("claudecfg.models").size == 2 }
            joinThreadsNamed("zeta-models")
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(emptyList<String>(), levels())

            // 写入之后重算的投影照收；全程不为思考强度另发请求
            modelsReply.set(models(21, effort("medium")))
            store.refreshModelChoices(backendA, Harnesses.AGY)
            awaitCore { levels() == listOf("medium") }
            assertEquals(reads, transport.calls("claudecfg.defaults").size)

            // 写入之前发起的读取晚到：默认配置和投影都不倒退
            defaultsReply.set(defaults("gemini-4-neon", effort("low"), 19))
            store.refreshClaudeDefaults(backendA, Harnesses.AGY)
            awaitCore { transport.calls("claudecfg.defaults").size == reads + 1 }
            joinThreadsNamed("zeta-defaults")
            joinThreadsNamed("zeta-models")
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals("orchestrator", store.claudeDefaults(backendA, Harnesses.AGY)?.model)
            assertEquals(listOf("medium"), levels())
        }
    }

    @Test
    fun assistantEffortFollowsModelChoices() {
        testDeviceHarness(app, transport = InMemoryHubTransport()).use { h ->
            h.deviceSettings.updateRemoteHosts(listOf(hostA))
            h.deviceSettings.updateModelChoices(
                backendA,
                HubModelChoices(
                    source = HubModelChoices.SOURCE_HARNESS,
                    models =
                        listOf(
                            HubModelChoice("gpt-5.4", "GPT-5.4", "gpt-5.4", effortLevels = null),
                            HubModelChoice(
                                "gpt-no-effort",
                                "No Effort",
                                "gpt-no-effort",
                                effortLevels = emptyList(),
                            ),
                        ),
                ),
                Harnesses.CODEX,
            )
            assertNull(
                assistantAllowedEfforts(h.deviceSettings, backendA, Harnesses.CODEX, "gpt-5.4"),
            )
            assertEquals(
                emptyList<String>(),
                assistantAllowedEfforts(
                    h.deviceSettings,
                    backendA,
                    Harnesses.CODEX,
                    "gpt-no-effort",
                ),
            )
            h.deviceSettings.updateModelChoices(
                backendA,
                HubModelChoices(
                    source = HubModelChoices.SOURCE_HARNESS,
                    models =
                        listOf(
                            HubModelChoice(
                                "gemini-plain",
                                "Gemini Plain",
                                "gemini-plain",
                                effortLevels = null,
                            ),
                            HubModelChoice(
                                "gemini-4-neon",
                                "Neon",
                                "gemini-4-neon",
                                effortLevels = listOf("low", "high"),
                            ),
                        ),
                ),
                Harnesses.AGY,
            )
            assertEquals(
                emptyList<String>(),
                assistantAllowedEfforts(h.deviceSettings, backendA, Harnesses.AGY, "gemini-plain"),
            )
            assertEquals(
                emptyList<String>(),
                assistantAllowedEfforts(h.deviceSettings, backendA, Harnesses.AGY, null),
            )
            assertEquals(
                listOf("low", "high"),
                assistantAllowedEfforts(
                    h.deviceSettings,
                    backendA,
                    Harnesses.AGY,
                    "gemini-4-neon-high",
                ),
            )
            h.deviceSettings.updateModelChoices(
                backendA,
                HubModelChoices(
                    source = HubModelChoices.SOURCE_RELAY,
                    models =
                        listOf(
                            HubModelChoice(
                                "gemini-4-neon",
                                "Neon",
                                "gemini-4-neon",
                                effortLevels = listOf("low", "high"),
                            ),
                        ),
                ),
                Harnesses.AGY,
            )
            assertEquals(
                emptyList<String>(),
                assistantAllowedEfforts(h.deviceSettings, backendA, Harnesses.AGY, "gemini-4-neon"),
            )
        }
    }
}
