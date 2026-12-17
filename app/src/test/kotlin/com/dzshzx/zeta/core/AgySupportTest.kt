package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.parseAgySettings
import com.dzshzx.zeta.core.hub.AddedHost
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.notify.NotifyRules
import com.dzshzx.zeta.core.notify.RuleDraft
import com.dzshzx.zeta.core.schedule.ScheduleRecords
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.core.schedule.TaskDraft
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.settings.choiceEntries
import com.dzshzx.zeta.ui.setup.probeSummary
import java.time.LocalTime
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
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
class AgySupportTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun remoteHostProbeAcceptsAgyOnlyOrBoth() {
        val agyOnly =
            RemoteHosts.parseProbe(
                CommandResult(
                    0,
                    "zeta_home /home/user\nzeta_claude \nzeta_agy 1.5.18\nzeta_system Linux x86_64\nzeta_hostname box\n",
                    "",
                ),
            )
        assertEquals(
            RemoteHosts.Probe.Ok(
                home = "/home/user",
                claude = "",
                system = "Linux x86_64",
                hostname = "box",
                agy = "1.5.18",
            ),
            agyOnly,
        )
        val okAgy = agyOnly as RemoteHosts.Probe.Ok
        assertTrue(probeSummary(okAgy).contains("Antigravity 1.5.18"))

