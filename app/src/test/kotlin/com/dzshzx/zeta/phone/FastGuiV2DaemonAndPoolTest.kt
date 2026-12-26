package com.dzshzx.zeta.phone

import java.io.Closeable
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.io.PipedInputStream
import java.io.PipedOutputStream
import java.util.concurrent.Callable
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** Wave 2 纯 JVM 单元测试：常驻守护进程多屏托管协议、断连通知、剪贴板预热与休眠虚拟屏回收池。 */
class FastGuiV2DaemonAndPoolTest {
    private class PipedDaemonProcess(
        val pid: Int,
        val uid: Int,
        handler: PrivilegedDaemon.CommandHandler,
        idleTimeoutMs: Long = 0L,
    ) : ManagedDaemonProcess {
        private val c2sIn = PipedInputStream(64 * 1024)
        private val c2sOut = PipedOutputStream(c2sIn)
        private val s2cIn = PipedInputStream(64 * 1024)
        private val s2cOut = PipedOutputStream(s2cIn)
        private val writerClosed = AtomicBoolean(false)
        private val alive = AtomicBoolean(true)
        private val exitedLatch = CountDownLatch(1)
        val cleanupCalled = AtomicBoolean(false)

        private val pipeWriter = Executors.newSingleThreadExecutor { r ->
            Thread(r, "test-v2-pipe-$pid").apply { isDaemon = true }
        }

        private val serverThread =
            Thread(
                    {
                        try {
                            PrivilegedDaemon.Server(
                                    input = c2sIn,
                                    output = s2cOut,
                                    handler = handler,
                                    pid = pid,
                                    uid = uid,
                                    idleTimeoutMs = idleTimeoutMs,
                                    onCleanup = { cleanupCalled.set(true) },
                                )
                                .run()
                        } catch (_: Throwable) {} finally {
                            closeQuietly(s2cOut)
                            closeQuietly(c2sIn)
                            alive.set(false)
                            exitedLatch.countDown()
                        }
                    },
                    "test-v2-daemon-$pid",
                )
                .apply {
                    isDaemon = true
                    start()
                }

        override val inputStream: InputStream
            get() = s2cIn

        override val outputStream: OutputStream =
            object : OutputStream() {
                override fun write(b: Int) = write(byteArrayOf(b.toByte()), 0, 1)

                override fun write(b: ByteArray, off: Int, len: Int) {
                    if (writerClosed.get()) throw IOException("pipe closed")
                    val copy = b.copyOfRange(off, off + len)
                    runOnWriter { c2sOut.write(copy) }
                }

                override fun flush() {
                    if (writerClosed.get()) throw IOException("pipe closed")
                    runOnWriter { c2sOut.flush() }
                }

                override fun close() {
                    if (writerClosed.compareAndSet(false, true)) {
                        closeQuietly(c2sOut)
                        pipeWriter.shutdownNow()
                    }
                }

                private fun runOnWriter(block: () -> Unit) {
                    val future =
                        try {
                            pipeWriter.submit(Callable<Unit> { block() })
                        } catch (t: Throwable) {
                            throw IOException("pipe writer stopped", t)
                        }
                    future.get(5, TimeUnit.SECONDS)
                }
            }

        override val isAlive: Boolean
            get() = alive.get()

        override fun exitsWithin(timeoutMs: Long): Boolean =
            exitedLatch.await(timeoutMs, TimeUnit.MILLISECONDS)

        fun crash() {
            closeQuietly(s2cOut)
            closeQuietly(c2sIn)
            serverThread.interrupt()
        }

        override fun forceKill() {
            writerClosed.set(true)
            closeQuietly(c2sOut)
            closeQuietly(c2sIn)
            closeQuietly(s2cOut)
            closeQuietly(s2cIn)
            pipeWriter.shutdownNow()
            serverThread.interrupt()
            exitedLatch.await(1_000L, TimeUnit.MILLISECONDS)
        }

        private fun closeQuietly(c: Closeable) {
            try {
                c.close()
            } catch (_: Throwable) {}
        }
    }

    private class FakeVdController : PrivilegedDaemon.VirtualDisplayController {
        val log = CopyOnWriteArrayList<String>()
        val createdIds = CopyOnWriteArrayList<Int>()
        val nextId = AtomicInteger(10)
        val releasedAll = AtomicBoolean(false)
        val removedTasks = CopyOnWriteArrayList<Int>()
        var tasks: List<RootTask> = emptyList()
        val tasksRemover = { taskId: Int ->
            removedTasks += taskId
            true
        }

