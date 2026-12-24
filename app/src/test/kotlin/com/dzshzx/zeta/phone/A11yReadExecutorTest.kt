package com.dzshzx.zeta.phone

import java.util.Collections
import java.util.IdentityHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.CyclicBarrier
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class A11yReadExecutorTest {
    private fun sampleSnapshot(label: String): ScreenSnapshot =
        ScreenSnapshot(
            found =
                listOf(
                    PhoneTools.Seen(
                        node = null,
                        centerX = 100,
                        centerY = 200,
                        label = label,
                    ),
                ),
            lines = listOf("[0] 按钮 \"$label\" 可点"),
            packageName = "com.example.app",
            topApp = "com.example.app",
            imeShown = false,
            typingPassword = false,
        )

    @Test
    fun fiveSecondBlockTimesOutAround700msAndDiscardsLateResult() {
        val executor = A11yReadExecutor()
        val entered = CountDownLatch(1)
        val releaseBlock = CountDownLatch(1)
        val lateProduced = AtomicBoolean(false)
        val lateSnapshot = sampleSnapshot("迟到结果")

        val testStartNs = System.nanoTime()
        try {
            val startNs = System.nanoTime()
            val outcome =
                executor.execute(displayId = 0) {
                    entered.countDown()
                    releaseBlock.await(5, TimeUnit.SECONDS)
                    lateProduced.set(true)
                    lateSnapshot
                }
            val elapsedMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - startNs)
            println("[A11yReadExecutorTest] 5s block timeout elapsedMs=$elapsedMs")

            assertEquals(A11yReadOutcome.TimedOut, outcome)
            assertTrue("工作线程应已进入阻塞调用", entered.await(500, TimeUnit.MILLISECONDS))
            assertTrue("超时应在 ~700ms 附近，实际 ${elapsedMs}ms", elapsedMs in 600L..1_400L)
            assertFalse("超时返回时后台任务尚未完成", lateProduced.get())
            assertTrue("超时后卡死屏应仍处于单飞在途态", executor.isInFlight(0))
        } finally {
            releaseBlock.countDown()
            assertTrue("后台阻塞任务应快速收尾不泄漏", executor.awaitInFlightForTest(0, 2_000L))
        }

        val totalMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - testStartNs)
        assertTrue("后台迟到结果仅在后台产生且已收尾", lateProduced.get())
        assertFalse("收尾后不应残留 inFlight", executor.isInFlight(0))
        assertTrue("整个超时用例应在 <2s 内完成，实际 ${totalMs}ms", totalMs < 2_000L)
    }

    @Test
    fun secondRequestAt2800msFastFailsZeroMsWithoutSecondWorkerThread() {
        val nowMs = AtomicLong(0L)
        val executor =
            A11yReadExecutor(
                clockMs = { nowMs.get() },
                defaultTimeoutMs = 80L,
                cooldownMs = A11yReadExecutor.COOLDOWN_MS,
            )
        val entered = CountDownLatch(1)
        val releaseBlock = CountDownLatch(1)
        val invocations = AtomicInteger(0)
        val threadsUsed = Collections.synchronizedSet(HashSet<Thread>())

        try {
            nowMs.set(700L)
            val first =
                executor.execute(displayId = 0) {
                    invocations.incrementAndGet()
                    threadsUsed += Thread.currentThread()
                    entered.countDown()
                    releaseBlock.await(5, TimeUnit.SECONDS)
                    "stale"
                }
            assertEquals(A11yReadOutcome.TimedOut, first)
            assertTrue(entered.await(500, TimeUnit.MILLISECONDS))
            assertTrue(executor.isInFlight(0))

            // 模拟 t=2800ms：已超过初始 700+1500=2200ms 冷却，但第 1 条 5s 阻塞仍在途
            nowMs.set(2_800L)
            val startNs = System.nanoTime()
            val second =
                executor.execute(displayId = 0) {
                    invocations.incrementAndGet()
                    threadsUsed += Thread.currentThread()
                    "must-not-run"
                }
            val elapsedMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - startNs)
            println("[A11yReadExecutorTest] t=2800ms single-flight fast-fail elapsedMs=$elapsedMs")

            assertEquals(A11yReadOutcome.SkippedInFlight, second)
            assertTrue("单飞快败应 <15ms，实际 ${elapsedMs}ms", elapsedMs < 15L)
            assertEquals("同屏绝不得派发第 2 次任务", 1, invocations.get())
            assertEquals("同屏绝不得占用第 2 条工作线程", 1, threadsUsed.size)
        } finally {
            releaseBlock.countDown()
            assertTrue(executor.awaitInFlightForTest(0, 2_000L))
        }
    }

    @Test
    fun otherDisplaySucceedsFastWhileOneDisplayIsBlocked() {
        val executor = A11yReadExecutor(defaultTimeoutMs = 80L)
        // 预热池内工作线程，避免首次 OS 建线程抖动干扰并发延迟测量
        assertEquals(A11yReadOutcome.Success("warm"), executor.execute(displayId = 99) { "warm" })

        val entered = CountDownLatch(1)
        val releaseBlock = CountDownLatch(1)
        val blockedThread = AtomicReference<Thread?>()
        val otherThread = AtomicReference<Thread?>()
        val expectedSnapshot = sampleSnapshot("健康虚拟屏")

        try {
            val first =
                executor.execute(displayId = 0) {
                    blockedThread.set(Thread.currentThread())
                    entered.countDown()
                    releaseBlock.await(5, TimeUnit.SECONDS)
                    "hung"
                }
            assertEquals(A11yReadOutcome.TimedOut, first)
            assertTrue(entered.await(500, TimeUnit.MILLISECONDS))

            val startNs = System.nanoTime()
            val otherResult =
                executor.readSnapshot(displayId = 2) {
                    otherThread.set(Thread.currentThread())
                    expectedSnapshot
                }
            val elapsedMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - startNs)
            println("[A11yReadExecutorTest] healthy other display elapsedMs=$elapsedMs")

            assertTrue("另一屏幕应正常返回 Ready，实际 $otherResult", otherResult is SnapshotResult.Ready)
            assertSame(expectedSnapshot, (otherResult as SnapshotResult.Ready).snapshot)
            assertTrue("另一屏幕应在低延迟内返回（目标 <10ms，放宽抖动上限 50ms），实际 ${elapsedMs}ms", elapsedMs < 50L)
            assertTrue(
                "另一屏幕应使用池中其他空闲工作线程",
                otherThread.get() != null && otherThread.get() !== blockedThread.get(),
            )
        } finally {
            releaseBlock.countDown()
            assertTrue(executor.awaitInFlightForTest(0, 2_000L))
        }
    }

    @Test
    fun cooldownFastFailsFor1500msAfterCompletionThenRecovers() {
        val nowMs = AtomicLong(1_000L)
        val executor =
            A11yReadExecutor(
                clockMs = { nowMs.get() },
                defaultTimeoutMs = 50L,
                cooldownMs = A11yReadExecutor.COOLDOWN_MS,
            )
        val entered = CountDownLatch(1)
        val releaseBlock = CountDownLatch(1)
        val invocations = AtomicInteger(0)

        try {
            val timedOut =
                executor.execute(displayId = 0) {
                    invocations.incrementAndGet()
                    entered.countDown()
                    releaseBlock.await(5, TimeUnit.SECONDS)
                    "late"
                }
            assertEquals(A11yReadOutcome.TimedOut, timedOut)
            assertTrue(entered.await(500, TimeUnit.MILLISECONDS))

            // 阻塞任务在 t=5000ms 才真正结束，应从此刻重新计算 1500ms 冷却（至 t=6500ms）
            nowMs.set(5_000L)
        } finally {
            releaseBlock.countDown()
        }
        assertTrue(executor.awaitInFlightForTest(0, 2_000L))
        assertEquals(1_500L, executor.remainingCooldownMs(0))

        // 冷却期内 0ms 快败，不执行 block
        assertEquals(
            A11yReadOutcome.SkippedCooldown,
            executor.execute(displayId = 0) {
                invocations.incrementAndGet()
                "skip-1"
            },
        )
        nowMs.set(6_499L)
        assertEquals(1L, executor.remainingCooldownMs(0))
        assertEquals(
            A11yReadOutcome.SkippedCooldown,
            executor.execute(displayId = 0) {
                invocations.incrementAndGet()
                "skip-2"
            },
        )
        assertEquals("冷却期内不得再触发任何读任务", 1, invocations.get())

        // 到达 1500ms 边界（t=6500ms）后立即恢复，且正常完成后不进入冷却
        nowMs.set(6_500L)
        assertEquals(0L, executor.remainingCooldownMs(0))
        assertEquals(
            A11yReadOutcome.Success("recovered"),
            executor.execute(displayId = 0) {
                invocations.incrementAndGet()
                "recovered"
            },
        )
        assertEquals(2, invocations.get())
        assertEquals(0L, executor.remainingCooldownMs(0))
        assertEquals(
            A11yReadOutcome.Success("second-ok"),
            executor.execute(displayId = 0) { "second-ok" },
        )
    }

    @Test
    fun onPackageChangedClearsCooldownImmediatelyWithoutBreakingInFlightSingleFlight() {
        val nowMs = AtomicLong(10_000L)
        val executor =
            A11yReadExecutor(
                clockMs = { nowMs.get() },
                defaultTimeoutMs = 50L,
                cooldownMs = A11yReadExecutor.COOLDOWN_MS,
            )

        // 场景 A：阻塞结束后处于冷却期，切包立即清零（且按 displayId 隔离）
        val releaseA = CountDownLatch(1)
        try {
            assertEquals(
                A11yReadOutcome.TimedOut,
                executor.execute(displayId = 0) {
                    releaseA.await(5, TimeUnit.SECONDS)
                    "late-a"
                },
            )
            nowMs.set(12_000L)
        } finally {
            releaseA.countDown()
        }
        assertTrue(executor.awaitInFlightForTest(0, 2_000L))

        nowMs.set(12_100L)
        assertEquals(A11yReadOutcome.SkippedCooldown, executor.execute(displayId = 0) { "nope" })
        // 另一块屏切包不影响 display 0 的冷却
        executor.onPackageChanged(displayId = 2)
        assertEquals(A11yReadOutcome.SkippedCooldown, executor.execute(displayId = 0) { "nope" })

        // display 0 切包即刻清零冷却
        executor.onPackageChanged(displayId = 0)
        assertEquals(0L, executor.remainingCooldownMs(0))
        assertEquals(A11yReadOutcome.Success("fresh"), executor.execute(displayId = 0) { "fresh" })

        // 场景 B：任务仍在 inFlight 时切包，绝不破坏单飞保护；旧任务结束后也不向新包施加过期冷却
        val enteredB = CountDownLatch(1)
        val releaseB = CountDownLatch(1)
        val invocationsB = AtomicInteger(0)
        try {
            nowMs.set(20_000L)
            assertEquals(
                A11yReadOutcome.TimedOut,
                executor.execute(displayId = 0) {
                    invocationsB.incrementAndGet()
                    enteredB.countDown()
                    releaseB.await(5, TimeUnit.SECONDS)
                    "late-b"
                },
            )
            assertTrue(enteredB.await(500, TimeUnit.MILLISECONDS))

            nowMs.set(20_200L)
            executor.onPackageChanged(displayId = 0)
            assertEquals(0L, executor.remainingCooldownMs(0))
            assertTrue("切包不得清空仍在途的 inFlight", executor.isInFlight(0))
            assertEquals(
                A11yReadOutcome.SkippedInFlight,
                executor.execute(displayId = 0) {
                    invocationsB.incrementAndGet()
                    "must-not-run"
                },
            )
            assertEquals(1, invocationsB.get())
            nowMs.set(24_000L)
        } finally {
            releaseB.countDown()
        }
        assertTrue(executor.awaitInFlightForTest(0, 2_000L))
        assertEquals(0L, executor.remainingCooldownMs(0))
        assertEquals(
            A11yReadOutcome.Success("new-pkg-ok"),
            executor.execute(displayId = 0) { "new-pkg-ok" },
        )
    }

    @Test
    fun interruptDuringWaitReturnsCancelledWithin50msPreservingFlagAndNoDeadlock() {
        val executor = A11yReadExecutor(defaultTimeoutMs = A11yReadExecutor.DEFAULT_TIMEOUT_MS)
        val workerEntered = CountDownLatch(1)
        val releaseBlock = CountDownLatch(1)
        val callerOutcome = AtomicReference<A11yReadOutcome<String>?>()
        val callerInterruptPreserved = AtomicBoolean(false)
        val callerDone = CountDownLatch(1)

        val caller =
            thread(name = "test-a11y-caller") {
                try {
                    val outcome =
                        executor.execute(displayId = 0) {
                            workerEntered.countDown()
                            releaseBlock.await(5, TimeUnit.SECONDS)
                            "never-returned"
                        }
                    callerOutcome.set(outcome)
                    callerInterruptPreserved.set(Thread.currentThread().isInterrupted)
                } finally {
                    callerDone.countDown()
                }
            }

        try {
            assertTrue(workerEntered.await(500, TimeUnit.MILLISECONDS))
            val interruptStartNs = System.nanoTime()
            caller.interrupt()
            assertTrue("中断后应在极短时间内返回", callerDone.await(500, TimeUnit.MILLISECONDS))
            val elapsedMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - interruptStartNs)
            println("[A11yReadExecutorTest] interrupt cancel elapsedMs=$elapsedMs")

            assertEquals(A11yReadOutcome.Cancelled, callerOutcome.get())
            assertTrue("返回后必须恢复调用线程中断标志", callerInterruptPreserved.get())
            assertTrue("响应中断应 <50ms，实际 ${elapsedMs}ms", elapsedMs < 50L)
        } finally {
            releaseBlock.countDown()
            caller.join(2_000L)
            assertTrue(executor.awaitInFlightForTest(0, 2_000L))
        }

        // 中断取消不进入冷却、零死锁，后续请求立即可用
        assertEquals(0L, executor.remainingCooldownMs(0))
        assertEquals(
            A11yReadOutcome.Success("after-cancel"),
            executor.execute(displayId = 0) { "after-cancel" },
        )

        // 入口已中断时直接 0ms 返回 Cancelled，不派发任务且保留中断标志
        val preInterruptedInvoked = AtomicBoolean(false)
        try {
            Thread.currentThread().interrupt()
            val outcome =
                executor.execute(displayId = 0) {
                    preInterruptedInvoked.set(true)
                    "nope"
                }
            assertEquals(A11yReadOutcome.Cancelled, outcome)
            assertTrue("入口已中断时应保留中断标志", Thread.currentThread().isInterrupted)
            assertFalse("入口已中断时不得派发工作任务", preInterruptedInvoked.get())
        } finally {
            Thread.interrupted()
        }
    }

    @Test
    fun fixedThreeThreadDaemonPoolReusesThreadsWithoutDestroyingOrRecreating() {
        // 核验进程级共享池配置不变量
        val sharedPool = A11yReadExecutor.sharedPool
        assertEquals(A11yReadExecutor.WORKER_POOL_SIZE, sharedPool.corePoolSize)
        assertEquals(A11yReadExecutor.WORKER_POOL_SIZE, sharedPool.maximumPoolSize)
        assertFalse("核心线程绝不可开启空闲回收", sharedPool.allowsCoreThreadTimeOut())

        // 用独立固定 3 线程守护池从冷启动全流程验证线程数 ≤3 且遇异常不销毁重建
        val pool = A11yReadExecutor.createFixedWorkerPool(threadNamePrefix = "test-a11y-pool-")
        val executor = A11yReadExecutor(workerPool = pool)
        try {
            assertEquals(3, pool.corePoolSize)
            assertEquals(3, pool.maximumPoolSize)
            assertFalse(pool.allowsCoreThreadTimeOut())

            val initialThreads = Collections.newSetFromMap(IdentityHashMap<Thread, Boolean>())
            val initialLock = Any()
            val workerError = AtomicReference<Throwable?>()
            val barrier = CyclicBarrier(3)
            val workers =
                (0 until 3).map { d ->
                    thread(name = "test-parallel-display-$d") {
                        try {
                            val res =
                                executor.execute(displayId = d, timeoutMs = 2_000L) {
                                    synchronized(initialLock) {
                                        initialThreads += Thread.currentThread()
                                    }
                                    barrier.await(2, TimeUnit.SECONDS)
                                    d
                                }
                            assertEquals(A11yReadOutcome.Success(d), res)
                        } catch (t: Throwable) {
                            workerError.compareAndSet(null, t)
                        }
                    }
                }
            workers.forEach { it.join(3_000L) }
            workerError.get()?.let { throw it }

            assertEquals("3 路并行应正好创建 3 条守护线程", 3, initialThreads.size)
            assertEquals(3, pool.largestPoolSize)
            initialThreads.forEach { t ->
                assertTrue("工作线程必须为守护线程", t.isDaemon)
                assertTrue("工作线程必须保持存活", t.isAlive)
                assertTrue("线程名前缀应匹配", t.name.startsWith("test-a11y-pool-"))
            }

            // 连续 40 次调用（穿插抛异常与多屏切换）必须全部复用同一批 3 条线程实例
            val observedThreads = Collections.newSetFromMap(IdentityHashMap<Thread, Boolean>())
            repeat(40) { i ->
                val displayId = i % 6
                if (i % 7 == 0) {
                    var caught: IllegalStateException? = null
                    try {
                        executor.execute(displayId = displayId) {
                            observedThreads += Thread.currentThread()
                            throw IllegalStateException("boom-$i")
                        }
                    } catch (e: IllegalStateException) {
                        caught = e
                    }
                    assertEquals("boom-$i", caught?.message)
                } else {
                    val outcome =
                        executor.execute(displayId = displayId) {
                            observedThreads += Thread.currentThread()
                            i
                        }
                    assertEquals(A11yReadOutcome.Success(i), outcome)
                }
            }

            assertTrue("复用集合大小应 ≤3，实际 ${observedThreads.size}", observedThreads.size <= 3)
            assertTrue(
                "后续调用应全部复用初始 3 条线程实例，绝不销毁重建",
                observedThreads.all { it in initialThreads },
            )
            assertEquals(3, pool.largestPoolSize)
            initialThreads.forEach { t -> assertTrue("所有 3 条核心线程应始终存活", t.isAlive) }
        } finally {
            pool.shutdownNow()
        }
    }

    @Test
    fun readSnapshotMapsServiceOffReadyTimedOutAndNullableSuccess() {
        val nowMs = AtomicLong(1_000L)
        val executor =
            A11yReadExecutor(
                clockMs = { nowMs.get() },
                defaultTimeoutMs = 50L,
                cooldownMs = A11yReadExecutor.COOLDOWN_MS,
            )

        // 无障碍服务关闭时零派发直接返回 ServiceOff
        val readCalled = AtomicBoolean(false)
        assertEquals(
            SnapshotResult.ServiceOff,
            executor.readSnapshot(displayId = 0, serviceAvailable = false) {
                readCalled.set(true)
                sampleSnapshot("unused")
            },
        )
        assertFalse(readCalled.get())

        // read 返回 null 时映射为 ServiceOff
        assertEquals(SnapshotResult.ServiceOff, executor.readSnapshot(displayId = 0) { null })

        // execute 支持可空泛型 Success(null)
        val nullOutcome: A11yReadOutcome<String?> = executor.execute(displayId = 0) { null }
        assertEquals(A11yReadOutcome.Success(null), nullOutcome)
        assertNull(nullOutcome.valueOrNull())

        // 正常完成保留原 ScreenSnapshot 实例（Blocker-5）
        val snap = sampleSnapshot("登录")
        val ready = executor.readSnapshot(displayId = 0) { snap }
        assertTrue(ready is SnapshotResult.Ready)
        assertSame(snap, (ready as SnapshotResult.Ready).snapshot)

        // 超时、单飞与冷却均映射为 SnapshotResult.TimedOut 并携带轻量元数据
        val release = CountDownLatch(1)
        try {
            val timedOut =
                executor.readSnapshot(
                    displayId = 0,
                    imeShownOnTimeout = { true },
                    topPkgOnTimeout = { "com.example.hang" },
                ) {
                    release.await(5, TimeUnit.SECONDS)
                    sampleSnapshot("迟到")
                }
            assertEquals(
                SnapshotResult.TimedOut(imeShown = true, topPkg = "com.example.hang"),
                timedOut,
            )

            // 在途单飞快败同样映射为 TimedOut
            val inFlightOut =
                executor.readSnapshot(
                    displayId = 0,
                    imeShownOnTimeout = { false },
                    topPkgOnTimeout = { "com.example.hang" },
                ) {
                    sampleSnapshot("不该执行")
                }
            assertEquals(
                SnapshotResult.TimedOut(imeShown = false, topPkg = "com.example.hang"),
                inFlightOut,
            )
            nowMs.set(2_000L)
        } finally {
            release.countDown()
        }
        assertTrue(executor.awaitInFlightForTest(0, 2_000L))

        // 冷却快败同样映射为 TimedOut
        nowMs.set(2_500L)
        val cooldownOut =
            executor.readSnapshot(
                displayId = 0,
                imeShownOnTimeout = { true },
                topPkgOnTimeout = { "com.example.cooldown" },
            ) {
                sampleSnapshot("冷却中")
            }
        assertEquals(
            SnapshotResult.TimedOut(imeShown = true, topPkg = "com.example.cooldown"),
            cooldownOut,
        )
    }

    @Test
    fun queuedTaskAbandonedBeforeStartNeverInvokesBlock() {
        val pool =
            A11yReadExecutor.createFixedWorkerPool(
                poolSize = 1,
                threadNamePrefix = "test-a11y-sat-",
            )
        val nowMs = AtomicLong(1_000L)
        val executor =
            A11yReadExecutor(
                clockMs = { nowMs.get() },
                defaultTimeoutMs = 40L,
                cooldownMs = A11yReadExecutor.COOLDOWN_MS,
                workerPool = pool,
            )
        val firstEntered = CountDownLatch(1)
        val releaseFirst = CountDownLatch(1)
        val secondInvoked = AtomicBoolean(false)

        try {
            try {
                // 占满唯一工作线程
                assertEquals(
                    A11yReadOutcome.TimedOut,
                    executor.execute(displayId = 0) {
                        firstEntered.countDown()
                        releaseFirst.await(5, TimeUnit.SECONDS)
                        "first"
                    },
                )
                assertTrue(firstEntered.await(500, TimeUnit.MILLISECONDS))

                // display 1 任务在队列中等待超时后应直接放弃，释放线程后绝不补跑过期 block
                assertEquals(
                    A11yReadOutcome.TimedOut,
                    executor.execute(displayId = 1) {
                        secondInvoked.set(true)
                        "stale-queued"
                    },
                )
                assertFalse("尚未启动即超时的排队任务应立即清掉 inFlight", executor.isInFlight(1))
            } finally {
                releaseFirst.countDown()
                assertTrue(executor.awaitInFlightForTest(0, 2_000L))
            }

            // 用一次后续健康执行冲刷队列，确保已放弃的 display 1 任务确实未执行
            nowMs.set(5_000L)
            assertEquals(
                A11yReadOutcome.Success("probe"),
                executor.execute(displayId = 2) { "probe" },
            )
            assertFalse("队列中超时放弃的 block 绝不可事后补跑", secondInvoked.get())
        } finally {
            pool.shutdownNow()
        }
    }

    @Test
    fun concurrentHealthyReadsSerializeOnSingleWorkerWithoutSkippedInFlight() {
        val executor = A11yReadExecutor(defaultTimeoutMs = 700L)
        val firstEntered = CountDownLatch(1)
        val releaseFirst = CountDownLatch(1)
        val firstFinished = AtomicBoolean(false)
        val activeWorkers = AtomicInteger(0)
        val maxConcurrentWorkers = AtomicInteger(0)
        val secondSawFirstFinished = AtomicBoolean(false)
        val firstOutcome = AtomicReference<A11yReadOutcome<String>?>(null)
        val secondOutcome = AtomicReference<A11yReadOutcome<String>?>(null)

        val t1 =
            thread(name = "healthy-caller-1", isDaemon = true) {
                firstOutcome.set(
                    executor.execute(displayId = 0) {
                        val cur = activeWorkers.incrementAndGet()
                        maxConcurrentWorkers.accumulateAndGet(cur, ::maxOf)
                        try {
                            firstEntered.countDown()
                            releaseFirst.await(500, TimeUnit.MILLISECONDS)
                            "first-ok"
                        } finally {
                            firstFinished.set(true)
                            activeWorkers.decrementAndGet()
                        }
                    },
                )
            }
        assertTrue(firstEntered.await(500, TimeUnit.MILLISECONDS))

        val t2 =
            thread(name = "healthy-caller-2", isDaemon = true) {
                secondOutcome.set(
                    executor.execute(displayId = 0) {
                        val cur = activeWorkers.incrementAndGet()
                        maxConcurrentWorkers.accumulateAndGet(cur, ::maxOf)
                        try {
                            secondSawFirstFinished.set(firstFinished.get())
                            "second-ok"
                        } finally {
                            activeWorkers.decrementAndGet()
                        }
                    },
                )
            }
        Thread.sleep(25)
        releaseFirst.countDown()
        t1.join(1_000)
        t2.join(1_000)
        assertFalse(t1.isAlive)
        assertFalse(t2.isAlive)

        assertEquals(A11yReadOutcome.Success("first-ok"), firstOutcome.get())
        assertEquals(A11yReadOutcome.Success("second-ok"), secondOutcome.get())
        assertTrue("后继健康读必须在前序结束后才进入执行", secondSawFirstFinished.get())
        assertEquals("同屏并发健康短读同时最多占 1 条工作线程", 1, maxConcurrentWorkers.get())
    }

    @Test
    fun concurrentStuckReadsBothBoundAround700msOnSingleWorkerAndSpareOtherDisplay() {
        val executor = A11yReadExecutor(defaultTimeoutMs = 700L)
        val firstEntered = CountDownLatch(1)
        val releaseBlock = CountDownLatch(1)
        val threadsUsed = Collections.synchronizedSet(HashSet<Thread>())
        val firstOutcome = AtomicReference<A11yReadOutcome<String>?>(null)
        val secondOutcome = AtomicReference<A11yReadOutcome<String>?>(null)
        val firstElapsedMs = AtomicLong(0L)
        val secondElapsedMs = AtomicLong(0L)
        val secondInvoked = AtomicBoolean(false)

        try {
            val t1 =
                thread(name = "stuck-caller-1", isDaemon = true) {
                    val start = System.nanoTime()
                    firstOutcome.set(
                        executor.execute(displayId = 0) {
                            threadsUsed += Thread.currentThread()
                            firstEntered.countDown()
                            releaseBlock.await(5, TimeUnit.SECONDS)
                            "hung-1"
                        },
                    )
                    firstElapsedMs.set(TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - start))
                }
            assertTrue(firstEntered.await(500, TimeUnit.MILLISECONDS))

            val t2 =
                thread(name = "stuck-caller-2", isDaemon = true) {
                    val start = System.nanoTime()
                    secondOutcome.set(
                        executor.execute(displayId = 0) {
                            secondInvoked.set(true)
                            threadsUsed += Thread.currentThread()
                            "hung-2"
                        },
                    )
                    secondElapsedMs.set(TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - start))
                }

            // 另一健康屏幕并发读取不受卡死屏影响
            val otherStart = System.nanoTime()
            val otherResult = executor.execute(displayId = 2) { "other-ok" }
            val otherElapsedMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - otherStart)
            assertEquals(A11yReadOutcome.Success("other-ok"), otherResult)
            assertTrue("他屏应低延迟完成，实际 ${otherElapsedMs}ms", otherElapsedMs < 100L)

            t1.join(2_000)
            t2.join(2_000)
            assertFalse(t1.isAlive)
            assertFalse(t2.isAlive)
            assertEquals(A11yReadOutcome.TimedOut, firstOutcome.get())
            assertEquals(A11yReadOutcome.SkippedInFlight, secondOutcome.get())
            assertFalse("前序卡死超时后不得向同屏派发第 2 条任务", secondInvoked.get())
            assertEquals("卡死屏最多仅占 1 条工作线程", 1, threadsUsed.size)
            assertTrue(
                "调用 1 应在 ~700ms 超时，实际 ${firstElapsedMs.get()}ms",
                firstElapsedMs.get() in 600L..1_400L,
            )
            assertTrue(
                "调用 2 应在 ~700ms 随前序超时唤醒快败，实际 ${secondElapsedMs.get()}ms",
                secondElapsedMs.get() in 550L..1_400L,
            )
        } finally {
            releaseBlock.countDown()
            assertTrue(executor.awaitInFlightForTest(0, 2_000L))
        }
    }

    @Test
    fun abandonedHealthyFlightLetsNextCallerProceedAndAbandonedStuckFlightTimesOut() {
        val nowMs = AtomicLong(1_000L)
        val executor =
            A11yReadExecutor(
                clockMs = { nowMs.get() },
                defaultTimeoutMs = 120L,
                cooldownMs = A11yReadExecutor.COOLDOWN_MS,
            )
        // 1) 前序调用被中断但后台健康任务 25ms 后结束：后继调用等待后正常拿到 Success
        val enteredHealthy = CountDownLatch(1)
        val releaseHealthy = CountDownLatch(1)
        val caller1 =
            thread(name = "abandoned-healthy", isDaemon = true) {
                executor.execute(displayId = 0) {
                    enteredHealthy.countDown()
                    releaseHealthy.await(500, TimeUnit.MILLISECONDS)
                    "old"
                }
            }
        assertTrue(enteredHealthy.await(500, TimeUnit.MILLISECONDS))
        caller1.interrupt()
        caller1.join(500)
        val releaseThread =
            thread(name = "release-healthy", isDaemon = true) {
                Thread.sleep(25)
                releaseHealthy.countDown()
            }
        assertEquals(
            A11yReadOutcome.Success("next-ok"),
            executor.execute(displayId = 0) { "next-ok" },
        )
        releaseThread.join(500)

        // 2) 前序调用被中断但后台卡死超过 deadlineNs：后继调用到期补标 timedOut + 冷却并返回 SkippedInFlight
        val enteredStuck = CountDownLatch(1)
        val releaseStuck = CountDownLatch(1)
        try {
            val caller2 =
                thread(name = "abandoned-stuck", isDaemon = true) {
                    executor.execute(displayId = 1) {
                        enteredStuck.countDown()
                        releaseStuck.await(5, TimeUnit.SECONDS)
                        "stuck"
                    }
                }
            assertTrue(enteredStuck.await(500, TimeUnit.MILLISECONDS))
            caller2.interrupt()
            caller2.join(500)

            assertEquals(
                A11yReadOutcome.SkippedInFlight,
                executor.execute(displayId = 1) { "must-not-run" },
            )
            assertTrue("补标超时后应写入冷却窗口", executor.remainingCooldownMs(1) > 0L)
        } finally {
            releaseStuck.countDown()
            assertTrue(executor.awaitInFlightForTest(1, 2_000L))
        }
    }
}