        val both =
            RemoteHosts.parseProbe(
                CommandResult(
                    0,
                    "zeta_home /home/user\nzeta_claude 2.1.330\nzeta_agy antigravity 1.5.18\nzeta_system Linux aarch64\n",
                    "",
                ),
            ) as RemoteHosts.Probe.Ok
        assertEquals("2.1.330", both.claude)
        assertEquals("1.5.18", both.agy)
        assertTrue(probeSummary(both).contains("Claude Code 2.1.330"))
        assertTrue(probeSummary(both).contains("Antigravity 1.5.18"))
    }

    @Test
    fun addedHostTakesDefaultHarnessFromHub() {
        testDeviceHarness(app).use { h ->
            val agy = RemoteHost("r-agy", null, "user@example.com", "/home/user", "/home/user")
            h.deviceSettings.onRemoteHostAdded(AddedHost(agy, Harnesses.AGY))
            assertEquals(Harnesses.AGY, h.deviceSettings.defaultHarness(agy.id))

            val both = RemoteHost("r-both", null, "both@example.com", "/home/user", "/home/user")
            h.deviceSettings.onRemoteHostAdded(AddedHost(both, Harnesses.CLAUDE))
            assertEquals(Harnesses.CLAUDE, h.deviceSettings.defaultHarness(both.id))
        }
    }

    @Test
    fun settingsDefaultHarnessAndSessionSummaryHarness() {
        val backend = Fixtures.workstation.id
        testDeviceHarness(app).use { h ->
            assertEquals(Harnesses.CLAUDE, h.deviceSettings.defaultHarness(backend))
            h.deviceSettings.setDefaultHarnessIfUnset(backend, Harnesses.AGY)
            assertEquals(Harnesses.AGY, h.deviceSettings.defaultHarness(backend))
            h.deviceSettings.setDefaultHarnessIfUnset(backend, Harnesses.CLAUDE)
            assertEquals(Harnesses.AGY, h.deviceSettings.defaultHarness(backend))
            h.deviceSettings.setDefaultHarness(backend, Harnesses.CLAUDE)
            assertEquals(Harnesses.CLAUDE, h.deviceSettings.defaultHarness(backend))
        }

        val agySession =
            sessionSummaryOf(
                Json.parseToJsonElement(
                        """{"id":"agy-1","file":"/f/agy-1.jsonl","cwd":"/workspace","title":"Agy 会话","harness":"agy"}""",
                    )
                    .jsonObject,
                backend,
            )!!
        assertEquals(Harnesses.AGY, agySession.harness)
        val defaultSession =
            sessionSummaryOf(
                Json.parseToJsonElement("""{"id":"c-1","file":"/f/c-1.jsonl"}""").jsonObject,
                backend,
            )!!
        assertEquals(Harnesses.CLAUDE, defaultSession.harness)
    }

    @Test
    fun newConversationSwitchesHarnessAndPassesPhoneMcpOptions() {
        Settings.of(app).apply { phoneTools = true }
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        val backend = Fixtures.workstation.id
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
        runtime.deviceSettings.selectBackend(backend)
        try {
            runtime.conversations.renewBlank()
            val conv = runtime.conversations.current
            assertEquals(Harnesses.CLAUDE, conv.harness)
            assertTrue(conv.canSwitchHarness)

            conv.setHarness(Harnesses.AGY)
            assertEquals(Harnesses.CLAUDE, conv.harness)
            val opened = transport.awaitCall("new")
            assertEquals(Harnesses.CLAUDE, opened.params.str("harness"))
            assertEquals(Harnesses.AGY, transport.awaitCall("composer.harness").params.str("value"))
            runtime.host.flushSync()
            val convId = checkNotNull(runtime.bridge.convIdOf(conv))
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", backend)
                            put("harness", Harnesses.AGY)
                            put("can_switch_harness", true)
                            put("key", "k-agy")
                            put("connected", true)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { conv.harness == Harnesses.AGY && conv.view.state.key.isNotEmpty() }

            conv.setHarness(Harnesses.CLAUDE)
            assertEquals(Harnesses.AGY, conv.harness)
            val switched = transport.awaitCall("composer.harness")
            assertEquals(Harnesses.CLAUDE, switched.params.str("value"))
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", backend)
                            put("harness", Harnesses.CLAUDE)
                            put("can_switch_harness", true)
                            put("key", "k-agy")
                            put("connected", true)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { conv.harness == Harnesses.CLAUDE }

            conv.coreItems(listOf(UserItem("u1", "你好")))
            assertFalse(conv.canSwitchHarness)
        } finally {
            runtime.host.shutdown()
        }
    }

    @Test
    fun setHarnessDelegatesToHubWithoutMutatingLocalStateBeforeProjection() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
        runtime.deviceSettings.selectBackend(Fixtures.workstation.id)
        try {
            runtime.conversations.renewBlank()
            val conv = runtime.conversations.current
            assertEquals(Harnesses.CLAUDE, conv.harness)
            transport.clearCalls()

            conv.setHarness(Harnesses.AGY)
            val opened = transport.awaitCall("new")
            val switched = transport.awaitCall("composer.harness")
            joinThreadsNamed("zeta-defaults")
            joinThreadsNamed("zeta-models")
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(Harnesses.CLAUDE, conv.harness)
            assertEquals(Harnesses.CLAUDE, opened.params.str("harness"))
            assertEquals(Harnesses.AGY, switched.params.str("value"))
            assertTrue(transport.coreCalls("config.defaults.read").isEmpty())
            assertTrue(transport.calls("claudecfg.models").isEmpty())

            transport.clearCalls()
            conv.core { it.copy(harness = Harnesses.AGY, canSwitchHarness = true) }
            assertEquals(Harnesses.AGY, conv.harness)
            conv.setHarness(Harnesses.AGY)
            runtime.host.flushSync()
            assertTrue(transport.calls("composer.harness").isEmpty())

            conv.setHarness("unknown")
            assertEquals(Harnesses.AGY, conv.harness)
            assertEquals(
                Harnesses.CLAUDE,
                transport.awaitCall("composer.harness").params.str("value"),
            )

            runtime.conversations.renewBlank()
            assertEquals(Harnesses.AGY, runtime.conversations.current.harness)

            transport.clearCalls()
            runtime.conversations.current.coreItems(listOf(UserItem("u1", "已开始")))
            runtime.conversations.current.setHarness(Harnesses.CLAUDE)
            runtime.host.flushSync()
            assertTrue(transport.calls("composer.harness").isEmpty())
        } finally {
            runtime.host.shutdown()
        }
    }

    @Test
    fun effortIncludesXhighAndNoneAndConfigModelsPreservesAgyFullIds() {
        assertTrue(EffortLevels.any { it.first == "xhigh" })
        assertEquals(
            listOf("none", "low"),
            filterEffortLevels(listOf("low", "none")).map { it.first },
        )
        val decoded =
            com.dzshzx.zeta.core.hub.HubConfigDecoder.decodeModels(
                Json.parseToJsonElement(
                        """
                        {
                          "source": "harness",
                          "models": [
                            {"value":"gemini-2.5-pro","label":"Gemini 2.5 Pro","id":"gemini-2.5-pro","effortLevels":["low","medium","high","xhigh"]},
                            {"value":"gemini-2.5-flash","label":"Gemini 2.5 Flash","id":"gemini-2.5-flash"},
                            {"value":"gpt-5","label":"GPT-5","id":"gpt-5"},
                            {"value":"claude-sonnet-4-6","label":"Claude Sonnet 4.6","id":"claude-sonnet-4-6"}
                          ]
                        }
                        """
                            .trimIndent(),
                    )
                    .jsonObject,
            )
        val values = decoded.models.map { it.value }
        assertEquals(
            listOf("gemini-2.5-pro", "gemini-2.5-flash", "gpt-5", "claude-sonnet-4-6"),
            values,
        )
        assertEquals(
            listOf("low", "medium", "high", "xhigh"),
            decoded.models.first().effortLevels,
        )
    }

    @Test
    fun configAccountsLoginRelayAndSystemAgyProtocol() {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val cfg =
            ClaudeConfigCore(Harnesses.AGY) { method, params, _ ->
                calls += method to params
                Json.parseToJsonElement("""{"model":"gemini-2.5-pro","permissionMode":"auto"}""")
            }
        assertEquals("gemini-2.5-pro", cfg.defaults().model)
        assertEquals(Harnesses.AGY, calls.single().second.str("harness"))

        val geminiDraft = RelayDraft("gemini-key", "", "AIzaSyTestKey0001", "gemini-2.5-pro")
        assertNull(geminiDraft.problem(create = true, taken = emptySet(), harness = Harnesses.AGY))
        assertTrue(
            geminiDraft.problem(create = true, taken = emptySet(), harness = Harnesses.CLAUDE) !=
                null,
        )

        val transport =
            InMemoryHubTransport()
                .onCore("system.agy") { Json.parseToJsonElement("""{"version":"1.5.18"}""") }
                .onCore("system.agy_update") {
                    Json.parseToJsonElement(
                        """{"ok":true,"before":"1.5.17","version":"1.5.18","output":"updated"}""",
                    )
                }
                .onCore("system.agy_install") {
                    Json.parseToJsonElement(
                        """{"ok":true,"before":null,"version":"1.5.20","output":"installed"}""",
                    )
                }
        val bridge = HubBridge { transport }
        val backend = Fixtures.workstation.id
        try {
            assertEquals("1.5.18", bridge.cliVersion(backend, Harnesses.AGY))
            val updated = bridge.updateCli(backend, Harnesses.AGY)
            assertTrue(updated.ok)
            assertEquals("1.5.18", updated.version)
            val installed = bridge.installCli(backend, Harnesses.AGY)
            assertTrue(installed.ok)
            assertEquals("1.5.20", installed.version)
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }

    @Test
    fun scheduleNotifyAndAssistantSupportAgyHarness() {
        val backend = Fixtures.workstation.id
        val daily = ScheduleRule.Daily(LocalTime.of(9, 0))
        val draft =
            TaskDraft(
                name = "早报",
                prompt = "汇总动态",
                rule = daily,
                newSession = false,
                harness = Harnesses.AGY,
            )
        val task =
            Schedules.toTask(draft, 1000L, backend, id = "t1")
                .copy(sessionId = "11111111-2222-3333-4444-555555555555")
        val decodedTask = Schedules.decode(Schedules.encode(listOf(task))).single()
        assertEquals(Harnesses.AGY, decodedTask.harness)
        assertEquals(Harnesses.AGY, ScheduleRecords.spec(decodedTask).harness)
        val switched =
            Schedules.applyDraft(
                decodedTask,
                Schedules.draftOf(decodedTask).copy(harness = Harnesses.CLAUDE),
            )
        assertEquals(Harnesses.CLAUDE, switched.harness)
        assertNull(switched.sessionId)

        val ruleDraft =
            RuleDraft(
                name = "提醒",
                packageName = "com.example.chat",
                appLabel = "Chat",
                keywords = "",
                window = null,
                prompt = "处理通知",
                harness = Harnesses.AGY,
            )
        val rule = NotifyRules.toRule(ruleDraft, 2000L, backend, id = "r1")
        val decodedRule = NotifyRules.decode(NotifyRules.encode(listOf(rule))).single()
        assertEquals(Harnesses.AGY, decodedRule.harness)

        val settings = Settings.of(app)
        assertNull(settings.assistantHarness)
        settings.assistantHarness = Harnesses.AGY
        assertEquals(Harnesses.AGY, settings.assistantHarness)

        assertEquals(
            "问问 Claude",
            Strings.assistantInputHint(Harnesses.shortTitle(Harnesses.CLAUDE)),
        )
        assertEquals(
            "问问 Antigravity",
            Strings.assistantInputHint(Harnesses.shortTitle(Harnesses.AGY)),
        )
        assertTrue(
            Strings.settingsAssistantFooter(Harnesses.shortTitle(Harnesses.AGY))
                .contains("Antigravity"),
        )
        assertTrue(
            Strings.settingsAssistantConversationsFooter(
                    Strings.commonFollowTool(Harnesses.title(Harnesses.AGY)),
                    Harnesses.title(Harnesses.AGY),
                )
                .contains("跟随 Antigravity"),
        )
    }

    @Test
    fun orchestratorDisplayNameGroupingAndStructuredSettings() {
        val entries =
            choiceEntries(
                latest = listOf("gemini-4-neon" to "Gemini 4 Neon"),
                older = emptyList(),
                selected = "gemini-pro-orchestrator-neon",
                onPick = {},
                lead = listOf("" to "默认"),
                orchestrators =
                    listOf(
                        "gemini-pro-orchestrator-neon" to "Neon",
                        "gemini-pro-orchestrator" to "Carbon",
                        "gemini-pro-orchestrator-argon" to "Argon",
                    ),
            )
        val items = entries.single().items
        assertEquals("默认", items[0].text)
        assertEquals("Orchestrator", items[1].text)
        assertEquals("Neon", items[1].summary)
        assertEquals(
            listOf("Neon", "Carbon", "Argon"),
            items[1].children?.flatMap { it.items }?.map { it.text },
        )
        assertEquals("Gemini 4 Neon", items[2].text)

        val singleItems =
            choiceEntries(
                    latest =
                        listOf(
                            "gemini-pro-orchestrator-neon" to "Orchestrator (Neon)",
                            "gemini-4-neon" to "Gemini 4 Neon",
                        ),
                    older = emptyList(),
                    selected = "gemini-pro-orchestrator-neon",
                    onPick = {},
                    lead = listOf("" to "默认"),
                )
                .single()
                .items
        assertEquals(
            listOf("默认", "Orchestrator (Neon)", "Gemini 4 Neon"),
            singleItems.map { it.text },
        )

        val parsed =
            parseAgySettings(
                    Json.parseToJsonElement(
                            """
                            {
                              "orchestrator": {
                                "planner": "Gemini 4 Neon (Medium)",
                                "executor": "Gemini 4 Neon (Low)",
                                "plannerModel": "gemini-4-neon",
                                "plannerEffort": "medium",
                                "executorModel": "gemini-4-neon",
                                "executorEffort": "low"
                              }
                            }
                            """
                                .trimIndent(),
                        )
                        .jsonObject,
                )
                .orchestrator
        assertEquals("Gemini 4 Neon (Medium)", parsed.planner)
        assertEquals("gemini-4-neon", parsed.plannerModel)
        assertEquals("medium", parsed.plannerEffort)
        assertEquals("gemini-4-neon", parsed.executorModel)
        assertEquals("low", parsed.executorEffort)
    }
}
