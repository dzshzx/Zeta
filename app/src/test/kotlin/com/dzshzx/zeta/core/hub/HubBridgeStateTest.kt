package com.dzshzx.zeta.core.hub

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.HubImportedSettings
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.wire.ChatWire
import com.dzshzx.zeta.core.hub.wire.DeviceWire
import com.dzshzx.zeta.core.hub.wire.ItemAppendWire
import com.dzshzx.zeta.core.hub.wire.ItemsChangeWire
import com.dzshzx.zeta.core.hub.wire.OptionalField
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.testRuntime
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 经 [InMemoryHubTransport] 确定性验证合并后的 [HubBridge]、单一有序控制队列、单一写代次与 [ConversationReducer]：
 * - 乱序事件与增量合并（含越界自动重同步）
 * - 断连恢复与 `new` 缺 `conv_id` 复位重试
 * - 设备删除联动清理
 * - 单写代次防旧覆盖与类型化备份导入
 * - 设置修改、会话操作与焦点控制在同一有序控制写队列 FIFO 执行
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubBridgeStateTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private lateinit var transport: InMemoryHubTransport
    private lateinit var runtime: ZetaRuntime
    private val bridge: HubBridge
        get() = runtime.bridge

    @Before
    fun setUp() {
        val key = SshKey.generate("zeta-hub-bridge-state-test")
        transport = InMemoryHubTransport()
        runtime =
            testRuntime(
                app = app,
                transport = transport,
                keyFactory = { key },
                keyStore = MemorySshKeyStore(),
            )
    }

    @After
    fun tearDown() {
        runCatching { runtime.host.shutdown() }
        runCatching { transport.shutdown() }
    }

    private fun idle() {
        shadowOf(Looper.getMainLooper()).idle()
    }

    private fun drain() {
        bridge.flush()
        idle()
        bridge.flush()
        idle()
    }

    @Test
    fun outOfOrderEventsIncrementalMergeAndResyncOnMismatch() {
        assertTrue(bridge.start())
        drain()
        transport.onCall("new") { buildJsonObject { put("conv_id", "c-1") } }
        val conv = runtime.conversations.current
        conv.ensureOpened()
        drain()
        assertEquals("c-1", bridge.convIdOf(conv))

        // 1. 推送全量历史（seq=5）
        val initialAnswer = buildJsonObject {
            put("kind", "answer")
            put("id", "a1")
            put("text", "第一段")
            put("streaming", true)
        }
        transport.pushDelta(
            StateDeltaWire(
                seq = 5L,
                baseSeq = 0L,
                full = false,
                foregroundConvId = OptionalField.Present("c-1"),
                conversations =
                    OptionalField.Present(
                        listOf(
                            ChatWire(
                                convId = "c-1",
                                backend = Backends.LOCAL,
                                connected = true,
                                busy = true,
                                session = "s-1",
                                items =
                                    listOf(
                                        ItemsChangeWire(
                                            full = true,
                                            at = 0,
                                            remove = 0,
                                            items = listOf(initialAnswer),
                                        ),
                                    ),
                            ),
                        ),
                    ),
            ),
        )
        idle()
        assertTrue(conv.busy)
        assertEquals("第一段", (conv.items.single() as AnswerItem).text)

        // 2. 推送流式增量追加（seq=6）
        transport.pushDelta(
            StateDeltaWire(
                seq = 6L,
                baseSeq = 5L,
                full = false,
                conversations =
                    OptionalField.Present(
                        listOf(
                            ChatWire(
                                convId = "c-1",
                                backend = Backends.LOCAL,
                                connected = true,
                                busy = true,
                                session = "s-1",
                                items =
                                    listOf(
                                        ItemsChangeWire(
                                            full = false,
                                            append = ItemAppendWire(id = "a1", text = "+第二段"),
                                        ),
                                    ),
                            ),
                        ),
                    ),
            ),
        )
        idle()
        assertEquals("第一段+第二段", (conv.items.single() as AnswerItem).text)

        // 3. 推送落后序号的 turnFinished（seq=5 <= 6）：保留 busy=true
        transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-1")
                put("backend", Backends.LOCAL)
                put("outcome", "done")
                put("answer", "旧轮回答")
            },
            eventSeq = 5L,
        )
        idle()
        assertTrue("落后序号事件不得覆写新忙碌态", conv.busy)

        // 4. 推送越界条目增量（seq=7）：自动触发 requestSnapshot 整份重同步
        val snapshotsBefore = transport.snapshotRequests
        val resyncAnswer = buildJsonObject {
            put("kind", "answer")
            put("id", "a1")
            put("text", "重同步后的完整内容")
            put("streaming", false)
        }
        transport.setSnapshot(
            StateWire(
                seq = 8L,
                devices = listOf(DeviceWire(id = Backends.LOCAL, needsDebian = true)),
                foregroundConvId = "c-1",
                conversations =
                    listOf(
                        ChatWire(
                            convId = "c-1",
                            backend = Backends.LOCAL,
                            connected = true,
                            busy = false,
                            session = "s-1",
                            items =
                                listOf(
                                    ItemsChangeWire(
                                        full = true,
                                        items = listOf(resyncAnswer),
                                    ),
                                ),
                        ),
                    ),
            ),
        )
        transport.pushDelta(
            StateDeltaWire(
                seq = 7L,
                baseSeq = 6L,
                full = false,
                conversations =
                    OptionalField.Present(
                        listOf(
                            ChatWire(
                                convId = "c-1",
                                backend = Backends.LOCAL,
                                connected = true,
                                busy = true,
                                items = listOf(ItemsChangeWire(full = false, at = 99, remove = 1)),
                            ),
                        ),
                    ),
            ),
        )
        drain()
        assertTrue("越界增量应触发整份快照重同步", transport.snapshotRequests > snapshotsBefore)
        assertFalse(conv.busy)
        assertEquals("重同步后的完整内容", (conv.items.single() as AnswerItem).text)
    }

    @Test
    fun disconnectRecoveryAndBlankNewMissingConvIdResetsRetry() {
        assertTrue(bridge.start())
        drain()
        val newAttempts = AtomicInteger(0)
        transport.onCall("new") {
            if (newAttempts.incrementAndGet() == 1) {
                // 首次故意缺 conv_id，验证归约器将 openPhase 复位回 Idle
                buildJsonObject { put("ok", true) }
            } else {
                buildJsonObject { put("conv_id", "c-recovered") }
            }
        }
        val conv = runtime.conversations.current
        conv.ensureOpened()
        drain()
        assertNull("缺 conv_id 时不应绑定", bridge.convIdOf(conv))
        assertEquals(1, newAttempts.get())

        // 第二次 ensureOpened 必须能重试并成功绑定
        conv.ensureOpened()
        drain()
        assertEquals(2, newAttempts.get())
        assertEquals("c-recovered", bridge.convIdOf(conv))

        // 模拟断连（connected=false）再恢复（full=true, seq 重置为 1）
        transport.pushDelta(
            StateDeltaWire(
                seq = 10L,
                baseSeq = 1L,
                full = false,
                conversations =
                    OptionalField.Present(
                        listOf(
                            ChatWire(
                                convId = "c-recovered",
                                backend = Backends.LOCAL,
                                connected = false,
                                problem = "ssh reset",
                                busy = false,
                            ),
                        ),
                    ),
            ),
        )
        idle()
        assertTrue("已打开后断连应进入离线态", conv.offline)

        transport.pushDelta(
            StateDeltaWire(
                seq = 1L,
                baseSeq = 0L,
                full = true,
                state =
                    StateWire(
                        seq = 1L,
                        devices = listOf(DeviceWire(id = Backends.LOCAL, needsDebian = true)),
                        foregroundConvId = "c-recovered",
                        conversations =
                            listOf(
                                ChatWire(
                                    convId = "c-recovered",
                                    backend = Backends.LOCAL,
                                    connected = true,
                                    busy = false,
                                ),
                            ),
                    ),
            ),
        )
        idle()
        assertFalse("重连全量快照到达后应恢复在线", conv.offline)
        assertTrue(conv.isConnected)
    }

    @Test
    fun deviceRemovalCleansConversationsCachesAndFallsBackToLocal() {
        val remoteId = "r-del-01"
        val remoteDevice =
            DeviceWire(
                id = remoteId,
                customName = "测试机",
                target = "dev@host",
                home = "/home/dev",
                defaultCwd = "/home/dev/work",
                via = "direct",
                defaultHarness = Harnesses.CLAUDE,
                needsDebian = false,
            )
        transport.setSnapshot(
            StateWire(
                seq = 2L,
                devices = listOf(DeviceWire(id = Backends.LOCAL, needsDebian = true), remoteDevice),
                backend = remoteId,
                listed = remoteId,
            ),
        )
        assertTrue(bridge.start())
        transport.requestSnapshot()
        drain()
        assertEquals(remoteId, runtime.deviceSettings.backend)
        assertEquals(remoteId, runtime.conversations.current.backend)
        runtime.deviceSettings.updateModelChoices(
            remoteId,
            HubModelChoices(HubModelChoices.SOURCE_HARNESS, listOf(HubModelChoice("opus", "Opus"))),
        )

        // 中枢推送移除该远程设备
        transport.pushDelta(
            StateDeltaWire(
                seq = 3L,
                baseSeq = 2L,
                full = false,
                devices =
                    OptionalField.Present(
                        listOf(DeviceWire(id = Backends.LOCAL, needsDebian = true)),
                    ),
            ),
        )
        drain()
        assertNull(runtime.deviceSettings.remoteHost(remoteId))
        assertEquals(Backends.LOCAL, runtime.deviceSettings.backend)
        assertEquals(Backends.LOCAL, runtime.conversations.current.backend)
        assertTrue(runtime.deviceSettings.modelChoices(remoteId).isUnknown)
    }

    @Test
    fun singleWriteGenerationPreventsStalePrefsAndTypedImportAdvancesGen() {
        assertTrue(bridge.start())
        drain()
        val enteredPrefsRead = CountDownLatch(1)
        val releasePrefsRead = CountDownLatch(1)
        transport.onCall("prefs") {
            enteredPrefsRead.countDown()
            releasePrefsRead.await(5, TimeUnit.SECONDS)
            buildJsonObject {
                put("dark", false)
                put("auto_load_remote_images", false)
                put("auto_update_check", true)
                put("session_sort", "replied")
            }
        }

        // 先发起异步刷新（捕获旧写代次）
        bridge.config.refreshPrefs()
        assertTrue(enteredPrefsRead.await(5, TimeUnit.SECONDS))

        // 在刷新返回前，用户修改深色模式并导入强类型备份设置
        runtime.deviceSettings.setDarkTheme(true)
        runtime.deviceSettings.applyImported(
            HubImportedSettings(
                autoLoadRemoteImages = true,
                autoCompact = false,
                autoCompactPercentSet = true,
                autoCompactPercent = 75,
                localCwd = "/workspace/imported",
                sessionSort = SessionSort.Manual,
            ),
        )
        releasePrefsRead.countDown()
        drain()

        // 晚到的旧 prefs 快照（dark=false, autoLoadRemoteImages=false）不得覆写最新值
        assertEquals(true, runtime.deviceSettings.darkTheme)
        assertEquals(true, runtime.deviceSettings.autoLoadRemoteImages)
        assertEquals(false, runtime.deviceSettings.claudeLocal(Backends.LOCAL).autoCompact)
        assertEquals(75, runtime.deviceSettings.claudeLocal(Backends.LOCAL).compactPercent)
        assertEquals("/workspace/imported", runtime.deviceSettings.defaultCwd(Backends.LOCAL))
        assertEquals(SessionSort.Manual, runtime.sessionList.sort)
    }

    @Test
    fun settingsSessionAndFocusControlShareSingleOrderedControlQueueWithoutBarrier() {
        transport.onCall("new") { buildJsonObject { put("conv_id", "c-fifo") } }
        transport.onCall("claudecfg.setlocal") {
            buildJsonObject {
                put("auto_compact", false)
                put("compact_percent", 65)
                put("auto_title", false)
                put("cwd", "/workspace/ordered")
            }
        }
        assertTrue(bridge.start())
        drain()
        transport.clearCalls()

        // 连续提交设置写、设备目录写、默认工具写与新对话焦点打开
        runtime.deviceSettings.setDarkTheme(true)
        runtime.deviceSettings.setLocalClaude(
            Backends.LOCAL,
            autoCompact = false,
            compactPercent = 65,
        )
        runtime.deviceSettings.setDefaultHarness(Backends.LOCAL, Harnesses.AGY)
        runtime.deviceSettings.setDefaultCwd(Backends.LOCAL, "/workspace/ordered")
        runtime.conversations.startNew("/workspace/ordered")
        drain()

        val methods = transport.recordedCalls.map { it.method }
        val prefsIdx = methods.indexOf("prefs.set")
        val localIdx = methods.indexOf("claudecfg.setlocal")
        val harnessIdx = methods.indexOf("device.setharness")
        val cwdIdx = methods.indexOf("device.setcwd")
        val newIdx = methods.indexOf("new")
        assertTrue("应按 FIFO 顺序完成全部控制写再发 new：$methods", prefsIdx >= 0 && localIdx > prefsIdx)
        assertTrue("harness 应在 setlocal 后：$methods", harnessIdx > localIdx)
        assertTrue("setcwd 应在 setharness 后：$methods", cwdIdx > harnessIdx)
        assertTrue("new 必须在所有前置控制写之后执行：$methods", newIdx > cwdIdx)
    }
}
