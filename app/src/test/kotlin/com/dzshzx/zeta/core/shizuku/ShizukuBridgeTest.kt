package com.dzshzx.zeta.core.shizuku

import android.content.Intent
import android.content.pm.PackageManager
import android.os.Bundle
import android.os.IBinder
import android.os.ParcelFileDescriptor
import android.os.RemoteException
import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.PrivilegedProcessLauncher
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.ShizukuProbe
import com.dzshzx.zeta.core.ShizukuState
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.OutputStream
import java.io.PipedInputStream
import java.io.PipedOutputStream
import java.util.Collections
import java.util.IdentityHashMap
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import moe.shizuku.server.IRemoteProcess
import moe.shizuku.server.IShizukuApplication
import moe.shizuku.server.IShizukuService
import moe.shizuku.server.IShizukuServiceConnection
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class ShizukuBridgeTest {
    private lateinit var codec: InMemoryBundleCodec
    private val processStreams =
        Collections.synchronizedMap(IdentityHashMap<IRemoteProcess, RemoteProcessStreams>())

    @Before
    fun setUp() {
        codec = InMemoryBundleCodec()
        processStreams.clear()
        ShizukuBridge.resetForTest(
            codec = codec,
            opener = { remote ->
                processStreams[remote]
                    ?: error("no test streams registered for remote process $remote")
            },
            mainThreadCheck = { false },
        )
        PrivilegedProcessLauncher.resetForTest()
    }

    @After
    fun tearDown() {
        ShizukuBridge.resetForTest()
        PrivilegedProcessLauncher.resetForTest()
        processStreams.clear()
    }

    @Test
    fun aidlGeneratedTransactionCodesMatchUpstreamShizukuProtocol() {
        // Blocker-3：官方 aidl 编译器对 method() = N 生成 IBinder.FIRST_CALL_TRANSACTION (1) + N
        assertEquals(
            IBinder.FIRST_CALL_TRANSACTION + 2,
            stubTransactionCode(IShizukuService.Stub::class.java, "TRANSACTION_getVersion"),
        )
        assertEquals(
            IBinder.FIRST_CALL_TRANSACTION + 3,
            stubTransactionCode(IShizukuService.Stub::class.java, "TRANSACTION_getUid"),
        )
        assertEquals(
            IBinder.FIRST_CALL_TRANSACTION + 4,
            stubTransactionCode(IShizukuService.Stub::class.java, "TRANSACTION_checkPermission"),
        )
        assertEquals(
            IBinder.FIRST_CALL_TRANSACTION + 7,
            stubTransactionCode(IShizukuService.Stub::class.java, "TRANSACTION_newProcess"),
        )
        assertEquals(
            IBinder.FIRST_CALL_TRANSACTION + 14,
            stubTransactionCode(IShizukuService.Stub::class.java, "TRANSACTION_requestPermission"),
        )
        assertEquals(
            IBinder.FIRST_CALL_TRANSACTION + 15,
            stubTransactionCode(
                IShizukuService.Stub::class.java,
                "TRANSACTION_checkSelfPermission",
            ),
        )
        assertEquals(
            IBinder.FIRST_CALL_TRANSACTION + 17,
            stubTransactionCode(IShizukuService.Stub::class.java, "TRANSACTION_attachApplication"),
        )
        assertEquals(
            IBinder.FIRST_CALL_TRANSACTION + 1,
            stubTransactionCode(
                IShizukuApplication.Stub::class.java,
                "TRANSACTION_bindApplication",
            ),
        )
        assertEquals(
            IBinder.FIRST_CALL_TRANSACTION + 2,
            stubTransactionCode(
                IShizukuApplication.Stub::class.java,
                "TRANSACTION_dispatchRequestPermissionResult",
            ),
        )
    }

    @Test
    fun attachApplicationAsyncBindApplicationPopulatesStateWithoutCallingProtectedGetters() {
        val fake =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = false,
                asyncBindDelayMs = 20L,
            )
        val boundLatch = CountDownLatch(1)
        ShizukuBridge.addStateChangedListener { snap ->
            if (snap.attached) boundLatch.countDown()
        }

        ShizukuBridge.onBinderReceived(fake, "com.example.zeta")

        assertTrue("应在短时间内收到异步 oneway bindApplication 回调", boundLatch.await(2, TimeUnit.SECONDS))
        val snap = ShizukuBridge.snapshot()
        assertTrue(snap.binderAlive)
        assertTrue(snap.attached)
        assertFalse(snap.permissionGranted)
        assertFalse(snap.isReady)
        assertEquals(ShizukuState.SHELL_UID, snap.serverUid)
        assertEquals(13, snap.serverVersion)
        assertEquals("com.example.zeta", fake.attachedPackage)
        assertEquals(ShizukuBridge.CLIENT_API_VERSION, fake.attachedApiVersion)
        // 未授权前绝不调 getVersion/getUid（服务端对两者强查 enforceCallingPermission 会抛 SecurityException）
        assertEquals(0, fake.getVersionCalls.get())
        assertEquals(0, fake.getUidCalls.get())
        assertEquals(
            ShizukuState.Unauthorized(version = 13),
            ShizukuProbe.fromSnapshot(installed = true, snapshot = snap),
        )

        // 同一存活 Binder 再次回调 sendBinder 不得重复 attachApplication（防 Shizuku 服务端 NPE）
        ShizukuBridge.onBinderReceived(fake, "com.example.zeta")
        assertEquals(1, fake.attachCalls.get())
    }

    @Test
    fun serverUidDistinguishesShell2000AndRoot0() {
        val shellService =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = true,
            )
        ShizukuBridge.onBinderReceived(shellService, "com.example.zeta")

        val shellSnap = ShizukuBridge.snapshot()
        assertTrue(shellSnap.isReady)
        assertEquals(ShizukuState.SHELL_UID, shellSnap.serverUid)
        assertEquals(
            ShizukuState.Ready(version = 13, uid = ShizukuState.SHELL_UID),
            ShizukuProbe.fromSnapshot(installed = true, snapshot = shellSnap),
        )
        PrivilegedProcessLauncher.configureForTest(
            hasRoot = { false },
            shizukuReady = { ShizukuBridge.snapshot().isReady },
            shizukuUid = { ShizukuBridge.snapshot().serverUid.takeIf { it >= 0 } },
        )
        assertEquals(
            PrivilegedProcessLauncher.Backend.SHIZUKU,
            PrivilegedProcessLauncher.activeBackend(),
        )
        assertEquals(2000, PrivilegedProcessLauncher.activeUid())

        val rootService =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.ROOT_UID,
                serverVersion = 13,
                initiallyGranted = true,
            )
        ShizukuBridge.onBinderReceived(rootService, "com.example.zeta")

        val rootSnap = ShizukuBridge.snapshot()
        assertTrue(rootSnap.isReady)
        assertEquals(ShizukuState.ROOT_UID, rootSnap.serverUid)
        assertEquals(
            ShizukuState.Ready(version = 13, uid = ShizukuState.ROOT_UID),
            ShizukuProbe.fromSnapshot(installed = true, snapshot = rootSnap),
        )
        assertEquals(
            PackageManager.PERMISSION_GRANTED,
            ShizukuBridge.checkRemotePermission("android.permission.WRITE_SECURE_SETTINGS"),
        )
        assertEquals(0, PrivilegedProcessLauncher.activeUid())
    }

    @Test
    fun requestPermissionAsyncCallbackUpdatesListenersAndState() {
        val fake =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = false,
            )
        ShizukuBridge.onBinderReceived(fake, "com.example.zeta")
        assertFalse(ShizukuBridge.isPermissionGranted())

        val results = CopyOnWriteArrayList<Pair<Int, Boolean>>()
        val deniedLatch = CountDownLatch(1)
        val grantedLatch = CountDownLatch(1)
        val listener = ShizukuBridge.OnPermissionResultListener { code, granted ->
            results += code to granted
            if (code == 101) deniedLatch.countDown()
            if (code == 102) grantedLatch.countDown()
        }
        ShizukuBridge.addPermissionResultListener(listener)

        fake.nextPermissionDecision = false
        assertTrue(ShizukuBridge.requestPermission(101))
        assertTrue(deniedLatch.await(2, TimeUnit.SECONDS))
        assertFalse(ShizukuBridge.snapshot().permissionGranted)
        assertEquals(listOf(101 to false), results)

        fake.nextPermissionDecision = true
        assertTrue(ShizukuBridge.requestPermission(102))
        assertTrue(grantedLatch.await(2, TimeUnit.SECONDS))
        assertTrue(ShizukuBridge.snapshot().permissionGranted)
        assertTrue(ShizukuBridge.stateFlow.value.isReady)
        assertEquals(listOf(101 to false, 102 to true), results)

        ShizukuBridge.removePermissionResultListener(listener)
    }

    @Test
    fun externalGrantInManagerIsObservedViaCheckSelfPermission() {
        val fake =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = false,
            )
        ShizukuBridge.onBinderReceived(fake, "com.example.zeta")
        assertFalse(ShizukuBridge.isPermissionGranted())

        // 模拟用户在 Shizuku 管理器中手动开启授权开关
        fake.granted.set(true)
        assertTrue(ShizukuBridge.isPermissionGranted())
        assertTrue(ShizukuBridge.snapshot().isReady)
        assertEquals(0, fake.getVersionCalls.get())
        assertEquals(0, fake.getUidCalls.get())
    }

    @Test
    fun deathRecipientClearsStateAndIgnoresStaleCallbackAfterReconnect() {
        val first =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = true,
            )
        ShizukuBridge.onBinderReceived(first, "com.example.zeta")
        assertTrue(ShizukuBridge.snapshot().isReady)
        assertNotNull(first.deathRecipient)

        val deadLatch = CountDownLatch(1)
        ShizukuBridge.addStateChangedListener { snap ->
            if (!snap.binderAlive) deadLatch.countDown()
        }

        val firstRecipient = first.deathRecipient!!
        first.simulateDeath()

        assertTrue(deadLatch.await(2, TimeUnit.SECONDS))
        val afterDead = ShizukuBridge.snapshot()
        assertFalse(afterDead.binderAlive)
        assertFalse(afterDead.attached)
        assertFalse(afterDead.permissionGranted)
        assertEquals(-1, afterDead.serverUid)
        assertNull(ShizukuBridge.getBinder())
        assertEquals(
            ShizukuState.Stopped,
            ShizukuProbe.fromSnapshot(installed = true, snapshot = afterDead),
        )

        // 重连新服务端后，旧服务端的延迟 DeathRecipient 绝不得误清当前活连接
        val second =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = true,
            )
        ShizukuBridge.onBinderReceived(second, "com.example.zeta")
        assertTrue(ShizukuBridge.snapshot().isReady)

        firstRecipient.binderDied()
        assertTrue("旧 Binder 的延迟断连回调不得影响新连接", ShizukuBridge.snapshot().isReady)
        assertEquals(second, ShizukuBridge.getBinder())

        // 被第三个 Binder 替换时须 unlinkToDeath 第二个 Binder
        val third =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.ROOT_UID,
                serverVersion = 13,
                initiallyGranted = true,
            )
        ShizukuBridge.onBinderReceived(third, "com.example.zeta")
        assertEquals(1, second.unlinkCalls.get())
        assertEquals(0, ShizukuBridge.snapshot().serverUid)
    }

    @Test
    fun runProcessDrainsOver64KbStdoutAndStderrConcurrentlyAndClosesAllStreams() {
        val fake =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = true,
            )
        val stdoutPayload = "O".repeat(128 * 1024)
        val stderrPayload = "E".repeat(128 * 1024)
        val stdinCaptured = ByteArrayOutputStream()
        val closedCount = AtomicInteger(0)

        fake.processFactory = { _, _, _ ->
            val stdoutPipeIn = PipedInputStream(4096)
            val stdoutPipeOut = PipedOutputStream(stdoutPipeIn)
            val stderrPipeIn = PipedInputStream(4096)
            val stderrPipeOut = PipedOutputStream(stderrPipeIn)
            val stdinPipeIn = PipedInputStream(4096)
            val stdinPipeOut = PipedOutputStream(stdinPipeIn)
            val done = CountDownLatch(1)

            val remote =
                FakeRemoteProcess(
                    waitBlock = {
                        done.await(5, TimeUnit.SECONDS)
                        0
                    },
                )
            processStreams[remote] =
                RemoteProcessStreams(
                    stdin = stdinPipeOut,
                    stdout = stdoutPipeIn,
                    stderr = stderrPipeIn,
                    closeAll = {
                        closedCount.incrementAndGet()
                        closeTestQuietly(stdinPipeOut)
                        closeTestQuietly(stdoutPipeIn)
                        closeTestQuietly(stderrPipeIn)
                    },
                )
            thread(isDaemon = true) {
                try {
                    stdinPipeIn.use { it.copyTo(stdinCaptured) }
                } catch (_: Throwable) {}
                val tOut =
                    thread(isDaemon = true) {
                        stdoutPipeOut.use { it.write(stdoutPayload.toByteArray(Charsets.UTF_8)) }
                    }
                val tErr =
                    thread(isDaemon = true) {
                        stderrPipeOut.use { it.write(stderrPayload.toByteArray(Charsets.UTF_8)) }
                    }
                tOut.join(4_000L)
                tErr.join(4_000L)
                done.countDown()
            }
            remote
        }

        ShizukuBridge.onBinderReceived(fake, "com.example.zeta")
        val result =
            ShizukuBridge.runProcess(
                cmd = arrayOf("/system/bin/sh", "-c", "echo big"),
                timeoutMs = 5_000L,
                stdin = "hello-shizuku".toByteArray(Charsets.UTF_8),
            )

        assertEquals(0, result.exitCode)
        assertEquals(stdoutPayload.length, result.stdout.length)
        assertEquals(stderrPayload.length, result.stderr.length)
        assertEquals(stdoutPayload, result.stdout)
        assertEquals(stderrPayload, result.stderr)
        assertEquals("hello-shizuku", stdinCaptured.toString(Charsets.UTF_8))
        assertTrue("三路流必须在返回前统一关闭", closedCount.get() >= 1)
    }

    @Test
    fun runProcessTimeoutDestroysRemoteProcessAndMarksTimedOut() {
        val fake =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = true,
            )
        val destroyed = AtomicBoolean(false)
        val closed = AtomicBoolean(false)
        val blockLatch = CountDownLatch(1)

        fake.processFactory = { _, _, _ ->
            val remote =
                FakeRemoteProcess(
                    waitBlock = {
                        blockLatch.await(5, TimeUnit.SECONDS)
                        137
                    },
                    onDestroy = {
                        destroyed.set(true)
                        blockLatch.countDown()
                    },
                )
            processStreams[remote] =
                RemoteProcessStreams(
                    stdin = OutputStream.nullOutputStream(),
                    stdout = ByteArrayInputStream(ByteArray(0)),
                    stderr = ByteArrayInputStream(ByteArray(0)),
                    closeAll = { closed.set(true) },
                )
            remote
        }

        ShizukuBridge.onBinderReceived(fake, "com.example.zeta")
        val result =
            ShizukuBridge.runProcess(
                cmd = arrayOf("/system/bin/sh", "-c", "sleep 60"),
                timeoutMs = 80L,
            )

        assertTrue(result.timedOut)
        assertEquals(-1, result.exitCode)
        assertEquals(CommandResult.TIMEOUT, result.stderr)
        assertTrue("超时必须调用 IRemoteProcess.destroy()", destroyed.get())
        assertTrue("超时必须关闭全部三路流", closed.get())
    }

    @Test
    fun startAppProcessCommandForShizukuUsesExecStderrNullAndInheritsEnvironment() {
        val apk = "/data/app/~~abc/com.dzshzx.zeta.dev-xyz/base.apk"
        val mainClass = "com.dzshzx.zeta.phone.PrivilegedDaemon"
        val cmd =
            PrivilegedProcessLauncher.startAppProcessCommandForShizuku(
                apkPath = apk,
                mainClass = mainClass,
                args = listOf("--role", "main", "arg with spaces"),
            )

        assertArrayEquals(
            arrayOf(
                "/system/bin/sh",
                "-c",
                """CLASSPATH="$1" exec app_process /system/bin $mainClass "$2" "$3" "$4" 2>/dev/null""",
                "zeta-shizuku",
                apk,
                "--role",
                "main",
                "arg with spaces",
            ),
            cmd,
        )
        assertFalse("Shizuku 模式严禁读 /proc/<system_server>/environ", "/proc/" in cmd[2])
        assertFalse("Shizuku 模式严禁依赖 system_server 环境变量", "system_server" in cmd[2])
        assertTrue("必须使用 exec 原地替换 sh PID 防孤儿进程", "exec app_process " in cmd[2])
        assertTrue("默认必须重定向 2>/dev/null 防 64KB 堵管", cmd[2].endsWith(" 2>/dev/null"))

        val keepStderr =
            PrivilegedProcessLauncher.startAppProcessCommandForShizuku(
                apkPath = apk,
                mainClass = mainClass,
                args = emptyList(),
                discardStderr = false,
            )
        assertEquals(
            """CLASSPATH="$1" exec app_process /system/bin $mainClass""",
            keepStderr[2],
        )

        assertThrows(IllegalArgumentException::class.java) {
            PrivilegedProcessLauncher.startAppProcessCommandForShizuku(
                apkPath = apk,
                mainClass = "com.example.Evil; rm -rf /",
            )
        }

        // Shizuku-Root (serverUid == 0) 传入 uid 时须在打开 /dev/binder 前通过 BusyBox nsenter 切 UID/GID
        val rootAsSystem =
            PrivilegedProcessLauncher.startAppProcessCommandForShizuku(
                apkPath = apk,
                mainClass = mainClass,
                args = listOf("--uid=1000"),
                uid = 1000,
            )
        assertEquals("/system/bin/sh", rootAsSystem[0])
        assertEquals("-c", rootAsSystem[1])
        assertTrue(
            "应先导出 CLASSPATH 并使用 nsenter -S 1000 -G 1000 -- app_process",
            rootAsSystem[2].contains("export CLASSPATH") &&
                rootAsSystem[2].contains(
                    """exec "${'$'}BB" nsenter -t 1 -m -S 1000 -G 1000 -- app_process /system/bin $mainClass "${'$'}2" 2>/dev/null""",
                ) &&
                rootAsSystem[2].contains(
                    """else exec app_process /system/bin $mainClass "${'$'}2" 2>/dev/null; fi""",
                ),
        )
        assertEquals(apk, rootAsSystem[4])
        assertEquals("--uid=1000", rootAsSystem[5])

        assertThrows(IllegalArgumentException::class.java) {
            PrivilegedProcessLauncher.startAppProcessCommandForShizuku(
                apkPath = apk,
                mainClass = mainClass,
                uid = 0,
            )
        }
    }

    @Test
    fun runPositionalScriptAlignsDollarOnePlaceholderAndProtectsEnabledAccessibilityServices() {
        // Blocker-6：RootExec.busyboxScript 以 $1 传 BusyBox 路径，业务参数从 $2..$9 取；
        // Shizuku 必须以 "" 占住 $1，确保 AccessibilityGuard.COMPARE_AND_SET 的 $3 永远是新服务列表而非 "1"
        val compareAndSet =
            "cur=\$(settings get secure enabled_accessibility_services); [ \"\$cur\" = null ] && cur=; " +
                "if [ \"\$cur\" != \"\$2\" ]; then printf 'changed:%s' \"\$cur\"; exit 3; fi; " +
                "if [ -n \"\$3\" ]; then settings put secure enabled_accessibility_services \"\$3\" || exit 4; " +
                "else settings delete secure enabled_accessibility_services >/dev/null || exit 4; fi; " +
                "if [ \"\$4\" = 1 ]; then settings put secure accessibility_enabled 1; fi; echo ok"
        val expected = "com.other.app/.OtherService"
        val next = "com.other.app/.OtherService:com.dzshzx.zeta/.phone.ZetaAccessibilityService"

        var capturedCmd: Array<String>? = null
        PrivilegedProcessLauncher.configureForTest(
            hasRoot = { false },
            shizukuReady = { true },
            shizukuUid = { ShizukuState.SHELL_UID },
            onShizukuRun = { cmd, _, _ ->
                capturedCmd = cmd
                CommandResult(0, "ok\n", "")
            },
        )

        val res =
            PrivilegedProcessLauncher.runPositionalScript(
                compareAndSet,
                expected,
                next,
                "1",
                timeoutMs = 10_000L,
            )
        assertEquals(0, res.exitCode)
        val cmd = requireNotNull(capturedCmd)
        assertArrayEquals(
            arrayOf("/system/bin/sh", "-c", compareAndSet, "zeta-shizuku", "", expected, next, "1"),
            cmd,
        )

        // 用宿主机真实 /bin/sh 执行同一套位置参数布局，模拟 settings 命令核实写入值绝非 "1"
        val harness =
            """
            settings() {
                if [ "$1" = get ] && [ "$2" = secure ] && [ "$3" = enabled_accessibility_services ]; then
                    printf '%s\n' '$expected'
                    return 0
                fi
                if [ "$1" = put ] && [ "$2" = secure ]; then
                    printf 'PUT:%s=%s\n' "$3" "$4"
                    return 0
                fi
                return 1
            }
            """
                .trimIndent() + "\n" + compareAndSet
        val shCmd =
            PrivilegedProcessLauncher.buildShizukuPositionalCommand(harness, expected, next, "1")
        val process =
            ProcessBuilder(listOf("/bin/sh") + shCmd.drop(1)).redirectErrorStream(true).start()
        val output = process.inputStream.bufferedReader().use { it.readText() }
        assertEquals("真实 /bin/sh 执行应成功：$output", 0, process.waitFor())
        val lines = output.trim().lines()
        assertTrue(
            "enabled_accessibility_services 必须写入完整列表 $next：$lines",
            "PUT:enabled_accessibility_services=$next" in lines,
        )
        assertFalse(
            "enabled_accessibility_services 绝不得被错位写成 1：$lines",
            "PUT:enabled_accessibility_services=1" in lines,
        )
        assertTrue("accessibility_enabled 应设为 1：$lines", "PUT:accessibility_enabled=1" in lines)
        assertEquals("ok", lines.last())
    }

    @Test
    fun privilegedProcessLauncherPrefersRootOverShizukuAndFallsBackCleanly() {
        val rootCommands = mutableListOf<String>()
        val shizukuCommands = mutableListOf<Array<String>>()

        // 1. Root 与 Shizuku 同时就绪：Root 始终优先
        PrivilegedProcessLauncher.configureForTest(
            hasRoot = { true },
            shizukuReady = { true },
            shizukuUid = { ShizukuState.SHELL_UID },
            onRootRun = { script, _, _ ->
                rootCommands += script
                CommandResult(0, "root-ok", "")
            },
            onShizukuRun = { cmd, _, _ ->
                shizukuCommands += cmd
                CommandResult(0, "shizuku-ok", "")
            },
        )
        assertEquals(
            PrivilegedProcessLauncher.Backend.ROOT,
            PrivilegedProcessLauncher.activeBackend(),
        )
        assertEquals(0, PrivilegedProcessLauncher.activeUid())
        val rootPos = PrivilegedProcessLauncher.runPositionalScript("echo \"\$2\"", "hello")
        assertEquals("root-ok", rootPos.stdout)
        assertEquals(1, rootCommands.size)
        assertEquals(RootExec.busyboxScript("echo \"\$2\"", "hello"), rootCommands.single())
        assertTrue(shizukuCommands.isEmpty())

        // 2. 无 Root、Shizuku 就绪：降级到 Shizuku，runShell 不读 system_server environ
        PrivilegedProcessLauncher.configureForTest(
            hasRoot = { false },
            shizukuReady = { true },
            shizukuUid = { ShizukuState.SHELL_UID },
            onShizukuRun = { cmd, _, _ ->
                shizukuCommands += cmd
                CommandResult(0, "2000\n", "")
            },
        )
        assertEquals(
            PrivilegedProcessLauncher.Backend.SHIZUKU,
            PrivilegedProcessLauncher.activeBackend(),
        )
        assertEquals(2000, PrivilegedProcessLauncher.activeUid())
        val shizukuShell = PrivilegedProcessLauncher.runShell("id -u")
        assertEquals("2000\n", shizukuShell.stdout)
        assertArrayEquals(arrayOf("/system/bin/sh", "-c", "id -u"), shizukuCommands.single())

        // 3. 两者均不可用：返回 NONE 且安全报错
        PrivilegedProcessLauncher.configureForTest(
            hasRoot = { false },
            shizukuReady = { false },
        )
        assertEquals(
            PrivilegedProcessLauncher.Backend.NONE,
            PrivilegedProcessLauncher.activeBackend(),
        )
        assertNull(PrivilegedProcessLauncher.activeUid())
        val noneRes = PrivilegedProcessLauncher.runPositionalScript("echo hi")
        assertEquals(-1, noneRes.exitCode)
        assertEquals(PrivilegedProcessLauncher.NO_BACKEND_ERROR, noneRes.stderr)
    }

    @Test
    fun buildRequestBinderIntentTargetsManagerPackageExplicitly() {
        val dummyCallback = FakeShizukuService(codec = codec)
        val intent = ShizukuBridge.buildRequestBinderIntent(dummyCallback)
        assertNotNull(intent)
        assertEquals(
            "rikka.shizuku.intent.action.REQUEST_BINDER",
            ShizukuBridge.ACTION_REQUEST_BINDER,
        )
        assertEquals("moe.shizuku.privileged.api", ShizukuBridge.MANAGER_PACKAGE)
    }

    @Test
    fun requestBinderSendsWakeBroadcastAndCompletesWhenSendBinderArrives() {
        val fake =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = true,
                asyncBindDelayMs = 15L,
            )
        val broadcasts = AtomicInteger(0)
        ShizukuBridge.resetForTest(
            codec = codec,
            opener = { remote -> processStreams[remote] ?: error("no streams") },
            sender = { _, _ ->
                broadcasts.incrementAndGet()
                // 模拟 Shizuku 服务端收到广播后经 ZetaShizukuProvider.call("sendBinder") 异步回传 Binder
                thread(isDaemon = true) {
                    Thread.sleep(15L)
                    ShizukuBridge.onBinderReceived(fake, "com.example.zeta")
                }
            },
            mainThreadCheck = { false },
        )
        val stubContext = android.content.ContextWrapper(null)

        assertTrue(ShizukuBridge.requestBinder(stubContext, waitTimeoutMs = 2_000L))
        assertEquals(1, broadcasts.get())
        assertTrue(ShizukuBridge.snapshot().isReady)
        assertEquals(ShizukuState.SHELL_UID, ShizukuBridge.snapshot().serverUid)

        // 已完成握手后再次 requestBinder 必须零额外广播直接命中缓存
        assertTrue(ShizukuBridge.requestBinder(stubContext, waitTimeoutMs = 2_000L))
        assertEquals(1, broadcasts.get())
    }

    @Test
    fun getSystemPropertyRequiresAuthorizationAndReadsWhenReady() {
        val fake =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = false,
            )
        fake.systemProperties["persist.security.adbinput"] = "1"
        ShizukuBridge.onBinderReceived(fake, "com.example.zeta")
        assertNull("未授权时不得读取系统属性", ShizukuBridge.getSystemProperty("persist.security.adbinput"))

        fake.granted.set(true)
        assertEquals("1", ShizukuBridge.getSystemProperty("persist.security.adbinput", "0"))
        assertEquals("0", ShizukuBridge.getSystemProperty("persist.missing", "0"))
    }

    @Test
    fun shouldShowRequestPermissionRationaleQueriesLiveServerAndSyncsDynamicFlips() {
        val fake =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = false,
            )
        ShizukuBridge.onBinderReceived(fake, "com.example.zeta")
        assertFalse(ShizukuBridge.stateFlow.value.shouldShowRequestPermissionRationale)

        val observed = CopyOnWriteArrayList<Boolean>()
        ShizukuBridge.addStateChangedListener { snap ->
            observed += snap.shouldShowRequestPermissionRationale
        }

        // 1. 初始未拒绝：false
        assertFalse(ShizukuBridge.shouldShowRequestPermissionRationale())
        assertFalse(ShizukuBridge.stateFlow.value.shouldShowRequestPermissionRationale)
        assertEquals(1, fake.rationaleCalls.get())

        // 2. 服务端记录拒绝/关过开关：动态翻转为 true 并同步 stateFlow
        fake.rationale.set(true)
        assertTrue(ShizukuBridge.shouldShowRequestPermissionRationale())
        assertTrue(ShizukuBridge.stateFlow.value.shouldShowRequestPermissionRationale)
        assertEquals(2, fake.rationaleCalls.get())

        // 3. 服务端清除拒绝标记：绝不返回陈旧 true 缓存，动态翻回 false 并同步 stateFlow
        fake.rationale.set(false)
        assertFalse(ShizukuBridge.shouldShowRequestPermissionRationale())
        assertFalse(ShizukuBridge.stateFlow.value.shouldShowRequestPermissionRationale)
        assertEquals(3, fake.rationaleCalls.get())
        assertEquals(listOf(true, false), observed)

        // 4. 获授权限后直接短路 false，不再向服务端查询
        fake.rationale.set(true)
        fake.granted.set(true)
        assertTrue(ShizukuBridge.isPermissionGranted())
        assertFalse(ShizukuBridge.shouldShowRequestPermissionRationale())
        assertEquals(3, fake.rationaleCalls.get())
    }

    @Test
    fun attachFailureCleansUpBinderSoFutureReconnectCanSucceed() {
        val broken =
            FakeShizukuService(
                codec = codec,
                serverUid = ShizukuState.SHELL_UID,
                serverVersion = 13,
                initiallyGranted = true,
            )
        broken.failAttachWith = RemoteException("transient attach failure")

        ShizukuBridge.onBinderReceived(broken, "com.example.zeta")
        assertNull("attachApplication 失败后必须清理半连接态", ShizukuBridge.getBinder())
        assertFalse(ShizukuBridge.snapshot().binderAlive)

        // 修复后同一 Binder 重试必须能够成功握手
        broken.failAttachWith = null
        ShizukuBridge.onBinderReceived(broken, "com.example.zeta")
        assertTrue(ShizukuBridge.snapshot().isReady)
    }

    private fun closeTestQuietly(closeable: AutoCloseable?) {
        try {
            closeable?.close()
        } catch (_: Throwable) {}
    }

    private fun stubTransactionCode(stubClass: Class<*>, fieldName: String): Int {
        val field = stubClass.getDeclaredField(fieldName)
        field.isAccessible = true
        return field.getInt(null)
    }
}

