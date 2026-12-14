package com.dzshzx.zeta.core.hub

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.HubImportedSettings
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
                    """{"devices":[{"id":"${Backends.LOCAL}","needs_debian":true}]}""",
                ),
            )
        settings.applyHubDevices(initial)
        settings.updateModelChoices(Backends.LOCAL, old, Harnesses.CODEX)
        settings.updateModelChoices(Backends.LOCAL, old, Harnesses.CLAUDE)
        val changed =
            HubDevicesDecoder.decodeSnapshot(
                HubWireJson.parseObject(
                    """{"devices":[{"id":"${Backends.LOCAL}","needs_debian":true,"harnesses":[{"name":"codex","subagent_models":[{"value":"fresh","label":"Fresh"}]}]}]}""",
                ),
            )
        settings.applyHubDevices(changed)
        assertEquals(
            "fresh",
            settings
                .harnessDescription(Backends.LOCAL, Harnesses.CODEX)
                .subagentModels
                .single()
                .value,
        )
        assertTrue(settings.modelChoices(Backends.LOCAL, Harnesses.CODEX).isUnknown)
        assertEquals(old, settings.modelChoices(Backends.LOCAL, Harnesses.CLAUDE))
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
            }
        }

        bridge.config.refreshPrefs()
        assertTrue(enteredPrefsRead.await(5, TimeUnit.SECONDS))

        runtime.deviceSettings.setDarkTheme(true)
        runtime.deviceSettings.applyImported(
            HubImportedSettings(
                autoLoadRemoteImages = true,
                autoCompact = false,
                autoCompactPercentSet = true,
                autoCompactPercent = 75,
                localCwd = "/workspace/imported",
            ),
        )
        releasePrefsRead.countDown()
        drain()

        assertEquals(true, runtime.deviceSettings.darkTheme)
        assertEquals(true, runtime.deviceSettings.autoLoadRemoteImages)
        assertEquals(false, runtime.deviceSettings.claudeLocal(Backends.LOCAL).autoCompact)
        assertEquals(75, runtime.deviceSettings.claudeLocal(Backends.LOCAL).compactPercent)
        assertEquals("/workspace/imported", runtime.deviceSettings.defaultCwd(Backends.LOCAL))
    }

    @Test
    fun startupRecommendationAcceptsTheHostsExistingChoice() {
        assertTrue(bridge.start())
        drain()
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        transport.onCall("device.setharness") {
            entered.countDown()
            check(release.await(5, TimeUnit.SECONDS))
            buildJsonObject {}
        }
        val settings = runtime.deviceSettings
        try {
            settings.setDefaultHarnessIfUnset(Backends.LOCAL, Harnesses.CLAUDE)
            assertTrue(entered.await(5, TimeUnit.SECONDS))
            settings.applyHubDevices(
                HubDevicesPatch(
                    full = false,
                    remoteHosts = emptyList(),
                    hasLocalDevice = true,
                    defaultHarnesses = mapOf(Backends.LOCAL to Harnesses.CODEX),
                ),
            )
        } finally {
            release.countDown()
        }
        drain()
        assertEquals(Harnesses.CODEX, settings.defaultHarness(Backends.LOCAL))
    }

    @Test
    fun lateIdleReadCannotOverwriteAWriteOrPush() {
        val settings = runtime.deviceSettings
        val backend = Backends.LOCAL
        val first = settings.beginIdleRequest(backend)
        val write = settings.beginIdleRequest(backend)
        write(30)
        first(10)
        assertEquals(30, settings.coreIdleMinutes(backend))
        val next = settings.beginIdleRequest(backend)
        settings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = emptyList(),
                hasLocalDevice = true,
                coreSettingsByBackend = mapOf(backend to HubDeviceCoreSettings(true, null, 60)),
            ),
        )
        next(30)
        assertEquals(60, settings.coreIdleMinutes(backend))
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
            bridge.config.setDefaultHarness(Backends.LOCAL, Harnesses.CODEX)
            bridge.config.setDefaultHarness(Backends.LOCAL, Harnesses.AGY)
            assertTrue(second.await(5, TimeUnit.SECONDS))
            assertTrue(bridge.config.hasPendingDefaultHarnessWrite(Backends.LOCAL))
            assertFalse(bridge.config.hasPendingDefaultHarnessWrite("other"))
        } finally {
            release.countDown()
        }
        drain()
        assertFalse(bridge.config.hasPendingDefaultHarnessWrite(Backends.LOCAL))
    }

    @Test
    fun legacyCwdIsClearedOnlyAfterTheMatchingWriteSucceeds() {
        assertTrue(bridge.start())
        drain()
        val settings = runtime.settings
        assertTrue(settings.restore(mapOf("cwd" to "/workspace/legacy")))
        transport.failCall("device.setcwd", "offline")
        runtime.deviceSettings.migrateLegacyCwd()
        drain()
        assertEquals("/workspace/legacy", settings.legacyCwd())

        transport.onCall("device.setcwd") { params ->
            check(params["if_unset"].toString() == "true")
            buildJsonObject {}
        }
        runtime.deviceSettings.migrateLegacyCwd()
        bridge.flush()
        assertTrue(settings.restore(mapOf("cwd" to "/workspace/new")))
        drain()
        assertEquals("/workspace/new", settings.legacyCwd())
        runtime.deviceSettings.migrateLegacyCwd()
        drain()
        assertNull(settings.legacyCwd())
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
                                backend = Backends.LOCAL,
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
                                backend = Backends.LOCAL,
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
}
