package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.conv.ComposerModelChoice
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
 * 经这边的 [HubSessionDecoder]、[HubDevicesDecoder]、[HubChatDecoder] 解出来是样例里写的那些值：两边字段名或含义对不上时在这里失败。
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
        assertEquals(SessionSort.Replied, patch.sort)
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
        assertEquals("dev-1", patch.backend)
        assertEquals("dev-1", patch.listed)
    }

    @Test
    fun fullStateChat() {
        val patch = HubChatDecoder.decodeSnapshot(fixture("state_full.json"))
        assertTrue(patch.full)
        assertEquals(emptyList<HubChatState>(), patch.background)
        val chat = assertNotNullChat(patch)
        assertEquals("dev-1", chat.backend)
        assertTrue(chat.connected)
        assertFalse(chat.opening)
        assertNull(chat.problem)
        assertNull(chat.failed)
        assertEquals(emptyList<Any>(), chat.itemChanges)
        val state = chat.state
        assertEquals("s1", state.session)
        assertEquals("修 Bug", state.title)
        assertEquals("/home/me/proj", state.cwd)
        assertEquals(Harnesses.CLAUDE, state.harness)
        assertTrue(state.busy)
        assertTrue(state.process)
        assertEquals("claude-opus-4-6", state.reportedModel)
        assertEquals("输入栏选的模型", "opus", state.model)
        assertEquals("high", state.effort)
        assertEquals(listOf("low", "medium", "high"), state.effortLevels)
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
        assertFalse(HubChatDecoder.decodeDelta(delta).hasChat)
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
        assertFalse(HubChatDecoder.decodeDelta(delta).hasChat)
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
        assertTrue("整份里 chat 为 null 是没有聊天页", chat.hasChat)
        assertNull(chat.chat)
    }

    private fun assertNotNullChat(patch: HubChatPatch): HubChatState {
        assertTrue(patch.hasChat)
        return patch.chat ?: throw AssertionError("state_full.json 的 chat 没解出来")
    }
}
