package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ActionConfirm
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.conv.SessionActivity
import java.io.File
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 中枢的 `state` / `state.delta` 契约样例（hub/mobile/testdata，Go 的 TestJSONContractFixtures 按 Go 结构体逐字核对）
 * 经这边的 [HubSessionDecoder]、[HubDevicesDecoder]、[HubChatDecoder]、[HubComposerDecoder]
 * 解出来是样例里写的那些值：两边字段名或含义对不上时在这里失败。 `state_android.json`、`state_delta_android.json` 给这边读的可选字段（零值时 Go
 * 省略，别的样例里不出现）都取了非零值，逐个断言。
 */
class HubStateFixturesTest {
    private val dir = File("../hub/mobile/testdata")

    private fun fixture(name: String): JsonObject =
        File(dir, name)
            .also { assertTrue("${it.absolutePath} 不在", it.isFile) }
            .readText()
            .let(ZetaHubProtocol::parseObject)

    private fun delta(name: String): HubDelta = ZetaHubProtocol.decodeDelta(fixture(name))

    @Test
    fun fullStateSessionsAndSide() {
        val patch = HubSessionDecoder.decodeSnapshot(fixture("state_full.json"))
        val session = patch.sessions!!.single()
        assertEquals("s1", session.id)
        assertEquals("dev-1", session.backend)
        assertEquals("修 Bug", session.title)
        assertEquals("没有 cwd 时用 place", "proj", session.cwd)
        assertEquals(1_700_000_000_000L, session.updated)
        assertEquals(Harnesses.CLAUDE, session.harness)
        assertTrue(session.pinned)
        assertTrue("没结束的会话算在跑", session.live)
        assertFalse(session.external)
        assertFalse(session.archived)
        assertEquals(setOf(session.pinKey), patch.pinnedKeys)
        assertEquals(
            mapOf("dev-1" to mapOf("s1" to SessionActivity(SessionStatus.Activity.Answering, 1))),
            patch.sessionActivities,
        )
        assertEquals(emptyMap<String, String>(), patch.snippets)
        assertTrue(patch.problemUpdated)
        assertNull(patch.problem)
        assertTrue(patch.sideUpdated)
        assertEquals(false, patch.searching)
        assertEquals(SessionSearchProgress.Idle, patch.searchProgress)
        assertEquals(emptyMap<String, Any>(), patch.backgroundActivities)
        assertNull(patch.failedMessage)
    }

    @Test
    fun fullStateDevices() {
        val patch = HubDevicesDecoder.decodeSnapshot(fixture("state_full.json"))
        assertEquals(
            listOf(
                RemoteHost(
                    id = "dev-1",
                    customName = "工作站",
                    target = "me@box",
                    home = "/home/me",
                    defaultCwd = "/home/me/work",
                    via = RemoteHost.Via.Direct,
                    hostKey = "AAAAC3NzaC1lZDI1NTE5AAAA",
                    hostname = "box-host",
                    connected = true,
                    key = "zeta",
                ),
            ),
            patch.remoteHosts,
        )
        assertFalse(patch.hasLocalDevice)
        assertEquals(mapOf("dev-1" to Harnesses.CLAUDE), patch.defaultHarnesses)
        assertEquals(mapOf("dev-1" to false), patch.needsDebianByBackend)
        assertEquals("dev-1", patch.backend)
        assertEquals("dev-1", patch.listed)
    }

