package com.dzshzx.zeta.core

import android.app.Activity
import android.app.Application
import android.content.Intent
import android.os.PowerManager
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ConvView
import com.dzshzx.zeta.core.hub.HubChatState
import com.dzshzx.zeta.core.hub.HubTransport
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File
import java.time.Duration
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.jsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 验证锁屏断连与三态（息屏 / 锁屏亮屏 / 解锁）行为契约：
 * - 息屏仅在存在可释放远端连接时进入 10s 短宽限期并持 12s 短锁，10s 内解锁立即取消并释放，满 10s 撤销宽限并释放；
 * - 锁屏亮屏（`isInteractive=true && isKeyguardLocked=true`）绝不覆写 `silent=false`/`away=false` 或拉活
 *   `AgentService`；
 * - 停泊对话省略 `items` 时保留本地消息并清 `busy=false`，无中枢条目的空白停泊页复位 `openPhase=Idle`；
 * - 停泊远端对话停服无锁，本机 Debian 与在途 `phone.call` 保持保活与唤醒锁。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ScreenOffThreeStateTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val hosts = mutableListOf<HubHost>()
    private val runtimes = mutableListOf<ZetaRuntime>()

    @After
    fun tearDown() {
        hosts.forEach { runCatching { it.shutdown() }.getOrNull() }
        hosts.clear()
        runtimes.forEach { runCatching { it.host.shutdown() }.getOrNull() }
        runtimes.clear()
    }

    private fun createHost(
        transport: HubTransport,
        keyguardLocked: () -> Boolean,
        lockGraceMs: Long = HubHost.LOCK_GRACE_MS,
        acquireWakeLock: () -> (() -> Unit)? = { null },
    ): Pair<ZetaRuntime, HubHost> {
        val key = SshKey.generate("zeta-three-state")
        val runtime =
            testRuntime(
                    app = app,
                    attachHubBridge = false,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                )
                .also(runtimes::add)
        val host =
            HubHost(
                    app = app,
                    settings = runtime.settings,
                    deviceSettingsProvider = { runtime.deviceSettings },
                    conversationsProvider = { runtime.conversations },
                    sessionListProvider = { runtime.sessionList },
                    draftsProvider = { runtime.drafts },
                    accountsProvider = { runtime.accounts },
                    platformProvider = { runtime.platform },
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = { File("/nonexistent/zeta-hub") },
                    attachHubBridge = true,
                    startAndroidServices = true,
                    transportOverride = transport,
                    isKeyguardLocked = keyguardLocked,
                    lockGraceMs = lockGraceMs,
                    acquireLockGraceWakeLock = acquireWakeLock,
                )
                .also(hosts::add)
        host.start()
        return runtime to host
    }

    @Test
    fun lockedDisplayOnNeverOverwritesSilentOrWakesAgentService() {
        var locked = false
        val transport = InMemoryHubTransport()
        val (runtime, host) = createHost(transport = transport, keyguardLocked = { locked })

        val fg = Robolectric.buildActivity(Activity::class.java).create().start()
        host.flushSync()
        shadowOf(app.mainLooper).idle()

        // 进入锁屏息屏态
        locked = true
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        fg.stop()
        host.flushSync()
        shadowOf(app.mainLooper).idle()

        // 排空已发出的服务启动意图，验证后续 LockedDisplayOn 不拉活 AgentService
        while (shadowOf(app).nextStartedService != null) {}
        transport.clearCalls()

        // 锁屏通知亮屏（LockedDisplayOn：isInteractive=true 但 keyguardLocked=true）
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        // 即使锁屏上弹起 showWhenLocked Activity，也不得覆盖 silent=false 或 away=false
        val lockActivity = Robolectric.buildActivity(Activity::class.java).create().start()
        host.flushSync()
        shadowOf(app.mainLooper).idle()

        assertTrue(
            "LockedDisplayOn 不得发送 silent=false",
            transport.calls("away").none {
                it.params["silent"]?.jsonPrimitive?.booleanOrNull == false
            },
        )
        assertTrue(
            "LockedDisplayOn 不得发送 away=false",
            transport.calls("away").none {
                it.params["away"]?.jsonPrimitive?.booleanOrNull == false
            },
        )
        assertNull("LockedDisplayOn 不得拉活 AgentService", shadowOf(app).nextStartedService)

        // 真正解锁（ACTION_USER_PRESENT）：退出静默并恢复前台
        locked = false
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        host.flushSync()
        shadowOf(app.mainLooper).idle()

        val afterUnlock = transport.lastCall("away")
        assertEquals(false, afterUnlock?.params?.get("away")?.jsonPrimitive?.booleanOrNull)
        assertEquals(false, afterUnlock?.params?.get("silent")?.jsonPrimitive?.booleanOrNull)
        assertEquals(false, afterUnlock?.params?.get("grace")?.jsonPrimitive?.booleanOrNull)
        lockActivity.stop().destroy()
        fg.destroy()
        assertFalse(runtime.conversations.foreground)
    }

    @Test
    fun lockGraceHoldsShortWakeLockOnlyForRemoteAndExpiresAt10s() {
        var locked = false
        var wakeAcquireCount = 0
        var wakeReleaseCount = 0
        val transport = InMemoryHubTransport()
        val (runtime, host) =
            createHost(
                transport = transport,
                keyguardLocked = { locked },
                lockGraceMs = 10_000L,
                acquireWakeLock = {
                    wakeAcquireCount++
                    { wakeReleaseCount++ }
                },
            )

        val fg = Robolectric.buildActivity(Activity::class.java).create().start()
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        transport.clearCalls()

        // 挂入一个远端对话，满足「存在可释放远端连接」条件
        val remote =
            Conversation(
                store = runtime.conversations,
                cwd = "/w",
                sessionId = "s-remote",
                title = "远端",
                backend = "r-1",
            )
        runtime.conversations.park(remote)

        // 熄屏进入 10s 宽限：持短锁并发送 grace=true；随后的 onStop 不得清除 grace
        locked = true
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        fg.stop()
        host.flushSync()
        shadowOf(app.mainLooper).idle()

        assertEquals("有远端连接时应申请一次 12s 短锁", 1, wakeAcquireCount)
        assertEquals("宽限期内短锁尚未释放", 0, wakeReleaseCount)
        val atT0 = transport.lastCall("away")
        assertEquals(true, atT0?.params?.get("silent")?.jsonPrimitive?.booleanOrNull)
        assertEquals(true, atT0?.params?.get("grace")?.jsonPrimitive?.booleanOrNull)

        // 推进 10s：撤销 grace 并立刻释放短锁
        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(10_000L))
        host.flushSync()
        shadowOf(app.mainLooper).idle()

        val atT10 = transport.lastCall("away")
        assertEquals(true, atT10?.params?.get("away")?.jsonPrimitive?.booleanOrNull)
        assertEquals(true, atT10?.params?.get("silent")?.jsonPrimitive?.booleanOrNull)
        assertEquals(false, atT10?.params?.get("grace")?.jsonPrimitive?.booleanOrNull)
        assertEquals("满 10s 断连后应立即释放短锁", 1, wakeReleaseCount)

        fg.destroy()
    }

    @Test
    fun lockGraceCancelledOnEarlyUnlockAndSkippedWithoutRemote() {
        var locked = false
        var wakeAcquireCount = 0
        var wakeReleaseCount = 0
        val transport = InMemoryHubTransport()
        val (runtime, host) =
            createHost(
                transport = transport,
                keyguardLocked = { locked },
                lockGraceMs = 10_000L,
                acquireWakeLock = {
                    wakeAcquireCount++
                    { wakeReleaseCount++ }
                },
            )

        val fg = Robolectric.buildActivity(Activity::class.java).create().start()
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        transport.clearCalls()

        // 无远端主机/对话时息屏：不申请短锁，直接 grace=false
        locked = true
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertEquals("无远端连接时不应申请短锁", 0, wakeAcquireCount)
        assertEquals(
            false,
            transport.lastCall("away")?.params?.get("grace")?.jsonPrimitive?.booleanOrNull,
        )

        // 解锁后挂入远端对话，再次息屏并在 3s 时提前解锁
        locked = false
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(true)
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        host.flushSync()
        shadowOf(app.mainLooper).idle()

        val remote =
            Conversation(
                store = runtime.conversations,
                cwd = "/w",
                sessionId = "s-remote-early",
                title = "远端",
                backend = "r-1",
            )
        runtime.conversations.park(remote)
        transport.clearCalls()

        locked = true
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertEquals(1, wakeAcquireCount)
        assertEquals(0, wakeReleaseCount)

        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(3_000L))
        locked = false
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(true)
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertEquals("10s 内解锁应立刻释放短锁", 1, wakeReleaseCount)

        transport.clearCalls()
        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(10_000L))
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertTrue(
            "宽限计时器被取消后满 10s 不得再发延迟断连",
            transport.calls("away").isEmpty(),
        )

        fg.stop().destroy()
    }

    @Test
    fun reducerPreservesItemsClearsBusyOnParkedAndResetsBlankToIdle() {
        // 1. 已有消息的对话停泊：省略 items 时保留本地缓存消息，同时清除 busy=false
        val cachedItem = UserItem(id = "u-1", text = "锁屏前的消息")
        val busySnap =
            ConversationSnapshot(
                key = "k-1",
                initialCwd = "/w",
                initialSession = "s-1",
                initialTitle = "会话",
                initialHarness = Harnesses.CLAUDE,
                view =
                    ConvView(
                        state = ConvState(session = "s-1", busy = true),
                        items = listOf(cachedItem),
                        connected = true,
                    ),
                openPhase = ConversationOpenPhase.Attached,
                everOpened = true,
                turnRunning = true,
            )
        val parkedPatch =
            HubChatState(
                convId = "r-1/1",
                backend = "r-1",
                opening = false,
                connected = false,
                problem = null,
                handing = false,
                handoffProblem = null,
                state = ConvState(session = "s-1", busy = false),
                itemChanges = emptyList(),
                parked = true,
            )
        val afterPark =
            ConversationReducer.reduce(busySnap, ConversationEvent.HubProjection(parkedPatch))
                .snapshot
        assertEquals(1, afterPark.view.items.size)
        assertFalse("停泊后 busy 必须为 false，防止锁屏亮屏误拉活", afterPark.busy)
        assertFalse(afterPark.view.connected)

        // 2. 仍挂着中枢 convId 的未落盘空白对话停泊：保持 Attached 由中枢 reattachParked 重开，避免重复 new RPC
        val blankSnap =
            ConversationSnapshot(
                key = "k-blank",
                initialCwd = "/w",
                initialSession = null,
                initialTitle = "",
                initialHarness = Harnesses.CLAUDE,
                view = ConvView(state = ConvState(session = null, busy = false), connected = true),
                openPhase = ConversationOpenPhase.Attached,
                everOpened = true,
            )
        val blankParkedWithConvId =
            HubChatState(
                convId = "r-1/2",
                backend = "r-1",
                opening = false,
                connected = false,
                problem = null,
                handing = false,
                handoffProblem = null,
                state = ConvState(session = null, busy = false),
                itemChanges = emptyList(),
                parked = true,
            )
        val afterBlankParkWithId =
            ConversationReducer.reduce(
                    blankSnap,
                    ConversationEvent.HubProjection(blankParkedWithConvId),
                )
                .snapshot
        assertEquals(ConversationOpenPhase.Attached, afterBlankParkWithId.openPhase)

        // 3. 无中枢 convId 的空白停泊页：复位 openPhase=Idle 且 everOpened=false 供解锁重建
        val blankParkedDetached = blankParkedWithConvId.copy(convId = "")
        val afterBlankPark =
            ConversationReducer.reduce(
                    blankSnap,
                    ConversationEvent.HubProjection(blankParkedDetached),
                )
                .snapshot
        assertEquals(ConversationOpenPhase.Idle, afterBlankPark.openPhase)
        assertFalse(afterBlankPark.everOpened)
    }

    @Test
    fun focusCoordinatorProtectsLocalAndPhoneCallWhileStoppingForParkedRemote() {
        val coordinator = FocusCoordinator()

        // 停泊后的远端对话（busy=false, active=false）：停服、无锁
        val parkedRemote =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            ConversationStatus(
                                key = "r-1/s1",
                                title = "远端",
                                backend = "r-1",
                                active = false,
                                busy = false,
                            ),
                        ),
                    interactive = false,
                ),
            )
        assertFalse(parkedRemote.service.active)
        assertFalse(parkedRemote.service.wakeLock)

        // 本机 Debian 活跃对话：保活 + 持有 WakeLock
        val localBusy =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            ConversationStatus(
                                key = "local/s1",
                                title = "本机",
                                backend = Backends.LOCAL,
                                active = true,
                                busy = true,
                            ),
                        ),
                    interactive = false,
                ),
            )
        assertTrue(localBusy.service.active)
        assertTrue(localBusy.service.wakeLock)

        // 在途 phone.call：保活 + 持有 WakeLock
        val phoneBusy =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            ConversationStatus(
                                key = "r-1/s2",
                                title = "远端调用手机",
                                backend = "r-1",
                                active = true,
                                busy = true,
                            ),
                        ),
                    phoneCallRunning = true,
                    interactive = false,
                ),
            )
        assertTrue(phoneBusy.service.active)
        assertTrue(phoneBusy.service.wakeLock)
    }

    @Test
    fun lockedScreenOffAgainDoesNotReenterGraceOrExtendExistingGrace() {
        var locked = false
        var wakeAcquireCount = 0
        var wakeReleaseCount = 0
        val transport = InMemoryHubTransport()
        val (runtime, host) =
            createHost(
                transport = transport,
                keyguardLocked = { locked },
                lockGraceMs = 10_000L,
                acquireWakeLock = {
                    wakeAcquireCount++
                    { wakeReleaseCount++ }
                },
            )

        val fg = Robolectric.buildActivity(Activity::class.java).create().start()
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        val remote =
            Conversation(
                store = runtime.conversations,
                cwd = "/w",
                sessionId = "s-remote",
                title = "远端",
                backend = "r-1",
            )
        runtime.conversations.park(remote)
        transport.clearCalls()

        // 1. 首次息屏进入 10s 宽限并到期释放
        locked = true
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        fg.stop()
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertEquals(1, wakeAcquireCount)

        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(10_000L))
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertEquals(1, wakeReleaseCount)
        transport.clearCalls()

        // 2. 锁屏通知亮屏后再次熄屏（全程未解锁）：绝不可重进 grace=true 或再次申请唤醒锁
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        host.flushSync()
        shadowOf(app.mainLooper).idle()

        assertEquals("已锁屏息屏态再次熄屏不得重申短锁", 1, wakeAcquireCount)
        assertTrue(
            "已锁屏息屏态再次熄屏不得发送 grace=true",
            transport.calls("away").none {
                it.params["grace"]?.jsonPrimitive?.booleanOrNull == true
            },
        )

        // 3. 解锁后再息屏，宽限第 6s 时锁屏闪亮再熄屏不得重置 10s 计时
        locked = false
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(true)
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        transport.clearCalls()

        locked = true
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertEquals(2, wakeAcquireCount)

        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(6_000L))
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertEquals("宽限期内锁屏再熄屏不得重申短锁", 2, wakeAcquireCount)

        // 再推进 4s（累计 10s）应准时到期释放，而非被延长到 16s
        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(4_000L))
        host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertEquals("宽限期应按首次息屏准时到期释放", 2, wakeReleaseCount)
        assertEquals(
            false,
            transport.lastCall("away")?.params?.get("grace")?.jsonPrimitive?.booleanOrNull,
        )

        fg.destroy()
    }
}
