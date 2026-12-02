package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.ui.settings.effortRows
import com.dzshzx.zeta.ui.settings.effortSummary
import com.dzshzx.zeta.ui.settings.hostDefaultsSummary
import com.dzshzx.zeta.ui.settings.perModelEffortChoices
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 新对话的默认值是各台主机上 Claude Code 自己的设置（[ConversationHub.claudeDefaults]）：新对话打开时不带模型、思考强度和权限模式；
 * 对话里选的（conv.model、conv.effort、conv.mode）只管那个对话，不改别的对话，也不改默认值。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ClaudeDefaultsTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun conversation(hub: ConversationHub) =
        Conversation(hub, "/workspace/claude", sessionId = null, title = "", historyFile = null)

    @Test
    fun newConversationLeavesDefaultsToClaudeCode() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        hub.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults("opus", "auto", mapOf("claude-opus-5-5" to "xhigh"), null),
        )
        val chat = conversation(hub)
        // 还没选过：输入栏显示 Claude Code 的默认权限模式
        assertNull(chat.permissionMode)
        assertEquals("auto", chat.shownPermissionMode)
        chat.send("你好")
        val open = core.next("conv.open")
        assertNull(open.params["model"])
        assertNull(open.params["effort"])
        assertNull(open.params["mode"])
        assertEquals("你好", core.next("conv.send").str("text"))
    }

    @Test
    fun choicesStayInTheirConversation() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val defaults = ClaudeDefaults("opus", "auto", emptyMap(), null)
        hub.updateClaudeDefaults(Backends.LOCAL, defaults)
        val chat = conversation(hub)
        chat.chooseModel("fable")
        chat.chooseEffort("low")
        chat.choosePermissionMode("plan")
        val opened = core.next("conv.open").conv
        val model = core.next("conv.model")
        assertEquals(opened, model.conv)
        assertEquals("fable", model.str("value"))
        assertEquals("low", core.next("conv.effort").str("value"))
        assertEquals("plan", core.next("conv.mode").str("value"))
        // 选了以后显示核心算好的（mode.shown）
        awaitCore { chat.shownPermissionMode == "plan" }
        // 别的对话、默认值都不动
        val other = conversation(hub)
        assertNull(other.model)
        assertNull(other.effort)
        assertEquals("auto", other.shownPermissionMode)
        assertEquals(defaults, hub.claudeDefaults(Backends.LOCAL))
        assertEquals("auto", hub.defaultPermissionMode(Backends.LOCAL))
        // 在终端里删掉了默认模式：回到逐项确认
        hub.updateClaudeDefaults(Backends.LOCAL, defaults.copy(permissionMode = null))
        assertEquals("default", other.shownPermissionMode)
    }

    /** 每台主机的默认值各是各的（存在各自的 settings.json）：远程主机上的对话显示那台的默认权限模式，不受手机的影响； 删掉这台主机时它的默认值一起丢掉。 */
    @Test
    fun defaultsArePerHost() {
        val hub = Fixtures.readyHub(app)
        val remote = Fixtures.workstation
        hub.updateRemoteHosts(listOf(remote))
        hub.updateClaudeDefaults(Backends.LOCAL, ClaudeDefaults("opus", "auto", emptyMap(), null))
        hub.updateClaudeDefaults(remote.id, ClaudeDefaults("sonnet", "plan", emptyMap(), null))
        val local = conversation(hub)
        val there =
            Conversation(
                hub,
                remote.defaultCwd,
                sessionId = null,
                title = "",
                historyFile = null,
                backend = remote.id,
            )
        assertEquals("auto", local.shownPermissionMode)
        assertEquals("plan", there.shownPermissionMode)
        assertEquals("sonnet", hub.claudeDefaults(remote.id)?.model)
        hub.updateRemoteHosts(emptyList())
        assertNull(hub.claudeDefaults(remote.id))
        assertEquals("opus", hub.claudeDefaults(Backends.LOCAL)?.model)
    }

    @Test
    fun relayModelsStayOnTheirDeviceAndIgnoreRemovedDeviceRequests() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val remote = Fixtures.workstation
        val backend = remote.id
        hub.updateRemoteHosts(listOf(remote))
        hub.updateModelChoices(Backends.LOCAL, Fixtures.modelChoices)
        val started = LinkedBlockingQueue<Thread>()
        val finishOld = CountDownLatch(1)
        val replyOld = AtomicBoolean(true)
        core.respond = { call ->
            if (call.method == "claudecfg.models") {
                started.put(Thread.currentThread())
                if (replyOld.get()) {
                    check(finishOld.await(5, TimeUnit.SECONDS))
                    """{"source":"relay","models":[{"value":"old-model","label":"Old Model","id":"old-model"}]}"""
                } else {
                    """{"source":"relay","models":[{"value":"relay-v2","label":"Relay V2","id":"relay-v2"},{"value":"preset","label":"Preset","id":"preset"}]}"""
                }
            } else {
                core.defaultReply(call)
            }
        }
        hub.refreshModelChoices(backend)
        val oldWorker = checkNotNull(started.poll(5, TimeUnit.SECONDS))
        try {
            assertTrue(hub.modelChoices(backend).isUnknown)
            assertEquals(Fixtures.modelChoices, hub.modelChoices(Backends.LOCAL))
            hub.updateRemoteHosts(emptyList())
            hub.updateRemoteHosts(listOf(remote))
            replyOld.set(false)
            hub.refreshModelChoices(backend)
            val newWorker = checkNotNull(started.poll(5, TimeUnit.SECONDS))
            newWorker.join(5_000)
            assertFalse(newWorker.isAlive)
            shadowOf(Looper.getMainLooper()).idle()
            assertTrue(hub.modelChoices(backend).isRelay)
        } finally {
            finishOld.countDown()
            oldWorker.join(5_000)
        }
        assertFalse(oldWorker.isAlive)
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(
            listOf("relay-v2", "preset"),
            hub.modelChoices(backend).models.map { it.value },
        )
        assertEquals("Relay V2", hub.modelChoices(backend).models.first().label)
        assertEquals(Fixtures.modelChoices, hub.modelChoices(Backends.LOCAL))
    }

    /** 设置首页一台主机右边的值：未设默认模型显示「默认模型」，非默认别名按中枢清单映射到完整 ID 查按模型思考强度。 */
    @Test
    fun hostSummaryShowsModelAndItsEffort() {
        val choices = Fixtures.modelChoices
        val efforts = mapOf("claude-opus-5-5" to "xhigh")
        assertEquals(
            "Opus 5.5 · 超高",
            hostDefaultsSummary(ClaudeDefaults("opus", null, efforts, null), choices),
        )
        assertEquals(
            "默认模型",
            hostDefaultsSummary(ClaudeDefaults(null, null, efforts, null), choices),
        )
        assertEquals(
            "默认模型 · 中",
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
            "默认模型",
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

    /**
     * 默认思考强度页：中枢清单里的模型按完整 ID 各一行，档位只列支持的，不支持也没设过的不列；settings.json 里有、清单里没有的旧模型接在后面；顶层设过时最后是「其他模型」。
     */
    @Test
    fun effortRowsFollowTheModelList() {
        val all = EffortLevels.map { it.first }
        val choices =
            HubModelChoices(
                source = HubModelChoices.SOURCE_HARNESS,
                models =
                    listOf(
                        HubModelChoice(
                            "opus",
                            "Opus",
                            "claude-opus-5-5",
                            "Opus 5.5",
                            effortLevels = all,
                        ),
                        HubModelChoice(
                            "fable",
                            "Fable",
                            "claude-fable-5-2",
                            "Fable 5.2",
                            effortLevels = listOf("low", "high"),
                        ),
                        HubModelChoice("lite", "Lite", "claude-lite-1", effortLevels = emptyList()),
                        HubModelChoice("custom", "Custom", "", effortLevels = all),
                    ),
            )
        val defaults =
            ClaudeDefaults(
                null,
                null,
                mapOf("claude-fable-5-1" to "high", "claude-opus-5-5" to "xhigh"),
                "medium",
            )
        val rows = effortRows(choices, defaults)
        assertEquals(
            listOf("claude-opus-5-5", "claude-fable-5-2", "claude-fable-5-1", null),
            rows.map { it.model },
        )
        // 清单里没有的（claude-fable-5-1）照原样写 ID
        assertEquals(
            listOf("Opus 5.5", "Fable 5.2", "claude-fable-5-1", "其他模型"),
            rows.map { it.title },
        )
        assertEquals(listOf("xhigh", null, "high", "medium"), rows.map { it.value })
        assertEquals(listOf("low" to "低", "high" to "高"), rows[1].choices)
        // 还没拿到清单：只列设过的
        assertEquals(
            listOf("claude-fable-5-1", "claude-opus-5-5"),
            effortRows(HubModelChoices.UNKNOWN, defaults.copy(effort = null)).map { it.model },
        )
    }

    /** 中转模型解析与中枢 Antigravity 模型清单档位透传，内联默认思考强度仅对可调默认模型出现。 */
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

        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val loaded = CountDownLatch(1)
        core.respond = { call ->
            if (call.method == "claudecfg.models") {
                loaded.countDown()
                """{"source":"harness","models":[""" +
                    """{"value":"gemini-4-neon","label":"Gemini 4 Neon","id":"gemini-4-neon","effortLevels":["low","medium","high","xhigh"]},""" +
                    """{"value":"gemini-pro-orchestrator-neon","label":"Orchestrator (Neon)","id":"gemini-pro-orchestrator-neon","effortLevels":[],"orchestrator":true,"preset":"Neon"}""" +
                    """]}"""
            } else {
                core.defaultReply(call)
            }
        }
        hub.refreshModelChoices(Backends.LOCAL, Harnesses.AGY)
        assertTrue(loaded.await(5, TimeUnit.SECONDS))
        awaitCore { hub.modelChoices(Backends.LOCAL, Harnesses.AGY).models.size == 2 }
        hub.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults("gemini-4-neon", "auto", emptyMap(), "xhigh"),
            Harnesses.AGY,
        )
        assertEquals(
            listOf("low", "medium", "high", "xhigh"),
            perModelEffortChoices(hub, Backends.LOCAL, Harnesses.AGY).map { it.first },
        )
        hub.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults("gemini-pro-orchestrator-neon", "auto", emptyMap(), null),
            Harnesses.AGY,
        )
        assertTrue(perModelEffortChoices(hub, Backends.LOCAL, Harnesses.AGY).isEmpty())
        hub.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults(null, "auto", emptyMap(), null),
            Harnesses.AGY,
        )
        assertTrue(perModelEffortChoices(hub, Backends.LOCAL, Harnesses.AGY).isEmpty())
    }

    /** 导入备份后各项按导入的值刷新内存状态与本机设置：空着的新对话换到导入的默认工作目录。 */
    @Test
    fun restoreRefreshesObservedSettings() {
        val hub = Fixtures.readyHub(app)
        val writes =
            mapOf<String, Any?>(
                "autoTitle" to false,
                "autoCompact" to false,
                "autoCompactPercent" to 70,
                "cwd" to "/workspace/other",
            )
        assertTrue(hub.settings.restore(mapOf("cwd" to "/workspace/other")))
        hub.applyImportedHubState(writes)
        assertFalse(hub.claudeLocal(Backends.LOCAL).autoTitle)
        assertFalse(hub.claudeLocal(Backends.LOCAL).autoCompact)
        assertEquals(70, hub.claudeLocal(Backends.LOCAL).compactPercent)
        assertEquals("/workspace/other", hub.settings.env?.defaultCwd)
        // 空着的新对话换到导入的默认工作目录
        hub.renewBlank()
        assertEquals("/workspace/other", hub.current.cwd)
    }
}