    @Test
    fun fullStateChat() {
        val patch = HubChatDecoder.decodeSnapshot(fixture("state_full.json"))
        assertTrue(patch.full)
        assertTrue(patch.hasForegroundConvId)
        assertEquals("c-1", patch.foregroundConvId)
        assertEquals(1, patch.conversations.size)
        val chat = assertNotNullForegroundChat(patch)
        assertEquals("c-1", chat.convId)
        assertEquals("dev-1", chat.backend)
        assertTrue(chat.connected)
        assertFalse(chat.opening)
        assertNull(chat.problem)
        assertEquals(emptyList<Any>(), chat.itemChanges)
        val state = chat.state
        assertEquals("s1", state.session)
        assertEquals("修 Bug", state.title)
        assertEquals("/home/me/proj", state.cwd)
        assertEquals(Harnesses.CLAUDE, state.harness)
        assertTrue(state.busy)
        assertTrue(state.process)
        assertTrue(state.canEnd)
        assertEquals("claude-opus-4-6", state.reportedModel)
        assertEquals("输入栏选的模型", "opus", state.model)
        assertEquals("high", state.effort)
        assertEquals("high", state.appliedEffort)
        assertFalse(state.canSwitchHarness)
        assertFalse(state.canEditLaunch)
        assertEquals(listOf("low", "medium", "high"), state.effortLevels)
        assertEquals(fullUsageView, state.usage)
        assertEquals(ConvMode(shown = "default"), state.mode)
        assertEquals("默认", state.modeLabel)
        assertEquals(listOf("default" to "默认"), state.modes)
        assertNull("Claude Code 对话没有全部放行开关", state.allowAll)
        val menu = state.composerModel
        assertTrue(menu.available && menu.canOpen && menu.harness)
        assertEquals("opus", menu.chosen)
        assertEquals("Opus 4.6", menu.chosenName)
        assertEquals("Opus 4.6", menu.inUse)
        assertEquals(listOf(ComposerModelChoice("opus", "Opus 4.6")), menu.latest)
        assertEquals(emptyList<ComposerModelChoice>(), menu.older)
        assertEquals(listOf(ConvMessage(uuid = "q1", text = "接着检查测试")), state.queued)
    }

    @Test
    fun emptyDeltaChangesNothing() {
        val delta = delta("state_delta_empty.json")
        assertEquals(3L, delta.seq)
        assertEquals(3L, delta.baseSeq)
        assertFalse(delta.full)
        val sessions = HubSessionDecoder.decodeDelta(delta)
        assertNull(sessions.sessions)
        assertFalse(sessions.problemUpdated)
        assertFalse(sessions.sideUpdated)
        assertNull(HubDevicesDecoder.decodeDelta(delta))
        val chat = HubChatDecoder.decodeDelta(delta)
        assertFalse(chat.hasForegroundConvId)
        assertTrue(chat.conversations.isEmpty())
        assertTrue(chat.removedConvIds.isEmpty())
    }

    @Test
    fun sessionsDeltaReplacesTheList() {
        val delta = delta("state_delta_patch.json")
        assertEquals(4L, delta.seq)
        assertEquals(3L, delta.baseSeq)
        val patch = HubSessionDecoder.decodeDelta(delta)
        assertFalse(patch.full)
        val session = patch.sessions!!.single()
        assertEquals("s1", session.id)
        assertEquals("新标题", session.title)
        assertEquals(1_700_000_001_000L, session.updated)
        assertFalse(session.pinned)
        assertEquals(emptySet<String>(), patch.pinnedKeys)
        assertEquals("活动清成空串时没有状态", emptyMap<String, Any>(), patch.sessionActivities)
        assertFalse(patch.sideUpdated)
        assertNull(HubDevicesDecoder.decodeDelta(delta))
        val chat = HubChatDecoder.decodeDelta(delta)
        assertFalse(chat.hasForegroundConvId)
        assertTrue(chat.conversations.isEmpty())
        assertTrue(chat.removedConvIds.isEmpty())
    }

    @Test
    fun fullDeltaIsAWholeEmptyState() {
        val delta = delta("state_delta_full.json")
        assertTrue(delta.full)
        assertEquals(5L, delta.seq)
        assertNotNull(delta.state)
        val sessions = HubSessionDecoder.decodeDelta(delta)
        assertTrue(sessions.full)
        assertEquals(emptyList<Any>(), sessions.sessions)
        val devices = HubDevicesDecoder.decodeDelta(delta)!!
        assertTrue(devices.full)
        assertEquals(emptyList<RemoteHost>(), devices.remoteHosts)
        assertNull("backend 是空串时没有选中的设备", devices.backend)
        val chat = HubChatDecoder.decodeDelta(delta)
        assertTrue(chat.full)
        assertTrue("整份里 foreground_conv_id 为空串是没有前台聊天页", chat.hasForegroundConvId)
        assertEquals("", chat.foregroundConvId)
        assertNull(chat.foregroundChat())
        assertTrue(chat.conversations.isEmpty())
    }