private class InMemoryBundleCodec : ShizukuBundleCodec {
    private val attachArgs =
        Collections.synchronizedMap(IdentityHashMap<Bundle, Pair<String, Int>>())
    private val bindPayloads =
        Collections.synchronizedMap(IdentityHashMap<Bundle, BindApplicationPayload>())
    private val permissionReplies = Collections.synchronizedMap(IdentityHashMap<Bundle, Boolean>())

    override fun buildAttachArgs(packageName: String, apiVersion: Int): Bundle {
        val bundle = Bundle()
        attachArgs[bundle] = packageName to apiVersion
        return bundle
    }

    fun readAttachArgs(bundle: Bundle?): Pair<String, Int>? = bundle?.let { attachArgs[it] }

    fun newBindBundle(payload: BindApplicationPayload): Bundle {
        val bundle = Bundle()
        bindPayloads[bundle] = payload
        return bundle
    }

    override fun readBindApplication(data: Bundle?): BindApplicationPayload =
        data?.let { bindPayloads[it] } ?: BindApplicationPayload()

    fun newPermissionBundle(allowed: Boolean): Bundle {
        val bundle = Bundle()
        permissionReplies[bundle] = allowed
        return bundle
    }

    override fun readPermissionResult(data: Bundle?): Boolean =
        data?.let { permissionReplies[it] } == true
}

