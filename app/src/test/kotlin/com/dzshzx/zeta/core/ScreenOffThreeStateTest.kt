package com.dzshzx.zeta.core

import android.app.Activity
import android.app.Application
import android.app.KeyguardManager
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
                    lockGraceMs = lockGraceMs,
                    acquireLockGraceWakeLock = acquireWakeLock,
                )
                .also(hosts::add)
        host.start()
        return runtime to host
    }

    @Test
    fun lockedDisplayOnNeverOverwritesSilentOrWakesAgentService() {
        val transport = InMemoryHubTransport()
        val (runtime, host) = createHost(transport = transport)

        val fg = Robolectric.buildActivity(Activity::class.java).create().start()
        flushMain(host)

        setKeyguardLocked(true)
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        fg.stop()
        flushMain(host)

        while (shadowOf(app).nextStartedService != null) {}
        transport.clearCalls()

        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        val lockActivity = Robolectric.buildActivity(Activity::class.java).create().start()
        flushMain(host)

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

        setKeyguardLocked(false)
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        flushMain(host)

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
        var wakeAcquireCount = 0
        var wakeReleaseCount = 0
        val transport = InMemoryHubTransport()
        val (runtime, host) =
            createHost(
                transport = transport,
                lockGraceMs = 10_000L,
                acquireWakeLock = {
                    wakeAcquireCount++
                    { wakeReleaseCount++ }
                },
            )

        val fg = Robolectric.buildActivity(Activity::class.java).create().start()
        flushMain(host)
        transport.clearCalls()

        val remote =
            Conversation(
                store = runtime.conversations,
                cwd = "/w",
                sessionId = "s-remote",
                title = "远端",
                backend = "r-1",
            )
        runtime.conversations.park(remote)

        setKeyguardLocked(true)
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        fg.stop()
        flushMain(host)

        assertEquals("有远端连接时应申请一次 12s 短锁", 1, wakeAcquireCount)
        assertEquals("宽限期内短锁尚未释放", 0, wakeReleaseCount)
        val atT0 = transport.lastCall("away")
        assertEquals(true, atT0?.params?.get("silent")?.jsonPrimitive?.booleanOrNull)
        assertEquals(true, atT0?.params?.get("grace")?.jsonPrimitive?.booleanOrNull)

        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(10_000L))
        flushMain(host)

        val atT10 = transport.lastCall("away")
        assertEquals(true, atT10?.params?.get("away")?.jsonPrimitive?.booleanOrNull)
        assertEquals(true, atT10?.params?.get("silent")?.jsonPrimitive?.booleanOrNull)
        assertEquals(false, atT10?.params?.get("grace")?.jsonPrimitive?.booleanOrNull)
        assertEquals("满 10s 断连后应立即释放短锁", 1, wakeReleaseCount)

        fg.destroy()
    }

    /**
     * 宽限期过后解锁回到 Zeta：界面恢复时锁屏还报着上锁、`ACTION_USER_PRESENT` 也不来（HyperOS 冻结过的应用收不到），主屏界面 onResume
     * 也得退出静默，否则中枢不订阅会话列表、侧栏只剩当前对话有状态。
     */
    @Test
    fun resumeWhileKeyguardStillReportedLockedRestoresPresenceWithoutUserPresent() {
        val transport = InMemoryHubTransport()
        val (runtime, host) = createHost(transport = transport, lockGraceMs = 10_000L)

        val fg = Robolectric.buildActivity(Activity::class.java).create().start().resume()
        flushMain(host)
        runtime.conversations.park(
            Conversation(
                store = runtime.conversations,
                cwd = "/w",
                sessionId = "s-remote-resume",
                title = "远端",
                backend = "r-1",
            ),
        )

        setKeyguardLocked(true)
        setScreenInteractive(false, Intent.ACTION_SCREEN_OFF)
        fg.pause().stop()
        flushMain(host)
        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(10_000L))
        flushMain(host)
        val afterGrace = transport.lastCall("away")
        assertEquals(true, afterGrace?.params?.get("silent")?.jsonPrimitive?.booleanOrNull)
        assertEquals(false, afterGrace?.params?.get("grace")?.jsonPrimitive?.booleanOrNull)
        transport.clearCalls()

        setScreenInteractive(true, Intent.ACTION_SCREEN_ON)
        fg.restart()
        flushMain(host)
        assertTrue(
            "界面只 onStart、锁屏仍在时不得报 silent=false",
            transport.calls("away").none {
                it.params["silent"]?.jsonPrimitive?.booleanOrNull == false
            },
        )
        fg.resume()
        flushMain(host)

        val afterResume = transport.lastCall("away")
        assertEquals(false, afterResume?.params?.get("away")?.jsonPrimitive?.booleanOrNull)
        assertEquals(false, afterResume?.params?.get("silent")?.jsonPrimitive?.booleanOrNull)
        assertEquals(false, afterResume?.params?.get("grace")?.jsonPrimitive?.booleanOrNull)
        assertTrue(runtime.conversations.foreground)

        Robolectric.buildActivity(Activity::class.java).create().start().stop().destroy()
        flushMain(host)
        assertEquals(
            false,
            transport.lastCall("away")?.params?.get("silent")?.jsonPrimitive?.booleanOrNull,
        )
        assertTrue(runtime.conversations.foreground)
        fg.pause().stop().destroy()
    }

    /** 冻结过收不到 ACTION_USER_PRESENT、解锁后又没打开 Zeta：无障碍报窗口切换时也得退出静默，但仍算离开。 */
    @Test
    fun windowChangeAfterMissedUserPresentLeavesSilentWithoutForeground() {
        val transport = InMemoryHubTransport()
        val (runtime, host) = createHost(transport = transport)
        setKeyguardLocked(true)
        setScreenInteractive(false, Intent.ACTION_SCREEN_OFF)
        setScreenInteractive(true, Intent.ACTION_SCREEN_ON)
        flushMain(host)
        assertEquals(
            true,
            transport.lastCall("away")?.params?.get("silent")?.jsonPrimitive?.booleanOrNull,
        )

        setKeyguardLocked(false)
        ScreenLock.onWindowChanged()
        flushMain(host)
        val unlocked = transport.lastCall("away")
        assertEquals(true, unlocked?.params?.get("away")?.jsonPrimitive?.booleanOrNull)
        assertEquals(false, unlocked?.params?.get("silent")?.jsonPrimitive?.booleanOrNull)
        assertFalse(runtime.conversations.foreground)
    }

    @Test
    fun lockGraceCancelledOnEarlyUnlockAndSkippedWithoutRemote() {
        var wakeAcquireCount = 0
        var wakeReleaseCount = 0
        val transport = InMemoryHubTransport()
        val (runtime, host) =
            createHost(
                transport = transport,
                lockGraceMs = 10_000L,
                acquireWakeLock = {
                    wakeAcquireCount++
                    { wakeReleaseCount++ }
                },
            )

        val fg = Robolectric.buildActivity(Activity::class.java).create().start()
        flushMain(host)
        transport.clearCalls()

        setKeyguardLocked(true)
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        flushMain(host)
        assertEquals("无远端连接时不应申请短锁", 0, wakeAcquireCount)
        assertEquals(
            false,
            transport.lastCall("away")?.params?.get("grace")?.jsonPrimitive?.booleanOrNull,
        )

        setKeyguardLocked(false)
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(true)
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        flushMain(host)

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

        setKeyguardLocked(true)
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        flushMain(host)
        assertEquals(1, wakeAcquireCount)
        assertEquals(0, wakeReleaseCount)

        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(3_000L))
        setKeyguardLocked(false)
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(true)
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        flushMain(host)
        assertEquals("10s 内解锁应立刻释放短锁", 1, wakeReleaseCount)

        transport.clearCalls()
        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(10_000L))
        flushMain(host)
        assertTrue(
            "宽限计时器被取消后满 10s 不得再发延迟断连",
            transport.calls("away").isEmpty(),
        )

        fg.stop().destroy()
    }

    @Test
    fun reducerPreservesItemsClearsBusyOnParkedAndResetsBlankToIdle() {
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

        val remoteBusy =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            ConversationStatus(
                                key = "r-1/s1",
                                title = "远端对话",
                                backend = "r-1",
                                active = true,
                                busy = true,
                            ),
                        ),
                    interactive = false,
                ),
            )
        assertTrue(remoteBusy.service.active)
        assertFalse(remoteBusy.service.wakeLock)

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

    private fun flushMain(host: HubHost) {
        shadowOf(app.mainLooper).idle()
        host.flushSync()
        shadowOf(app.mainLooper).idle()
    }

    private fun setKeyguardLocked(locked: Boolean) {
        shadowOf(app.getSystemService(KeyguardManager::class.java)).setKeyguardLocked(locked)
    }

    private fun setScreenInteractive(interactive: Boolean, action: String) {
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(interactive)
        app.sendBroadcast(Intent(action))
    }

    @Test
    fun lockedScreenOffAgainDoesNotReenterGraceOrExtendExistingGrace() {
        var wakeAcquireCount = 0
        var wakeReleaseCount = 0
        val transport = InMemoryHubTransport()
        val (runtime, host) =
            createHost(
                transport = transport,
                lockGraceMs = 10_000L,
                acquireWakeLock = {
                    wakeAcquireCount++
                    { wakeReleaseCount++ }
                },
            )

        val fg = Robolectric.buildActivity(Activity::class.java).create().start()
        flushMain(host)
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

        setKeyguardLocked(true)
        setScreenInteractive(false, Intent.ACTION_SCREEN_OFF)
        fg.stop()
        flushMain(host)
        assertEquals(1, wakeAcquireCount)

        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(10_000L))
        flushMain(host)
        assertEquals(1, wakeReleaseCount)
        transport.clearCalls()

        setScreenInteractive(true, Intent.ACTION_SCREEN_ON)
        setScreenInteractive(false, Intent.ACTION_SCREEN_OFF)
        flushMain(host)

        assertEquals("已锁屏息屏态再次熄屏不得重申短锁", 1, wakeAcquireCount)
        assertTrue(
            "已锁屏息屏态再次熄屏不得发送 grace=true",
            transport.calls("away").none {
                it.params["grace"]?.jsonPrimitive?.booleanOrNull == true
            },
        )

        setKeyguardLocked(false)
        setScreenInteractive(true, Intent.ACTION_USER_PRESENT)
        flushMain(host)
        transport.clearCalls()

        setKeyguardLocked(true)
        setScreenInteractive(false, Intent.ACTION_SCREEN_OFF)
        flushMain(host)
        assertEquals(2, wakeAcquireCount)

        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(6_000L))
        setScreenInteractive(true, Intent.ACTION_SCREEN_ON)
        setScreenInteractive(false, Intent.ACTION_SCREEN_OFF)
        flushMain(host)
        assertEquals("宽限期内锁屏再熄屏不得重申短锁", 2, wakeAcquireCount)

        shadowOf(app.mainLooper).idleFor(Duration.ofMillis(4_000L))
        flushMain(host)
        assertEquals("宽限期应按首次息屏准时到期释放", 2, wakeReleaseCount)
        assertEquals(
            false,
            transport.lastCall("away")?.params?.get("grace")?.jsonPrimitive?.booleanOrNull,
        )

        fg.destroy()
    }
}