    @Test
    fun androidSessionFields() {
        val patch = HubSessionDecoder.decodeSnapshot(fixture("state_android.json"))
        val session = patch.sessions!!.single()
        assertEquals("file", "/home/me/.gemini/antigravity/conversations/s2.pb", session.file)
        assertEquals("cwd 优先于 place", "/home/me/notes", session.cwd)
        assertEquals("preview", "[图片]", session.preview)
        assertEquals("preview_code", "previewImage", session.previewCode)
        assertEquals("session_link", NOTES_LINK, session.sessionLink)
        assertEquals(
            "side.background",
            mapOf("dev-2" to mapOf("s3" to SessionActivity(SessionStatus.Activity.Background, 2))),
            patch.backgroundActivities,
        )
        assertEquals(
            "side.drafts_forgotten",
            listOf("s-old"),
            HubComposerDecoder.decodeForgottenDrafts(fixture("state_android.json")),
        )
    }

    @Test
    fun androidDeviceFields() {
        val patch = HubDevicesDecoder.decodeSnapshot(fixture("state_android.json"))
        assertEquals("local_name 优先于本机的 custom_name", "我的手机", patch.localName)
        assertTrue(patch.hasLocalDevice)
        assertEquals("手机 Debian", patch.localCustomName)
        assertEquals("/workspace", patch.localDefaultCwd)
        assertEquals("via", RemoteHost.Via.Debian, patch.remoteHosts!!.single().via)
        assertEquals(
            "needs_debian",
            mapOf("local" to true, "dev-2" to true),
            patch.needsDebianByBackend,
        )
    }

    @Test
    fun androidChatFields() {
        val patch = HubChatDecoder.decodeSnapshot(fixture("state_android.json"))
        assertEquals("foreground_conv_id", "c-7", patch.foregroundConvId)
        assertEquals(2, patch.conversations.size)
        val chat = assertNotNullForegroundChat(patch)
        assertEquals("conv_id", "c-7", chat.convId)
        val state = chat.state
        assertTrue("can_end", state.canEnd)
        assertFalse("can_switch_harness", state.canSwitchHarness)
        assertTrue("composer.can_edit_launch", state.canEditLaunch)
        assertEquals("composer.applied_effort", "medium", state.appliedEffort)
        assertEquals("key", "k-7", state.key)
        assertTrue("loading_history", state.loadingHistory)
        assertEquals("chosen_model 优先于输入栏菜单", "gemini-3-pro", state.model)
        assertEquals(
            "conv_mode",
            ConvMode(user = "plan", process = "default", shown = "plan"),
            state.mode,
        )
        assertEquals("commands", listOf(SlashCommand("review", "审查改动", "[文件]")), state.commands)
        assertEquals("composer.usage", androidUsageView, state.usage)
        assertEquals("last_activity", 1_700_000_003_000L, state.lastActivity)
        assertEquals(
            "raw_queued 优先于输入栏的 queued",
            listOf(
                ConvMessage(
                    uuid = "q2",
                    text = "再跑一遍",
                    images = listOf(ConvImage("image/png", "cG5n", "/home/me/a.png")),
                    files = listOf("/home/me/a.png"),
                ),
            ),
            state.queued,
        )
        assertEquals("recalled", ConvMessage(uuid = "r1", text = "撤回的那条"), state.recalled)
        assertEquals("session_link", NOTES_LINK, state.sessionLink)
        assertEquals("composer.agent", "reviewer", state.agent)
        assertEquals("composer.extra_dirs", listOf("/home/me/lib"), state.extraDirs)
        assertTrue("composer.sandbox", state.sandbox)
        assertEquals("composer.allow_all", AllowAll(on = true, locked = true), state.allowAll)
        assertEquals(
            "composer.model.orchestrators",
            listOf(ComposerModelChoice("gemini-3-pro", "Gemini 3 Pro")),
            state.composerModel.orchestrators,
        )
        val background = checkNotNull(patch.conversation("c-8"))
        assertEquals("conversations[].conv_id", "c-8", background.convId)
        assertFalse("background without process/blocked has can_end=false", background.state.canEnd)
        assertTrue("model_from_session", background.state.modelFromSession)
        assertFalse(state.modelFromSession)
    }

