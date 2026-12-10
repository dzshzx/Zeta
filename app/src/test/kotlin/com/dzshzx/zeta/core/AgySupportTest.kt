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
import com.dzshzx.zeta.ui.setup.bottomLoginHarness
import com.dzshzx.zeta.ui.setup.pendingLoginHarnesses
import com.dzshzx.zeta.ui.setup.probeSummary
import java.io.File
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
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** Antigravity CLI（agy）探测、环境安装脚本、默认工具设置、会话与对话切换、模型与账号配置的单元测试。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AgySupportTest {
    @get:Rule val tempRule = TestDir("zeta-agy-test")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val temp: File
        get() = tempRule.file

    @Test
    fun envStatusAndInstallCliSteps() {
        val base = EnvStatus(base = true, tools = true, user = "zeta", claude = false, agy = false)
        assertFalse(base.complete)
        assertTrue(base.copy(claude = true).complete)
        assertTrue(base.copy(agy = true).complete)
        assertTrue(base.copy(codex = true).complete)
        assertTrue(base.copy(claude = true, agy = true).complete)
        assertEquals(listOf(Harnesses.AGY), base.copy(agy = true).harnesses)
        assertEquals(listOf(Harnesses.CODEX), base.copy(codex = true).harnesses)
        assertEquals(
            listOf(Harnesses.CLAUDE, Harnesses.AGY),
            base.copy(claude = true, agy = true).harnesses,
        )
        assertEquals(
            InstallStep.entries.filter { it !in setOf(InstallStep.Agy, InstallStep.Codex) },
            InstallCli.Claude.steps(),
        )
        assertEquals(
            InstallStep.entries.filter { it !in setOf(InstallStep.Claude, InstallStep.Codex) },
            InstallCli.Agy.steps(),
        )
        assertEquals(
            InstallStep.entries.filter { it !in setOf(InstallStep.Claude, InstallStep.Agy) },
            InstallCli.Codex.steps(),
        )
        assertEquals(InstallStep.entries, InstallCli.Both.steps())
        assertEquals(listOf(Harnesses.CLAUDE), InstallCli.Claude.harnesses())
        assertEquals(listOf(Harnesses.AGY), InstallCli.Agy.harnesses())
        assertEquals(listOf(Harnesses.CODEX), InstallCli.Codex.harnesses())
        assertEquals(
            listOf(Harnesses.CLAUDE, Harnesses.AGY, Harnesses.CODEX),
            InstallCli.Both.harnesses(),
        )
        assertEquals(
            listOf(Harnesses.CLAUDE, Harnesses.AGY, Harnesses.CODEX),
            pendingLoginHarnesses(InstallCli.Both) { false },
        )
        assertEquals(
            listOf(Harnesses.AGY, Harnesses.CODEX),
            pendingLoginHarnesses(InstallCli.Both) { it == Harnesses.CLAUDE },
        )
        assertEquals(
            listOf(Harnesses.CLAUDE, Harnesses.CODEX),
            pendingLoginHarnesses(InstallCli.Both) { it == Harnesses.AGY },
        )
        assertTrue(pendingLoginHarnesses(InstallCli.Both) { true }.isEmpty())
    }

    /** 装完后底部的「登录」按钮：只装一种时登录没登录的那个；都装时上方账号分组已逐个列出，底部不放，避免同一入口出现两次。 */
    @Test
    fun bottomLoginButtonOnlyForSingleCli() {
        assertEquals(Harnesses.AGY, bottomLoginHarness(InstallCli.Agy) { false })
        assertNull(bottomLoginHarness(InstallCli.Agy) { true })
        assertNull(bottomLoginHarness(InstallCli.Both) { false })
        assertNull(bottomLoginHarness(InstallCli.Both) { it == Harnesses.CLAUDE })
    }

    @Test
    fun androidSetupStatusReportsClaudeAndAgy() {
        val rootfs = File(temp, "rootfs")
        File(rootfs, "bin").mkdirs()
        File(rootfs, "usr/bin").mkdirs()
        File(rootfs, "etc").mkdirs()
        for (tool in listOf("bin/bash", "usr/bin/setpriv", "usr/bin/sudo")) {
            File(rootfs, tool).apply {
                writeText("#!/bin/sh\n")
                setExecutable(true)
            }
        }
        File(rootfs, "etc/passwd").writeText("zeta:x:5000:5000::/home/zeta:/bin/bash\n")
        val localBin = File(rootfs, "home/zeta/.local/bin").apply { mkdirs() }
        val agyBin =
            File(localBin, "agy").apply {
                writeText("#!/bin/sh\n")
                setExecutable(true)
            }
        val bb =
            File(temp, "bb").apply {
                writeText("#!/bin/sh\ncmd=\$1; shift; exec \"\$cmd\" \"\$@\"\n")
                setExecutable(true)
            }
        val outOnlyAgy = runAsset("zeta_setup_android.sh", bb.path, "status", temp.path)
        assertTrue(outOnlyAgy, outOnlyAgy.contains("claude=0\n"))
        assertTrue(outOnlyAgy, outOnlyAgy.contains("agy=1\n"))

        File(localBin, "claude").apply {
            writeText("#!/bin/sh\n")
            setExecutable(true)
        }
        agyBin.delete()
        val outOnlyClaude = runAsset("zeta_setup_android.sh", bb.path, "status", temp.path)
        assertTrue(outOnlyClaude, outOnlyClaude.contains("claude=1\n"))
        assertTrue(outOnlyClaude, outOnlyClaude.contains("agy=0\n"))
    }

    /**
     * 真跑 zeta_setup_debian.sh 的 agy 一步（已装好 agy，不下载）：合并 SessionStart hook 时别的键和别的 hook 原样留着， 旧的 Zeta
     * hook 换成新的，连续运行两遍只有一条。
     */
    @Test
    fun debianAgySettingsHookMergePreservesExistingKeys() {
        TestDeps.requireJq()
        val home = File(temp, "home")
        val bin = File(home, ".local/bin").apply { mkdirs() }
        File(bin, "agy").apply {
            writeText("#!/bin/sh\necho 1.5.18\n")
            setExecutable(true)
        }
        val settingsFile =
            File(home, ".gemini/antigravity-cli/settings.json").apply { parentFile.mkdirs() }
        settingsFile.writeText(
            """{"model":"gemini-2.5-pro","hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"custom-guard"}]}],""" +
                """"SessionStart":[{"hooks":[{"type":"command","command":"other-start"}]},""" +
                """{"hooks":[{"type":"command","command":"~/.cache/zeta/bin/zeta-helper session-start"}]}]}}""",
        )
        val script = File("src/main/assets/zeta_setup_debian.sh").absolutePath
        repeat(2) {
            runChecked(
                listOf(
                    "env",
                    "-i",
                    "HOME=${home.path}",
                    "PATH=${bin.path}:${TestDeps.searchPath}",
                    "bash",
                    script,
                    "agy",
                ),
            )
        }
        val merged = Json.parseToJsonElement(settingsFile.readText()).jsonObject
        assertEquals("gemini-2.5-pro", merged.str("model"))
        val hooks = merged.obj("hooks")!!
        assertEquals(1, hooks.arr("PreToolUse")!!.size)
        val commands =
            hooks.arr("SessionStart")!!.map {
                it.jsonObject.arr("hooks")!!.single().jsonObject.str("command").orEmpty()
            }
        assertEquals(2, commands.size)
        assertEquals("other-start", commands[0])
        assertTrue(
            commands[1],
            commands[1].contains("zeta-helper") && commands[1].contains("session-start"),
        )
    }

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
        // 新加设备的默认工具照中枢 add 答的记（中枢按探测结果定），不等状态推送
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
        testDeviceHarness(app).use { h ->
            assertEquals(Harnesses.CLAUDE, h.deviceSettings.defaultHarness(Backends.LOCAL))
            h.deviceSettings.setDefaultHarnessIfUnset(Backends.LOCAL, Harnesses.AGY)
            assertEquals(Harnesses.AGY, h.deviceSettings.defaultHarness(Backends.LOCAL))
            h.deviceSettings.setDefaultHarnessIfUnset(Backends.LOCAL, Harnesses.CLAUDE)
            assertEquals(Harnesses.AGY, h.deviceSettings.defaultHarness(Backends.LOCAL))
            h.deviceSettings.setDefaultHarness(Backends.LOCAL, Harnesses.CLAUDE)
            assertEquals(Harnesses.CLAUDE, h.deviceSettings.defaultHarness(Backends.LOCAL))
        }

        val agySession =
            sessionSummaryOf(
                Json.parseToJsonElement(
                        """{"id":"agy-1","file":"/f/agy-1.jsonl","cwd":"/workspace","title":"Agy 会话","harness":"agy"}""",
                    )
                    .jsonObject,
                Backends.LOCAL,
            )!!
        assertEquals(Harnesses.AGY, agySession.harness)
        val defaultSession =
            sessionSummaryOf(
                Json.parseToJsonElement("""{"id":"c-1","file":"/f/c-1.jsonl"}""").jsonObject,
                Backends.LOCAL,
            )!!
        assertEquals(Harnesses.CLAUDE, defaultSession.harness)
    }

    @Test
    fun newConversationSwitchesHarnessAndPassesPhoneMcpOptions() {
        Settings.of(app).apply {
            env = Fixtures.env
            phoneTools = true
        }
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.platform.environment.setup = SetupState.Ready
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
                            put("backend", Backends.LOCAL)
                            put("harness", Harnesses.AGY)
                            put("can_switch_harness", true)
                            put("key", "k-agy")
                            put("connected", true)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { conv.harness == Harnesses.AGY && conv.view.state.key.isNotEmpty() }

            // 已经在核心打开的空白新对话再切回 Claude，发 composer.harness
            conv.setHarness(Harnesses.CLAUDE)
            assertEquals(Harnesses.AGY, conv.harness)
            val switched = transport.awaitCall("composer.harness")
            assertEquals(Harnesses.CLAUDE, switched.params.str("value"))
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Backends.LOCAL)
                            put("harness", Harnesses.CLAUDE)
                            put("can_switch_harness", true)
                            put("key", "k-agy")
                            put("connected", true)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { conv.harness == Harnesses.CLAUDE }

            // 一旦有了消息条目，不能再切工具
            conv.coreItems(listOf(UserItem("u1", "你好")))
            assertFalse(conv.canSwitchHarness)
        } finally {
            runtime.host.shutdown()
        }
    }

    @Test
    fun setHarnessDelegatesToHubWithoutMutatingLocalStateBeforeProjection() {
        Settings.of(app).env = Fixtures.env
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.platform.environment.setup = SetupState.Ready
        try {
            runtime.conversations.renewBlank()
            val conv = runtime.conversations.current
            assertEquals(Harnesses.CLAUDE, conv.harness)

            // 未收到中枢投影前不本地改写 initialHarness，也不额外触发本地默认刷新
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

            // 中枢推送新工具后才生效，随后重建空白对话沿用该工具
            transport.clearCalls()
            conv.core { it.copy(harness = Harnesses.AGY, canSwitchHarness = true) }
            assertEquals(Harnesses.AGY, conv.harness)
            conv.setHarness(Harnesses.AGY)
            runtime.host.flushSync()
            assertTrue(transport.calls("composer.harness").isEmpty())

            // 未知工具名归一化为 Claude 后走中枢切换，同样不本地改写
            conv.setHarness("unknown")
            assertEquals(Harnesses.AGY, conv.harness)
            assertEquals(
                Harnesses.CLAUDE,
                transport.awaitCall("composer.harness").params.str("value"),
            )

            runtime.conversations.renewBlank()
            assertEquals(Harnesses.AGY, runtime.conversations.current.harness)

            // 有消息后不能再切工具，不发请求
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
        // Antigravity CLI 1.5.27 起有 --effort none，模型声明了就认得，排在 low 前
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

        // agy 中转支持留空 Base URL（直连 Gemini 官方默认地址）或自定义 https 地址
        val geminiDraft = RelayDraft("gemini-key", "", "AIzaSyTestKey0001", "gemini-2.5-pro")
        assertNull(geminiDraft.problem(create = true, taken = emptySet(), harness = Harnesses.AGY))
        assertTrue(
            geminiDraft.problem(create = true, taken = emptySet(), harness = Harnesses.CLAUDE) !=
                null,
        )

        // system.agy、system.agy_update 与 system.agy_install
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
        try {
            assertEquals("1.5.18", bridge.cliVersion(Backends.LOCAL, Harnesses.AGY))
            val updated = bridge.updateCli(Backends.LOCAL, Harnesses.AGY)
            assertTrue(updated.ok)
            assertEquals("1.5.18", updated.version)
            val installed = bridge.installCli(Backends.LOCAL, Harnesses.AGY)
            assertTrue(installed.ok)
            assertEquals("1.5.20", installed.version)
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }

    @Test
    fun scheduleNotifyAndAssistantSupportAgyHarness() {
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
            Schedules.toTask(draft, 1000L, Backends.LOCAL, id = "t1")
                .copy(sessionId = "11111111-2222-3333-4444-555555555555")
        val decodedTask = Schedules.decode(Schedules.encode(listOf(task))).single()
        assertEquals(Harnesses.AGY, decodedTask.harness)
        assertEquals(Harnesses.AGY, ScheduleRecords.spec(decodedTask).harness)
        // 切换工具后清空旧 sessionId，防止跨工具 resume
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
        val rule = NotifyRules.toRule(ruleDraft, 2000L, Backends.LOCAL, id = "r1")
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

        // 单个 Orchestrator 预设由中枢排进 latest 首位，不建二级菜单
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

        // parseAgySettings 解析结构化 plannerModel/plannerEffort/executorModel/executorEffort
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

    private fun runAsset(name: String, vararg args: String): String =
        runChecked(listOf("sh", "src/main/assets/$name") + args)

    /** 跑 [cmd]（stderr 并进 stdout），15 秒内须以 0 退出；返回输出。 */
    private fun runChecked(cmd: List<String>): String {
        val proc = ProcessBuilder(cmd).redirectErrorStream(true).start()
        val result = RootExec.capture(proc, null, 15_000, onTimeout = { it.destroyForcibly() })
        assertEquals(result.stdout, 0, result.exitCode)
        return result.stdout
    }
}
