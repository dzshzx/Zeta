package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.joinThreadsNamed
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.thread
import kotlin.concurrent.withLock
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class AgentDisplayWakeTest {
    private var now = 10_000L
    private val slept = ArrayList<Long>()
    private val main = ImmediateMainThread()
    private val gate = ControlGate()
    private val lock = ReentrantLock()
    private var busy = false
    private var screenGoneCount = 0
    private var changedCount = 0
    private var beforeCreateAction: () -> Unit = {}
    private var createDisplayAction: () -> AgentDisplay = { FakeAgentDisplay() }

    private fun newSlot(
        idleSleepMs: Long = 10_000L,
        slotLock: ReentrantLock = lock,
        slotGate: ControlGate = gate,
        slotBusy: () -> Boolean = { busy },
        beforeCreate: () -> Unit = { beforeCreateAction() },
        onScreenGone: () -> Unit = { screenGoneCount++ },
        onChanged: () -> Unit = { changedCount++ },
        createDisplay: () -> AgentDisplay = { createDisplayAction() },
    ): AgentDisplaySlot {
        val guard = AudioFocusGuard(FakePhone(), FakeAudioStore(), user = 0)
        return AgentDisplaySlot(
            context = testContext(),
            lock = slotLock,
            gate = slotGate,
            beforeCreate = beforeCreate,
            onScreenGone = onScreenGone,
            muteApps = {},
            busy = slotBusy,
            onChanged = onChanged,
            main = main,
            clock = { now },
            sleep = { slept += it },
            createDisplay = createDisplay,
            audioProvider = { guard },
            idleSleepMsProvider = { idleSleepMs },
        )
    }

    @Test
    fun awakeScreenIsLeftAloneAndSaysNothing() {
        val slot = newSlot()
        val display = FakeAgentDisplay(asleep = false)
        assertNull(slot.wakeIfAsleep(display) { "没了" })
        assertEquals(0, display.wakeCalls)
        assertTrue(slept.isEmpty())
        assertTrue(slot.takeWokeNote().isEmpty())
    }

    @Test
    fun sleepingScreenIsWokenAndTheNextObservationSaysSoOnce() {
        val slot = newSlot()
        val display = FakeAgentDisplay(asleep = true, wakeResult = true)
        assertNull(slot.wakeIfAsleep(display) { "没了" })
        assertEquals(1, display.wakeCalls)
        assertFalse(display.asleep.value)
        assertEquals(listOf(40L), slept)
        assertEquals(listOf(AgentDisplaySlot.WOKE_NOTE), slot.takeWokeNote())
        assertTrue("说过一次就不再说", slot.takeWokeNote().isEmpty())
    }

    @Test
    fun sleepAndWakeUpdateReactiveAgentDisplayAsleepStateAndNotify() {
        val display = FakeAgentDisplay(asleep = false)
        val slot = newSlot(createDisplay = { display })
        val ensured = slot.ensure { "没了" }
        assertSame(display, ensured)
        assertFalse("新建醒着屏幕后 agentDisplayAsleep 应为 false", slot.agentDisplayAsleep)
        val changesBeforeSleep = changedCount

        display.sleep()
        assertTrue("sleep() 后 onAsleep 应实时置 agentDisplayAsleep = true", slot.agentDisplayAsleep)
        assertTrue("sleep() 后应触发 onChanged", changedCount > changesBeforeSleep)
        val changesBeforeWake = changedCount

        assertTrue(display.wake())
        assertFalse("wake() 后 onAwake 应实时置 agentDisplayAsleep = false", slot.agentDisplayAsleep)
        assertTrue("wake() 后应触发 onChanged", changedCount > changesBeforeWake)
    }

    @Test
    fun failedWakeExplainsWhy() {
        val slot = newSlot()
        val stillAlive =
            FakeAgentDisplay(asleep = true, wakeResult = false, dieOnFailedWake = false)
        assertEquals(
            "后台屏幕在休眠，没能唤醒。可以再试一次，或者用 open_app 重新打开应用",
            slot.wakeIfAsleep(stillAlive) { "没了" },
        )
        val died = FakeAgentDisplay(asleep = true, wakeResult = false, dieOnFailedWake = true)
        assertEquals(
            "屏已经没了时用调用方的说明",
            "没了",
            slot.wakeIfAsleep(died) { "没了" },
        )
        assertTrue("没唤醒就不说唤醒了", slot.takeWokeNote().isEmpty())
    }

    @Test
    fun idleTimerSleepsScreenOnlyWhenStillIdleAndNotBusy() {
        val display = FakeAgentDisplay(displayId = 11)
        createDisplayAction = { display }
        val slot = newSlot(idleSleepMs = 10_000L)
        lock.withLock { slot.ensure { "没了" } }
        slot.lastUse = now

        slot.onTurnEnded()
        assertEquals(1, main.delayed.size)
        assertEquals(10_000L, main.delayed.single().delayMs)

        now += 5_000L
        main.runAllDelayed()
        assertEquals(0, display.sleepCalls)
        assertFalse(display.asleep.value)

        slot.onTurnEnded()
        busy = true
        now += 10_000L
        main.runAllDelayed()
        joinThreadsNamed("zeta-phone-idle")
        assertEquals(0, display.sleepCalls)

        busy = false
        slot.onTurnEnded()
        main.runAllDelayed()
        joinThreadsNamed("zeta-phone-idle")
        assertEquals(1, display.sleepCalls)
        assertTrue(display.asleep.value)

        lock.withLock { assertSame(display, slot.ensure { "没了" }) }
        assertEquals(1, display.wakeCalls)
        assertFalse(display.asleep.value)
        assertEquals(listOf(AgentDisplaySlot.WOKE_NOTE), slot.takeWokeNote())
    }

    @Test
    fun callFinishingAfterTheTurnOnlyPostponesTheSleep() {
        val display = FakeAgentDisplay(displayId = 12)
        createDisplayAction = { display }
        val slot = newSlot(idleSleepMs = 10_000L)
        lock.withLock { slot.ensure { "没了" } }

        // 用户点了停止：这一轮先结束，手上的调用 4 秒后才做完
        slot.onTurnEnded()
        now += 4_000L
        slot.lastUse = now
        now += 6_000L
        main.runAllDelayed()
        joinThreadsNamed("zeta-phone-idle")
        assertEquals("从调用做完算起才过 6 秒", 0, display.sleepCalls)
        assertEquals("还要再看一次", listOf(4_000L), main.delayed.map { it.delayMs })

        now += 4_000L
        main.runAllDelayed()
        joinThreadsNamed("zeta-phone-idle")
        assertEquals(1, display.sleepCalls)
    }

    @Test
    fun idleCheckComesBackWhileBusyAndSleepsOnceDone() {
        val display = FakeAgentDisplay(displayId = 13)
        createDisplayAction = { display }
        val slot = newSlot(idleSleepMs = 10_000L)
        lock.withLock { slot.ensure { "没了" } }
        slot.lastUse = now

        slot.onTurnEnded()
        busy = true
        repeat(2) {
            now += 10_000L
            main.runAllDelayed()
            assertEquals("还忙着：没睡，过一阵再看", 0, display.sleepCalls)
            assertEquals(listOf(10_000L), main.delayed.map { it.delayMs })
        }

        busy = false
        now += 10_000L
        main.runAllDelayed()
        joinThreadsNamed("zeta-phone-idle")
        assertTrue("忙完以后没有新一轮也睡下", display.asleep.value)
        assertTrue("睡下就不再看", main.delayed.isEmpty())
    }

    @Test
    fun idleCheckStopsOnceTheScreenIsReleased() {
        createDisplayAction = { FakeAgentDisplay(displayId = 14) }
        val slot = newSlot()
        lock.withLock { slot.ensure { "没了" } }
        busy = true
        slot.onTurnEnded()
        assertEquals(1, main.delayed.size)
        lock.withLock { slot.release() }
        main.runAllDelayed()
        assertTrue(main.delayed.isEmpty())
    }

    @Test
    fun sleepIfIdleSkipsBusyAndSleepsIdleDisplay() {
        val display = FakeAgentDisplay(displayId = 12)
        createDisplayAction = { display }
        val slot = newSlot()
        lock.withLock { slot.ensure { "没了" } }

        busy = true
        slot.sleepIfIdle()
        joinThreadsNamed("zeta-phone-screenoff")
        assertEquals(0, display.sleepCalls)

        busy = false
        slot.sleepIfIdle()
        joinThreadsNamed("zeta-phone-screenoff")
        assertEquals(1, display.sleepCalls)
        assertTrue(display.asleep.value)
    }

    @Test
    fun overLimitEvictionReleasesOldIdleSlotWithoutBreakingNewSlot() {
        val victimDisplay = FakeAgentDisplay(displayId = 21)
        val freshDisplay = FakeAgentDisplay(displayId = 22)
        val victimLock = ReentrantLock()
        val victimSlot = newSlot(slotLock = victimLock, createDisplay = { victimDisplay })
        victimLock.withLock { victimSlot.ensure { "没了" } }
        victimSlot.lastUse = 1_000L

        val victimGone = CountDownLatch(1)
        val newLock = ReentrantLock()
        val newSlot =
            newSlot(
                slotLock = newLock,
                beforeCreate = {
                    val toEvict =
                        ScreenRoom.toFree(
                            others = listOf(victimSlot),
                            max = 1,
                            busy = { it.busy() },
                            watching = null,
                            lastUse = { it.lastUse },
                        )
                    toEvict.forEach {
                        it.releaseAsync()
                        joinThreadsNamed("zeta-phone-release")
                        victimGone.countDown()
                    }
                },
                createDisplay = { freshDisplay },
            )
        val created = newLock.withLock { newSlot.ensure { "没了" } }
        assertTrue(victimGone.await(5, TimeUnit.SECONDS))
        assertSame(freshDisplay, created)
        assertNull("旧闲置槽位已被腾出", victimSlot.current)
        assertEquals(1, victimDisplay.closeCalls)
        assertFalse(victimDisplay.alive)
        assertSame(freshDisplay, newSlot.current)
        assertTrue(freshDisplay.alive)
    }

    @Test
    fun unexpectedCrashClearsUiAndSwitchesControllingToPaused() {
        val display = FakeAgentDisplay(displayId = 31)
        createDisplayAction = { display }
        val slot = newSlot()
        lock.withLock { slot.ensure { "没了" } }
        slot.opened(display, "设置")
        gate.set(pause = false, control = true)
        assertEquals("设置", slot.agentDisplayApp)
        assertTrue(gate.userControlling)

        display.crash()

        assertNull(slot.current)
        assertNull(slot.displayOnUi)
        assertNull(slot.agentDisplayApp)
        assertFalse("失屏后退出接管", gate.userControlling)
        assertTrue("失屏后改为暂停等用户确认", gate.paused)
        assertEquals(1, screenGoneCount)
    }

    @Test
    fun detachSleepsAndRunsAlsoUnlessAlreadyDestroyed() {
        val display = FakeAgentDisplay(displayId = 41)
        createDisplayAction = { display }
        val slot = newSlot()
        lock.withLock { slot.ensure { "没了" } }

        val detached = CountDownLatch(1)
        slot.detach { detached.countDown() }
        assertTrue(detached.await(5, TimeUnit.SECONDS))
        assertEquals(1, display.sleepCalls)
        assertTrue(display.asleep.value)

        val destroyed = CountDownLatch(1)
        slot.destroy { destroyed.countDown() }
        assertTrue(destroyed.await(5, TimeUnit.SECONDS))
        assertEquals(1, display.closeCalls)
        assertNull(slot.current)

        val alsoAfterDestroy = AtomicBoolean(false)
        slot.detach { alsoAfterDestroy.set(true) }
        joinThreadsNamed("zeta-phone-detach")
        assertFalse("destroy 后 detach 不再执行 also", alsoAfterDestroy.get())

        val err =
            assertThrows(IllegalStateException::class.java) {
                lock.withLock { slot.ensure { "没了" } }
            }
        assertEquals("这个会话已经结束", err.message)
    }

    @Test
    fun destroyRacingWithCreateClosesNewlyCreatedDisplay() {
        val enteredFactory = CountDownLatch(1)
        val allowFinish = CountDownLatch(1)
        val createdDisplays = AtomicInteger(0)
        var createdDisplay: FakeAgentDisplay? = null

        val slot =
            newSlot(
                createDisplay = {
                    createdDisplays.incrementAndGet()
                    enteredFactory.countDown()
                    assertTrue(allowFinish.await(5, TimeUnit.SECONDS))
                    FakeAgentDisplay(displayId = 51).also { createdDisplay = it }
                },
            )

        var ensureError: Throwable? = null
        val creator =
            thread(name = "test-slot-create") {
                lock.withLock {
                    ensureError = runCatching { slot.ensure { "没了" } }.exceptionOrNull()
                }
            }
        assertTrue(enteredFactory.await(5, TimeUnit.SECONDS))

        val destroyDone = CountDownLatch(1)
        slot.destroy { destroyDone.countDown() }
        allowFinish.countDown()

        creator.join(5_000)
        assertTrue(destroyDone.await(5, TimeUnit.SECONDS))
        assertEquals(1, createdDisplays.get())
        assertNotNull("destroy 竞态下 ensure 应报错", ensureError)
        assertEquals("这个会话已经结束", ensureError?.message)
        val created = requireNotNull(createdDisplay)
        assertEquals("竞态建出的屏必须立刻关闭不泄漏", 1, created.closeCalls)
        assertFalse(created.alive)
        assertNull(slot.current)
        assertNull(slot.displayOnUi)
    }
}