    @Test
    fun actionConfirmReplyFixture() {
        val confirm = HubChatDecoder.decodeActionConfirm(fixture("action_confirm_reply.json"))
        assertEquals(
            ActionConfirm(
                title = "结束这个对话？",
                summary = "该对话仍在进行（正在回答、等待确认或有后台任务），结束将一并停止。对话记录会保留，之后可从历史对话中继续。",
                button = "结束",
            ),
            confirm,
        )
        assertNull(HubChatDecoder.decodeActionConfirm(fixture("ok_reply.json")))
    }

    @Test
    fun androidDeltaFields() {
        val delta = delta("state_delta_android.json")
        assertEquals(8L, delta.seq)
        assertEquals("eyJzIjo4fQ", delta.cursor)
        assertEquals(listOf("c-9"), delta.removedConvIds)
        val devices = HubDevicesDecoder.decodeDelta(delta)!!
        assertTrue("增量里的 local_name", devices.localNameUpdated)
        assertEquals("新手机名", devices.localName)
        assertNull("没带 devices 时设备清单不变", devices.remoteHosts)
        val chat = HubChatDecoder.decodeDelta(delta)
        assertFalse("没带 foreground_conv_id 时前台编号不变", chat.hasForegroundConvId)
        val background = chat.conversations.single()
        assertEquals("增量里的 conversations[].conv_id", "c-8", background.convId)
        assertFalse(background.state.busy)
        assertEquals(listOf("c-9"), chat.removedConvIds)
    }

    private fun assertNotNullForegroundChat(patch: HubChatPatch): HubChatState {
        assertTrue(patch.hasForegroundConvId)
        return patch.foregroundChat() ?: throw AssertionError("样例的前台对话没解出来")
    }

    private companion object {
        /** state_android.json 里会话行和聊天页共用的会话链接（Go 的 chat.Link.String() 出的）。 */
        const val NOTES_LINK =
            "Antigravity conversation s2 | cwd: /home/me/notes | host: pc-host | title: 整理笔记"

        /** state_full.json 的 composer.usage 解出来的样子。 */
        val fullUsageView =
            UsageView(
                fraction = null,
                level = ContextLevel.Normal,
                context = "",
                contextKnown = false,
                contextEstimated = false,
                autoCompactOff = false,
                compactAt = "",
                compactPercent = null,
                compactions = 0,
                model = "",
                appliedEffort = "high",
                showTotals = true,
                showCacheRead = true,
                showCacheWrite = true,
                cacheHitRate = "80.0%",
                input = "10",
                cacheRead = "80",
                cacheWrite = "10",
                output = "20",
                cost = "$0.0100",
                costPartial = false,
                earlier = false,
                turnCount = 1,
                turns =
                    listOf(
                        UsageTurnView(
                            n = 1,
                            duration = "3 秒",
                            cost = "$0.0100",
                            detail = "输入 10 · 缓存读 80（80.0%） · 缓存写 10 · 输出 20",
                        ),
                    ),
            )

        /** state_android.json 的 composer.usage 解出来的样子：每一项都不是默认值。 */
        val androidUsageView =
            UsageView(
                fraction = 0.25f,
                level = ContextLevel.Warning,
                context = "50K / 200K · 25.0%",
                contextKnown = true,
                contextEstimated = true,
                autoCompactOff = false,
                compactAt = "160K",
                compactPercent = 80,
                compactions = 1,
                model = "Gemini 3 Pro",
                appliedEffort = "medium",
                showTotals = true,
                showCacheRead = true,
                showCacheWrite = true,
                cacheHitRate = "37.5%",
                input = "10",
                cacheRead = "30",
                cacheWrite = "40",
                output = "20",
                cost = "≈$0.5000",
                costPartial = true,
                earlier = false,
                turnCount = 1,
                turns =
                    listOf(
                        UsageTurnView(
                            n = 1,
                            duration = "1 秒",
                            cost = "≈$0.5000",
                            detail = "输入 10 · 缓存读 30（37.5%） · 缓存写 40 · 输出 20",
                        ),
                    ),
            )
    }
}
