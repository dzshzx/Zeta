package com.dzshzx.zeta.core.hub

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.HubImportedSettings
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.ToolDetailCacheKey
import com.dzshzx.zeta.core.ToolDetailData
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.wire.ChatWire
import com.dzshzx.zeta.core.hub.wire.DeviceWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.ItemAppendWire
import com.dzshzx.zeta.core.hub.wire.ItemsChangeWire
import com.dzshzx.zeta.core.hub.wire.OptionalField
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.core.hub.wire.StepPatchUpdateWire
import com.dzshzx.zeta.core.hub.wire.StepPatchWire
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.testRuntime
import com.dzshzx.zeta.core.toolDetail
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubBridgeStateTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val testHostId = "r-00000001"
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
    fun lateDeviceDescriptionInvalidatesOnlyItsModelChoices() {
        val settings = runtime.deviceSettings
        val old =
            HubModelChoices(HubModelChoices.SOURCE_HARNESS, listOf(HubModelChoice("old", "Old")))
        val initial =
            HubDevicesDecoder.decodeSnapshot(
                HubWireJson.parseObject(
                    """{"devices":[{"id":"$testHostId","target":"dev@host","home":"/home/dev"}]}""",
                ),
            )
        settings.applyHubDevices(initial)
        settings.updateModelChoices(testHostId, old, Harnesses.CODEX)
        settings.updateModelChoices(testHostId, old, Harnesses.AGY)
        val changed =
            HubDevicesDecoder.decodeSnapshot(
                HubWireJson.parseObject(
                    """{"devices":[{"id":"$testHostId","target":"dev@host","home":"/home/dev","harnesses":[{"name":"codex","subagent_models":[{"value":"fresh","label":"Fresh"}]}]}]}""",
                ),
            )
        settings.applyHubDevices(changed)
        assertEquals(
            "fresh",
            settings.harnessDescription(testHostId, Harnesses.CODEX).subagentModels.single().value,
        )
        assertTrue(settings.modelChoices(testHostId, Harnesses.CODEX).isUnknown)
        assertEquals(old, settings.modelChoices(testHostId, Harnesses.AGY))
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
                                backend = testHostId,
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
                                backend = testHostId,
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

        transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-1")
                put("backend", testHostId)
                put("outcome", "done")
                put("answer", "旧轮回答")
            },
            eventSeq = 5L,
        )
        idle()
        assertTrue("落后序号事件不得覆写新忙碌态", conv.busy)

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
                devices =
                    listOf(DeviceWire(id = testHostId, target = "dev@host", home = "/home/dev")),
                foregroundConvId = "c-1",
                conversations =
                    listOf(
                        ChatWire(
                            convId = "c-1",
                            backend = testHostId,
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
                                backend = testHostId,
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
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = true,
                remoteHosts =
                    listOf(
                        com.dzshzx.zeta.core.RemoteHost(
                            testHostId,
                            null,
                            "dev@host",
                            "/home/dev",
                            "/home/dev",
                        ),
                    ),
            ),
        )
        val newAttempts = AtomicInteger(0)
        transport.onCall("new") {
            if (newAttempts.incrementAndGet() == 1) {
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

        conv.ensureOpened()
        drain()
        assertEquals(2, newAttempts.get())
        assertEquals("c-recovered", bridge.convIdOf(conv))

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
                                backend = testHostId,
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
                        devices =
                            listOf(
                                DeviceWire(
                                    id = testHostId,
                                    target = "dev@host",
                                    home = "/home/dev",
                                ),
                            ),
                        foregroundConvId = "c-recovered",
                        conversations =
                            listOf(
                                ChatWire(
                                    convId = "c-recovered",
                                    backend = testHostId,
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
    fun deviceRemovalCleansConversationsCachesAndFallsBackToRemainingHost() {
        val keepId = "r-keep-01"
        val keepDevice =
            DeviceWire(
                id = keepId,
                customName = "保留机",
                target = "keep@host",
                home = "/home/keep",
                defaultCwd = "/home/keep",
                defaultHarness = Harnesses.AGY,
            )
        val remoteId = "r-del-01"
        val remoteDevice =
            DeviceWire(
                id = remoteId,
                customName = "测试机",
                target = "dev@host",
                home = "/home/dev",
                defaultCwd = "/home/dev/work",
                defaultHarness = Harnesses.AGY,
            )
        transport.setSnapshot(
            StateWire(
                seq = 2L,
                devices = listOf(keepDevice, remoteDevice),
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

        transport.pushDelta(
            StateDeltaWire(
                seq = 3L,
                baseSeq = 2L,
                full = false,
                devices = OptionalField.Present(listOf(keepDevice)),
            ),
        )
        drain()
        assertNull(runtime.deviceSettings.remoteHost(remoteId))
        assertEquals(keepId, runtime.deviceSettings.backend)
        assertEquals(keepId, runtime.conversations.current.backend)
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
            }
        }

        bridge.config.refreshPrefs()
        assertTrue(enteredPrefsRead.await(5, TimeUnit.SECONDS))

        runtime.deviceSettings.setDarkTheme(true)
        runtime.deviceSettings.applyImported(
            HubImportedSettings(
                autoLoadRemoteImages = true,
            ),
        )
        releasePrefsRead.countDown()
        drain()

        assertEquals(true, runtime.deviceSettings.darkTheme)
        assertEquals(true, runtime.deviceSettings.autoLoadRemoteImages)
    }

    @Test
    fun lateIdleReadCannotOverwriteAWriteOrPush() {
        val settings = runtime.deviceSettings
        val backend = testHostId
        val host =
            RemoteHost(
                id = backend,
                customName = null,
                target = "dev@host",
                home = "/home/dev",
                defaultCwd = "/home/dev",
            )
        settings.applyHubDevices(HubDevicesPatch(full = false, remoteHosts = listOf(host)))
        val first = settings.beginIdleRequest(backend)
        val write = settings.beginIdleRequest(backend)
        write(30)
        first(10)
        assertEquals(30, settings.coreIdleMinutes(backend))
        val next = settings.beginIdleRequest(backend)
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to HubDeviceCoreSettings(true, 60)),
            ),
        )
        next(30)
        assertEquals(60, settings.coreIdleMinutes(backend))
    }

    @Test
    fun removedHostLateCoreSettingsAndIdleCallbacksAreIgnored() {
        val settings = runtime.deviceSettings
        val backend = testHostId
        val host =
            RemoteHost(
                id = backend,
                customName = null,
                target = "dev@host",
                home = "/home/dev",
                defaultCwd = "/home/dev",
            )
        val initial =
            HubDeviceCoreSettings(
                autoTitle = true,
                idleMinutes = 15,
                thinkingTranslateEnabled = true,
                thinkingTranslateBaseUrl = "https://api.example.com/v1",
                thinkingTranslateModel = "gpt-4o-mini",
                thinkingTranslateHasKey = true,
                thinkingTranslateKeyRev = 1L,
            )
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to initial),
            ),
        )

        val lateCoreSettings = settings.beginCoreSettingsRequest(backend)
        val lateIdle = settings.beginIdleRequest(backend)

        // Remove host
        settings.removeRemoteHost(backend)
        assertNull(settings.coreSettings(backend))
        assertNull(settings.coreIdleMinutes(backend))

        // Late callbacks arrive after host removal => must be ignored
        lateCoreSettings(initial.copy(thinkingTranslateModel = "stale-model"))
        lateIdle(45)
        assertNull(settings.coreSettings(backend))
        assertNull(settings.coreIdleMinutes(backend))

        // Even if host is re-added with the same id, old write generation must stay rejected
        settings.applyHubDevices(HubDevicesPatch(full = false, remoteHosts = listOf(host)))
        lateCoreSettings(initial.copy(thinkingTranslateModel = "stale-model-after-readd"))
        lateIdle(99)
        assertNull(settings.coreSettings(backend))
        assertNull(settings.coreIdleMinutes(backend))
    }

    @Test
    fun pendingThinkingTranslateWriteGuardsStalePushAndReleasesCleanly() {
        val settings = runtime.deviceSettings
        val backend = testHostId
        val host =
            RemoteHost(
                id = backend,
                customName = null,
                target = "dev@host",
                home = "/home/dev",
                defaultCwd = "/home/dev",
            )
        val old =
            HubDeviceCoreSettings(
                autoTitle = true,
                idleMinutes = 15,
                thinkingTranslateEnabled = true,
                thinkingTranslateBaseUrl = "https://api.example.com/v1",
                thinkingTranslateModel = "gpt-4o-mini",
                thinkingTranslateReasoningEffort = "none",
                thinkingTranslateHasKey = true,
                thinkingTranslateKeyRev = 1L,
            )
        val updated =
            old.copy(
                thinkingTranslateModel = "gpt-4.1-mini",
                thinkingTranslateReasoningEffort = "low",
                thinkingTranslateKeyRev = 2L,
            )
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to old),
            ),
        )

        // 1. Stale push during in-flight write is ignored; applySuccess wins & releases pending.
        val write1 = settings.beginCoreSettingsWrite(backend)
        assertTrue(settings.hasPendingCoreSettingsWrite(backend))
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to old),
            ),
        )
        write1.applySuccess(updated)
        assertFalse(settings.hasPendingCoreSettingsWrite(backend))
        assertEquals(updated, settings.coreSettings(backend))
        assertEquals("low", settings.coreSettings(backend)?.thinkingTranslateReasoningEffort)

        // 2. finish() on failure/cancel releases pending so later pushes apply normally.
        val write2 = settings.beginCoreSettingsWrite(backend)
        assertTrue(settings.hasPendingCoreSettingsWrite(backend))
        write2.finish()
        assertFalse(settings.hasPendingCoreSettingsWrite(backend))
        val pushed = updated.copy(thinkingTranslateModel = "gpt-4.1", thinkingTranslateKeyRev = 3L)
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to pushed),
            ),
        )
        assertEquals(pushed, settings.coreSettings(backend))

        // 3. Removing host while write is pending blocks late applySuccess even after re-add.
        val write3 = settings.beginCoreSettingsWrite(backend)
        settings.removeRemoteHost(backend)
        settings.applyHubDevices(HubDevicesPatch(full = false, remoteHosts = listOf(host)))
        write3.applySuccess(pushed.copy(thinkingTranslateModel = "ghost-model"))
        assertFalse(settings.hasPendingCoreSettingsWrite(backend))
        assertNull(settings.coreSettings(backend))
    }

    @Test
    fun deferredThinkingTranslatePushReplaysOnWriteFailureAndReadDoesNotInvalidateWrite() {
        val settings = runtime.deviceSettings
        val backend = testHostId
        val host =
            RemoteHost(
                id = backend,
                customName = null,
                target = "dev@host",
                home = "/home/dev",
                defaultCwd = "/home/dev",
            )
        val initial =
            HubDeviceCoreSettings(
                autoTitle = true,
                idleMinutes = 15,
                thinkingTranslateEnabled = true,
                thinkingTranslateBaseUrl = "https://api.example.com/v1",
                thinkingTranslateModel = "gpt-4o-mini",
                thinkingTranslateHasKey = true,
                thinkingTranslateKeyRev = 1L,
            )
        val serverCommitted =
            initial.copy(thinkingTranslateModel = "gpt-4.1-mini", thinkingTranslateKeyRev = 2L)
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to initial),
            ),
        )

        // 1. Write in flight: server commits & pushes state.devices (suppressed while pending),
        // then client write fails/cancels (calls finish() without applySuccess) => deferred push
        // must replay.
        val write1 = settings.beginCoreSettingsWrite(backend)
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to serverCommitted),
            ),
        )
        assertEquals(initial, settings.coreSettings(backend))
        write1.finish()
        assertFalse(settings.hasPendingCoreSettingsWrite(backend))
        assertEquals(serverCommitted, settings.coreSettings(backend))

        // 2. Concurrent read started during in-flight write must NOT invalidate the write's
        // generation,
        // and its stale response must NOT overwrite the write result.
        val write2 = settings.beginCoreSettingsWrite(backend)
        val concurrentRead = settings.beginCoreSettingsRequest(backend)
        val savedByWrite2 =
            serverCommitted.copy(
                thinkingTranslateModel = "gpt-4.1",
                thinkingTranslateKeyRev = 3L,
            )
        concurrentRead(initial)
        assertEquals(serverCommitted, settings.coreSettings(backend))
        write2.applySuccess(savedByWrite2)
        assertEquals(savedByWrite2, settings.coreSettings(backend))
        concurrentRead(initial)
        assertEquals(savedByWrite2, settings.coreSettings(backend))
    }

    @Test
    fun coreSettingsWriteSuccessVerifiesReadBackOnlyWhenDeferredPushDiffers() {
        val settings = runtime.deviceSettings
        val backend = testHostId
        val host =
            RemoteHost(
                id = backend,
                customName = null,
                target = "dev@host",
                home = "/home/dev",
                defaultCwd = "/home/dev",
            )
        val initial =
            HubDeviceCoreSettings(
                autoTitle = true,
                idleMinutes = 10,
                fastguiEnabled = false,
                fastguiMaxTurns = 45,
            )
        val localWriteResult = initial.copy(fastguiEnabled = true)
        val concurrentOtherClientPush = initial.copy(fastguiMaxTurns = 80)
        val verifyReadStarted = CountDownLatch(1)
        val verifyCalls = AtomicInteger(0)
        transport.onCore("system.settings") {
            verifyCalls.incrementAndGet()
            verifyReadStarted.countDown()
            buildJsonObject {
                put("auto_title", true)
                put("idle_minutes", 10)
                put("next_suggestion", true)
                put("fastgui_enabled", true)
                put("fastgui_max_turns", 80)
            }
        }
        assertTrue(bridge.start())
        drain()
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to initial),
            ),
        )

        // 1. Deferred push matches write result => no verification read-back RPC.
        val sameWrite = settings.beginCoreSettingsWrite(backend)
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to localWriteResult),
            ),
        )
        sameWrite.applySuccess(localWriteResult)
        idle()
        assertEquals(0, verifyCalls.get())
        assertEquals(localWriteResult, settings.coreSettings(backend))

        // 2. Deferred push differs from write result => triggers coreSettings(backend) read-back
        // and merges cross-client update cleanly.
        val conflictWrite = settings.beginCoreSettingsWrite(backend)
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to concurrentOtherClientPush),
            ),
        )
        conflictWrite.applySuccess(localWriteResult)
        assertTrue(verifyReadStarted.await(5, TimeUnit.SECONDS))
        val deadline = System.currentTimeMillis() + 5_000L
        while (
            settings.coreSettings(backend)?.fastguiMaxTurns != 80 &&
                System.currentTimeMillis() < deadline
        ) {
            idle()
            Thread.sleep(10)
        }
        assertEquals(1, verifyCalls.get())
        assertEquals(true, settings.coreSettings(backend)?.fastguiEnabled)
        assertEquals(80, settings.coreSettings(backend)?.fastguiMaxTurns)
    }

    @Test
    fun overlappingCoreSettingsWritesPreserveDeferredVerifyAndBlockStaleReplay() {
        val settings = runtime.deviceSettings
        val backend = testHostId
        val host =
            RemoteHost(
                id = backend,
                customName = null,
                target = "dev@host",
                home = "/home/dev",
                defaultCwd = "/home/dev",
            )
        val initial =
            HubDeviceCoreSettings(
                autoTitle = true,
                idleMinutes = 10,
                fastguiEnabled = false,
                fastguiMaxTurns = 45,
            )
        val cs2 = initial.copy(fastguiEnabled = true)
        val stalePush = initial.copy(fastguiEnabled = false, fastguiMaxTurns = 30)
        val serverTruth =
            AtomicReference(
                buildJsonObject {
                    put("auto_title", true)
                    put("idle_minutes", 10)
                    put("next_suggestion", true)
                    put("fastgui_enabled", true)
                    put("fastgui_max_turns", 90)
                },
            )
        val verifyCalls = AtomicInteger(0)
        transport.onCore("system.settings") {
            verifyCalls.incrementAndGet()
            serverTruth.get()
        }
        assertTrue(bridge.start())
        drain()
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to initial),
            ),
        )

        // Case 1: write1 & write2 overlap, push P != cs2 arrives before write2 succeeds,
        // write2 succeeds first (pending 2->1), then write1 fails -> must NOT lose verify read-back
        // or blind-overwrite cs2 with stale push.
        val w1 = settings.beginCoreSettingsWrite(backend)
        val w2 = settings.beginCoreSettingsWrite(backend)
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to stalePush),
            ),
        )
        w2.applySuccess(cs2)
        assertTrue(settings.hasPendingCoreSettingsWrite(backend))
        assertEquals(cs2, settings.coreSettings(backend))
        assertEquals(0, verifyCalls.get())

        // Even if another stale push arrives while w1 is still finishing, w1.finish() must NOT
        // overwrite cs2 with stalePush; instead it triggers verifyCoreSettings once batch empties.
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to stalePush),
            ),
        )
        w1.finish()
        assertFalse(settings.hasPendingCoreSettingsWrite(backend))
        assertEquals(true, settings.coreSettings(backend)?.fastguiEnabled)
        val deadline1 = System.currentTimeMillis() + 5_000L
        while (
            settings.coreSettings(backend)?.fastguiMaxTurns != 90 &&
                System.currentTimeMillis() < deadline1
        ) {
            idle()
            Thread.sleep(10)
        }
        assertEquals(1, verifyCalls.get())
        assertEquals(true, settings.coreSettings(backend)?.fastguiEnabled)
        assertEquals(90, settings.coreSettings(backend)?.fastguiMaxTurns)

        // Case 2: out-of-order older write succeeds while newer write fails (no deferred push) ->
        // batch empties and triggers verifyCoreSettings so older write's server commit isn't lost.
        serverTruth.set(
            buildJsonObject {
                put("auto_title", true)
                put("idle_minutes", 10)
                put("next_suggestion", true)
                put("fastgui_enabled", true)
                put("fastgui_max_turns", 120)
            },
        )
        val older = settings.beginCoreSettingsWrite(backend)
        val newer = settings.beginCoreSettingsWrite(backend)
        older.applySuccess(cs2.copy(fastguiMaxTurns = 120))
        newer.finish()
        val deadline2 = System.currentTimeMillis() + 5_000L
        while (
            settings.coreSettings(backend)?.fastguiMaxTurns != 120 &&
                System.currentTimeMillis() < deadline2
        ) {
            idle()
            Thread.sleep(10)
        }
        assertEquals(2, verifyCalls.get())
        assertEquals(120, settings.coreSettings(backend)?.fastguiMaxTurns)
    }

    @Test
    fun removedHostLateWriteFinishDoesNotDecrementNewWriteAfterReadd() {
        val settings = runtime.deviceSettings
        val backend = testHostId
        val host =
            RemoteHost(
                id = backend,
                customName = null,
                target = "dev@host",
                home = "/home/dev",
                defaultCwd = "/home/dev",
            )
        val initial =
            HubDeviceCoreSettings(autoTitle = true, idleMinutes = 10, fastguiMaxTurns = 45)
        val updated = initial.copy(fastguiEnabled = true, fastguiMaxTurns = 70)
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to initial),
            ),
        )

        // Start write1, remove host, re-add same host id, and start write2.
        val staleWrite = settings.beginCoreSettingsWrite(backend)
        settings.removeRemoteHost(backend)
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to initial),
            ),
        )
        val liveWrite = settings.beginCoreSettingsWrite(backend)
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = mapOf(backend to initial.copy(fastguiMaxTurns = 33)),
            ),
        )

        // Late finish() from pre-removal write1 MUST NOT decrement liveWrite or replay deferred.
        staleWrite.finish()
        assertTrue(settings.hasPendingCoreSettingsWrite(backend))
        assertEquals(initial, settings.coreSettings(backend))

        // liveWrite completes cleanly and commits updated settings.
        liveWrite.applySuccess(updated)
        assertFalse(settings.hasPendingCoreSettingsWrite(backend))
        assertEquals(updated, settings.coreSettings(backend))
    }

    @Test
    fun sameHostRemainsPendingUntilLastWriteCompletes() {
        assertTrue(bridge.start())
        drain()
        val second = CountDownLatch(1)
        val release = CountDownLatch(1)
        val calls = AtomicInteger()
        transport.onCall("device.setharness") {
            if (calls.incrementAndGet() == 2) {
                second.countDown()
                check(release.await(5, TimeUnit.SECONDS))
            }
            buildJsonObject {}
        }
        try {
            bridge.config.setDefaultHarness(testHostId, Harnesses.CODEX)
            bridge.config.setDefaultHarness(testHostId, Harnesses.AGY)
            assertTrue(second.await(5, TimeUnit.SECONDS))
            assertTrue(bridge.config.hasPendingDefaultHarnessWrite(testHostId))
            assertFalse(bridge.config.hasPendingDefaultHarnessWrite("other"))
        } finally {
            release.countDown()
        }
        drain()
        assertFalse(bridge.config.hasPendingDefaultHarnessWrite(testHostId))
    }

    @Test
    fun settingsSessionAndFocusControlShareSingleOrderedControlQueueWithoutBarrier() {
        transport.onCall("new") { buildJsonObject { put("conv_id", "c-fifo") } }
        transport.onCall("harnesscfg.setlocal") {
            buildJsonObject {
                put("auto_title", false)
                put("cwd", "/workspace/ordered")
            }
        }
        assertTrue(bridge.start())
        drain()
        transport.clearCalls()

        runtime.deviceSettings.setDarkTheme(true)
        runtime.deviceSettings.setLocalHarness(
            testHostId,
            autoTitle = false,
        )
        runtime.deviceSettings.setDefaultHarness(testHostId, Harnesses.AGY)
        runtime.deviceSettings.setDefaultCwd(testHostId, "/workspace/ordered")
        runtime.conversations.startNew("/workspace/ordered")
        drain()

        val methods = transport.recordedCalls.map { it.method }
        val prefsIdx = methods.indexOf("prefs.set")
        val localIdx = methods.indexOf("harnesscfg.setlocal")
        val harnessIdx = methods.indexOf("device.setharness")
        val cwdIdx = methods.indexOf("device.setcwd")
        val newIdx = methods.indexOf("new")
        assertTrue("应按 FIFO 顺序完成全部控制写再发 new：$methods", prefsIdx >= 0 && localIdx > prefsIdx)
        assertTrue("harness 应在 setlocal 后：$methods", harnessIdx > localIdx)
        assertTrue("setcwd 应在 setharness 后：$methods", cwdIdx > harnessIdx)
        assertTrue("new 必须在所有前置控制写之后执行：$methods", newIdx > cwdIdx)
    }

    @Test
    fun wireStepPatchAndToolDetailOmitInputWhenBoundAndClearCacheOnLeave() {
        transport.onCall("new") { buildJsonObject { put("conv_id", "c-step") } }
        val capturedDetailParams = AtomicReference<kotlinx.serialization.json.JsonObject?>(null)
        transport.onCall("tool.detail") { params ->
            capturedDetailParams.set(params)
            if (
                params["step_id"]?.let {
                    (it as kotlinx.serialization.json.JsonPrimitive).content
                } == "s-diff"
            ) {
                buildJsonObject {
                    put("text", "/w/big.kt\n\ncode")
                    put(
                        "diff",
                        buildJsonObject {
                            put("path", "/w/big.kt")
                            put("numbered", true)
                            put(
                                "hunks",
                                kotlinx.serialization.json.buildJsonArray {
                                    add(
                                        buildJsonObject {
                                            put(
                                                "lines",
                                                kotlinx.serialization.json.buildJsonArray {
                                                    add(
                                                        buildJsonObject {
                                                            put("kind", "added")
                                                            put("text", "val ok = true")
                                                            put("new", 1)
                                                        },
                                                    )
                                                },
                                            )
                                        },
                                    )
                                },
                            )
                        },
                    )
                }
            } else {
                buildJsonObject { put("text", "remote body") }
            }
        }
        assertTrue(bridge.start())
        drain()

        val conv = runtime.conversations.current
        conv.ensureOpened()
        drain()
        assertEquals("c-step", bridge.convIdOf(conv))

        transport.pushDelta(
            StateDeltaWire(
                seq = 2L,
                baseSeq = 1L,
                full = false,
                conversations =
                    OptionalField.Present(
                        listOf(
                            ChatWire(
                                convId = "c-step",
                                backend = testHostId,
                                connected = true,
                                items =
                                    listOf(
                                        ItemsChangeWire(
                                            full = true,
                                            items =
                                                listOf(
                                                    buildJsonObject {
                                                        put("kind", "work")
                                                        put("id", "w1")
                                                        put(
                                                            "steps",
                                                            kotlinx.serialization.json
                                                                .buildJsonArray {
                                                                    add(
                                                                        buildJsonObject {
                                                                            put("kind", "tool")
                                                                            put("id", "s1")
                                                                            put("name", "Read")
                                                                            put("status", "running")
                                                                            put("has_detail", true)
                                                                        },
                                                                    )
                                                                },
                                                        )
                                                    },
                                                ),
                                        ),
                                    ),
                            ),
                        ),
                    ),
            ),
        )
        idle()

        transport.pushDelta(
            StateDeltaWire(
                seq = 3L,
                baseSeq = 2L,
                full = false,
                conversations =
                    OptionalField.Present(
                        listOf(
                            ChatWire(
                                convId = "c-step",
                                backend = testHostId,
                                connected = true,
                                items =
                                    listOf(
                                        ItemsChangeWire(
                                            at = 0,
                                            stepPatch =
                                                StepPatchWire(
                                                    id = "w1",
                                                    updates =
                                                        listOf(
                                                            StepPatchUpdateWire(
                                                                index = 0,
                                                                step =
                                                                    buildJsonObject {
                                                                        put("kind", "tool")
                                                                        put("id", "s1")
                                                                        put("name", "Read")
                                                                        put("status", "success")
                                                                        put("result", "ok")
                                                                        put("has_detail", true)
                                                                    },
                                                            ),
                                                        ),
                                                    append =
                                                        listOf(
                                                            buildJsonObject {
                                                                put("kind", "tool")
                                                                put("id", "s2")
                                                                put("name", "Bash")
                                                                put("status", "running")
                                                                put("has_detail", true)
                                                            },
                                                        ),
                                                ),
                                        ),
                                    ),
                            ),
                        ),
                    ),
            ),
        )
        idle()
        val work = conv.items.single() as WorkItem
        assertEquals(2, work.steps.size)
        val s1 = work.steps[0] as ToolStep
        val s2 = work.steps[1] as ToolStep
        assertEquals(ToolStatus.Success, s1.status)
        assertEquals("ok", s1.result)
        assertTrue(s1.look.hasDetail)
        assertEquals("s2", s2.id)
        assertTrue(s2.look.hasDetail)

        val latch = CountDownLatch(1)
        val detailGot = AtomicReference<ToolDetailData?>(null)
        bridge.toolDetail(
            conversation = conv,
            stepId = "s1",
            subagentId = "sub1",
            name = "Read",
            input = buildJsonObject { put("file_path", "/tmp/big") },
        ) { data ->
            detailGot.set(data)
            latch.countDown()
        }
        for (attempt in 0 until 20) {
            shadowOf(Looper.getMainLooper()).idle()
            if (latch.await(50, TimeUnit.MILLISECONDS)) break
        }
        assertEquals(ToolDetailData(text = "remote body"), detailGot.get())
        val sent = capturedDetailParams.get()!!
        assertEquals(
            "c-step",
            sent["conv_id"]?.let { (it as kotlinx.serialization.json.JsonPrimitive).content },
        )
        assertEquals(
            "s1",
            sent["step_id"]?.let { (it as kotlinx.serialization.json.JsonPrimitive).content },
        )
        assertEquals(
            "sub1",
            sent["subagent_id"]?.let { (it as kotlinx.serialization.json.JsonPrimitive).content },
        )
        assertNull("绑定会话时不回传 input", sent["input"])

        val diffLatch = CountDownLatch(1)
        val diffGot = AtomicReference<ToolDetailData?>(null)
        bridge.toolDetail(conversation = conv, stepId = "s-diff") { data ->
            diffGot.set(data)
            diffLatch.countDown()
        }
        for (attempt in 0 until 20) {
            shadowOf(Looper.getMainLooper()).idle()
            if (diffLatch.await(50, TimeUnit.MILLISECONDS)) break
        }
        val diffData = diffGot.get()!!
        assertEquals("/w/big.kt\n\ncode", diffData.text)
        assertEquals("/w/big.kt", diffData.diff?.path)
        assertEquals(false, diffData.diff?.deferred)
        assertEquals(1, diffData.diff?.added)

        val cacheKey = ToolDetailCacheKey("ZH_HANS", "sub1", "s1", "")
        conv.toolDetailCache.put(cacheKey, ToolDetailData(text = "cached"))
        assertEquals(ToolDetailData(text = "cached"), conv.toolDetailCache.get(cacheKey))
        conv.leave()
        assertNull("会话离开后应清空详情缓存", conv.toolDetailCache.get(cacheKey))
    }

    @Test
    fun requestCoreSettingsCoalescesConcurrentColdReadsForSameBackend() {
        val settings = runtime.deviceSettings
        val backend = testHostId
        val host =
            RemoteHost(
                id = backend,
                customName = null,
                target = "dev@host",
                home = "/home/dev",
                defaultCwd = "/home/dev",
            )
        val rpcStarted = CountDownLatch(1)
        val releaseRpc = CountDownLatch(1)
        val rpcCalls = AtomicInteger(0)
        transport.onCore("system.settings") {
            rpcCalls.incrementAndGet()
            rpcStarted.countDown()
            assertTrue(releaseRpc.await(5, TimeUnit.SECONDS))
            buildJsonObject {
                put("auto_title", true)
                put("idle_minutes", 10)
                put("next_suggestion", true)
                put("fastgui_enabled", true)
                put("fastgui_max_turns", 25)
            }
        }
        assertTrue(bridge.start())
        drain()
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                coreSettingsByBackend = emptyMap(),
            ),
        )

        val got1 = AtomicReference<Result<HubDeviceCoreSettings>?>(null)
        val got2 = AtomicReference<Result<HubDeviceCoreSettings>?>(null)
        settings.requestCoreSettings(backend, bridge, onlyIfMissing = true) { got1.set(it) }
        assertTrue(rpcStarted.await(5, TimeUnit.SECONDS))
        settings.requestCoreSettings(backend, bridge, onlyIfMissing = true) { got2.set(it) }
        releaseRpc.countDown()

        val deadline = System.currentTimeMillis() + 5_000L
        while (
            (got1.get() == null || got2.get() == null) && System.currentTimeMillis() < deadline
        ) {
            idle()
            Thread.sleep(10)
        }
        assertEquals(1, rpcCalls.get())
        assertEquals(25, got1.get()?.getOrNull()?.fastguiMaxTurns)
        assertEquals(25, got2.get()?.getOrNull()?.fastguiMaxTurns)
        assertEquals(25, settings.coreSettings(backend)?.fastguiMaxTurns)
    }
}