        override fun createDisplay(
            authority: String,
            token: String,
            width: Int,
            height: Int,
            dpi: Int,
            displayName: String,
        ): Int {
            val id = nextId.incrementAndGet()
            createdIds += id
            log += "create:$authority:$token:${width}x${height}@$dpi:$displayName->$id"
            return id
        }

        override fun sleepDisplay(displayId: Int) {
            log += "sleep:$displayId"
        }

        override fun wakeDisplay(displayId: Int) {
            log += "wake:$displayId"
        }

        override fun releaseDisplay(displayId: Int) {
            log += "release:$displayId"
        }

        override fun removeTasksOnDisplay(displayId: Int): Int {
            log += "remove_tasks:$displayId"
            return PrivilegedActions.removeTasksOnDisplayFiltered(
                displayId = displayId,
                tasks = tasks,
                removeTask = tasksRemover,
            )
        }

        override fun releaseAll() {
            releasedAll.set(true)
            log += "release_all"
        }
    }

    @Test
    fun daemonVirtualDisplayCommandsRoundTripAndNeverTouchMainDisplay() {
        val vd = FakeVdController()
        vd.tasks =
            listOf(
                RootTask(
                    id = 1,
                    displayId = 0,
                    packageName = "com.main.app",
                    visible = true,
                    topActivity = "com.main.app/.Main",
                ),
                RootTask(
                    id = 2,
                    displayId = 11,
                    packageName = "com.bg.one",
                    visible = true,
                    topActivity = "com.bg.one/.Main",
                ),
                RootTask(
                    id = 3,
                    displayId = 12,
                    packageName = "com.bg.two",
                    visible = true,
                    topActivity = "com.bg.two/.Main",
                ),
                RootTask(
                    id = 4,
                    displayId = 11,
                    packageName = "com.bg.three",
                    visible = false,
                    topActivity = "com.bg.three/.Main",
                ),
            )
        val handler = PrivilegedDaemon.ActionsCommandHandler(PrivilegedActions(), vd)
        val client =
            PrivilegedDaemonClient(
                launcher = {
                    PipedDaemonProcess(
                        pid = 5001,
                        uid = PrivilegedActions.SYSTEM_UID,
                        handler = handler,
                    )
                },
            )
        try {
            val created =
                client.createVirtualDisplay(
                    authority = "com.example.background",
                    token = "tok-abc",
                    width = 1080,
                    height = 2400,
                    dpi = 420,
                    displayName = "zeta-background",
                )
            assertTrue("create_vd 应成功：$created", created is RpcResult.Ok)
            val displayId = (created as RpcResult.Ok).payload.toInt()
            assertEquals(11, displayId)

            assertTrue(client.sleepVirtualDisplay(displayId) is RpcResult.Ok)
            assertTrue(client.wakeVirtualDisplay(displayId) is RpcResult.Ok)

            // 严禁触碰主屏 0 或非法 displayId
            val refuse0 = client.removeTasksOnDisplay(0)
            assertTrue("displayId=0 必须拒绝：$refuse0", refuse0 is RpcResult.Err)
            assertEquals(PrivilegedActions.ERR_BAD_ARGS, (refuse0 as RpcResult.Err).code)
            assertTrue(vd.removedTasks.isEmpty())

            val refuseNeg = client.removeTasksOnDisplay(-3)
            assertTrue("displayId<0 必须拒绝：$refuseNeg", refuseNeg is RpcResult.Err)

            // 直接调用服务端 handler 也必须拦截 displayId <= 0（抛 ERR_BAD_ARGS，由 Server 转成 ERR 帧）
            val serverErr =
                runCatching {
                    handler.handle(
                        PrivilegedDaemon.LANE_RPC,
                        "remove_tasks_on_display",
                        listOf("0"),
                    )
                }
                    .exceptionOrNull() as? PrivilegedActions.ActionException
            assertNotNull("displayId=0 必须抛 ActionException", serverErr)
            assertEquals(PrivilegedActions.ERR_BAD_ARGS, serverErr!!.code)

            // 仅清理目标虚拟屏 11 上的任务（2、4），不动主屏任务 1 和其他虚拟屏任务 3
            val removedRes = client.removeTasksOnDisplay(displayId)
            assertTrue("remove_tasks_on_display 应成功：$removedRes", removedRes is RpcResult.Ok)
            assertEquals("2", (removedRes as RpcResult.Ok).payload)
            assertEquals(listOf(2, 4), vd.removedTasks.toList())

            assertTrue(client.releaseVirtualDisplay(displayId) is RpcResult.Ok)
            assertTrue(vd.log.contains("sleep:$displayId"))
            assertTrue(vd.log.contains("wake:$displayId"))
            assertTrue(vd.log.contains("release:$displayId"))
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun primaryDeathListenerFiresWhenHostedDaemonCrashes() {
        val procRef = AtomicReference<PipedDaemonProcess>()
        val client =
            PrivilegedDaemonClient(
                launcher = {
                    PipedDaemonProcess(
                            pid = 5002,
                            uid = PrivilegedActions.SYSTEM_UID,
                            handler = { _, op, _ ->
                                if (op == "ping") PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                else PrivilegedDaemon.CommandResultFrame.Ok("99")
                            },
                        )
                        .also { procRef.set(it) }
                },
            )
        try {
            assertTrue(client.ping())
            val died = CountDownLatch(1)
            val unregister = client.addPrimaryDeathListener { died.countDown() }
            procRef.get()!!.crash()
            assertTrue("主守护意外断开应触发 death listener 毒化虚拟屏", died.await(3, TimeUnit.SECONDS))
            unregister()
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun prewarmClipboardAsyncStartsOnceAndSkipsWhenShizukuSharesPrimary() {
        val clipLaunches = AtomicInteger(0)
        val primaryLaunches = AtomicInteger(0)
        val launchedLatch = CountDownLatch(1)
        val rootClient =
            PrivilegedDaemonClient(
                launcher = { role ->
                    if (role == DaemonRole.CLIPBOARD) {
                        clipLaunches.incrementAndGet()
                        launchedLatch.countDown()
                        PipedDaemonProcess(
                            pid = 6002,
                            uid = PrivilegedActions.SHELL_UID,
                            handler = { _, _, _ ->
                                PrivilegedDaemon.CommandResultFrame.Ok("pong")
                            },
                        )
                    } else {
                        primaryLaunches.incrementAndGet()
                        PipedDaemonProcess(
                            pid = 6001,
                            uid = PrivilegedActions.SYSTEM_UID,
                            handler = { _, _, _ ->
                                PrivilegedDaemon.CommandResultFrame.Ok("pong")
                            },
                        )
                    }
                },
                clipboardIdleTimeoutMs = 200L,
            )
        try {
            rootClient.prewarmClipboardAsync()
            assertTrue("后台应异步预热 uid=2000 剪贴板守护", launchedLatch.await(3, TimeUnit.SECONDS))
            // 等待会话就绪后重复调用不应再次启动
            Thread.sleep(150L)
            rootClient.prewarmClipboardAsync()
            assertEquals("重复预热应命中已有守护", 1, clipLaunches.get())
            assertEquals("预热剪贴板守护不应拉起主守护", 0, primaryLaunches.get())
        } finally {
            rootClient.shutdownAll()
        }

        // Shizuku 单实例共享主守护时不应另起剪贴板伴生守护
        val shizukuClipLaunches = AtomicInteger(0)
        val shizukuClient =
            PrivilegedDaemonClient(
                launcher =
                    object : DaemonLauncher {
                        override fun sharesPrimaryForClipboard(): Boolean = true

                        override fun launch(role: DaemonRole): ManagedDaemonProcess {
                            if (role == DaemonRole.CLIPBOARD) shizukuClipLaunches.incrementAndGet()
                            return PipedDaemonProcess(
                                pid = 6010,
                                uid = PrivilegedActions.SHELL_UID,
                                handler = { _, _, _ ->
                                    PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                },
                            )
                        }
                    },
            )
        try {
            shizukuClient.prewarmClipboardAsync()
            Thread.sleep(100L)
            assertEquals(0, shizukuClipLaunches.get())
        } finally {
            shizukuClient.shutdownAll()
        }
    }

    @Test
    fun recyclePoolSleepsClearsBeforeWakeExpiresAtTtlAndRespectsCapacity() {
        var now = 1_000L
        val timers = ArrayList<Pair<Long, Runnable>>()
        val pool =
            VirtualDisplayPool(
                maxScreens = 3,
                ttlMs = 4 * 60_000L,
                clockMs = { now },
                schedule = { delayMs, task -> timers += (now + delayMs) to task },
                cancel = { task -> timers.removeAll { it.second === task } },
                runOffMain = { block -> block() },
            )

        fun makeScreen(
            id: Int,
            recyclable: Boolean = true,
            clearOk: Boolean = true,
            wakeOk: Boolean = true,
            events: MutableList<String> = ArrayList(),
        ): FakeAgentDisplay =
            FakeAgentDisplay(
                displayId = id,
                wakeResult = wakeOk,
                supportsRecycle = recyclable,
                clearTasksResult = clearOk,
                log = events,
            )

        // 1. 入池会休眠且不关闭；领用先 clearTasks 再 wake
        val events1 = CopyOnWriteArrayList<String>()
        val s1 = makeScreen(101, events = events1)
        assertTrue(pool.offer(s1, activeCount = 0))
        assertTrue(s1.asleep.value)
        assertEquals(0, s1.closeCalls)
        assertEquals(1, pool.size)

        val claimed = pool.claim()
        assertSame(s1, claimed)
        assertFalse(s1.asleep.value)
        assertEquals(0, pool.size)
        val clearIdx = events1.indexOf("clearTasks")
        val wakeIdx = events1.indexOf("wake")
        assertTrue("领用前必须先执行 clearTasks 再 wake：$events1", clearIdx in 0 until wakeIdx)

        // 2. clearTasks 失败的脏屏直接销毁不返回
        val dirty = makeScreen(102, clearOk = false)
        assertTrue(pool.offer(dirty, activeCount = 0))
        assertNull(pool.claim())
        assertEquals("clearTasks 失败的屏必须直接销毁", 1, dirty.closeCalls)

        // 3. TTL 4 分钟到期自动销毁
        val expiring = makeScreen(103)
        assertTrue(pool.offer(expiring, activeCount = 0))
        now += 4 * 60_000L - 1
        timers
            .filter { it.first <= now }
            .toList()
            .forEach {
                timers.remove(it)
                it.second.run()
            }
        assertEquals("TTL 前 1ms 仍应存活", 0, expiring.closeCalls)
        now += 1
        timers
            .filter { it.first <= now }
            .toList()
            .forEach {
                timers.remove(it)
                it.second.run()
            }
        assertEquals("到达 4 分钟 TTL 必须销毁", 1, expiring.closeCalls)
        assertEquals(0, pool.size)

        // 4. 与活跃屏共同计入 MAX_SCREENS=3 总上限，超限淘汰最旧休眠屏
        val oldPooled = makeScreen(104)
        val newPooled = makeScreen(105)
        assertTrue(pool.offer(oldPooled, activeCount = 1))
        now += 100
        assertTrue(pool.offer(newPooled, activeCount = 1))
        assertEquals("active(1) + pooled(2) == 3，暂未超限", 0, oldPooled.closeCalls)
        val thirdPooled = makeScreen(106)
        assertTrue(pool.offer(thirdPooled, activeCount = 1))
        assertEquals("超 MAX_SCREENS=3 应淘汰最旧休眠屏", 1, oldPooled.closeCalls)
        assertEquals(0, newPooled.closeCalls)
        assertEquals(0, thirdPooled.closeCalls)
        assertEquals(2, pool.size)

        // 5. 不健康或不可回收屏拒绝入池并直接销毁
        val dead = makeScreen(107)
        dead.crash()
        assertFalse(pool.offer(dead, activeCount = 0))
        assertEquals(1, dead.closeCalls)
        assertFalse(dead.alive)

        val nonRecyclable = makeScreen(108, recyclable = false)
        assertFalse(pool.offer(nonRecyclable, activeCount = 0))
        assertEquals(1, nonRecyclable.closeCalls)

        // 6. makeRoom 场景：evictForNewScreen 优先回收池中最旧屏
        val evicted = pool.evictOldestIfOverCapacity(activeOtherCount = 2, maxScreens = 3)
        assertEquals(2, evicted)
        assertEquals(1, newPooled.closeCalls)
        assertEquals(1, thirdPooled.closeCalls)
        assertEquals(0, pool.size)

        assertNotNull(pool)
    }

    @Test
    fun ensureSessionNotifiesPrimaryDeathWhenTearingDownStaleSession() {
        val launchCount = AtomicInteger(0)
        val firstAlive = AtomicBoolean(true)
        val procs = CopyOnWriteArrayList<ManagedDaemonProcess>()
        val client =
            PrivilegedDaemonClient(
                launcher = {
                    val idx = launchCount.incrementAndGet()
                    val inner =
                        PipedDaemonProcess(
                            pid = 7000 + idx,
                            uid = PrivilegedActions.SYSTEM_UID,
                            handler = { _, op, _ ->
                                if (op == "ping") PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                else PrivilegedDaemon.CommandResultFrame.Ok("")
                            },
                        )
                    object : ManagedDaemonProcess {
                            override val inputStream: InputStream
                                get() = inner.inputStream

                            override val outputStream: OutputStream
                                get() = inner.outputStream

                            override val isAlive: Boolean
                                get() =
                                    if (idx == 1) firstAlive.get() && inner.isAlive
                                    else inner.isAlive

                            override fun exitsWithin(timeoutMs: Long): Boolean =
                                inner.exitsWithin(timeoutMs)

                            override fun forceKill() = inner.forceKill()

                            override fun release() = inner.release()
                        }
                        .also { procs += it }
                },
            )
        try {
            assertTrue(client.ping())
            assertEquals(1, launchCount.get())
            val deathCount = AtomicInteger(0)
            val unregister = client.addPrimaryDeathListener { deathCount.incrementAndGet() }

            // 仅将旧进程标为 isAlive=false（模拟读线程未抢先 teardown 的竞态），
            // 下次 ping() 触发 ensureSession() 清理旧 session 并重建。
            firstAlive.set(false)
            assertTrue(client.ping())
            assertEquals(2, launchCount.get())
            assertTrue("ensureSession 清理失效旧主会话时必须通知死亡监听", deathCount.get() >= 1)
            unregister()
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun recyclePoolDoesNotExposeScreenBeforeSleepCompletesAndHandlesFailedSleep() {
        var now = 1_000L
        val timers = ArrayList<Pair<Long, Runnable>>()
        val pendingTasks = CopyOnWriteArrayList<Runnable>()
        val pool =
            VirtualDisplayPool(
                maxScreens = 3,
                ttlMs = 4 * 60_000L,
                clockMs = { now },
                schedule = { delayMs, task -> timers += (now + delayMs) to task },
                cancel = { task -> timers.removeAll { it.second === task } },
                runOffMain = { block -> pendingTasks += Runnable(block) },
            )

        // 1. sleep 尚未完成时不得入池暴露给 claim()
        val sleeping = FakeAgentDisplay(displayId = 201, supportsRecycle = true)
        assertTrue(pool.offer(sleeping, activeCount = 0))
        assertEquals("sleep 完成前池大小应为 0", 0, pool.size)
        assertNull("sleep 完成前 claim() 不得领出未休眠屏", pool.claim())
        assertFalse("未完成入池前不应被调用 sleep 以外的关闭操作", sleeping.asleep.value)

        // 执行后台 sleep 任务后屏应已休眠且可领出
        val task1 = pendingTasks.removeAt(0)
        task1.run()
        assertTrue("后台任务完成后屏必须已处于休眠态", sleeping.asleep.value)
        assertEquals(1, pool.size)
        val claimed = pool.claim()
        assertSame(sleeping, claimed)
        assertFalse(sleeping.asleep.value)

        // 2. sleep 失败（未进入休眠态）的屏不得入池并应直接销毁
        val sleepFail =
            object : FakeAgentDisplay(displayId = 202, supportsRecycle = true) {
                override fun sleep() {
                    // 故意不把 asleep 置为 true，模拟 sleep 失败
                }
            }
        pool.offer(sleepFail, activeCount = 0)
        pendingTasks.removeAt(0).run()
        assertEquals("sleep 失败的屏不得入池", 0, pool.size)
        assertEquals("sleep 失败的屏必须关闭", 1, sleepFail.closeCalls)

        // 3. sleep 过程中死亡的屏不得入池并应直接销毁
        val dieOnSleep =
            object : FakeAgentDisplay(displayId = 203, supportsRecycle = true) {
                override fun sleep() {
                    super.sleep()
                    crash()
                }
            }
        pool.offer(dieOnSleep, activeCount = 0)
        pendingTasks.removeAt(0).run()
        assertEquals("sleep 后已死亡的屏不得入池", 0, pool.size)
        assertEquals("sleep 后已死亡的屏必须关闭", 1, dieOnSleep.closeCalls)
    }
}
