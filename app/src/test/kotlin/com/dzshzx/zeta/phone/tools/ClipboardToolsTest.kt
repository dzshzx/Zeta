package com.dzshzx.zeta.phone.tools

import com.dzshzx.zeta.phone.DaemonLauncher
import com.dzshzx.zeta.phone.DaemonRole
import com.dzshzx.zeta.phone.ManagedDaemonProcess
import com.dzshzx.zeta.phone.PrivilegedActions
import com.dzshzx.zeta.phone.PrivilegedDaemon
import com.dzshzx.zeta.phone.PrivilegedDaemonClient
import java.io.Closeable
import java.io.InputStream
import java.io.OutputStream
import java.io.PipedInputStream
import java.io.PipedOutputStream
import java.util.Base64
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ClipboardToolsTest {
    private class PipedClipDaemon(handler: PrivilegedDaemon.CommandHandler) : ManagedDaemonProcess {
        private val c2sIn = PipedInputStream(1024 * 1024)
        private val c2sOut = PipedOutputStream(c2sIn)
        private val s2cIn = PipedInputStream(1024 * 1024)
        private val s2cOut = PipedOutputStream(s2cIn)
        private val alive = AtomicBoolean(true)
        private val writerClosed = AtomicBoolean(false)
        private val exited = CountDownLatch(1)
        private val writer = Executors.newSingleThreadExecutor { r ->
            Thread(r, "clip-test-pipe-writer").apply { isDaemon = true }
        }

        private val serverThread =
            Thread(
                    {
                        try {
                            PrivilegedDaemon.Server(
                                    input = c2sIn,
                                    output = s2cOut,
                                    handler = handler,
                                    pid = 5151,
                                    uid = PrivilegedActions.SHELL_UID,
                                )
                                .run()
                        } catch (_: Throwable) {} finally {
                            closeQuietly(s2cOut)
                            closeQuietly(c2sIn)
                            alive.set(false)
                            exited.countDown()
                        }
                    },
                    "clip-test-daemon",
                )
                .apply {
                    isDaemon = true
                    start()
                }

        override val inputStream: InputStream = s2cIn

        override val outputStream: OutputStream =
            object : OutputStream() {
                override fun write(b: Int) {
                    write(byteArrayOf(b.toByte()), 0, 1)
                }

                override fun write(b: ByteArray, off: Int, len: Int) {
                    val copy = b.copyOfRange(off, off + len)
                    writer
                        .submit {
                            if (!writerClosed.get()) {
                                c2sOut.write(copy)
                            }
                        }
                        .get(2, TimeUnit.SECONDS)
                }

                override fun flush() {
                    writer
                        .submit {
                            if (!writerClosed.get()) {
                                c2sOut.flush()
                            }
                        }
                        .get(2, TimeUnit.SECONDS)
                }

                override fun close() {
                    if (writerClosed.compareAndSet(false, true)) {
                        try {
                            writer.submit { closeQuietly(c2sOut) }.get(2, TimeUnit.SECONDS)
                        } catch (_: Throwable) {
                            closeQuietly(c2sOut)
                        }
                        writer.shutdownNow()
                    }
                }
            }

        override val isAlive: Boolean
            get() = alive.get()

        override fun exitsWithin(timeoutMs: Long): Boolean =
            exited.await(timeoutMs, TimeUnit.MILLISECONDS)

        override fun forceKill() {
            closeQuietly(outputStream)
            closeQuietly(c2sIn)
            closeQuietly(s2cOut)
            serverThread.interrupt()
            try {
                exited.await(1_000L, TimeUnit.MILLISECONDS)
            } catch (_: InterruptedException) {
                Thread.currentThread().interrupt()
            }
        }

        private fun closeQuietly(c: Closeable?) {
            try {
                c?.close()
            } catch (_: Throwable) {}
        }
    }

    private class CountingFallback(
        var getResult: ClipboardBackend.ReadOutcome = ClipboardBackend.ReadOutcome.Empty,
        var setResult: ClipboardBackend.WriteOutcome = ClipboardBackend.WriteOutcome.Done,
    ) : ClipboardBackend {
        val getCalls = AtomicInteger(0)
        val setCalls = AtomicInteger(0)
        val written = CopyOnWriteArrayList<String>()
        val writtenSensitive = CopyOnWriteArrayList<Boolean>()

        override fun get(): ClipboardBackend.ReadOutcome {
            getCalls.incrementAndGet()
            return getResult
        }

        override fun set(text: String, sensitive: Boolean): ClipboardBackend.WriteOutcome {
            setCalls.incrementAndGet()
            written += text
            writtenSensitive += sensitive
            return setResult
        }
    }

    private fun resultText(obj: JsonObject): String =
        obj["content"]!!.jsonArray[0].jsonObject["text"]!!.jsonPrimitive.content

    private fun isError(obj: JsonObject): Boolean =
        (obj["isError"] as? JsonPrimitive)?.booleanOrNull == true

    private fun b64(text: String): String =
        Base64.getEncoder().encodeToString(text.toByteArray(Charsets.UTF_8))

    private fun withClipboardDaemon(
        handler: PrivilegedDaemon.CommandHandler,
        block: (PrivilegedDaemonClient, List<DaemonRole>) -> Unit,
    ) {
        val roles = CopyOnWriteArrayList<DaemonRole>()
        val client =
            PrivilegedDaemonClient(
                launcher =
                    DaemonLauncher { role ->
                        roles += role
                        PipedClipDaemon(handler)
                    },
            )
        try {
            block(client, roles)
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun daemonOnlineHandlesReadEmptyOtherWriteClearAndWriteTextWithoutFallback() {
        val readPayload = AtomicReference("EMPTY")
        val receivedWrites = CopyOnWriteArrayList<Pair<String, Boolean>>()
        val fallback = CountingFallback()
        withClipboardDaemon(
            handler = { _, op, args ->
                when (op) {
                    "clip_get" -> PrivilegedDaemon.CommandResultFrame.Ok(readPayload.get())
                    "clip_set" -> {
                        val raw = args.getOrNull(0) ?: "-"
                        val decoded =
                            if (raw == "-") ""
                            else String(Base64.getDecoder().decode(raw), Charsets.UTF_8)
                        val sensitive = args.getOrNull(1) == "1"
                        receivedWrites += decoded to sensitive
                        PrivilegedDaemon.CommandResultFrame.Ok()
                    }
                    else ->
                        PrivilegedDaemon.CommandResultFrame.Err(
                            PrivilegedActions.ERR_UNSUPPORTED,
                            op,
                        )
                }
            },
        ) { daemon, roles ->
            val backend = DaemonFirstClipboardBackend(daemon, fallback)

            // 1. 读文本
            readPayload.set("TEXT ${b64("你好 Zeta")}")
            val textRes = ClipboardTools.callWith(null, backend) { false }
            assertFalse(isError(textRes))
            assertEquals("你好 Zeta", resultText(textRes))

            // 2. 读空（未锁屏 vs 锁屏）
            readPayload.set("EMPTY")
            val emptyUnlocked = ClipboardTools.callWith(null, backend) { false }
            assertFalse(isError(emptyUnlocked))
            assertEquals("剪贴板是空的", resultText(emptyUnlocked))

            val emptyLocked = ClipboardTools.callWith(null, backend) { true }
            assertTrue(isError(emptyLocked))
            assertTrue(resultText(emptyLocked).contains("锁着屏"))

            // 3. 读非文本（Other）
            readPayload.set("OTHER ${b64("uri content:… (image/png)")}")
            val otherRes = ClipboardTools.callWith(null, backend) { false }
            assertFalse(isError(otherRes))
            assertEquals("剪贴板里不是文字：uri content:… (image/png)", resultText(otherRes))

            // 4. 写入
            val writeRes = ClipboardTools.callWith("测试写入", backend) { false }
            assertFalse(isError(writeRes))
            assertEquals("已把 4 个字符写入剪贴板", resultText(writeRes))

            // 5. 清空
            val clearRes = ClipboardTools.callWith("", backend) { false }
            assertFalse(isError(clearRes))
            assertEquals("已清空剪贴板", resultText(clearRes))

            // 6. writeText 便捷入口（含普通与敏感密码标记）
            assertTrue(ClipboardTools.writeTextWith("中文粘贴", backend))
            assertTrue(ClipboardTools.writeTextWith("密口令123", backend, sensitive = true))

            assertEquals(
                listOf(
                    "测试写入" to false,
                    "" to false,
                    "中文粘贴" to false,
                    "密口令123" to true,
                ),
                receivedWrites.toList(),
            )
            assertEquals(listOf(DaemonRole.CLIPBOARD), roles.toList())
            assertEquals(0, fallback.getCalls.get())
            assertEquals(0, fallback.setCalls.get())
        }
    }

    @Test
    fun unavailableFallsBackToClipboardHelperBackend() {
        val unavailable = PrivilegedDaemonClient(launcher = { null })
        try {
            val helperOut = AtomicReference("")
            val helperCalls = CopyOnWriteArrayList<Pair<String, String?>>()
            val fallback = ClipboardHelperBackend { mode, stdin ->
                helperCalls += mode to stdin
                helperOut.get()
            }
            val backend = DaemonFirstClipboardBackend(unavailable, fallback)

            helperOut.set("CLIP_TEXT:${b64("fallback text")}\n")
            val rText = ClipboardTools.callWith(null, backend) { false }
            assertFalse(isError(rText))
            assertEquals("fallback text", resultText(rText))

            helperOut.set("CLIP_EMPTY\n")
            assertEquals(
                "剪贴板是空的",
                resultText(ClipboardTools.callWith(null, backend) { false }),
            )
            assertTrue(isError(ClipboardTools.callWith(null, backend) { true }))

            helperOut.set("CLIP_OTHER:intent (text/plain)\n")
            assertEquals(
                "剪贴板里不是文字：intent (text/plain)",
                resultText(ClipboardTools.callWith(null, backend) { false }),
            )

            helperOut.set("CLIP_DONE\n")
            assertEquals(
                "已把 2 个字符写入剪贴板",
                resultText(ClipboardTools.callWith("ok", backend) { false }),
            )
            assertTrue(ClipboardTools.writeTextWith("paste", backend))
            assertTrue(ClipboardTools.writeTextWith("pwd-secret", backend, sensitive = true))

            helperOut.set("no marker output")
            assertTrue(isError(ClipboardTools.callWith(null, backend) { false }))
            assertFalse(ClipboardTools.writeTextWith("fail", backend))

            helperOut.set("CLIP_TEXT:%%%invalid%%%\n")
            val badB64 = ClipboardTools.callWith(null, backend) { false }
            assertTrue(isError(badB64))
            assertTrue(resultText(badB64).contains("解不开"))

            helperOut.set("CLIP_ERR:boom\n")
            val errRes = ClipboardTools.callWith(null, backend) { false }
            assertTrue(isError(errRes))
            assertTrue(resultText(errRes).contains("boom"))

            assertTrue(helperCalls.any { it == ("set" to "ok") })
            assertTrue(helperCalls.any { it == ("set" to "paste") })
            assertTrue(helperCalls.any { it == ("set-sensitive" to "pwd-secret") })
        } finally {
            unavailable.shutdownAll()
        }
    }

    @Test
    fun errPermDegradesSessionToFallbackWithoutRepeatingDaemonRpc() {
        val daemonCalls = AtomicInteger(0)
        val fallback =
            CountingFallback(
                getResult = ClipboardBackend.ReadOutcome.Text("from-helper"),
                setResult = ClipboardBackend.WriteOutcome.Done,
            )
        withClipboardDaemon(
            handler = { _, _, _ ->
                daemonCalls.incrementAndGet()
                PrivilegedDaemon.CommandResultFrame.Err(PrivilegedActions.ERR_PERM, "denied")
            },
        ) { daemon, _ ->
            val backend = DaemonFirstClipboardBackend(daemon, fallback)

            val r1 = ClipboardTools.callWith(null, backend) { false }
            assertFalse(isError(r1))
            assertEquals("from-helper", resultText(r1))
            assertEquals(1, daemonCalls.get())
            assertEquals(1, fallback.getCalls.get())

            // 后续读写直接走回退，不再打守护
            val w1 = ClipboardTools.callWith("abc", backend) { false }
            assertFalse(isError(w1))
            assertEquals(1, daemonCalls.get())
            assertEquals(1, fallback.setCalls.get())
            assertEquals(listOf("abc"), fallback.written.toList())

            assertTrue(ClipboardTools.writeTextWith("def", backend))
            assertEquals(1, daemonCalls.get())
            assertEquals(2, fallback.setCalls.get())
        }
    }

    @Test
    fun noServiceAndRuntimeFallBackWithoutPermanentDegradation() {
        val errCode = AtomicReference<String?>(PrivilegedActions.ERR_NO_SERVICE)
        val fallback =
            CountingFallback(
                getResult = ClipboardBackend.ReadOutcome.Text("helper-ok"),
                setResult = ClipboardBackend.WriteOutcome.Done,
            )
        withClipboardDaemon(
            handler = { _, op, _ ->
                val code = errCode.get()
                if (code != null) {
                    PrivilegedDaemon.CommandResultFrame.Err(code, "temp")
                } else if (op == "clip_get") {
                    PrivilegedDaemon.CommandResultFrame.Ok("TEXT ${b64("daemon-recovered")}")
                } else {
                    PrivilegedDaemon.CommandResultFrame.Ok()
                }
            },
        ) { daemon, _ ->
            val backend = DaemonFirstClipboardBackend(daemon, fallback)

            assertEquals("helper-ok", resultText(ClipboardTools.callWith(null, backend) { false }))
            errCode.set(PrivilegedActions.ERR_RUNTIME)
            assertTrue(ClipboardTools.writeTextWith("x", backend))
            assertEquals(1, fallback.getCalls.get())
            assertEquals(1, fallback.setCalls.get())

            errCode.set(null)
            assertEquals(
                "daemon-recovered",
                resultText(ClipboardTools.callWith(null, backend) { false }),
            )
            assertEquals(1, fallback.getCalls.get())
        }
    }

    @Test
    fun maxWriteRejectionAndMaxReadTruncationAreEnforced() {
        val fallback = CountingFallback()
        val daemon = PrivilegedDaemonClient(launcher = { error("超长写入不应启动守护") })
        try {
            val backend = DaemonFirstClipboardBackend(daemon, fallback)
            val tooLong = "a".repeat(ClipboardTools.MAX_WRITE + 1)

            val callRes = ClipboardTools.callWith(tooLong, backend) { false }
            assertTrue(isError(callRes))
            assertTrue(resultText(callRes).contains("最多写入 ${ClipboardTools.MAX_WRITE}"))
            assertFalse(ClipboardTools.writeTextWith(tooLong, backend))
            assertEquals(0, fallback.setCalls.get())
        } finally {
            daemon.shutdownAll()
        }

        val exactLong = "x".repeat(ClipboardTools.MAX_READ)
        val overRead = "y".repeat(ClipboardTools.MAX_READ + 5)
        withClipboardDaemon(
            handler = { _, op, _ ->
                if (op == "clip_get") {
                    PrivilegedDaemon.CommandResultFrame.Ok("TEXT ${b64(overRead)}")
                } else {
                    PrivilegedDaemon.CommandResultFrame.Ok()
                }
            },
        ) { d, _ ->
            val backend = DaemonFirstClipboardBackend(d, CountingFallback())
            val truncated = ClipboardTools.callWith(null, backend) { false }
            assertFalse(isError(truncated))
            val body = resultText(truncated)
            assertTrue(body.startsWith("y".repeat(ClipboardTools.MAX_READ) + "\n…（剪贴板共 "))
            assertTrue(body.contains("${ClipboardTools.MAX_READ + 5}"))
            assertTrue(body.contains("前 ${ClipboardTools.MAX_READ} 个"))
        }

        val exactBackend =
            object : ClipboardBackend {
                override fun get() = ClipboardBackend.ReadOutcome.Text(exactLong)

                override fun set(text: String, sensitive: Boolean) =
                    ClipboardBackend.WriteOutcome.Done
            }
        val exactRes = ClipboardTools.callWith(null, exactBackend) { false }
        assertEquals(exactLong, resultText(exactRes))
    }
}
