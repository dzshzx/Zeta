package com.dzshzx.zeta.phone

import java.io.BufferedInputStream
import java.io.ByteArrayInputStream
import java.io.Closeable
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.io.PipedInputStream
import java.io.PipedOutputStream
import java.util.Base64
import java.util.concurrent.Callable
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class PrivilegedDaemonProtocolTest {
    /**
     * 基于真实 JDK `PipedInputStream`/`PipedOutputStream` 连接 [PrivilegedDaemon.Server] 与
     * [PrivilegedDaemonClient] 的内存受控守护进程。
     *
     * 为避免短命测试线程写完 `PipedOutputStream` 后退出触发 JDK `PipedInputStream` 的 `Write end dead`
     * 假故障，客户端侧写入经单一常驻写入线程泵入真实 `PipedOutputStream`。
     */
    private class PipedDaemonProcess(
        val pid: Int,
        val uid: Int,
        handler: PrivilegedDaemon.CommandHandler,
        idleTimeoutMs: Long = 0L,
        rawServerBody: ((InputStream, OutputStream) -> Unit)? = null,
    ) : ManagedDaemonProcess {
        private val c2sIn = PipedInputStream(PIPE_BUFFER_BYTES)
        private val c2sOut = PipedOutputStream(c2sIn)
        private val s2cIn = PipedInputStream(PIPE_BUFFER_BYTES)
        private val s2cOut = PipedOutputStream(s2cIn)
        private val writerClosed = AtomicBoolean(false)
        private val alive = AtomicBoolean(true)
        private val exitedLatch = CountDownLatch(1)
        val forceKilled = AtomicBoolean(false)
        val cleanupCalled = AtomicBoolean(false)
        val shutdownSentLatch = CountDownLatch(1)
        val shutdownByeRepliedLatch = CountDownLatch(1)

        private val pipeWriter = Executors.newSingleThreadExecutor { r ->
            Thread(r, "test-pipe-writer-$pid").apply { isDaemon = true }
        }

        private val observedServerOut =
            object : OutputStream() {
                private val lineBuf = StringBuilder()

                override fun write(b: Int) {
                    s2cOut.write(b)
                    recordChar(b.toChar())
                }

                override fun write(b: ByteArray, off: Int, len: Int) {
                    s2cOut.write(b, off, len)
                    if (len <= 64) {
                        val s = String(b, off, len, Charsets.UTF_8)
                        if ("OK bye" in s) shutdownByeRepliedLatch.countDown()
                    }
                }

                override fun flush() {
                    s2cOut.flush()
                }

                override fun close() {
                    s2cOut.close()
                }

                private fun recordChar(c: Char) {
                    if (c == '\n') {
                        if ("OK bye" in lineBuf) shutdownByeRepliedLatch.countDown()
                        lineBuf.setLength(0)
                    } else if (lineBuf.length < 64) {
                        lineBuf.append(c)
                    }
                }
            }

        private val serverThread: Thread =
            Thread(
                    {
                        try {
                            if (rawServerBody != null) {
                                rawServerBody(c2sIn, observedServerOut)
                            } else {
                                PrivilegedDaemon.Server(
                                        input = c2sIn,
                                        output = observedServerOut,
                                        handler = handler,
                                        pid = pid,
                                        uid = uid,
                                        idleTimeoutMs = idleTimeoutMs,
                                        onCleanup = { cleanupCalled.set(true) },
                                    )
                                    .run()
                            }
                        } catch (_: Throwable) {
                            // 模拟进程异常退出或管道关闭
                        } finally {
                            closeQuietly(observedServerOut)
                            closeQuietly(c2sIn)
                            alive.set(false)
                            exitedLatch.countDown()
                        }
                    },
                    "test-daemon-server-$pid",
                )
                .apply {
                    isDaemon = true
                    start()
                }

        override val inputStream: InputStream
            get() = s2cIn

        override val outputStream: OutputStream =
            object : OutputStream() {
                override fun write(b: Int) {
                    write(byteArrayOf(b.toByte()), 0, 1)
                }

                override fun write(b: ByteArray, off: Int, len: Int) {
                    if (writerClosed.get()) throw IOException("pipe closed")
                    val copy = b.copyOfRange(off, off + len)
                    if (len <= 64) {
                        val txt = String(copy, Charsets.UTF_8)
                        if (" shutdown" in txt) shutdownSentLatch.countDown()
                    }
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
                    try {
                        future.get(5, TimeUnit.SECONDS)
                    } catch (e: java.util.concurrent.ExecutionException) {
                        val cause = e.cause
                        if (cause is IOException) throw cause
                        throw IOException("pipe write failed", cause)
                    } catch (e: InterruptedException) {
                        Thread.currentThread().interrupt()
                        throw IOException("pipe write interrupted", e)
                    } catch (t: Throwable) {
                        throw IOException("pipe write failed", t)
                    }
                }
            }

        override val isAlive: Boolean
            get() = alive.get()

        override fun exitsWithin(timeoutMs: Long): Boolean =
            exitedLatch.await(timeoutMs, TimeUnit.MILLISECONDS)

        /** 立即模拟服务端被 SIGKILL 强杀（不回包直接断开 stdout/stdin 管道）。 */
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
            if (!Thread.currentThread().isInterrupted) {
                try {
                    exitedLatch.await(1_000L, TimeUnit.MILLISECONDS)
                } catch (_: InterruptedException) {
                    Thread.currentThread().interrupt()
                }
            }
        }

        private fun closeQuietly(closeable: Closeable) {
            try {
                closeable.close()
            } catch (_: Throwable) {}
        }
    }

    private fun monoClockMs(): () -> Long = { (System.nanoTime() / 1_000_000L).coerceAtLeast(1L) }

    @Test
    fun concurrentRpcListTasksIsNotBlockedBy500msInjectSwipe() {
        val swipeStarted = CountDownLatch(1)
        val swipeElapsedMs = AtomicLong(0L)
        val sampleTasks =
            listOf(
                RootTask(
                    id = 42,
                    displayId = 0,
                    packageName = "com.example.shop",
                    visible = true,
                    topActivity = "com.example.shop/.MainActivity",
                ),
            )
        val encodedTasks = PrivilegedActions.encodeTasksTsv(sampleTasks)
        val client =
            PrivilegedDaemonClient(
                launcher = { role ->
                    assertEquals(DaemonRole.PRIMARY, role)
                    PipedDaemonProcess(
                        pid = 1001,
                        uid = PrivilegedActions.SYSTEM_UID,
                        handler = { lane, op, _ ->
                            when (op) {
                                "ping" -> PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                "swipe" -> {
                                    assertEquals(PrivilegedDaemon.LANE_INJECT, lane)
                                    val t0 = System.nanoTime()
                                    swipeStarted.countDown()
                                    Thread.sleep(500L)
                                    swipeElapsedMs.set((System.nanoTime() - t0) / 1_000_000L)
                                    PrivilegedDaemon.CommandResultFrame.Ok()
                                }
                                "list_tasks" -> {
                                    assertEquals(PrivilegedDaemon.LANE_RPC, lane)
                                    PrivilegedDaemon.CommandResultFrame.Ok(encodedTasks)
                                }
                                else ->
                                    PrivilegedDaemon.CommandResultFrame.Err(
                                        PrivilegedActions.ERR_UNSUPPORTED,
                                    )
                            }
                        },
                    )
                },
                clockMs = monoClockMs(),
            )
        try {
            // 先预热连接，确保测量不包含首次拉起耗时
            assertTrue(client.ping())

            val swipeOutcome = AtomicReference<InjectOutcome>()
            val swipeThread =
                Thread(
                        {
                            swipeOutcome.set(
                                client.injectSwipe(0, 100, 900, 100, 200, durationMs = 500L),
                            )
                        },
                    )
                    .apply { start() }

            assertTrue("swipe 应在 2s 内进入执行", swipeStarted.await(2, TimeUnit.SECONDS))

            val rpcStartNs = System.nanoTime()
            val tasks = client.listTasks()
            val rpcElapsedMs = (System.nanoTime() - rpcStartNs) / 1_000_000L
            println(
                "[PrivilegedDaemonProtocolTest] concurrent R-lane list_tasks during 500ms I-lane swipe elapsed=${rpcElapsedMs}ms",
            )

            assertNotNull(tasks)
            assertEquals(1, tasks!!.size)
            assertEquals(42, tasks[0].id)
            assertEquals("com.example.shop", tasks[0].packageName)
            assertTrue(
                "并发 R 通道 list_tasks 应远快于 500ms swipe（放宽阈值 <100ms），实测 ${rpcElapsedMs}ms",
                rpcElapsedMs < 100L,
            )

            swipeThread.join(3_000L)
            assertFalse("swipe 线程应正常结束", swipeThread.isAlive)
            assertEquals(InjectOutcome.INJECTED, swipeOutcome.get())
            assertTrue(
                "swipe 实际执行时长应 >=450ms，实测 ${swipeElapsedMs.get()}ms",
                swipeElapsedMs.get() >= 450L,
            )
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun concurrentLarge400KbBase64AndShortRepliesHaveZeroInterleaving() {
        val rawBytesA = ByteArray(360 * 1024) { idx -> ((idx * 31 + 7) and 0xFF).toByte() }
        val rawBytesB = ByteArray(380 * 1024) { idx -> ((idx * 17 + 13) and 0xFF).toByte() }
        val largeB64A = Base64.getEncoder().encodeToString(rawBytesA)
        val largeB64B = Base64.getEncoder().encodeToString(rawBytesB)
        assertTrue("大报文 A 必须 > 400KB，当前 ${largeB64A.length}", largeB64A.length > 450_000)
        assertTrue("大报文 B 必须 > 400KB，当前 ${largeB64B.length}", largeB64B.length > 450_000)

        val client =
            PrivilegedDaemonClient(
                launcher = {
                    PipedDaemonProcess(
                        pid = 1002,
                        uid = PrivilegedActions.SYSTEM_UID,
                        handler = { _, op, args ->
                            when (op) {
                                "ping" -> PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                "large_a" ->
                                    PrivilegedDaemon.CommandResultFrame.Ok("1080 2400 0 $largeB64A")
                                "large_b" ->
                                    PrivilegedDaemon.CommandResultFrame.Ok("720 1600 1 $largeB64B")
                                "short" ->
                                    PrivilegedDaemon.CommandResultFrame.Ok(
                                        "token_${args.firstOrNull()}",
                                    )
                                "tap" -> PrivilegedDaemon.CommandResultFrame.Ok()
                                else ->
                                    PrivilegedDaemon.CommandResultFrame.Err(
                                        PrivilegedActions.ERR_UNSUPPORTED,
                                    )
                            }
                        },
                    )
                },
                clockMs = monoClockMs(),
            )
        val pool = Executors.newFixedThreadPool(8)
        try {
            assertTrue(client.ping())

            val startGate = CountDownLatch(1)
            val tasks = ArrayList<java.util.concurrent.Future<String?>>()

            // 并发发起 4 次 >450KB 大响应 + 24 次短响应 + 4 次 I 通道短输入，争夺同一 stdout 管道
            repeat(2) {
                tasks +=
                    pool.submit(
                        Callable {
                            startGate.await(5, TimeUnit.SECONDS)
                            val res =
                                client.callRaw(
                                    PrivilegedDaemon.LANE_RPC,
                                    "large_a",
                                    timeoutMs = 5_000L,
                                )
                            val ok = res as? RpcResult.Ok ?: return@Callable "large_a failed: $res"
                            val expected = "1080 2400 0 $largeB64A"
                            if (ok.payload != expected) {
                                "large_a mismatch len=${ok.payload.length} expected=${expected.length}"
                            } else null
                        },
                    )
                tasks +=
                    pool.submit(
                        Callable {
                            startGate.await(5, TimeUnit.SECONDS)
                            val res =
                                client.callRaw(
                                    PrivilegedDaemon.LANE_RPC,
                                    "large_b",
                                    timeoutMs = 5_000L,
                                )
                            val ok = res as? RpcResult.Ok ?: return@Callable "large_b failed: $res"
                            val expected = "720 1600 1 $largeB64B"
                            if (ok.payload != expected) {
                                "large_b mismatch len=${ok.payload.length} expected=${expected.length}"
                            } else null
                        },
                    )
            }
            for (i in 0 until 24) {
                tasks +=
                    pool.submit(
                        Callable {
                            startGate.await(5, TimeUnit.SECONDS)
                            val res =
                                client.callRaw(
                                    PrivilegedDaemon.LANE_RPC,
                                    "short $i",
                                    timeoutMs = 5_000L,
                                )
                            val ok = res as? RpcResult.Ok ?: return@Callable "short $i failed: $res"
                            if (ok.payload != "token_$i") "short $i got '${ok.payload}'" else null
                        },
                    )
            }
            for (i in 0 until 4) {
                tasks +=
                    pool.submit(
                        Callable {
                            startGate.await(5, TimeUnit.SECONDS)
                            val outcome = client.injectTap(0, 10 + i, 20 + i, 5L)
                            if (outcome != InjectOutcome.INJECTED) "tap $i got $outcome" else null
                        },
                    )
            }

            startGate.countDown()
            val failures = tasks.mapNotNull { it.get(10, TimeUnit.SECONDS) }
            assertTrue("并发大报文与短响应出现错位/损坏：$failures", failures.isEmpty())
        } finally {
            pool.shutdownNow()
            client.shutdownAll()
        }
    }

    @Test
    fun idempotentRpcAutoRestartsAndRetriesOnEof() {
        val launches = AtomicInteger(0)
        val serverCalls = AtomicInteger(0)
        val expectedTask =
            RootTask(7, 0, "com.example.retry", true, "com.example.retry/.HomeActivity")
        val encoded = PrivilegedActions.encodeTasksTsv(listOf(expectedTask))

        val client =
            PrivilegedDaemonClient(
                launcher = {
                    val seq = launches.incrementAndGet()
                    val procRef = AtomicReference<PipedDaemonProcess>()
                    val proc =
                        PipedDaemonProcess(
                            pid = 2000 + seq,
                            uid = PrivilegedActions.SYSTEM_UID,
                            handler = { _, op, _ ->
                                if (op == "list_tasks") {
                                    val count = serverCalls.incrementAndGet()
                                    if (count == 1) {
                                        procRef.get().crashImmediately()
                                        throw InterruptedException("simulated crash")
                                    }
                                    PrivilegedDaemon.CommandResultFrame.Ok(encoded)
                                } else {
                                    PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                }
                            },
                        )
                    procRef.set(proc)
                    proc
                },
                clockMs = monoClockMs(),
            )
        try {
            val tasks = client.listTasks()
            assertNotNull("幂等 list_tasks 遇 EOF 应自动重启并重试成功", tasks)
            assertEquals(1, tasks!!.size)
            assertEquals(7, tasks[0].id)
            assertEquals("com.example.retry", tasks[0].packageName)
            assertEquals(2, launches.get())
            assertEquals(2, serverCalls.get())
            assertEquals(2002, client.activePrimaryPid)
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun nonIdempotentOpsReturnUncertainOnEofAfterFlushWithoutRetry() {
        // 1. tap 遇 EOF
        verifyNonIdempotentEofNoRetry("tap") { client ->
            val outcome = client.injectTap(0, 120, 240, 25L)
            assertEquals(InjectOutcome.UNCERTAIN, outcome)
        }
        // 2. swipe 遇 EOF
        verifyNonIdempotentEofNoRetry("swipe") { client ->
            val outcome = client.injectSwipe(0, 100, 800, 100, 200, 220L)
            assertEquals(InjectOutcome.UNCERTAIN, outcome)
        }
        // 3. start_activity 遇 EOF
        verifyNonIdempotentEofNoRetry("start_activity") { client ->
            val res =
                client.startActivity(
                    displayId = 0,
                    userId = 0,
                    flags = 0,
                    noAnim = true,
                    action = "android.intent.action.MAIN",
                    category = null,
                    uri = null,
                    pkg = "com.example.demo",
                    component = null,
                )
            assertEquals(RpcResult.Uncertain, res)
        }
    }

    private fun verifyNonIdempotentEofNoRetry(
        expectedOp: String,
        invoke: (PrivilegedDaemonClient) -> Unit,
    ) {
        val launches = AtomicInteger(0)
        val received = AtomicInteger(0)
        val client =
            PrivilegedDaemonClient(
                launcher = {
                    val seq = launches.incrementAndGet()
                    val procRef = AtomicReference<PipedDaemonProcess>()
                    val proc =
                        PipedDaemonProcess(
                            pid = 2100 + seq,
                            uid = PrivilegedActions.SYSTEM_UID,
                            handler = { _, op, _ ->
                                if (op == expectedOp) {
                                    received.incrementAndGet()
                                    procRef.get().crashImmediately()
                                    throw InterruptedException("crash after flush")
                                }
                                PrivilegedDaemon.CommandResultFrame.Ok("pong")
                            },
                        )
                    procRef.set(proc)
                    proc
                },
                clockMs = monoClockMs(),
            )
        try {
            invoke(client)
            assertEquals("$expectedOp 绝不能重发，服务端只能收到 1 次", 1, received.get())
            assertEquals("$expectedOp 遇 EOF 不得自动拉起第二进程重发", 1, launches.get())
            assertNull("$expectedOp 遇 EOF 后应立即回收当前会话", client.activePrimaryPid)
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun nonIdempotentOpsReturnUncertainOnTimeoutWithoutRetry() {
        // 用短超时验证 tap / swipe / start_activity 超时立即回收且绝不重发
        verifyNonIdempotentTimeoutNoRetry("tap", PrivilegedDaemon.LANE_INJECT) { client ->
            val res =
                client.callRaw(
                    lane = PrivilegedDaemon.LANE_INJECT,
                    command = "tap 0 100 200 25",
                    timeoutMs = 150L,
                    idempotent = false,
                )
            assertEquals(RpcResult.Uncertain, res)
            assertEquals(InjectOutcome.UNCERTAIN, PrivilegedDaemonClient.toInjectOutcome(res))
        }
        verifyNonIdempotentTimeoutNoRetry("swipe", PrivilegedDaemon.LANE_INJECT) { client ->
            val res =
                client.callRaw(
                    lane = PrivilegedDaemon.LANE_INJECT,
                    command = "swipe 0 10 20 300 400 220 0 0",
                    timeoutMs = 150L,
                    idempotent = false,
                )
            assertEquals(RpcResult.Uncertain, res)
            assertEquals(InjectOutcome.UNCERTAIN, PrivilegedDaemonClient.toInjectOutcome(res))
        }
        verifyNonIdempotentTimeoutNoRetry("start_activity", PrivilegedDaemon.LANE_RPC) { client ->
            val res =
                client.callRaw(
                    lane = PrivilegedDaemon.LANE_RPC,
                    command = "start_activity 0 0 0 1 - - - - -",
                    timeoutMs = 150L,
                    idempotent = false,
                )
            assertEquals(RpcResult.Uncertain, res)
        }
        // 同步验证公开 injectTap 入口超时（BASE_TIMEOUT_MS=2s）同样返回 UNCERTAIN 且仅送达 1 次
        verifyNonIdempotentTimeoutNoRetry("tap", PrivilegedDaemon.LANE_INJECT) { client ->
            val outcome = client.injectTap(0, 50, 60, 25L)
            assertEquals(InjectOutcome.UNCERTAIN, outcome)
        }
    }

    private fun verifyNonIdempotentTimeoutNoRetry(
        expectedOp: String,
        expectedLane: String,
        invoke: (PrivilegedDaemonClient) -> Unit,
    ) {
        val launches = AtomicInteger(0)
        val received = AtomicInteger(0)
        val procRef = AtomicReference<PipedDaemonProcess>()
        val client =
            PrivilegedDaemonClient(
                launcher = {
                    val seq = launches.incrementAndGet()
                    PipedDaemonProcess(
                            pid = 2200 + seq,
                            uid = PrivilegedActions.SYSTEM_UID,
                            handler = { lane, op, _ ->
                                if (op == expectedOp) {
                                    assertEquals(expectedLane, lane)
                                    received.incrementAndGet()
                                    Thread.sleep(10_000L)
                                }
                                PrivilegedDaemon.CommandResultFrame.Ok("pong")
                            },
                        )
                        .also { procRef.set(it) }
                },
                clockMs = monoClockMs(),
            )
        try {
            invoke(client)
            assertEquals("$expectedOp 超时绝不能重发，服务端只能收到 1 次", 1, received.get())
            assertEquals("$expectedOp 超时不得拉起第二进程重发", 1, launches.get())
            assertNull("$expectedOp 超时后应立即回收会话", client.activePrimaryPid)
            assertTrue("超时后旧守护进程应已退出或被强杀", procRef.get().exitsWithin(1_500L))
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun interruptDuringWaitReturnsPromptlyPreservesFlagAndDoesNotDeadlock() {
        val rpcEntered = CountDownLatch(1)
        val rpcRelease = CountDownLatch(1)
        val injectEntered = CountDownLatch(1)
        val injectRelease = CountDownLatch(1)
        val launches = AtomicInteger(0)

        val client =
            PrivilegedDaemonClient(
                launcher = {
                    val seq = launches.incrementAndGet()
                    PipedDaemonProcess(
                        pid = 2300 + seq,
                        uid = PrivilegedActions.SYSTEM_UID,
                        handler = { _, op, _ ->
                            when (op) {
                                "ping" -> PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                "slow_rpc" -> {
                                    rpcEntered.countDown()
                                    rpcRelease.await(5, TimeUnit.SECONDS)
                                    PrivilegedDaemon.CommandResultFrame.Ok("late")
                                }
                                "swipe" -> {
                                    injectEntered.countDown()
                                    injectRelease.await(5, TimeUnit.SECONDS)
                                    PrivilegedDaemon.CommandResultFrame.Ok()
                                }
                                else -> PrivilegedDaemon.CommandResultFrame.Ok()
                            }
                        },
                    )
                },
                clockMs = monoClockMs(),
            )
        try {
            assertTrue(client.ping())

            // 1. R 通道等待期间被中断
            val rpcResult = AtomicReference<RpcResult>()
            val rpcInterrupted = AtomicBoolean(false)
            val rpcElapsed = AtomicLong(-1L)
            val rpcWorker =
                Thread(
                        {
                            val t0 = System.nanoTime()
                            rpcResult.set(
                                client.callRaw(
                                    lane = PrivilegedDaemon.LANE_RPC,
                                    command = "slow_rpc",
                                    timeoutMs = 5_000L,
                                    idempotent = true,
                                ),
                            )
                            rpcElapsed.set((System.nanoTime() - t0) / 1_000_000L)
                            rpcInterrupted.set(Thread.currentThread().isInterrupted)
                            Thread.interrupted()
                        },
                    )
                    .apply { start() }

            assertTrue(rpcEntered.await(2, TimeUnit.SECONDS))
            rpcWorker.interrupt()
            rpcWorker.join(2_000L)
            assertFalse("R 通道被中断后应迅速退出", rpcWorker.isAlive)
            assertEquals(RpcResult.Unavailable, rpcResult.get())
            assertTrue("R 通道被中断后必须保留线程中断标志", rpcInterrupted.get())
            assertTrue("R 通道中断应迅速返回（<500ms），实测 ${rpcElapsed.get()}ms", rpcElapsed.get() < 500L)
            rpcRelease.countDown()
            assertTrue("R 通道中断后客户端不得死锁，后续 ping 应正常成功", client.ping())

            // 2. I 通道等待期间被中断
            val injectOutcome = AtomicReference<InjectOutcome>()
            val injectInterrupted = AtomicBoolean(false)
            val injectElapsed = AtomicLong(-1L)
            val injectWorker =
                Thread(
                        {
                            val t0 = System.nanoTime()
                            injectOutcome.set(
                                client.injectSwipe(0, 100, 900, 100, 200, durationMs = 500L),
                            )
                            injectElapsed.set((System.nanoTime() - t0) / 1_000_000L)
                            injectInterrupted.set(Thread.currentThread().isInterrupted)
                            Thread.interrupted()
                        },
                    )
                    .apply { start() }

            assertTrue(injectEntered.await(2, TimeUnit.SECONDS))
            injectWorker.interrupt()
            injectWorker.join(2_000L)
            assertFalse("I 通道被中断后应迅速退出", injectWorker.isAlive)
            assertEquals(InjectOutcome.UNCERTAIN, injectOutcome.get())
            assertTrue("I 通道被中断后必须保留线程中断标志", injectInterrupted.get())
            assertTrue(
                "I 通道中断应迅速返回（<500ms），实测 ${injectElapsed.get()}ms",
                injectElapsed.get() < 500L,
            )
            injectRelease.countDown()
            assertTrue("I 通道中断并回收后客户端不得死锁，后续 ping 应重启成功", client.ping())
        } finally {
            rpcRelease.countDown()
            injectRelease.countDown()
            client.shutdownAll()
        }
    }

    @Test
    fun oversizedResponseLineExceedingMaxLineBytesDisconnectsImmediately() {
        // 1. 直接验证 readBoundedLine 边界：恰好 maxBytes 通过，超 1 字节即抛出
        val exactLine = "A".repeat(64)
        val okRead =
            PrivilegedDaemonClient.readBoundedLine(
                BufferedInputStream(
                    ByteArrayInputStream("$exactLine\n".toByteArray(Charsets.UTF_8)),
                ),
                maxBytes = 64,
            )
        assertEquals(exactLine, okRead)

        val overLine = "B".repeat(65)
        try {
            PrivilegedDaemonClient.readBoundedLine(
                BufferedInputStream(
                    ByteArrayInputStream("$overLine\n".toByteArray(Charsets.UTF_8)),
                ),
                maxBytes = 64,
            )
            fail("超过 maxBytes 的单行必须立即抛出异常防 OOM")
        } catch (_: RuntimeException) {
            // 预期命中 LineTooLongException
        }

        // 2. 端到端管道验证：返回 200KB 行超过 maxLineBytes=1024 时立即断开并回收进程，不死锁
        val procRef = AtomicReference<PipedDaemonProcess>()
        val client =
            PrivilegedDaemonClient(
                launcher = {
                    PipedDaemonProcess(
                            pid = 2401,
                            uid = PrivilegedActions.SYSTEM_UID,
                            handler = { _, op, _ ->
                                when (op) {
                                    "ping" -> PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                    "huge" ->
                                        PrivilegedDaemon.CommandResultFrame.Ok(
                                            "X".repeat(200 * 1024),
                                        )
                                    else -> PrivilegedDaemon.CommandResultFrame.Ok()
                                }
                            },
                        )
                        .also { procRef.set(it) }
                },
                clockMs = monoClockMs(),
                maxLineBytes = 1024,
            )
        try {
            assertTrue(client.ping())
            assertEquals(2401, client.activePrimaryPid)

            val res =
                client.callRaw(
                    lane = PrivilegedDaemon.LANE_RPC,
                    command = "huge",
                    timeoutMs = 2_000L,
                    idempotent = false,
                )
            assertEquals(RpcResult.Uncertain, res)
            assertNull("单行超限后必须立即断开当前会话", client.activePrimaryPid)
            assertTrue("单行超限后旧进程必须退出", procRef.get().exitsWithin(2_000L))
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun consecutiveStartupAndCrashFailuresTriggerSixtySecondNegativeCache() {
        // 1. 启动失败（PD_ERR / 无 ready）触发 60s 负缓存
        val fakeClock = AtomicLong(10_000L)
        val startupLaunches = AtomicInteger(0)
        val failUntil = AtomicBoolean(true)
        val startupClient =
            PrivilegedDaemonClient(
                launcher = {
                    val seq = startupLaunches.incrementAndGet()
                    if (failUntil.get()) {
                        PipedDaemonProcess(
                            pid = 2500 + seq,
                            uid = PrivilegedActions.SYSTEM_UID,
                            handler = { _, _, _ -> PrivilegedDaemon.CommandResultFrame.Ok() },
                            rawServerBody = { _, out ->
                                out.write(
                                    "${PrivilegedDaemon.ERR_PREFIX}unsupported uid=10123\n"
                                        .toByteArray(),
                                )
                                out.flush()
                            },
                        )
                    } else {
                        PipedDaemonProcess(
                            pid = 2500 + seq,
                            uid = PrivilegedActions.SYSTEM_UID,
                            handler = { _, _, _ -> PrivilegedDaemon.CommandResultFrame.Ok("pong") },
                        )
                    }
                },
                clockMs = { fakeClock.get() },
            )
        try {
            assertFalse(startupClient.ping())
            assertEquals(1, startupLaunches.get())

            // 59_999ms 内全部命中负缓存，不再触发 launcher
            fakeClock.addAndGet(30_000L)
            assertFalse(startupClient.ping())
            assertEquals(1, startupLaunches.get())

            fakeClock.addAndGet(29_999L)
            assertFalse(startupClient.ping())
            assertEquals(1, startupLaunches.get())

            // 满 60_000ms 后解除负缓存并恢复成功
            failUntil.set(false)
            fakeClock.addAndGet(1L)
            assertTrue(startupClient.ping())
            assertEquals(2, startupLaunches.get())
        } finally {
            startupClient.shutdownAll()
        }

        // 2. 启动后连续 2 次无成功闪退（CRASH_NEG_CACHE_THRESHOLD = 2）触发 60s 负缓存
        val crashClock = AtomicLong(50_000L)
        val crashLaunches = AtomicInteger(0)
        val shouldCrash = AtomicBoolean(true)
        val crashClient =
            PrivilegedDaemonClient(
                launcher = {
                    val seq = crashLaunches.incrementAndGet()
                    val ref = AtomicReference<PipedDaemonProcess>()
                    PipedDaemonProcess(
                            pid = 2600 + seq,
                            uid = PrivilegedActions.SYSTEM_UID,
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
                clockMs = { crashClock.get() },
            )
        try {
            // 幂等 ping 自动重试一次：连续 2 次闪退触达阈值写入负缓存
            assertFalse(crashClient.ping())
            assertEquals(2, crashLaunches.get())

            crashClock.addAndGet(59_000L)
            assertFalse(crashClient.ping())
            assertEquals("负缓存窗口内不应继续拉起守护进程", 2, crashLaunches.get())

            shouldCrash.set(false)
            crashClock.addAndGet(1_000L)
            assertTrue(crashClient.ping())
            assertEquals(3, crashLaunches.get())
        } finally {
            crashClient.shutdownAll()
        }
    }

    @Test
    fun clipboardCompanionStartsLazilyAndShutsDownAfterIdleTimeout() {
        val primaryLaunches = AtomicInteger(0)
        val clipboardLaunches = AtomicInteger(0)
        val firstClipboardProc = AtomicReference<PipedDaemonProcess>()
        val clipStore = AtomicReference("initial-clip")

        val client =
            PrivilegedDaemonClient(
                launcher = { role ->
                    when (role) {
                        DaemonRole.PRIMARY -> {
                            val seq = primaryLaunches.incrementAndGet()
                            PipedDaemonProcess(
                                pid = 3000 + seq,
                                uid = PrivilegedActions.SYSTEM_UID,
                                handler = { _, op, _ ->
                                    when (op) {
                                        "ping" -> PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                        else ->
                                            PrivilegedDaemon.CommandResultFrame.Err(
                                                PrivilegedActions.ERR_UNSUPPORTED,
                                            )
                                    }
                                },
                            )
                        }
                        DaemonRole.CLIPBOARD -> {
                            val seq = clipboardLaunches.incrementAndGet()
                            PipedDaemonProcess(
                                    pid = 3100 + seq,
                                    uid = PrivilegedActions.SHELL_UID,
                                    handler = { _, op, args ->
                                        when (op) {
                                            "clip_get" -> {
                                                val v = clipStore.get()
                                                if (v.isNullOrEmpty()) {
                                                    PrivilegedDaemon.CommandResultFrame.Ok("EMPTY")
                                                } else {
                                                    PrivilegedDaemon.CommandResultFrame.Ok(
                                                        "TEXT ${PrivilegedDaemon.encodeB64(v)}",
                                                    )
                                                }
                                            }
                                            "clip_set" -> {
                                                val raw = args.firstOrNull()
                                                clipStore.set(
                                                    if (raw == null || raw == "-") null
                                                    else
                                                        String(
                                                            Base64.getDecoder().decode(raw),
                                                            Charsets.UTF_8,
                                                        ),
                                                )
                                                PrivilegedDaemon.CommandResultFrame.Ok()
                                            }
                                            else ->
                                                PrivilegedDaemon.CommandResultFrame.Err(
                                                    PrivilegedActions.ERR_UNSUPPORTED,
                                                )
                                        }
                                    },
                                )
                                .also { if (seq == 1) firstClipboardProc.set(it) }
                        }
                    }
                },
                clockMs = monoClockMs(),
                clipboardIdleTimeoutMs = 150L,
            )
        try {
            // 主守护启动（uid=1000）时绝不预先拉起剪贴板伴生守护
            assertTrue(client.ping())
            assertEquals(PrivilegedActions.SYSTEM_UID, client.activePrimaryUid)
            assertEquals(1, primaryLaunches.get())
            assertEquals(0, clipboardLaunches.get())

            // 首次读剪贴板按需懒起 uid=2000 伴生守护
            val firstGet = client.clipboardGet() as? RpcResult.Ok
            assertNotNull(firstGet)
            assertEquals(
                PrivilegedActions.ClipboardReadResult.Text("initial-clip"),
                PrivilegedDaemonClient.parseClipboardOk(firstGet!!.payload),
            )
            assertEquals(1, clipboardLaunches.get())

            val companion = firstClipboardProc.get()
            assertNotNull(companion)
            assertTrue(
                "空闲超时后客户端应发送 shutdown 指令",
                companion.shutdownSentLatch.await(2, TimeUnit.SECONDS),
            )
            assertTrue(
                "剪贴板伴生守护收到 shutdown 应回 OK bye",
                companion.shutdownByeRepliedLatch.await(2, TimeUnit.SECONDS),
            )
            assertTrue("剪贴板伴生守护应优雅退出", companion.exitsWithin(2_000L))
            assertFalse("优雅 shutdown 退出不应走 forceKill", companion.forceKilled.get())
            assertTrue("退出时应执行 onCleanup", companion.cleanupCalled.get())

            // 空闲退出后再次访问剪贴板可按需重新懒起
            assertTrue(client.clipboardSet("after-idle") is RpcResult.Ok)
            assertEquals(2, clipboardLaunches.get())
            val secondGet = client.clipboardGet() as? RpcResult.Ok
            assertNotNull(secondGet)
            assertEquals(
                PrivilegedActions.ClipboardReadResult.Text("after-idle"),
                PrivilegedDaemonClient.parseClipboardOk(secondGet!!.payload),
            )
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun shizukuModeUid2000PrimaryReusesPrimaryForClipboardWithoutSecondProcess() {
        val primaryLaunches = AtomicInteger(0)
        val clipboardLaunches = AtomicInteger(0)
        val clipStore = AtomicReference<String?>(null)

        val client =
            PrivilegedDaemonClient(
                launcher = { role ->
                    when (role) {
                        DaemonRole.PRIMARY -> {
                            val seq = primaryLaunches.incrementAndGet()
                            PipedDaemonProcess(
                                pid = 4000 + seq,
                                uid = PrivilegedActions.SHELL_UID,
                                handler = { _, op, args ->
                                    when (op) {
                                        "ping" -> PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                        "clip_set" -> {
                                            val raw = args.firstOrNull()
                                            clipStore.set(
                                                if (raw == null || raw == "-") null
                                                else
                                                    String(
                                                        Base64.getDecoder().decode(raw),
                                                        Charsets.UTF_8,
                                                    ),
                                            )
                                            PrivilegedDaemon.CommandResultFrame.Ok()
                                        }
                                        "clip_get" -> {
                                            val v = clipStore.get()
                                            if (v == null) {
                                                PrivilegedDaemon.CommandResultFrame.Ok("EMPTY")
                                            } else {
                                                PrivilegedDaemon.CommandResultFrame.Ok(
                                                    "TEXT ${PrivilegedDaemon.encodeB64(v)}",
                                                )
                                            }
                                        }
                                        else ->
                                            PrivilegedDaemon.CommandResultFrame.Err(
                                                PrivilegedActions.ERR_UNSUPPORTED,
                                            )
                                    }
                                },
                            )
                        }
                        DaemonRole.CLIPBOARD -> {
                            clipboardLaunches.incrementAndGet()
                            fail("主守护已为 uid=2000（Shizuku 模式）时绝不应再启动 CLIPBOARD 第二进程")
                            null
                        }
                    }
                },
                clockMs = monoClockMs(),
            )
        try {
            assertTrue(client.ping())
            assertEquals(PrivilegedActions.SHELL_UID, client.activePrimaryUid)
            assertEquals(1, primaryLaunches.get())
            assertEquals(0, clipboardLaunches.get())

            assertTrue(client.clipboardSet("shizuku-direct") is RpcResult.Ok)
            val read = client.clipboardGet() as? RpcResult.Ok
            assertNotNull(read)
            assertEquals(
                PrivilegedActions.ClipboardReadResult.Text("shizuku-direct"),
                PrivilegedDaemonClient.parseClipboardOk(read!!.payload),
            )
            assertEquals("Shizuku uid=2000 模式下剪贴板必须复用主守护", 0, clipboardLaunches.get())
            assertEquals(1, primaryLaunches.get())
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun emptyOptionalArgsPreservePositionAndInvalidArgsRejectWithoutBreakingFrameSync() {
        assertEquals("-", PrivilegedDaemon.encodeB64Opt(null))
        assertEquals("-", PrivilegedDaemon.encodeB64Opt(""))

        val serverRejectedOps = AtomicInteger(0)
        val capturedResolve = AtomicReference<List<String>>()
        val capturedStartA = AtomicReference<List<String>>()
        val capturedStartB = AtomicReference<List<String>>()
        val startCount = AtomicInteger(0)

        fun decodeOpt(token: String): String? =
            if (token == "-") null else String(Base64.getDecoder().decode(token), Charsets.UTF_8)

        val client =
            PrivilegedDaemonClient(
                launcher = {
                    PipedDaemonProcess(
                        pid = 4101,
                        uid = PrivilegedActions.SYSTEM_UID,
                        handler = { _, op, args ->
                            when (op) {
                                "ping" -> PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                "resolve_activity" -> {
                                    capturedResolve.set(args.toList())
                                    PrivilegedDaemon.CommandResultFrame.Ok(
                                        "com.example.browser/.WebActivity",
                                    )
                                }
                                "start_activity" -> {
                                    if (startCount.incrementAndGet() == 1) {
                                        capturedStartA.set(args.toList())
                                    } else {
                                        capturedStartB.set(args.toList())
                                    }
                                    PrivilegedDaemon.CommandResultFrame.Ok("0")
                                }
                                "appops_get",
                                "appops_set",
                                "statusbar" -> {
                                    serverRejectedOps.incrementAndGet()
                                    PrivilegedDaemon.CommandResultFrame.Ok()
                                }
                                else ->
                                    PrivilegedDaemon.CommandResultFrame.Err(
                                        PrivilegedActions.ERR_UNSUPPORTED,
                                    )
                            }
                        },
                    )
                },
                clockMs = monoClockMs(),
            )
        try {
            assertTrue(client.ping())
            val initialPid = client.activePrimaryPid
            assertEquals(4101, initialPid)

            // 1. resolveActivity 传空串 action="" 时必须占位 "-"，后续 uri/pkg 零左移错位
            val resolved =
                client.resolveActivity(
                    userId = 10,
                    action = "",
                    uri = "https://example.com",
                    pkg = "com.example.browser",
                )
            assertEquals(RpcResult.Ok("com.example.browser/.WebActivity"), resolved)
            val rArgs = capturedResolve.get()
            assertNotNull(rArgs)
            assertEquals(4, rArgs.size)
            assertEquals("10", rArgs[0])
            assertEquals("-", rArgs[1])
            assertEquals("https://example.com", decodeOpt(rArgs[2]))
            assertEquals("com.example.browser", decodeOpt(rArgs[3]))

            // 2. startActivity 传空串 action="" / category="" / component="" 时 9 参位置完整对齐
            val startA =
                client.startActivity(
                    displayId = 3,
                    userId = 10,
                    flags = 0x10000000,
                    noAnim = true,
                    action = "",
                    category = "",
                    uri = "https://example.com/item",
                    pkg = "com.example.browser",
                    component = "",
                )
            assertEquals(RpcResult.Ok("0"), startA)
            val sArgsA = capturedStartA.get()
            assertNotNull(sArgsA)
            assertEquals(9, sArgsA.size)
            assertEquals(listOf("3", "10", "268435456", "1"), sArgsA.subList(0, 4))
            assertEquals("-", sArgsA[4])
            assertEquals("-", sArgsA[5])
            assertEquals("https://example.com/item", decodeOpt(sArgsA[6]))
            assertEquals("com.example.browser", decodeOpt(sArgsA[7]))
            assertEquals("-", sArgsA[8])

            val startB =
                client.startActivity(
                    displayId = 0,
                    userId = 0,
                    flags = 0,
                    noAnim = false,
                    action = "android.intent.action.VIEW",
                    category = "",
                    uri = "",
                    pkg = "",
                    component = "com.example.app/.MainActivity",
                )
            assertEquals(RpcResult.Ok("0"), startB)
            val sArgsB = capturedStartB.get()
            assertNotNull(sArgsB)
            assertEquals(9, sArgsB.size)
            assertEquals("android.intent.action.VIEW", decodeOpt(sArgsB[4]))
            assertEquals("-", sArgsB[5])
            assertEquals("-", sArgsB[6])
            assertEquals("-", sArgsB[7])
            assertEquals("com.example.app/.MainActivity", decodeOpt(sArgsB[8]))

            // 3. appOpsGet / appOpsSet / statusBar / callRaw 传入空白或换行非法串在写管前即拦截报 ERR_BAD_ARGS
            val invalidCalls =
                listOf(
                    client.appOpsGet(0, "com.example.app\n0 R shutdown", 32),
                    client.appOpsGet(0, "com.example.app extra", 32),
                    client.appOpsGet(0, "", 32),
                    client.appOpsSet(0, "com.example.app", 32, "ignore\n0 R shutdown"),
                    client.appOpsSet(0, "com.example.app\r", 32, "allow"),
                    client.statusBar("collapse\n0 R shutdown"),
                    client.statusBar("collapse extra"),
                    client.statusBar(""),
                    client.callRaw(PrivilegedDaemon.LANE_RPC, "ping\n0 R shutdown"),
                )
            for (res in invalidCalls) {
                val err = res as? RpcResult.Err
                assertNotNull("非法参数应直接返回 RpcResult.Err，实得 $res", err)
                assertEquals(PrivilegedActions.ERR_BAD_ARGS, err!!.code)
            }
            assertEquals("被拦截的非法帧绝不能写入管道到达服务端", 0, serverRejectedOps.get())

            // 4. 拦截后不破坏同一会话的帧同步，后续 ping 仍在原进程立即成功
            assertTrue("非法参数被拒后后续 ping 必须保持帧同步", client.ping())
            assertEquals(initialPid, client.activePrimaryPid)
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun coldStartClipboardOnSharesPrimaryLauncherReusesPrimaryWithoutSecondProcess() {
        val primaryLaunches = AtomicInteger(0)
        val clipboardLaunches = AtomicInteger(0)
        val clipStore = AtomicReference<String?>(null)

        val singleInstanceLauncher =
            object : DaemonLauncher {
                override fun sharesPrimaryForClipboard(): Boolean = true

                override fun launch(role: DaemonRole): ManagedDaemonProcess? =
                    when (role) {
                        DaemonRole.PRIMARY -> {
                            val seq = primaryLaunches.incrementAndGet()
                            PipedDaemonProcess(
                                pid = 4200 + seq,
                                uid = PrivilegedActions.SHELL_UID,
                                handler = { _, op, args ->
                                    when (op) {
                                        "ping" -> PrivilegedDaemon.CommandResultFrame.Ok("pong")
                                        "clip_set" -> {
                                            val raw = args.firstOrNull()
                                            clipStore.set(
                                                if (raw == null || raw == "-") null
                                                else
                                                    String(
                                                        Base64.getDecoder().decode(raw),
                                                        Charsets.UTF_8,
                                                    ),
                                            )
                                            PrivilegedDaemon.CommandResultFrame.Ok()
                                        }
                                        "clip_get" -> {
                                            val v = clipStore.get()
                                            if (v == null) {
                                                PrivilegedDaemon.CommandResultFrame.Ok("EMPTY")
                                            } else {
                                                PrivilegedDaemon.CommandResultFrame.Ok(
                                                    "TEXT ${PrivilegedDaemon.encodeB64(v)}",
                                                )
                                            }
                                        }
                                        else ->
                                            PrivilegedDaemon.CommandResultFrame.Err(
                                                PrivilegedActions.ERR_UNSUPPORTED,
                                            )
                                    }
                                },
                            )
                        }
                        DaemonRole.CLIPBOARD -> {
                            clipboardLaunches.incrementAndGet()
                            fail("sharesPrimaryForClipboard=true 冷态首调剪贴板也绝不得启动第二进程")
                            null
                        }
                    }
            }

        val client =
            PrivilegedDaemonClient(
                launcher = singleInstanceLauncher,
                clockMs = monoClockMs(),
            )
        try {
            // 冷态未先调 ping()，直接写/读剪贴板即按需拉起 PRIMARY 单实例并复用
            assertNull(client.activePrimaryPid)
            assertTrue(client.clipboardSet("cold-shizuku") is RpcResult.Ok)
            assertEquals(PrivilegedActions.SHELL_UID, client.activePrimaryUid)
            assertEquals(1, primaryLaunches.get())
            assertEquals(0, clipboardLaunches.get())

            val read = client.clipboardGet() as? RpcResult.Ok
            assertNotNull(read)
            assertEquals(
                PrivilegedActions.ClipboardReadResult.Text("cold-shizuku"),
                PrivilegedDaemonClient.parseClipboardOk(read!!.payload),
            )
            assertTrue(client.ping())
            assertEquals("全程只应启动 1 个 PRIMARY 实例", 1, primaryLaunches.get())
            assertEquals("全程绝不启动 CLIPBOARD 第二进程", 0, clipboardLaunches.get())
        } finally {
            client.shutdownAll()
        }
    }

    companion object {
        private const val PIPE_BUFFER_BYTES = 64 * 1024
    }
}