private class FakeShizukuService(
    private val codec: InMemoryBundleCodec,
    private val serverUid: Int = ShizukuState.SHELL_UID,
    private val serverVersion: Int = 13,
    initiallyGranted: Boolean = false,
    private val asyncBindDelayMs: Long = 0L,
) : IShizukuService.Stub() {
    val alive = AtomicBoolean(true)
    val granted = AtomicBoolean(initiallyGranted)
    val rationale = AtomicBoolean(false)
    val attachCalls = AtomicInteger(0)
    val getVersionCalls = AtomicInteger(0)
    val getUidCalls = AtomicInteger(0)
    val rationaleCalls = AtomicInteger(0)
    val unlinkCalls = AtomicInteger(0)
    @Volatile var attachedPackage: String? = null
    @Volatile var attachedApiVersion: Int = -1
    @Volatile var attachedApp: IShizukuApplication? = null
    @Volatile var deathRecipient: IBinder.DeathRecipient? = null
    @Volatile var nextPermissionDecision: Boolean = true
    @Volatile var failAttachWith: Throwable? = null
    val systemProperties = mutableMapOf<String, String>()
    @Volatile
    var processFactory: ((Array<out String>?, Array<out String>?, String?) -> IRemoteProcess)? =
        null

    override fun pingBinder(): Boolean = alive.get()

    override fun linkToDeath(recipient: IBinder.DeathRecipient, flags: Int) {
        if (!alive.get()) throw RemoteException("dead binder")
        deathRecipient = recipient
    }

    override fun unlinkToDeath(recipient: IBinder.DeathRecipient, flags: Int): Boolean {
        unlinkCalls.incrementAndGet()
        if (deathRecipient === recipient) {
            deathRecipient = null
            return true
        }
        return false
    }

    fun simulateDeath() {
        alive.set(false)
        val recipient = deathRecipient
        deathRecipient = null
        recipient?.binderDied()
    }

    override fun attachApplication(application: IShizukuApplication?, args: Bundle?) {
        attachCalls.incrementAndGet()
        failAttachWith?.let { throw it }
        val parsed = codec.readAttachArgs(args)
        attachedPackage = parsed?.first
        attachedApiVersion = parsed?.second ?: -1
        attachedApp = application
        val reply =
            codec.newBindBundle(
                BindApplicationPayload(
                    serverUid = serverUid,
                    serverVersion = serverVersion,
                    serverPatchVersion = 6,
                    serverSeContext = if (serverUid == 0) "u:r:magisk:s0" else "u:r:shell:s0",
                    permissionGranted = granted.get(),
                    shouldShowRequestPermissionRationale = false,
                ),
            )
        if (asyncBindDelayMs > 0L) {
            thread(isDaemon = true) {
                Thread.sleep(asyncBindDelayMs)
                application?.bindApplication(reply)
            }
        } else {
            application?.bindApplication(reply)
        }
    }

    override fun getVersion(): Int {
        getVersionCalls.incrementAndGet()
        if (!granted.get()) throw SecurityException("Permission Denial: getVersion")
        return serverVersion
    }

    override fun getUid(): Int {
        getUidCalls.incrementAndGet()
        if (!granted.get()) throw SecurityException("Permission Denial: getUid")
        return serverUid
    }

    override fun checkPermission(permission: String?): Int {
        if (!granted.get()) throw SecurityException("Permission Denial: checkPermission")
        return PackageManager.PERMISSION_GRANTED
    }

    override fun newProcess(
        cmd: Array<out String>?,
        env: Array<out String>?,
        dir: String?,
    ): IRemoteProcess {
        if (!granted.get()) throw SecurityException("Permission Denial: newProcess")
        val factory = processFactory ?: error("processFactory not configured")
        return factory(cmd, env, dir)
    }

    override fun getSELinuxContext(): String {
        if (!granted.get()) throw SecurityException("Permission Denial: getSELinuxContext")
        return if (serverUid == 0) "u:r:magisk:s0" else "u:r:shell:s0"
    }

    override fun getSystemProperty(name: String?, defaultValue: String?): String? {
        if (!granted.get()) throw SecurityException("Permission Denial: getSystemProperty")
        return name?.let { systemProperties[it] } ?: defaultValue
    }

    override fun setSystemProperty(name: String?, value: String?) = Unit

    override fun addUserService(conn: IShizukuServiceConnection?, args: Bundle?): Int = 0

    override fun removeUserService(conn: IShizukuServiceConnection?, args: Bundle?): Int = 0

    override fun requestPermission(requestCode: Int) {
        val allow = nextPermissionDecision
        granted.set(allow)
        val reply = codec.newPermissionBundle(allow)
        thread(isDaemon = true) {
            attachedApp?.dispatchRequestPermissionResult(requestCode, reply)
        }
    }

    override fun checkSelfPermission(): Boolean = granted.get()

    override fun shouldShowRequestPermissionRationale(): Boolean {
        rationaleCalls.incrementAndGet()
        return rationale.get()
    }

    override fun exit() = Unit

    override fun attachUserService(binder: IBinder?, options: Bundle?) = Unit

    override fun dispatchPackageChanged(intent: Intent?) = Unit

    override fun isHidden(uid: Int): Boolean = false

    override fun dispatchPermissionConfirmationResult(
        requestUid: Int,
        requestPid: Int,
        requestCode: Int,
        data: Bundle?,
    ) = Unit

    override fun getFlagsForUid(uid: Int, mask: Int): Int = 0

    override fun updateFlagsForUid(uid: Int, mask: Int, value: Int) = Unit
}

private class FakeRemoteProcess(
    private val waitBlock: () -> Int,
    private val onDestroy: () -> Unit = {},
) : IRemoteProcess.Stub() {
    private val running = AtomicBoolean(true)
    @Volatile private var exit = 0

    override fun getOutputStream(): ParcelFileDescriptor? = null

    override fun getInputStream(): ParcelFileDescriptor? = null

    override fun getErrorStream(): ParcelFileDescriptor? = null

    override fun waitFor(): Int {
        exit = waitBlock()
        running.set(false)
        return exit
    }

    override fun exitValue(): Int {
        if (running.get()) throw IllegalThreadStateException("process has not exited")
        return exit
    }

    override fun destroy() {
        running.set(false)
        onDestroy()
    }

    override fun alive(): Boolean = running.get()

    override fun waitForTimeout(timeout: Long, unit: String?): Boolean = !running.get()
}
