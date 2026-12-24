package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.PrivilegedProcessLauncher
import com.dzshzx.zeta.core.shizuku.ShizukuBinderSnapshot
import com.dzshzx.zeta.phone.tools.PrivilegedShell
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
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PrivilegedBackendGlueTest {
    @After
    fun tearDown() {
        PrivilegedProcessLauncher.resetForTest()
    }

    private class PipedDaemon(
        val pid: Int,
        val uid: Int,
        handler: PrivilegedDaemon.CommandHandler = PrivilegedDaemon.CommandHandler { _, op, _ ->
            when (op) {
                "ping" -> PrivilegedDaemon.CommandResultFrame.Ok("pong")
                "list_tasks" -> PrivilegedDaemon.CommandResultFrame.Ok("")
                "clip_get" -> PrivilegedDaemon.CommandResultFrame.Ok("EMPTY")
                "clip_set" -> PrivilegedDaemon.CommandResultFrame.Ok()
                else -> PrivilegedDaemon.CommandResultFrame.Ok()
            }
        },
        rawServerBody: ((InputStream, OutputStream) -> Unit)? = null,
    ) : ManagedDaemonProcess {
        private val c2sIn = PipedInputStream(64 * 1024)
        private val c2sOut = PipedOutputStream(c2sIn)
        private val s2cIn = PipedInputStream(64 * 1024)
        private val s2cOut = PipedOutputStream(s2cIn)
        private val writerClosed = AtomicBoolean(false)
        private val alive = AtomicBoolean(true)
        private val exitedLatch = CountDownLatch(1)
        val closedOutput = AtomicBoolean(false)
        val forceKilled = AtomicBoolean(false)
        val released = AtomicBoolean(false)

        private val pipeWriter = Executors.newSingleThreadExecutor { r ->
            Thread(r, "glue-test-writer-$pid").apply { isDaemon = true }
        }

        private val serverThread =
            Thread(
                    {
                        try {
                            if (rawServerBody != null) {
                                rawServerBody(c2sIn, s2cOut)
                            } else {
                                PrivilegedDaemon.Server(
                                        input = c2sIn,
                                        output = s2cOut,
                                        handler = handler,
                                        pid = pid,
                                        uid = uid,
                                    )
                                    .run()
                            }
                        } catch (_: Throwable) {} finally {
                            closeQuietly(s2cOut)
                            closeQuietly(c2sIn)
                            alive.set(false)
                            exitedLatch.countDown()
                        }
                    },
                    "glue-test-server-$pid",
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
                    if (writerClosed.get()) throw IOException("closed")
                    val copy = b.copyOfRange(off, off + len)
                    runOnWriter { c2sOut.write(copy) }
                }

                override fun flush() {
                    if (writerClosed.get()) throw IOException("closed")
                    runOnWriter { c2sOut.flush() }
                }

                override fun close() {
                    closedOutput.set(true)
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
                            throw IOException("writer stopped", t)
                        }
                    try {
                        future.get(5, TimeUnit.SECONDS)
                    } catch (t: Throwable) {
                        throw IOException("write failed", t)
                    }
                }
            }

        override val isAlive: Boolean
            get() = alive.get()

        override fun exitsWithin(timeoutMs: Long): Boolean =
            exitedLatch.await(timeoutMs, TimeUnit.MILLISECONDS)

        fun crashImmediately() {
            closeQuietly(s2cOut)
            closeQuietly(c2sIn)
            serverThread.interrupt()
        }

        override fun forceKill() {
            forceKilled.set(true)
            writerClosed.set(true)
            closeQuietly(c2sOut)
            closeQuietly(c2sIn)
            closeQuietly(s2cOut)
            closeQuietly(s2cIn)
            pipeWriter.shutdownNow()
            serverThread.interrupt()
            exitedLatch.await(1_000L, TimeUnit.MILLISECONDS)
        }

        override fun release() {
            released.set(true)
        }

        private fun closeQuietly(closeable: Closeable) {
            try {
                closeable.close()
            } catch (_: Throwable) {}
        }
    }

    private data class LaunchRecord(
        val via: String,
        val apk: String,
        val args: List<String>,
        val uid: Int?,
        val launchUid: Int?,
    )

    private fun monoClockMs(): () -> Long = { (System.nanoTime() / 1_000_000L).coerceAtLeast(1L) }

    @Test
    fun adaptiveDaemonLauncherDispatchesRootShizukuAdbShizukuRootAndNone() {
        val launches = CopyOnWriteArrayList<LaunchRecord>()
        val backend = AtomicReference(PrivilegedProcessLauncher.Backend.ROOT)
        val shizukuUid = AtomicReference<Int?>(PrivilegedActions.SHELL_UID)
        val apk = AtomicReference("/data/app/zeta/base.apk")
        val nextPid = AtomicInteger(1000)

        val launcher =
            PrivilegedDaemonClient.AdaptiveDaemonLauncher(
                apkPath = { apk.get() },
                backendProvider = { backend.get() },
                shizukuUidProvider = { shizukuUid.get() },
                clipboardIdleTimeoutMs = 300_000L,
                rootLauncher = { path, args, uid ->
                    launches += LaunchRecord("root", path, args, uid, uid)
                    PipedDaemon(nextPid.incrementAndGet(), uid)
                },
                shizukuLauncher = { path, args, launchUid ->
                    val uid =
                        launchUid
                            ?: args
                                .firstOrNull { it.startsWith(PrivilegedDaemon.ARG_UID_PREFIX) }
                                ?.removePrefix(PrivilegedDaemon.ARG_UID_PREFIX)
                                ?.toIntOrNull()
                            ?: PrivilegedActions.SHELL_UID
                    launches += LaunchRecord("shizuku", path, args, uid, launchUid)
                    PipedDaemon(nextPid.incrementAndGet(), uid)
                },
            )

        // 1. Root 模式：PRIMARY uid=1000，CLIPBOARD 懒起 uid=2000 + 30s
        // 裕度，sharesPrimaryForClipboard=false
        backend.set(PrivilegedProcessLauncher.Backend.ROOT)
        assertFalse(launcher.sharesPrimaryForClipboard())
        val rootPrimary = launcher.launch(DaemonRole.PRIMARY)
        val rootClipboard = launcher.launch(DaemonRole.CLIPBOARD)
        assertNotNull(rootPrimary)
        assertNotNull(rootClipboard)
        rootPrimary!!.forceKill()
        rootClipboard!!.forceKill()
        assertEquals(
            LaunchRecord("root", "/data/app/zeta/base.apk", listOf("--uid=1000"), 1000, 1000),
            launches[0],
        )
        assertEquals(
            LaunchRecord(
                "root",
                "/data/app/zeta/base.apk",
                listOf("--uid=2000", "--idle-timeout-ms=330000"),
                2000,
                2000,
            ),
            launches[1],
        )

        // 2. Shizuku ADB (uid=2000)：sharesPrimaryForClipboard=true，仅启动单实例（launchUid=null）
        launches.clear()
        backend.set(PrivilegedProcessLauncher.Backend.SHIZUKU)
        shizukuUid.set(PrivilegedActions.SHELL_UID)
        assertTrue(launcher.sharesPrimaryForClipboard())
        val shizukuClient = PrivilegedDaemonClient(launcher = launcher, clockMs = monoClockMs())
        try {
            assertTrue(shizukuClient.ping())
            assertEquals(PrivilegedActions.SHELL_UID, shizukuClient.activePrimaryUid)
            assertTrue(shizukuClient.clipboardSet("hello") is RpcResult.Ok)
            assertTrue(shizukuClient.clipboardGet() is RpcResult.Ok)
            assertEquals(1, launches.size)
            assertEquals(
                LaunchRecord(
                    "shizuku",
                    "/data/app/zeta/base.apk",
                    listOf("--uid=2000"),
                    2000,
                    null,
                ),
                launches[0],
            )
        } finally {
            shizukuClient.shutdownAll()
        }

        // 3. Shizuku-Root (serverUid == 0)：开 Binder 前切
        // UID（launchUid=1000/2000），sharesPrimaryForClipboard=false
        launches.clear()
        backend.set(PrivilegedProcessLauncher.Backend.SHIZUKU)
        shizukuUid.set(0)
        assertFalse(launcher.sharesPrimaryForClipboard())
        val shizukuRootClient = PrivilegedDaemonClient(launcher = launcher, clockMs = monoClockMs())
        try {
            assertTrue(shizukuRootClient.ping())
            assertEquals(PrivilegedActions.SYSTEM_UID, shizukuRootClient.activePrimaryUid)
            assertEquals(1, launches.size)
            assertEquals(
                LaunchRecord(
                    "shizuku",
                    "/data/app/zeta/base.apk",
                    listOf("--uid=1000"),
                    1000,
                    1000,
                ),
                launches[0],
            )
            assertTrue(shizukuRootClient.clipboardGet() is RpcResult.Ok)
            assertEquals(2, launches.size)
            assertEquals(
                LaunchRecord(
                    "shizuku",
                    "/data/app/zeta/base.apk",
                    listOf("--uid=2000", "--idle-timeout-ms=330000"),
                    2000,
                    2000,
                ),
                launches[1],
            )
        } finally {
            shizukuRootClient.shutdownAll()
        }

        // 4. 无后端与空 APK 路径均返回 null
        launches.clear()
        backend.set(PrivilegedProcessLauncher.Backend.NONE)
        assertFalse(launcher.sharesPrimaryForClipboard())
        assertNull(launcher.launch(DaemonRole.PRIMARY))
        assertNull(launcher.launch(DaemonRole.CLIPBOARD))
        assertTrue(launches.isEmpty())

        backend.set(PrivilegedProcessLauncher.Backend.ROOT)
        apk.set("")
        assertNull(launcher.launch(DaemonRole.PRIMARY))
        assertTrue(launches.isEmpty())
    }

    @Test
    fun primaryPidRegistersOnReadyIgnoresClipboardCompanionAndClearsOnCrashTimeoutAndShutdown() {
        val pidEvents = CopyOnWriteArrayList<Int>()
        val launchSeq = AtomicInteger(0)
        val failStartup = AtomicBoolean(true)
        val crashNextListTasks = AtomicBoolean(false)
        val timeoutNextTap = AtomicBoolean(false)
        val lastPrimaryProc = AtomicReference<PipedDaemon>()
        val moduleActive = AtomicBoolean(false)
        val excludeEnabled = AtomicBoolean(true)
        val confirmedPid = AtomicInteger(0)
        val fakeClock = AtomicLong(10_000L)

        val client =
            PrivilegedDaemonClient(
                launcher = { role ->
                    if (role == DaemonRole.CLIPBOARD) {
                        PipedDaemon(pid = 9001, uid = PrivilegedActions.SHELL_UID)
                    } else {
                        val seq = launchSeq.incrementAndGet()
                        val ref = AtomicReference<PipedDaemon>()
                        if (failStartup.get()) {
                            PipedDaemon(
                                    pid = 5000 + seq,
                                    uid = PrivilegedActions.SYSTEM_UID,
                                    rawServerBody = { _, out ->
                                        out.write(
                                            "${PrivilegedDaemon.ERR_PREFIX}boom\n".toByteArray(),
                                        )
                                        out.flush()
                                    },
                                )
                                .also { lastPrimaryProc.set(it) }
                        } else {
                            PipedDaemon(
                                    pid = 5000 + seq,
                                    uid = PrivilegedActions.SYSTEM_UID,
                                    handler = { _, op, _ ->
                                        when (op) {
                                            "list_tasks" -> {
                                                if (crashNextListTasks.compareAndSet(true, false)) {
                                                    ref.get().crashImmediately()
                                                    throw InterruptedException("crash")
                                                }
                                                PrivilegedDaemon.CommandResultFrame.Ok("")
                                            }
                                            "tap" -> {
                                                if (timeoutNextTap.compareAndSet(true, false)) {
                                                    Thread.sleep(5_000L)
                                                }
                                                PrivilegedDaemon.CommandResultFrame.Ok()
                                            }
                                            else -> PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                        }
                                    },
                                )
                                .also {
                                    ref.set(it)
                                    lastPrimaryProc.set(it)
                                }
                        }
                    }
                },
                clockMs = { fakeClock.get() },
                onPrimaryPidChanged = { pid -> pidEvents += pid },
                wmsModuleActiveProvider = { moduleActive.get() },
                wmsExcludeEnabledProvider = { excludeEnabled.get() },
                confirmedPrimaryPidProvider = { confirmedPid.get() },
            )
        val ctx = testContext()
        try {
            // 启动失败不得登记假 PID，且必须释放传输句柄
            assertFalse(client.ping())
            assertTrue("启动失败时应调用 release()", lastPrimaryProc.get().released.get())
            assertTrue(pidEvents.isEmpty())
            assertFalse(client.isWmsCaptureExcludeActive(ctx))

            // 清除负缓存后正常就绪，登记 5002；剪贴板伴生守护 9001 不得覆写主守护 PID
            failStartup.set(false)
            client.clearNegativeCache()
            assertTrue(client.ping())
            assertEquals(listOf(5002), pidEvents.toList())
            assertTrue(client.clipboardGet() is RpcResult.Ok)
            assertEquals(listOf(5002), pidEvents.toList())

            // 验证 isWmsCaptureExcludeActive 全部门控条件
            assertFalse("未确认写入时应回落 false", client.isWmsCaptureExcludeActive(ctx))
            confirmedPid.set(5002)
            assertFalse("LSPosed 模块未激活时应回落 false", client.isWmsCaptureExcludeActive(ctx))
            moduleActive.set(true)
            excludeEnabled.set(false)
            assertFalse("热开关关闭时应回落 false", client.isWmsCaptureExcludeActive(ctx))
            excludeEnabled.set(true)
            assertTrue("三条件齐备时应返回 true", client.isWmsCaptureExcludeActive(ctx))

            // 幂等 list_tasks 途中崩溃 -> 清零 0，自动重启新实例 5003 -> 重新登记 5003
            crashNextListTasks.set(true)
            assertNotNull(client.listTasks())
            assertEquals(listOf(5002, 0, 5003), pidEvents.toList())
            assertFalse("新 PID 5003 尚未确认写入", client.isWmsCaptureExcludeActive(ctx))
            confirmedPid.set(5003)
            assertTrue(client.isWmsCaptureExcludeActive(ctx))

            // 非幂等 tap 超时回收 -> 清零 0，且 release() 被调用以清理传输句柄
            val timedOutProc = lastPrimaryProc.get()
            timeoutNextTap.set(true)
            val res =
                client.callRaw(
                    lane = PrivilegedDaemon.LANE_INJECT,
                    command = "tap 0 10 20 25",
                    timeoutMs = 150L,
                    idempotent = false,
                )
            assertEquals(RpcResult.Uncertain, res)
            assertEquals(listOf(5002, 0, 5003, 0), pidEvents.toList())
            assertTrue("回收时应调用 release()", timedOutProc.released.get())
            assertFalse(client.isWmsCaptureExcludeActive(ctx))

            // 重新拉起后主动 shutdownAll() -> 登记 5004 后清零 0
            assertTrue(client.ping())
            val shutdownProc = lastPrimaryProc.get()
            assertEquals(listOf(5002, 0, 5003, 0, 5004), pidEvents.toList())
            client.shutdownAll()
            assertEquals(listOf(5002, 0, 5003, 0, 5004, 0), pidEvents.toList())
            assertTrue("优雅关闭后仍应调用 release()", shutdownProc.released.get())
            assertNull(client.activePrimaryPid)
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun shizukuReadyRisingEdgeClearsNegativeCacheImmediatelyWithoutSixtySecondWait() {
        val fakeClock = AtomicLong(100_000L)
        val backend = AtomicReference(PrivilegedProcessLauncher.Backend.NONE)
        val shouldCrash = AtomicBoolean(false)
        val launches = AtomicInteger(0)

        val launcher =
            PrivilegedDaemonClient.AdaptiveDaemonLauncher(
                apkPath = { "/data/app/zeta/base.apk" },
                backendProvider = { backend.get() },
                shizukuUidProvider = { PrivilegedActions.SHELL_UID },
                shizukuLauncher = { _, _, _ ->
                    val seq = launches.incrementAndGet()
                    val ref = AtomicReference<PipedDaemon>()
                    PipedDaemon(
                            pid = 6000 + seq,
                            uid = PrivilegedActions.SHELL_UID,
                            handler = { _, _, _ ->
                                if (shouldCrash.get()) {
                                    ref.get().crashImmediately()
                                    throw InterruptedException("crash")
                                }
                                PrivilegedDaemon.CommandResultFrame.Ok("pong")
                            },
                        )
                        .also { ref.set(it) }
                },
            )
        val client =
            PrivilegedDaemonClient(
                launcher = launcher,
                clockMs = { fakeClock.get() },
                initialShizukuReady = false,
            )
        try {
            // 1. 初始无权限 -> 启动返回 null 记下 60s 负缓存
            assertFalse(client.ping())
            assertEquals(0, launches.get())

            // 10s 后即便后端已就绪，未收到状态通知前仍被负缓存拦截
            fakeClock.addAndGet(10_000L)
            backend.set(PrivilegedProcessLauncher.Backend.SHIZUKU)
            assertFalse(client.ping())
            assertEquals(0, launches.get())

            // 2. Shizuku 授权完成（false -> true 上升沿）-> 立刻清负缓存，不必再等剩余 50s
            client.onShizukuSnapshot(
                ShizukuBinderSnapshot(
                    binderAlive = true,
                    attached = true,
                    serverUid = PrivilegedActions.SHELL_UID,
                    serverVersion = 13,
                    permissionGranted = true,
                ),
            )
            assertTrue(client.ping())
            assertEquals(1, launches.get())
            assertEquals(PrivilegedActions.SHELL_UID, client.activePrimaryUid)

            // 3. 已就绪状态下发生连续闪退进入负缓存后，重复 isReady=true 通知不得误清负缓存
            client.shutdownAll()
            shouldCrash.set(true)
            assertFalse(client.ping())
            assertEquals(3, launches.get())
            client.onShizukuSnapshot(
                ShizukuBinderSnapshot(
                    binderAlive = true,
                    attached = true,
                    serverUid = PrivilegedActions.SHELL_UID,
                    serverVersion = 13,
                    permissionGranted = true,
                ),
            )
            assertFalse(client.ping())
            assertEquals("重复 ready 快照不得清空闪退负缓存", 3, launches.get())

            // 4. Shizuku 断连后再重连就绪（true -> false -> true）允许重新清缓存恢复
            shouldCrash.set(false)
            client.onShizukuSnapshot(ShizukuBinderSnapshot(binderAlive = false))
            client.onShizukuSnapshot(
                ShizukuBinderSnapshot(
                    binderAlive = true,
                    attached = true,
                    serverUid = PrivilegedActions.SHELL_UID,
                    serverVersion = 13,
                    permissionGranted = true,
                ),
            )
            assertTrue(client.ping())
            assertEquals(4, launches.get())
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun privilegedShellDelegatesToPrivilegedProcessLauncherAcrossBackends() {
        val rootCalls = CopyOnWriteArrayList<String>()
        val shizukuCalls = CopyOnWriteArrayList<List<String>>()
        val hasRoot = AtomicBoolean(false)
        val shizukuReady = AtomicBoolean(true)

        PrivilegedProcessLauncher.configureForTest(
            hasRoot = { hasRoot.get() },
            shizukuReady = { shizukuReady.get() },
            onRootRun = { script, timeoutMs, _ ->
                rootCalls += "$timeoutMs:$script"
                CommandResult(0, "root-ok", "")
            },
            onShizukuRun = { cmd, timeoutMs, _ ->
                shizukuCalls += listOf(timeoutMs.toString()) + cmd.toList()
                CommandResult(0, "shizuku-ok", "")
            },
        )

        // 1. 无 Root + Shizuku 就绪 -> 走 Shizuku，零 Root 调用
        val shzRes = PrivilegedShell.run("echo hi", 4_000L)
        assertEquals(0, shzRes.exitCode)
        assertEquals("shizuku-ok", shzRes.stdout)
        assertTrue(rootCalls.isEmpty())
        assertEquals(
            listOf(listOf("4000", "/system/bin/sh", "-c", "echo hi")),
            shizukuCalls.toList(),
        )

        // 2. Root 可用 -> 优先走 Root，零新增 Shizuku 调用
        hasRoot.set(true)
        val rootRes = PrivilegedShell.run("id -u", 3_000L)
        assertEquals(0, rootRes.exitCode)
        assertEquals("root-ok", rootRes.stdout)
        assertEquals(listOf("3000:id -u"), rootCalls.toList())
        assertEquals(1, shizukuCalls.size)

        // 3. 均不可用 -> 返回 -1 与 NO_BACKEND_ERROR
        hasRoot.set(false)
        shizukuReady.set(false)
        val noneRes = PrivilegedShell.run("echo none", 2_000L)
        assertEquals(-1, noneRes.exitCode)
        assertEquals(PrivilegedProcessLauncher.NO_BACKEND_ERROR, noneRes.stderr)

        // 4. bindAppContext 供无显式 Context 的冷启调用回退唤醒 Shizuku，resetForTest 清空
        val ctx = testContext()
        assertNull(PrivilegedProcessLauncher.effectiveContext(null))
        PrivilegedProcessLauncher.bindAppContext(ctx)
        assertEquals(ctx, PrivilegedProcessLauncher.effectiveContext(null))
        PrivilegedProcessLauncher.resetForTest()
        assertNull(PrivilegedProcessLauncher.effectiveContext(null))
    }

    @Test
    fun setDaemonPidScriptResetsAckBeforeWritingPidAndIdleEofOrOversizedLineTearsDownHandles() {
        assertEquals(
            "settings put secure \"\$4\" 0 >/dev/null 2>&1 || true; settings put secure \"\$2\" \"\$3\"",
            PrivilegedDaemonClient.SET_DAEMON_PID_SCRIPT,
        )
        assertEquals("settings get secure \"\$2\"", PrivilegedDaemonClient.GET_ACK_PID_SCRIPT)

        val pidEvents = CopyOnWriteArrayList<Int>()
        val procRef = AtomicReference<PipedDaemon>()
        val nextPid = AtomicInteger(7000)
        val idleCleared = AtomicReference(CountDownLatch(1))
        val client =
            PrivilegedDaemonClient(
                launcher = {
                    val pid = nextPid.incrementAndGet()
                    PipedDaemon(
                            pid = pid,
                            uid = PrivilegedActions.SYSTEM_UID,
                            rawServerBody = { input, out ->
                                out.write(
                                    "${PrivilegedDaemon.READY_PREFIX}$pid 1000\n".toByteArray(),
                                )
                                out.flush()
                                val reader = input.bufferedReader()
                                val first = reader.readLine()
                                if (first != null) {
                                    val seq = first.substringBefore(' ')
                                    out.write("$seq OK pong\n".toByteArray())
                                    out.flush()
                                }
                                if (pid == 7001) {
                                    // 模拟空闲期无在途 RPC 时进程崩溃 EOF
                                    Thread.sleep(50L)
                                } else {
                                    // 模拟空闲期无在途 RPC 时吐出超长垃圾行触发 LineTooLongException
                                    out.write(("X".repeat(256) + "\n").toByteArray())
                                    out.flush()
                                    Thread.sleep(5_000L)
                                }
                            },
                        )
                        .also { procRef.set(it) }
                },
                clockMs = monoClockMs(),
                maxLineBytes = 64,
                onPrimaryPidChanged = { pid ->
                    pidEvents += pid
                    if (pid == 0) idleCleared.get().countDown()
                },
            )
        try {
            // 1. 空闲期 EOF -> 自动关闭 stdin、forceKill/release 并清零主守护 PID
            assertTrue(client.ping())
            val crashedProc = procRef.get()
            assertTrue("空闲 EOF 应自动清零主守护 PID", idleCleared.get().await(2, TimeUnit.SECONDS))
            assertTrue("空闲 EOF 应等待回收并关闭 stdin", crashedProc.exitsWithin(2_000L))
            val deadline1 = System.nanoTime() + TimeUnit.SECONDS.toNanos(2)
            while (
                (!crashedProc.closedOutput.get() || !crashedProc.released.get()) &&
                    System.nanoTime() < deadline1
            ) {
                Thread.sleep(10L)
            }
            assertTrue("空闲 EOF 应关闭 outputStream", crashedProc.closedOutput.get())
            assertTrue("空闲 EOF 应调用 release()", crashedProc.released.get())
            assertNull(client.activePrimaryPid)

            // 2. 空闲期超长垃圾行 -> 立即关闭 stdin、forceKill、release 并清零主守护 PID
            idleCleared.set(CountDownLatch(1))
            assertTrue(client.ping())
            val runawayProc = procRef.get()
            assertTrue(
                "空闲超长行应自动清零主守护 PID",
                idleCleared.get().await(2, TimeUnit.SECONDS),
            )
            val deadline2 = System.nanoTime() + TimeUnit.SECONDS.toNanos(2)
            while (
                (!runawayProc.closedOutput.get() ||
                    !runawayProc.forceKilled.get() ||
                    !runawayProc.released.get()) && System.nanoTime() < deadline2
            ) {
                Thread.sleep(10L)
            }
            assertTrue("空闲超长行应关闭 outputStream", runawayProc.closedOutput.get())
            assertTrue("空闲超长行应 forceKill 失控进程", runawayProc.forceKilled.get())
            assertTrue("空闲超长行应调用 release()", runawayProc.released.get())
            assertNull(client.activePrimaryPid)
            assertEquals(listOf(7001, 0, 7002, 0), pidEvents.toList())
        } finally {
            client.shutdownAll()
        }
    }
}
