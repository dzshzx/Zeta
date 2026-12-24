package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.joinThreadsNamed
import java.io.Closeable
import java.io.InputStream
import java.io.OutputStream
import java.io.PipedInputStream
import java.io.PipedOutputStream
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AudioFocusGuardTest {
    private val music = "com.miui.player"

    private val usual = "foreground"
    private val video = "com.example.video"

    private fun guard(phone: FakePhone, store: FakeAudioStore = FakeAudioStore(log = phone.log)) =
        AudioFocusGuard(phone, store, user = 0)

    @Test
    fun parsesAppOpsOutput() {
        val none = AudioFocusGuard.parse("No operations.\nDefault mode: allow\n")!!
        assertNull(none.packageMode)
        assertNull(none.uidMode)
        assertEquals("allow", none.defaultMode)

        val used =
            AudioFocusGuard.parse("TAKE_AUDIO_FOCUS: allow; time=+2d3h ago; duration=+1s\n")!!
        assertEquals("allow", used.packageMode)

        val both =
            AudioFocusGuard.parse(
                "Uid mode: TAKE_AUDIO_FOCUS: ignore\nTAKE_AUDIO_FOCUS: allow; time=+5m ago\n",
            )!!
        assertEquals("ignore", both.uidMode)
        assertEquals("allow", both.packageMode)

        assertNull(AudioFocusGuard.parse(""))
        assertNull(AudioFocusGuard.parse("Error: No UID for x.y in user 0"))
    }

    @Test
    fun onlyDefaultModeIsChanged() {
        fun original(out: String) = AudioFocusGuard.originalMode(AudioFocusGuard.parse(out))
        assertEquals("allow", original("No operations.\nDefault mode: allow"))
        assertEquals("foreground", original("No operations.\nDefault mode: foreground"))
        assertEquals("allow", original("TAKE_AUDIO_FOCUS: allow; time=+1m ago"))
        assertEquals("foreground", original("TAKE_AUDIO_FOCUS: foreground; time=+6d4h ago"))
        assertNull(original("No operations."))
        for (mode in listOf("ignore", "deny", "default")) assertNull(
            mode,
            original("TAKE_AUDIO_FOCUS: $mode"),
        )
        assertNull(original("Uid mode: TAKE_AUDIO_FOCUS: ignore"))
        assertNull(original("Uid mode: TAKE_AUDIO_FOCUS: allow\nTAKE_AUDIO_FOCUS: allow"))
        assertNull(original("something went wrong"))
    }

    @Test
    fun muteRecordsBeforeChangingAndRestoresOnMoveToMain() {
        val phone = FakePhone()
        phone.modes[music] = "foreground"
        val store = FakeAudioStore(log = phone.log)
        val guard = guard(phone, store)
        assertTrue(guard.mute(music, display = 7) { "com.miui.home" })
        assertEquals("ignore", phone.mode(music))
        assertEquals(setOf("$music=foreground"), store.entries)
        val saved = phone.log.indexOfFirst { it.startsWith("save") }
        val set = phone.log.indexOfFirst { it.contains(" set ") }
        assertTrue(phone.log.toString(), saved in 0 until set)

        guard.movedToMain(music)
        assertEquals("foreground", phone.mode(music))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun olderSystemsGetAllowBack() {
        val phone = FakePhone(defaultMode = "allow")
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        assertTrue(guard.mute(music, 7) { null })
        assertEquals(setOf("$music=allow"), store.entries)
        guard.screenGone(7)
        assertEquals("allow", phone.modes[music])
    }

    @Test
    fun appInFrontOfTheUserIsNotChanged() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        assertFalse(guard(phone, store).mute(music, display = 7) { music })
        assertNull(phone.modes[music])
        assertTrue(store.entries.isEmpty())
        assertTrue(phone.log.none { it.contains(" set ") })
    }

    @Test
    fun explicitSettingsAreLeftAlone() {
        val phone = FakePhone()
        phone.modes[music] = "deny"
        phone.uidModes[video] = "ignore"
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        assertFalse(guard.mute(music, 7) { null })
        assertFalse(guard.mute(video, 7) { null })
        assertEquals("deny", phone.modes[music])
        assertNull(phone.modes[video])
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun alreadyMutedByUsJustAddsTheScreen() {
        val phone = FakePhone()
        val guard = guard(phone)
        assertTrue(guard.mute(music, 7) { null })
        val commands = phone.log.size
        assertTrue(guard.mute(music, 8) { error("不该再问前台") })
        assertEquals(commands, phone.log.size)
    }

    @Test
    fun restoredWhenTheLastScreenThatOpenedItCloses() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        guard.mute(music, 7) { null }
        guard.mute(video, 8) { null }
        guard.mute(music, 8) { null }

        guard.screenGone(7)
        assertEquals("ignore", phone.mode(music))
        assertEquals("ignore", phone.mode(video))

        guard.screenGone(8)
        assertEquals(usual, phone.mode(music))
        assertEquals(usual, phone.mode(video))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun screenClosingOnlyRestoresItsOwnApps() {
        val phone = FakePhone()
        val guard = guard(phone)
        guard.mute(music, 7) { null }
        guard.mute(video, 8) { null }
        guard.screenGone(7)
        assertEquals(usual, phone.mode(music))
        assertEquals("ignore", phone.mode(video))
    }

    @Test
    fun leftoversFromAKilledProcessAreRestoredOnStart() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        guard(phone, store).mute(music, 7) { null }
        val next = guard(phone, store)
        next.restoreLeftovers()
        assertEquals(usual, phone.mode(music))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun leftoversAreRestoredWhenAScreenIsCreatedOrClosed() {
        val phone = FakePhone()
        phone.modes[music] = "ignore"
        phone.modes[video] = "ignore"
        val store = FakeAudioStore(setOf("$music=foreground", "$video=foreground"))
        val guard = guard(phone, store)
        guard.mute(video, 9) { null }
        guard.restoreLeftovers()
        assertEquals("foreground", phone.mode(music))
        assertEquals("ignore", phone.mode(video))
        assertEquals(setOf("$video=foreground"), store.entries)
    }

    @Test
    fun restoreWritesTheOriginalModeNotDefault() {
        val phone = FakePhone()
        phone.modes[music] = "ignore"
        phone.modes[video] = "ignore"
        val store = FakeAudioStore(setOf("$music=default", "$video=deny"))
        guard(phone, store).restoreLeftovers()
        assertEquals("allow", phone.mode(music))
        assertEquals("deny", phone.mode(video))
    }

    @Test
    fun changedByOthersMeanwhileIsNotOverwritten() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        guard.mute(music, 7) { null }
        phone.modes[music] = "deny"
        guard.screenGone(7)
        assertEquals("deny", phone.mode(music))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun failedRestoreKeepsTheRecordForLater() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        guard.mute(music, 7) { null }
        phone.rootWorks = false
        guard.screenGone(7)
        assertEquals("ignore", phone.mode(music))
        assertEquals(setOf("$music=foreground"), store.entries)

        phone.rootWorks = true
        guard.restoreLeftovers()
        assertEquals(usual, phone.mode(music))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun failedMuteLeavesNothingBehind() {
        val phone = FakePhone()
        phone.setWorks = false
        val store = FakeAudioStore()
        assertFalse(guard(phone, store).mute(music, 7) { null })
        assertNull(phone.modes[music])
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun uninstalledAppsAreForgotten() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        guard.mute(music, 7) { null }
        phone.installed -= music
        guard.screenGone(7)
        assertTrue(store.entries.isEmpty())
        assertEquals(
            AudioFocusGuard.Restore.LATER,
            AudioFocusGuard.restoreAction(CommandResult(1, "", "su: not found")),
        )
    }

    @Test
    fun releaseAndDevBuildsKeepTheirOwnRecords() {
        val phone = FakePhone()
        val releaseStore = FakeAudioStore()
        val devStore = FakeAudioStore()
        val release = guard(phone, releaseStore)
        val dev = guard(phone, devStore)
        release.mute(music, 7) { null }
        assertFalse(dev.mute(music, 12) { null })
        assertTrue(devStore.entries.isEmpty())
        dev.restoreLeftovers()
        dev.screenGone(12)
        assertEquals("ignore", phone.mode(music))
        release.screenGone(7)
        assertEquals(usual, phone.mode(music))
    }

    @Test
    fun windowOnTheMainScreenRestores() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        guard.mute(music, 7) { null }
        guard.onWindowShown(music, 7) { 0 }
        guard.onWindowShown(video, 0) { 0 }
        guard.onWindowShown(null, 0) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals("ignore", phone.mode(music))

        guard.onWindowShown(music, 0) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals(usual, phone.mode(music))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun recordsRoundTripAndBadEntriesAreDropped() {
        val records = mapOf(music to "allow", video to "deny")
        assertEquals(records, AudioFocusGuard.decode(AudioFocusGuard.encode(records)))
        val decoded =
            AudioFocusGuard.decode(
                setOf("bad name=allow", "x=allow", "com.a.b=", "com.c.d=weird", "com.e.f=ignore"),
            )
        assertEquals(
            mapOf("com.a.b" to "allow", "com.c.d" to "allow", "com.e.f" to "allow"),
            decoded,
        )
    }

    @Test
    fun badPackageNamesRunNothing() {
        val phone = FakePhone()
        assertFalse(guard(phone).mute("x; reboot", 7) { null })
        assertTrue(phone.log.isEmpty())
    }

    @Test
    fun onWindowShownRetriesAfterTransientFailureAndDedupesMainForeground() {
        val phone = FakePhone()
        val guard = guard(phone)
        var mainFg: String? = null
        val seen = java.util.Collections.synchronizedList(mutableListOf<String>())
        guard.registerVirtualDisplay(7, { mainFg }) { seen += it }

        // 1. 临时 appops 失败后应清除 attemptedUnmuted，下次同包事件会重试并静音成功
        phone.rootWorks = false
        guard.onWindowShown(music, 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertNull(phone.modes[music])

        phone.rootWorks = true
        guard.onWindowShown(music, 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals("ignore", phone.mode(music))

        // 2. 切回主屏后清理虚拟屏缓存，再次回到虚拟屏会重新静音
        guard.movedToMain(music)
        assertEquals(usual, phone.mode(music))
        guard.onWindowShown(music, 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals("ignore", phone.mode(music))

        // 3. 主屏前台同包时跳过静音但不反复起线程/查 appops
        mainFg = video
        val beforeCmds = phone.log.size
        guard.onWindowShown(video, 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        val afterFirstCmds = phone.log.size
        guard.onWindowShown(video, 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals(beforeCmds, afterFirstCmds)
        assertEquals(afterFirstCmds, phone.log.size)
        assertNull(phone.modes[video])
    }

    @Test
    fun onWindowShownDropsStaleGenerationCallback() {
        val firstEntered = java.util.concurrent.CountDownLatch(1)
        val releaseFirst = java.util.concurrent.CountDownLatch(1)
        val blockedShell =
            object : com.dzshzx.zeta.phone.tools.Shell {
                private val delegate = FakePhone()

                override fun run(command: String, timeoutMs: Long): CommandResult {
                    if (music in command && "get" in command) {
                        firstEntered.countDown()
                        releaseFirst.await(2, java.util.concurrent.TimeUnit.SECONDS)
                    }
                    return delegate.run(command, timeoutMs)
                }
            }
        val guard = AudioFocusGuard(blockedShell, FakeAudioStore(), user = 0)
        val seen = java.util.Collections.synchronizedList(mutableListOf<String>())
        guard.registerVirtualDisplay(7, { null }) { seen += it }

        guard.onWindowShown(music, 7) { 0 }
        assertTrue(firstEntered.await(2, java.util.concurrent.TimeUnit.SECONDS))
        // 在 music 仍在跑 appops 时，同屏切到了 video（更高 gen）
        guard.onWindowShown(video, 7) { 0 }
        releaseFirst.countDown()
        joinThreadsNamed("zeta-audio-focus")

        assertEquals(listOf(video), seen.toList())
    }

    private class PipedAppOpsDaemon(
        handler: PrivilegedDaemon.CommandHandler,
        private val uid: Int = PrivilegedActions.SYSTEM_UID,
    ) : ManagedDaemonProcess {
        private val c2sIn = PipedInputStream(64 * 1024)
        private val c2sOut = PipedOutputStream(c2sIn)
        private val s2cIn = PipedInputStream(64 * 1024)
        private val s2cOut = PipedOutputStream(s2cIn)
        private val alive = AtomicBoolean(true)
        private val writerClosed = AtomicBoolean(false)
        private val exited = CountDownLatch(1)
        private val writer = Executors.newSingleThreadExecutor { r ->
            Thread(r, "audio-test-pipe-writer").apply { isDaemon = true }
        }

        private val serverThread =
            Thread(
                    {
                        try {
                            PrivilegedDaemon.Server(
                                    input = c2sIn,
                                    output = s2cOut,
                                    handler = handler,
                                    pid = 4242,
                                    uid = uid,
                                )
                                .run()
                        } catch (_: Throwable) {} finally {
                            closeQuietly(s2cOut)
                            closeQuietly(c2sIn)
                            alive.set(false)
                            exited.countDown()
                        }
                    },
                    "audio-test-daemon",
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

    private fun withDaemon(
        handler: PrivilegedDaemon.CommandHandler,
        block: (PrivilegedDaemonClient) -> Unit,
    ) {
        val client = PrivilegedDaemonClient(launcher = { PipedAppOpsDaemon(handler) })
        try {
            block(client)
        } finally {
            client.shutdownAll()
        }
    }

    @Test
    fun daemonOnlineNeverTouchesShellAcrossLifecycleAndPreservesSaveOrder() {
        val events = CopyOnWriteArrayList<String>()
        val pkgModes = HashMap<String, String>()
        val installed = mutableSetOf(music, video)
        val fallbackShell = FakePhone()
        val store = FakeAudioStore(log = events)
        withDaemon(
            handler = { _, op, args ->
                when (op) {
                    "appops_get" -> {
                        val pkg = args[1]
                        events += "daemon get $pkg"
                        if (pkg !in installed) {
                            PrivilegedDaemon.CommandResultFrame.Err(
                                PrivilegedActions.ERR_NO_UID,
                                "No UID for $pkg",
                            )
                        } else {
                            PrivilegedDaemon.CommandResultFrame.Ok(
                                "${pkgModes[pkg] ?: "-"} - foreground",
                            )
                        }
                    }
                    "appops_set" -> {
                        val pkg = args[1]
                        val mode = args[3]
                        events += "daemon set $pkg $mode"
                        pkgModes[pkg] = mode
                        PrivilegedDaemon.CommandResultFrame.Ok()
                    }
                    else ->
                        PrivilegedDaemon.CommandResultFrame.Err(
                            PrivilegedActions.ERR_UNSUPPORTED,
                            op,
                        )
                }
            },
        ) { daemon ->
            val guard =
                AudioFocusGuard(
                    backend = DaemonFirstAppOpsBackend(daemon, fallbackShell),
                    store = store,
                    user = 0,
                )

            // 1. 新装应用（packageMode=null, uidMode=null, defaultMode=foreground）静音并核对先落盘后改 appops
            assertTrue(guard.mute(music, display = 7) { "com.miui.home" })
            assertEquals("ignore", pkgModes[music])
            assertEquals(setOf("$music=foreground"), store.entries)
            val saveIdx = events.indexOfFirst { it.startsWith("save ") }
            val setIdx = events.indexOfFirst { it == "daemon set $music ignore" }
            assertTrue(events.toString(), saveIdx in 0 until setIdx)

            // 2. movedToMain 还原回 foreground
            guard.movedToMain(music)
            assertEquals("foreground", pkgModes[music])
            assertTrue(store.entries.isEmpty())

            // 3. screenGone 还原
            assertTrue(guard.mute(video, display = 8) { null })
            assertEquals("ignore", pkgModes[video])
            guard.screenGone(8)
            assertEquals("foreground", pkgModes[video])
            assertTrue(store.entries.isEmpty())

            // 4. restoreLeftovers 还原
            pkgModes[music] = "ignore"
            store.entries = setOf("$music=foreground")
            val restartGuard =
                AudioFocusGuard(
                    backend = DaemonFirstAppOpsBackend(daemon, fallbackShell),
                    store = store,
                    user = 0,
                )
            restartGuard.restoreLeftovers()
            assertEquals("foreground", pkgModes[music])
            assertTrue(store.entries.isEmpty())

            assertTrue(fallbackShell.log.toString(), fallbackShell.log.isEmpty())
        }
    }

    @Test
    fun noUidTriggersForgetWithoutShellFallback() {
        val fallbackShell = FakePhone()
        val store = FakeAudioStore(initial = setOf("$music=foreground"))
        val daemonGets = AtomicInteger(0)
        withDaemon(
            handler = { _, op, args ->
                if (op == "appops_get") {
                    daemonGets.incrementAndGet()
                    PrivilegedDaemon.CommandResultFrame.Err(
                        PrivilegedActions.ERR_NO_UID,
                        "No UID for ${args[1]}",
                    )
                } else {
                    PrivilegedDaemon.CommandResultFrame.Err(PrivilegedActions.ERR_UNSUPPORTED, op)
                }
            },
        ) { daemon ->
            val guard =
                AudioFocusGuard(
                    backend = DaemonFirstAppOpsBackend(daemon, fallbackShell),
                    store = store,
                    user = 0,
                )
            guard.restoreLeftovers()
            assertEquals(1, daemonGets.get())
            assertTrue(store.entries.isEmpty())
            assertTrue(fallbackShell.log.isEmpty())

            // mute 遇到 ERR_NO_UID 同样不回落 Shell 且不落盘
            assertFalse(guard.mute(video, display = 7) { null })
            assertEquals(2, daemonGets.get())
            assertTrue(store.entries.isEmpty())
            assertTrue(fallbackShell.log.isEmpty())
        }
    }

    @Test
    fun errPermDegradesSingleInstanceToShellWithoutRetryingDaemon() {
        val fallbackShell = FakePhone()
        val store = FakeAudioStore(log = fallbackShell.log)
        val daemonCalls = AtomicInteger(0)
        withDaemon(
            handler = { _, _, _ ->
                daemonCalls.incrementAndGet()
                PrivilegedDaemon.CommandResultFrame.Err(PrivilegedActions.ERR_PERM, "denied")
            },
        ) { daemon ->
            val guard =
                AudioFocusGuard(
                    backend = DaemonFirstAppOpsBackend(daemon, fallbackShell),
                    store = store,
                    user = 0,
                )
            assertTrue(guard.mute(music, display = 7) { null })
            assertEquals(1, daemonCalls.get())
            assertEquals("ignore", fallbackShell.mode(music))
            val saveIdx = fallbackShell.log.indexOfFirst { it.startsWith("save ") }
            val setIdx = fallbackShell.log.indexOfFirst { it.contains(" set ") }
            assertTrue(fallbackShell.log.toString(), saveIdx in 0 until setIdx)

            // 后续同类调用（还原、静音其他应用）不再反复打失败 RPC
            guard.screenGone(7)
            assertEquals("foreground", fallbackShell.mode(music))
            assertTrue(guard.mute(video, display = 8) { null })
            assertEquals("ignore", fallbackShell.mode(video))
            assertEquals(1, daemonCalls.get())
        }
    }

    @Test
    fun unavailableNoServiceAndBadArgsBehaveSafely() {
        val fallbackShell = FakePhone()
        val unavailableClient = PrivilegedDaemonClient(launcher = { null })
        try {
            val guard =
                AudioFocusGuard(
                    backend = DaemonFirstAppOpsBackend(unavailableClient, fallbackShell),
                    store = FakeAudioStore(),
                    user = 0,
                )
            assertTrue(guard.mute(music, display = 7) { null })
            assertEquals("ignore", fallbackShell.mode(music))
            guard.screenGone(7)
            assertEquals("foreground", fallbackShell.mode(music))
        } finally {
            unavailableClient.shutdownAll()
        }

        val errCode = AtomicReference(PrivilegedActions.ERR_NO_SERVICE)
        val serviceShell = FakePhone()
        withDaemon(
            handler = { _, op, _ ->
                val code = errCode.get()
                if (code != null) {
                    PrivilegedDaemon.CommandResultFrame.Err(code, "simulated")
                } else if (op == "appops_get") {
                    PrivilegedDaemon.CommandResultFrame.Ok("- - foreground")
                } else {
                    PrivilegedDaemon.CommandResultFrame.Ok()
                }
            },
        ) { daemon ->
            val backend = DaemonFirstAppOpsBackend(daemon, serviceShell)
            assertEquals(
                AppOpsBackend.GetResult.Ok::class,
                backend.get(0, music, PrivilegedActions.OP_TAKE_AUDIO_FOCUS)::class,
            )
            assertTrue(serviceShell.log.size == 1)

            // ERR_NO_SERVICE 不触发永久权限降级，守护恢复后重新走守护
            errCode.set(null)
            assertEquals(
                AppOpsBackend.GetResult.Ok::class,
                backend.get(0, music, PrivilegedActions.OP_TAKE_AUDIO_FOCUS)::class,
            )
            assertEquals(1, serviceShell.log.size)

            // ERR_BAD_ARGS 不回落 Shell
            errCode.set(PrivilegedActions.ERR_BAD_ARGS)
            assertEquals(
                AppOpsBackend.GetResult.TransientError,
                backend.get(0, music, PrivilegedActions.OP_TAKE_AUDIO_FOCUS),
            )
            assertFalse(backend.set(0, music, PrivilegedActions.OP_TAKE_AUDIO_FOCUS, "ignore"))
            assertEquals(1, serviceShell.log.size)
        }
    }
}
