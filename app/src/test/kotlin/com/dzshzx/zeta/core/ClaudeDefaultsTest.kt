package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubConfigDecoder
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
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 新对话的默认值是各台主机上 Claude Code 自己的设置（[DeviceSettingsStore.claudeDefaults]）：新对话打开时不带模型、思考强度和权限模式；
 * 对话里选的（composer.model、composer.effort、composer.mode）只管那个对话，不改别的对话，也不改默认值。
 */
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

    private fun convHarness(
        transport: InMemoryHubTransport = InMemoryHubTransport().installDefaultConvHandlers(),
    ): ConvHarness {
        val settings = Settings.of(app).apply { env = Fixtures.env }
        lateinit var conversations: ConversationStore
        lateinit var bridge: HubBridge
        val deviceSettings =
            DeviceSettingsStore(
                settings = settings,
                isLocalDebianReady = { true },
                localEnvDefaultCwdProvider = { settings.env?.defaultCwd },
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
        return ConvHarness(settings, deviceSettings, conversations, bridge, transport)
    }

    private fun conversation(store: ConversationStore) =
        Conversation(store, "/workspace/claude", sessionId = null, title = "")

    @Test
    fun newConversationLeavesDefaultsToClaudeCode() {
        convHarness().use { h ->
            h.deviceSettings.updateClaudeDefaults(
                Backends.LOCAL,
                ClaudeDefaults("opus", "auto", mapOf("claude-opus-5-5" to "xhigh"), null),
            )
            val chat = h.conversations.current
            // 还没选过：输入栏显示 Claude Code 的默认权限模式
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
            h.deviceSettings.updateClaudeDefaults(Backends.LOCAL, defaults)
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
            // 选了以后显示中枢推来的模式
            h.transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Backends.LOCAL)
                            put("connected", true)
                            putJsonObject("composer") { put("mode", "plan") }
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { chat.shownPermissionMode == "plan" }
            // 别的对话、默认值都不动
            val other = conversation(h.conversations)
            assertNull(other.model)
            assertNull(other.effort)
            assertEquals("auto", other.shownPermissionMode)
            assertEquals(defaults, h.deviceSettings.claudeDefaults(Backends.LOCAL))
            assertEquals("auto", h.deviceSettings.defaultPermissionMode(Backends.LOCAL))
            // 在终端里删掉了默认模式：回到逐项确认
            h.deviceSettings.updateClaudeDefaults(
                Backends.LOCAL,
                defaults.copy(permissionMode = null),
            )
            assertEquals("default", other.shownPermissionMode)
        }
    }

    /** 每台主机的默认值各是各的（存在各自的 settings.json）：远程主机上的对话显示那台的默认权限模式，不受手机的影响； 删掉这台主机时它的默认值一起丢掉。 */
    @Test
    fun defaultsArePerHost() {
        convHarness().use { h ->
            val remote = Fixtures.workstation
            h.deviceSettings.updateRemoteHosts(listOf(remote))
            h.deviceSettings.updateClaudeDefaults(
                Backends.LOCAL,
                ClaudeDefaults("opus", "auto", emptyMap(), null),
            )
            h.deviceSettings.updateClaudeDefaults(
                remote.id,
                ClaudeDefaults("sonnet", "plan", emptyMap(), null),
            )
            val local = conversation(h.conversations)
            val there =
                Conversation(
                    h.conversations,
                    remote.defaultCwd,
                    sessionId = null,
                    title = "",
                    backend = remote.id,
                )
            assertEquals("auto", local.shownPermissionMode)
            assertEquals("plan", there.shownPermissionMode)
            assertEquals("sonnet", h.deviceSettings.claudeDefaults(remote.id)?.model)
            h.deviceSettings.updateRemoteHosts(emptyList())
            assertNull(h.deviceSettings.claudeDefaults(remote.id))
            assertEquals("opus", h.deviceSettings.claudeDefaults(Backends.LOCAL)?.model)
        }
    }

    @Test
    fun relayModelsStayOnTheirDeviceAndIgnoreRemovedDeviceRequests() {
        val started = LinkedBlockingQueue<Thread>()
        val finishOld = CountDownLatch(1)
        val replyOld = AtomicBoolean(true)
        val transport =
            InMemoryHubTransport().onCall("claudecfg.models") {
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
            val remote = Fixtures.workstation
            val backend = remote.id
            h.deviceSettings.updateRemoteHosts(listOf(remote))
            h.deviceSettings.updateModelChoices(Backends.LOCAL, Fixtures.modelChoices)
            h.deviceSettings.refreshModelChoices(backend)
            val oldWorker = checkNotNull(started.poll(5, TimeUnit.SECONDS))
            try {
                assertTrue(h.deviceSettings.modelChoices(backend).isUnknown)
                assertEquals(Fixtures.modelChoices, h.deviceSettings.modelChoices(Backends.LOCAL))
                h.deviceSettings.updateRemoteHosts(emptyList())
                h.deviceSettings.updateRemoteHosts(listOf(remote))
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
            assertEquals(Fixtures.modelChoices, h.deviceSettings.modelChoices(Backends.LOCAL))
        }
    }

    /** 设置首页一台主机右边的值：未设默认模型显示「内置默认」，非默认别名按中枢清单映射到完整 ID 查按模型思考强度。 */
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
        // 清单还没带完整 ID（后备别名）：只写模型名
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
        // 清单里找不到的模型照原样写 ID
        assertEquals(
            "claude-opus-5-5 · 超高",
            hostDefaultsSummary(
                ClaudeDefaults("claude-opus-5-5", null, efforts, null),
                HubModelChoices.UNKNOWN,
            ),
        )
    }

    @Test
    fun effortSummaryReadsPerModel() {
        val choices = Fixtures.modelChoices
        assertEquals(
            "未设置，使用 Claude Code 默认值",
            effortSummary(ClaudeDefaults(null, null, emptyMap(), null), choices, Harnesses.CLAUDE),
        )
        assertEquals(
            "高",
            effortSummary(
                ClaudeDefaults(null, null, emptyMap(), "high"),
                choices,
                Harnesses.CLAUDE,
            ),
        )
        assertEquals(
            "Opus 5.5 超高，Fable 5.2 高",
            effortSummary(
                ClaudeDefaults(
                    null,
                    null,
                    mapOf("claude-opus-5-5" to "xhigh", "claude-fable-5-2" to "high"),
                    null,
                ),
                choices,
                Harnesses.CLAUDE,
            ),
        )
        assertEquals(
            "Opus 5.5 超高，其他模型 中",
            effortSummary(
                ClaudeDefaults(null, null, mapOf("claude-opus-5-5" to "xhigh"), "medium"),
                choices,
                Harnesses.CLAUDE,
            ),
        )
    }

    /** 中枢 `claudecfg.defaults` / `claudecfg.effort` 统一投影解码与参数编码：含按模型分档、显式不支持空档位与「其他模型」行。 */
    @Test
    fun effortConfigDecodesAndEncodesWithHub() {
        val raw =
            Json.parseToJsonElement(
                    """
                    {
                      "mode": "fixed",
                      "rows": [
                        {"model": "claude-opus-5-5", "title": "Opus 5.5", "value": "xhigh", "levels": ["low", "medium", "high", "xhigh", "max"]},
                        {"model": "claude-fable-5-2", "title": "Fable 5.2", "value": "", "levels": ["low", "high"]},
                        {"model": "claude-legacy-off-1", "title": "Legacy Off", "value": "high", "levels": []},
                        {"model": "", "value": "medium", "levels": ["low", "medium", "high", "xhigh", "max"]}
                      ]
                    }
                    """,
                )
                .let { it as kotlinx.serialization.json.JsonObject }
        val decoded = HubConfigDecoder.decodeEffortConfig(raw)
        assertEquals("fixed", decoded.mode)
        assertEquals(
            listOf(
                "claude-opus-5-5",
                "claude-fable-5-2",
                "claude-legacy-off-1",
                "",
            ),
            decoded.rows.map { it.model },
        )
        assertEquals(listOf("low", "high"), decoded.rows[1].levels)
        assertTrue(decoded.rows[2].levels.isEmpty())
        assertEquals("medium", decoded.rows[3].value)

        val encoded =
            HubConfigDecoder.encodeEffortConfigParams(
                backend = Backends.LOCAL,
                harness = Harnesses.CLAUDE,
                defaults =
                    ClaudeDefaults("opus", null, mapOf("claude-opus-5-5" to "xhigh"), "medium"),
            )
        assertEquals(Backends.LOCAL, encoded.str("backend"))
        assertEquals(Harnesses.CLAUDE, encoded.str("harness"))
    }

    /**
     * 中转模型解析与中枢 Antigravity 默认思考强度统一投影（claudecfg.defaults + claudecfg.effort）：按默认模型动态更新内联可见性与档位。
     */
    @Test
    fun agyRelayModelAndDefaultEffortChoices() {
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

        val transport =
            InMemoryHubTransport()
                .onCall("claudecfg.models") {
                    Json.parseToJsonElement(
                        """{"source":"harness","models":[""" +
                            """{"value":"gemini-4-neon","label":"Gemini 4 Neon","id":"gemini-4-neon","effortLevels":["low","medium","high","xhigh"]},""" +
                            """{"value":"gemini-pro-orchestrator-neon","label":"Orchestrator (Neon)","id":"gemini-pro-orchestrator-neon","effortLevels":[],"orchestrator":true,"preset":"Neon"}""" +
                            """]}""",
                    )
                }
                .onCall("claudecfg.effort") { params ->
                    val defs = params["defaults"] as kotlinx.serialization.json.JsonObject
                    val model = defs.str("model").orEmpty()
                    val effort = defs.str("effort").orEmpty()
                    if (model == "gemini-4-neon") {
                        Json.parseToJsonElement(
                            """{"mode":"per_model","rows":[],"inlineValue":"$effort","inlineLevels":["low","medium","high","xhigh"]}""",
                        )
                    } else {
                        Json.parseToJsonElement(
                            """{"mode":"per_model","rows":[]}""",
                        )
                    }
                }
        testDeviceHarness(app, transport = transport).use { h ->
            h.bridge.start()
            h.flush()
            h.deviceSettings.updateClaudeDefaults(
                Backends.LOCAL,
                ClaudeDefaults("gemini-4-neon", "auto", emptyMap(), "xhigh"),
                Harnesses.AGY,
            )
            awaitCore {
                h.deviceSettings
                    .effortConfig(Backends.LOCAL, Harnesses.AGY)
                    ?.inlineLevels
                    ?.isNotEmpty() == true
            }
            val neonEffort =
                checkNotNull(h.deviceSettings.effortConfig(Backends.LOCAL, Harnesses.AGY))
            assertEquals(listOf("low", "medium", "high", "xhigh"), neonEffort.inlineLevels)
            assertEquals("xhigh", neonEffort.inlineValue)

            h.deviceSettings.updateClaudeDefaults(
                Backends.LOCAL,
                ClaudeDefaults("gemini-pro-orchestrator-neon", "auto", emptyMap(), null),
                Harnesses.AGY,
            )
            awaitCore {
                h.deviceSettings
                    .effortConfig(Backends.LOCAL, Harnesses.AGY)
                    ?.inlineLevels
                    ?.isEmpty() == true
            }

            h.deviceSettings.updateClaudeDefaults(
                Backends.LOCAL,
                ClaudeDefaults(null, "auto", emptyMap(), null),
                Harnesses.AGY,
            )
            awaitCore {
                h.deviceSettings
                    .effortConfig(Backends.LOCAL, Harnesses.AGY)
                    ?.inlineLevels
                    ?.isEmpty() == true
            }
        }
    }

    /** 导入备份后各项按导入的值刷新内存状态与本机设置：空着的新对话换到导入的默认工作目录。 */
    @Test
    fun restoreRefreshesObservedSettings() {
        convHarness().use { h ->
            val writes =
                mapOf<String, Any?>(
                    "autoTitle" to false,
                    "autoCompact" to false,
                    "autoCompactPercent" to 70,
                    "cwd" to "/workspace/other",
                )
            assertTrue(h.settings.restore(mapOf("cwd" to "/workspace/other")))
            h.deviceSettings.applyImported(HubImportedSettings.fromWrites(writes))
            assertFalse(h.deviceSettings.claudeLocal(Backends.LOCAL).autoTitle)
            assertFalse(h.deviceSettings.claudeLocal(Backends.LOCAL).autoCompact)
            assertEquals(70, h.deviceSettings.claudeLocal(Backends.LOCAL).compactPercent)
            assertEquals("/workspace/other", h.settings.env?.defaultCwd)
            // 空着的新对话换到导入的默认工作目录
            h.conversations.renewBlank()
            assertEquals("/workspace/other", h.conversations.current.cwd)
        }
    }

    /** 读取默认值失败时记录错误并允许经 ensureClaudeDefaults 重读恢复；已有默认值时 ensureClaudeDefaults 不重复发请求。 */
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
            h.deviceSettings.refreshClaudeDefaults(Backends.LOCAL, Harnesses.CLAUDE)
            awaitCore {
                h.deviceSettings.claudeDefaultsError(Backends.LOCAL, Harnesses.CLAUDE) != null
            }
            assertNull(h.deviceSettings.claudeDefaults(Backends.LOCAL, Harnesses.CLAUDE))
            assertTrue(
                h.deviceSettings
                    .claudeDefaultsError(Backends.LOCAL, Harnesses.CLAUDE)!!
                    .contains(
                        "settings.json 损坏",
                    ),
            )
            val afterFailCalls = calls.get()

            shouldFail.set(false)
            h.deviceSettings.ensureClaudeDefaults(Backends.LOCAL, Harnesses.CLAUDE)
            awaitCore { h.deviceSettings.claudeDefaults(Backends.LOCAL, Harnesses.CLAUDE) != null }
            assertNull(h.deviceSettings.claudeDefaultsError(Backends.LOCAL, Harnesses.CLAUDE))
            assertEquals(
                "sonnet",
                h.deviceSettings.claudeDefaults(Backends.LOCAL, Harnesses.CLAUDE)?.model,
            )
            val afterSuccessCalls = calls.get()
            assertTrue(afterSuccessCalls > afterFailCalls)

            // 已有默认值后再调用 ensureClaudeDefaults 不重复向中枢发请求
            h.deviceSettings.ensureClaudeDefaults(Backends.LOCAL, Harnesses.CLAUDE)
            h.flush()
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(afterSuccessCalls, calls.get())
        }
    }

    /** 中枢 `claudecfg.defaults` 携带的 `effort` 投影正确解码，且 Orchestrator 变体后缀两轮匹配保持一致。 */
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
                            "autoCompactLimits": [100000, 200000],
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
        assertEquals(listOf(100_000L, 200_000L), merged.local?.autoCompactLimits)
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

    /** 并发拉取模型与默认值时，若模型先返回，迟到的默认值不锁死过时投影；且投影失败时清空旧值并支持重试。 */
    @Test
    fun concurrentModelsBeforeDefaultsAndEffortFailureRetry() {
        val defaultsGate = CountDownLatch(1)
        val failEffort = java.util.concurrent.atomic.AtomicBoolean(false)
        val transport =
            InMemoryHubTransport()
                .onCall("claudecfg.models") {
                    Json.parseToJsonElement(
                        """{"source":"harness","models":[{"value":"gemini-4-neon","label":"Gemini 4 Neon","id":"gemini-4-neon","effortLevels":["low","medium","high","xhigh"]}]}""",
                    )
                }
                .onCall("claudecfg.defaults") {
                    defaultsGate.await(5, TimeUnit.SECONDS)
                    // 模拟中枢在模型探测完成前按 unknown 算出的过时投影（inlineLevels 为空）
                    Json.parseToJsonElement(
                        """{"defaults":{"model":"gemini-4-neon","permissionMode":"auto","efforts":[],"effort":"xhigh"},""" +
                            """"local":{"autoCompact":true,"compactPercent":0,"compactPercents":[50,70],"autoTitle":true,"cwd":"/w"},""" +
                            """"effort":{"mode":"per_model","rows":[]}}""",
                    )
                }
                .onCall("claudecfg.effort") { params ->
                    if (failEffort.get()) error("hub effort failed")
                    val defs = params["defaults"] as kotlinx.serialization.json.JsonObject
                    val model = defs.str("model").orEmpty()
                    if (model == "gemini-4-neon") {
                        Json.parseToJsonElement(
                            """{"mode":"per_model","rows":[],"inlineValue":"xhigh","inlineLevels":["low","medium","high","xhigh"]}""",
                        )
                    } else {
                        Json.parseToJsonElement("""{"mode":"per_model","rows":[]}""")
                    }
                }
        testDeviceHarness(app, transport = transport).use { h ->
            h.bridge.start()
            h.flush()
            h.deviceSettings.refreshClaudeDefaults(Backends.LOCAL, Harnesses.AGY)
            // 等待模型先到达客户端
            awaitCore { !h.deviceSettings.modelChoices(Backends.LOCAL, Harnesses.AGY).isUnknown }
            // 再放行迟到的 claudecfg.defaults，应自动触发 claudecfg.effort 重算而非停在空 inlineLevels
            defaultsGate.countDown()
            awaitCore {
                h.deviceSettings.effortConfig(Backends.LOCAL, Harnesses.AGY)?.inlineLevels ==
                    listOf("low", "medium", "high", "xhigh")
            }

            // 修改无关字段（preserveEffort = true）保留当前新投影
            val fresh = checkNotNull(h.deviceSettings.effortConfig(Backends.LOCAL, Harnesses.AGY))
            h.deviceSettings.updateClaudeDefaults(
                Backends.LOCAL,
                ClaudeDefaults("gemini-4-neon", "plan", emptyMap(), "xhigh"),
                Harnesses.AGY,
                preserveEffort = true,
            )
            assertEquals(fresh, h.deviceSettings.effortConfig(Backends.LOCAL, Harnesses.AGY))

            // 切模型且 claudecfg.effort 失败时：清空旧投影并记错，重试后恢复
            failEffort.set(true)
            h.deviceSettings.updateClaudeDefaults(
                Backends.LOCAL,
                ClaudeDefaults("gemini-pro-orchestrator-neon", "plan", emptyMap(), null),
                Harnesses.AGY,
            )
            assertNull(h.deviceSettings.effortConfig(Backends.LOCAL, Harnesses.AGY))
            awaitCore { h.deviceSettings.effortConfigError(Backends.LOCAL, Harnesses.AGY) != null }

            failEffort.set(false)
            h.deviceSettings.retryEffortConfig(Backends.LOCAL, Harnesses.AGY)
            awaitCore {
                h.deviceSettings.effortConfig(Backends.LOCAL, Harnesses.AGY) != null &&
                    h.deviceSettings.effortConfigError(Backends.LOCAL, Harnesses.AGY) == null
            }
            assertTrue(
                h.deviceSettings
                    .effortConfig(Backends.LOCAL, Harnesses.AGY)
                    ?.inlineLevels
                    ?.isEmpty() == true,
            )
        }
    }

    /** Codex 独立思考强度投影：未设默认模型与走中转时仍解码 inlineClearable=true 与可用档位。 */
    @Test
    fun codexStandaloneEffortDecodesAndSupportsClearable() {
        val decoded =
            HubConfigDecoder.decodeEffortConfig(
                Json.parseToJsonElement(
                        """{"mode":"per_model","rows":[],"inlineValue":"high","inlineLevels":["low","medium","high","xhigh"],"inlineClearable":true}""",
                    )
                    .let { it as kotlinx.serialization.json.JsonObject },
            )
        assertTrue(decoded.inlineClearable)
        assertEquals("high", decoded.inlineValue)
        assertEquals(listOf("low", "medium", "high", "xhigh"), decoded.inlineLevels)

        val transport =
            InMemoryHubTransport()
                .onCall("claudecfg.models") {
                    Json.parseToJsonElement(
                        """{"source":"relay","models":[{"value":"gpt-5.4-mini","label":"GPT-5.4 Mini","id":"gpt-5.4-mini"}]}""",
                    )
                }
                .onCall("claudecfg.defaults") {
                    Json.parseToJsonElement(
                        """{"defaults":{"model":"","permissionMode":"full-auto","efforts":[],"effort":"high"},""" +
                            """"local":{"autoCompact":true,"compactPercent":0,"compactPercents":[50,70],"autoTitle":true,"cwd":"/w"},""" +
                            """"effort":{"mode":"per_model","rows":[],"inlineValue":"high","inlineLevels":["low","medium","high","xhigh","max","ultra"],"inlineClearable":true}}""",
                    )
                }
                .onCall("claudecfg.effort") { params ->
                    val defs = params["defaults"] as kotlinx.serialization.json.JsonObject
                    val effort = defs.str("effort").orEmpty()
                    Json.parseToJsonElement(
                        """{"mode":"per_model","rows":[],"inlineValue":"$effort","inlineLevels":["low","medium","high"],"inlineClearable":true}""",
                    )
                }
        testDeviceHarness(app, transport = transport).use { h ->
            h.bridge.start()
            h.flush()
            h.deviceSettings.refreshClaudeDefaults(Backends.LOCAL, Harnesses.CODEX)
            awaitCore {
                h.deviceSettings.effortConfig(Backends.LOCAL, Harnesses.CODEX)?.inlineClearable ==
                    true
            }
            h.deviceSettings.updateClaudeDefaults(
                Backends.LOCAL,
                ClaudeDefaults("gpt-5.4-mini", "full-auto", emptyMap(), null),
                Harnesses.CODEX,
            )
            awaitCore {
                val ec = h.deviceSettings.effortConfig(Backends.LOCAL, Harnesses.CODEX)
                ec?.inlineClearable == true &&
                    ec.inlineValue.isEmpty() &&
                    ec.inlineLevels == listOf("low", "medium", "high")
            }

            // 数字助理设置：Codex 清单条目未声明档位（null，例如 FallbackModels）时不视作显式不支持
            h.deviceSettings.updateModelChoices(
                Backends.LOCAL,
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
            assertNull(assistantAllowedEfforts(h.deviceSettings, Harnesses.CODEX, "gpt-5.4"))
            assertEquals(
                emptyList<String>(),
                assistantAllowedEfforts(h.deviceSettings, Harnesses.CODEX, "gpt-no-effort"),
            )
            h.deviceSettings.updateModelChoices(
                Backends.LOCAL,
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
                assistantAllowedEfforts(h.deviceSettings, Harnesses.AGY, "gemini-plain"),
            )
            // 非独立思考强度工具（AGY）：未设默认模型或走中转时一律隐藏，变体后缀模型回落匹配基础模型档位
            assertEquals(
                emptyList<String>(),
                assistantAllowedEfforts(h.deviceSettings, Harnesses.AGY, null),
            )
            assertEquals(
                listOf("low", "high"),
                assistantAllowedEfforts(h.deviceSettings, Harnesses.AGY, "gemini-4-neon-high"),
            )
            h.deviceSettings.updateModelChoices(
                Backends.LOCAL,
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
                assistantAllowedEfforts(h.deviceSettings, Harnesses.AGY, "gemini-4-neon"),
            )
            // Codex 走中枢投影时按模型没声明档位时的规则下发，不露出不支持的 max/ultra
            val codexFallback =
                h.deviceSettings.fetchEffortConfigOrNull(
                    Backends.LOCAL,
                    Harnesses.CODEX,
                    ClaudeDefaults(
                        model = null,
                        permissionMode = null,
                        efforts = emptyMap(),
                        effort = null,
                    ),
                )
            assertNotNull(codexFallback)
            assertEquals(
                codexFallback!!.inlineLevels,
                assistantAllowedEfforts(
                    h.deviceSettings,
                    Harnesses.CODEX,
                    null,
                    projected = codexFallback,
                ),
            )
            assertFalse("max" in codexFallback.inlineLevels)
            assertFalse("ultra" in codexFallback.inlineLevels)
            // 模型清单代次随 refreshModelChoices 更新递增，供写默认后识别预取投影已过时
            val genBefore = h.deviceSettings.choicesGen(Backends.LOCAL, Harnesses.CODEX)
            h.deviceSettings.refreshModelChoices(Backends.LOCAL, Harnesses.CODEX)
            awaitCore {
                h.deviceSettings.choicesGen(Backends.LOCAL, Harnesses.CODEX) > genBefore
            }
            assertTrue(
                h.deviceSettings.choicesGen(Backends.LOCAL, Harnesses.CODEX) > genBefore,
            )
        }
    }
}
