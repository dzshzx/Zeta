package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.diag.HubExitKind
import com.dzshzx.zeta.core.diag.HubExitLog
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.removeTestDir
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.core.waitUntil
import com.dzshzx.zeta.i18n.Strings
import java.io.File
import java.nio.file.Files
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

/**
 * 用 Gradle 编译出的真实宿主机 `zeta-hub` 二进制（`app/build.gradle.kts` 的 `zetaHubHost`）验证 Android
 * 子进程生命周期、握手、增量状态、强杀自动重启恢复、反向回调、超时回收与优雅关闭。
 */
class ZetaHubClientTest {
    private lateinit var tempDir: File
    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var key: SshKey
    private val clients = mutableListOf<ZetaHubClient>()

    @Before
    fun setUp() {
        tempDir = Files.createTempDirectory("zeta-hub-client-test").toFile()
        hubDir = File(tempDir, "hub").apply { mkdirs() }
        assetsDir = fakeHubAssets(tempDir, "test-stamp")
        key = SshKey.generate("zeta-hub-test")
    }

    @After
    fun tearDown() {
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
        removeTestDir(tempDir)
    }

    private fun newClient(
        keyStore: ImportedKeyStore = MemorySshKeyStore(),
        helloTimeoutMs: Long = ZetaHubClient.DEFAULT_HELLO_TIMEOUT_MS,
        autoRestart: Boolean = true,
        resolver: (String) -> List<String> = { listOf("127.0.0.1") },
        configProvider: () -> HubInitConfig = {
            HubInitConfig(
                dir = hubDir.path,
                device = "Pixel-Test",
                lang = "zh-Hans",
                assetsDir = assetsDir.path,
                timeZone = "UTC",
                trackRunning = false,
            )
        },
        exitLog: HubExitLog = HubExitLog(),
        program: () -> File = ::hubBinary,
    ): ZetaHubClient =
        ZetaHubClient(
                ownKey = { key },
                keyStore = keyStore,
                initConfig = configProvider,
                helloTimeoutMs = helloTimeoutMs,
                autoRestart = autoRestart,
                resolver = resolver,
                exitLog = exitLog,
                program = program,
            )
            .also(clients::add)

    @Test
    fun startInitStateDeltaSnapshotAndShutdown() {
        val client = newClient()
        val pid = client.start()
        assertTrue("hello 必须回报非零 PID", pid > 0L)
        assertEquals(pid, client.currentPid())
        assertTrue(client.isRunning)
        assertTrue(client.stateSeq > 0L)

        val state = client.call("state").jsonObject
        val snap = client.stateSnapshot()
        val snapSeq = checkNotNull(snap.long("seq"))
        assertTrue(snapSeq > 0L)
        assertEquals(state["devices"], snap["devices"])

        // since 对齐当前快照序号时，state.delta 返回增量（full == false）
        val incremental = client.stateDelta(snapSeq)
        assertFalse(incremental.flag("full"))
        assertEquals(snapSeq, incremental.long("seq"))

        // since == 0 时，state.delta 自动回退全量（full == true 且带 state）
        val fullDelta = client.stateDelta(0L)
        assertTrue(fullDelta.flag("full"))
        assertNotNull(fullDelta["state"])

        val parsed =
            client.parseSshConfig(
                target = "devbox",
                sshGOutput = "hostname 10.0.0.5\nuser alice\nport 2222\n",
                home = "/home/zeta",
                localUser = "zeta",
            )
        assertNull(parsed.problem)
        assertEquals("alice@10.0.0.5:2222", parsed.target)
        assertEquals(2222, parsed.port)

        client.dropAll()
        client.dropKey("k-none")

        client.shutdown()
        assertFalse(client.isRunning)
        assertNull(client.currentPid())
        assertTrue(
            "shutdown 后子进程应尽快退出",
            waitUntil(5) { ProcessHandle.of(pid).map { !it.isAlive }.orElse(true) },
        )

        // 关闭后再发起请求立即失败且不重启
        try {
            client.call("state")
            fail("expected HubException after shutdown")
        } catch (_: HubException) {
            // expected
        }
        assertFalse(client.isRunning)
    }

    @Test
    fun helloTimeoutKillsSilentBinaryWithoutResidualProcess() {
        val pidFile = File(tempDir, "silent.pid")
        val script =
            File(tempDir, "silent-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo $$ > "${pidFile.path}"
                    exec sleep 30
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val exits = HubExitLog()
        val client =
            newClient(helloTimeoutMs = 300L, autoRestart = false, exitLog = exits) { script }
        val startedAt = System.nanoTime()
        try {
            client.start()
            fail("expected HubException on hello timeout")
        } catch (_: HubException) {
            // expected
        }
        val elapsedMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - startedAt)
        assertTrue("hello 超时应在预期时间内返回（实际 ${elapsedMs}ms）", elapsedMs < 5_000L)
        assertFalse(client.isRunning)
        // 握手超时记成启动中、由 Zeta 结束的一次退出
        val exit = exits.snapshot().recent.single()
        assertFalse(exit.started)
        assertEquals(HubExitKind.KilledByZeta, exit.kind)

        val spawnedPid = pidFile.takeIf { it.isFile }?.readText()?.trim()?.toLongOrNull()
        if (spawnedPid != null) {
            assertTrue(
                "超时回收后不应残留假子进程 pid=$spawnedPid",
                waitUntil(5) { ProcessHandle.of(spawnedPid).map { !it.isAlive }.orElse(true) },
            )
        }
    }

    /** 只会握手、答 init 的假中枢：`echo` 先发一行解不开的、一条格式不对的推送，再答；别的调用不答。 */
    private fun scriptedHub(): File =
        File(tempDir, "scripted-hub.sh").apply {
            writeText(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":1,"pid":'$$'}'
                while IFS= read -r line; do
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"echo"'*)
                      echo 'not json'
                      echo '{"type":"event","event":"broken"}'
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                    *'"call":"push"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                      echo '{"type":"changed","seq":5}' ;;
                    *'"call":"state.delta"'*)
                      echo x >> "${'$'}0.deltas"
                      echo '{"type":"reply","id":'${'$'}id',"result":"broken"}' ;;
                    *'"call":"state.snapshot"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":5,"chat":null}}' ;;
                  esac
                done
                """
                    .trimIndent() + "\n",
            )
            setExecutable(true)
        }

    @Test
    fun malformedLinesAreLoggedAndSkippedWithoutDroppingThePipe() {
        val client = newClient(autoRestart = false) { scriptedHub() }
        val pid = client.start()
        val marker = "zeta-hub 发来的一行格式不对"
        val before = DiagLog.entries().count { it.message.contains(marker) }
        val reply = client.call("echo").jsonObject
        assertTrue("坏的那两行之后的应答应照常收到", reply.flag("ok"))
        assertEquals("读循环不应因为坏行断掉", pid, client.currentPid())
        val logged = DiagLog.entries().filter { it.message.contains(marker) }
        assertEquals(before + 2, logged.size)
        assertTrue("日志不记行的内容", logged.none { it.message.contains("broken") })
    }

    /** state.delta 答的不是对象：改取一次整份快照交出去，不反复重拉增量（之前会一直重排、空转）。 */
    @Test
    fun malformedDeltaFallsBackToSnapshotInsteadOfSpinning() {
        val script = scriptedHub()
        val client = newClient(autoRestart = false) { script }
        val delivered = LinkedBlockingQueue<HubDelta>()
        client.addDeltaListener { delivered.add(it) }
        client.start()
        client.call("push")
        val delta = delivered.poll(10, TimeUnit.SECONDS)
        assertNotNull("增量格式不对时应改交整份快照", delta)
        assertTrue(delta!!.full)
        assertEquals(5L, delta.seq)
        // 快照交出去以后已经对齐，往返一次管道后再数：增量只拉过一次
        client.call("push")
        assertEquals(1, File(script.path + ".deltas").readLines().size)
    }

    /**
     * 中枢答增量和发事件在两个 goroutine 上写管道：先算好的增量（对话还在忙）可能晚于随后的 turnFinished 写出来。脚本先写事件那行，
     * 等事件交出去（收的一方建了标记文件）或至多约 2 秒才写增量的应答。
     */
    private fun eventBeforeReplyHub(): File =
        File(tempDir, "event-first-hub.sh").apply {
            writeText(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":1,"pid":'$$'}'
                while IFS= read -r line; do
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"push"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                      echo '{"type":"changed","seq":2}' ;;
                    *'"call":"state.delta"'*)
                      echo '{"type":"event","event":{"type":"turnFinished","conv_id":"c1","backend":"local"}}'
                      n=0
                      while [ ! -e "${'$'}0.event-seen" ] && [ ${'$'}n -lt 100 ]; do sleep 0.02; n=${'$'}((n+1)); done
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":1}}' ;;
                  esac
                done
                """
                    .trimIndent() + "\n",
            )
            setExecutable(true)
        }

    /** 读到事件时已经在拉的增量先交出去，事件随后：后台对话最后一份「在忙」不会盖掉已经到了的 turnFinished。 */
    @Test
    fun eventWaitsForDeltaPulledBeforeIt() {
        val script = eventBeforeReplyHub()
        val client = newClient(autoRestart = false) { script }
        val order = LinkedBlockingQueue<String>()
        client.addDeltaListener { order.add("delta:${it.seq}") }
        client.addEventListener {
            order.add("event:${it.type}")
            File(script.path + ".event-seen").createNewFile()
        }
        client.start()
        client.call("push")
        val first = order.poll(10, TimeUnit.SECONDS)
        val second = order.poll(10, TimeUnit.SECONDS)
        assertEquals("已经在拉的增量应先交出去", "delta:2", first)
        assertEquals("event:turnFinished", second)
    }

    @Test
    fun callTimeoutSaysTheHubDidNotRespond() {
        val client = newClient(autoRestart = false) { scriptedHub() }
        client.start()
        val err = runCatching { client.call("never", timeoutMs = 200L) }.exceptionOrNull()
        assertTrue(err is HubException)
        assertEquals(Strings.sshNoResponse(), err!!.message)
    }

    @Test
    fun kill9TriggersAutoRestartAndFullStateRecovery() {
        val replayLocalEnv = AtomicReference<LocalEnvSpec?>(null)
        val exitedPid = AtomicLong(0L)
        val recoveredLatch = CountDownLatch(1)
        val recoveredPid = AtomicLong(0L)
        val recoveredCount = AtomicInteger(0)
        val recoveredSnapshot = AtomicReference<JsonObject?>(null)
        val callbackSnapshot = AtomicReference<JsonObject?>(null)
        val lostExit = AtomicReference<HubExit?>(null)
        val exits = HubExitLog()

        val client =
            newClient(
                exitLog = exits,
                configProvider = {
                    HubInitConfig(
                        dir = hubDir.path,
                        device = "Pixel-Recovery",
                        lang = "zh-Hans",
                        assetsDir = assetsDir.path,
                        localEnv = replayLocalEnv.get(),
                        timeZone = "Asia/Shanghai",
                        trackRunning = false,
                    )
                },
            )
        client.onRecovered = { snap -> callbackSnapshot.set(snap) }
        client.addObserver(
            object : ZetaHubClient.ChildObserver {
                override fun onExited(pid: Long, exit: HubExit) {
                    exitedPid.compareAndSet(0L, pid)
                    lostExit.compareAndSet(null, exit)
                }

                override fun onRecovered(pid: Long, restartCount: Int, snapshot: JsonObject) {
                    recoveredPid.set(pid)
                    recoveredCount.set(restartCount)
                    recoveredSnapshot.set(snapshot)
                    recoveredLatch.countDown()
                }
            },
        )

        val pid1 = client.start()
        assertTrue(pid1 > 0L)
        assertFalse(client.call("local.status").jsonObject.flag("ready"))

        // 更新最新配置：崩溃后重拉应自动重放该 local_env
        replayLocalEnv.set(
            LocalEnvSpec(
                rootfs = "/data/local/zeta/debian/rootfs",
                user = "zeta",
                uid = 1000,
                gid = 1000,
                home = "/home/zeta",
            ),
        )

        // 强杀子进程，事件驱动等待恢复完成（不等硬编码秒数）
        assertEquals(0, ProcessBuilder("kill", "-9", pid1.toString()).start().waitFor())
        assertTrue("应在恢复事件中完成重启与全量恢复", recoveredLatch.await(15, TimeUnit.SECONDS))

        val pid2 = checkNotNull(client.currentPid())
        assertEquals(pid1, exitedPid.get())
        assertNotEquals("重启后 PID 必须变化", pid1, pid2)
        assertEquals(pid2, recoveredPid.get())
        assertTrue(client.restartCount >= 1)
        assertEquals(client.restartCount, recoveredCount.get())

        // 退出记录：被 SIGKILL 结束（退出码 128+9）、是运行中退出、累计次数进了退出记录
        val exit = checkNotNull(lostExit.get())
        assertEquals(HubExitKind.Signal, exit.kind)
        assertEquals(9, exit.signal)
        assertEquals(137, exit.exitCode)
        assertTrue(exit.started)
        assertFalse(exit.killedByZeta)
        assertEquals(pid1, exit.pid)
        val recorded = exits.snapshot()
        assertEquals(1, recorded.exits)
        assertEquals(1, recorded.restarts)
        assertEquals(exit, recorded.recent.single())
        // 起来不到 STABLE_UPTIME_MS 就退出，下一次重启要退避
        assertEquals(ZetaHubClient.backoffMs(1), client.nextRestartDelayMs)

        val snapFromObserver = checkNotNull(recoveredSnapshot.get())
        val snapFromCallback = checkNotNull(callbackSnapshot.get())
        assertEquals(snapFromObserver, snapFromCallback)

        val liveState = client.call("state").jsonObject
        assertEquals(snapFromObserver["devices"], liveState["devices"])
        assertEquals(snapFromObserver["backend"], liveState["backend"])
        assertEquals(snapFromObserver["listed"], liveState["listed"])

        // 确认重启时重放了最新的 init 状态（local_env 已生效），且能正常处理新请求
        assertTrue(client.call("local.status").jsonObject.flag("ready"))
        assertTrue(client.stateSnapshot().long("seq")!! > 0L)
    }

    @Test
    fun sshCallbacksKeyStoreParseKeyAndDropAllWorkEndToEnd() {
        val home = File(tempDir, "ssh-home").apply { mkdirs() }
        val store = MemorySshKeyStore()
        val resolvedHost = AtomicReference<String?>(null)
        val server = TestSshServer(key, home)
        try {
            val client =
                newClient(
                    keyStore = store,
                    resolver = { host ->
                        resolvedHost.set(host)
                        listOf("127.0.0.1")
                    },
                )

            // 1. 生成一把带口令的临时导入私钥，验证 parseKey（缺口令/错口令/正确口令）
            val keyFile = File(tempDir, "imported_ed25519")
            val gen =
                ProcessBuilder(
                        "ssh-keygen",
                        "-t",
                        "ed25519",
                        "-N",
                        "pass-xyz",
                        "-f",
                        keyFile.path,
                        "-q",
                    )
                    .start()
            assertEquals(0, gen.waitFor())
            val lockedPem = keyFile.readText()
            assertEquals(KeyParseResult.NeedsPassphrase, client.parseKey(lockedPem, ""))
            assertTrue(client.parseKey(lockedPem, "wrong") is KeyParseResult.Failed)
            val parsed = client.parseKey(lockedPem, "pass-xyz") as KeyParseResult.Ok
            assertEquals("ssh-ed25519", parsed.algorithm)
            assertTrue(parsed.fingerprint.startsWith("SHA256:"))

            // 2. 把这把不匹配的导入私钥存入密钥库，通过域名触发 probeCandidates(includeStore = true)：
            //    Go 侧依次回调 list_keys -> imported_key -> public_key -> sign -> resolve，最终用 Zeta 密钥连上真
            // SSH 服务器
            val saved =
                store.save(
                    name = "other-key",
                    pem = parsed.pem,
                    publicKey = parsed.publicKey,
                    fingerprint = parsed.fingerprint,
                    algorithm = parsed.algorithm,
                )
            val listKeysCalled = AtomicBoolean(false)
            val importedKeyCalled = AtomicBoolean(false)
            val trackingStore =
                object : ImportedKeyStore by store {
                    override fun list() = store.list().also { listKeysCalled.set(true) }

                    override fun readPem(id: String) =
                        store.readPem(id).also { if (id == saved.id) importedKeyCalled.set(true) }
                }
            val sshClient =
                newClient(
                    keyStore = trackingStore,
                    resolver = { host ->
                        resolvedHost.set(host)
                        listOf("127.0.0.1")
                    },
                )
            val targetHost = "zeta-hub-cb.invalid"
            val target = "zeta-test@$targetHost:${server.target.port}"
            val firstProbe =
                sshClient.probeCandidates(
                    target = target,
                    command = "echo callback-ok",
                    linuxName = "zeta-test",
                    timeZone = "UTC",
                    trustedHostKeys = emptyList(),
                    includeStore = true,
                )
            val seenHostKey = checkNotNull(firstProbe.hostKey)
            val probe =
                sshClient.probeCandidates(
                    target = target,
                    command = "echo callback-ok",
                    linuxName = "zeta-test",
                    timeZone = "UTC",
                    trustedHostKeys = listOf(seenHostKey),
                    includeStore = true,
                )
            assertNull("probeCandidates 不应失败：${probe.problem}", probe.problem)
            assertEquals(ImportedKeyStore.KEY_ZETA, probe.matchedId)
            assertEquals(0, probe.output?.exitCode)
            assertEquals("callback-ok\n", probe.output?.stdout)
            assertTrue("应触发 list_keys 反向回调", listKeysCalled.get())
            assertTrue("应触发 imported_key 反向回调", importedKeyCalled.get())
            assertEquals("应触发 resolve 反向回调", targetHost, resolvedHost.get())

            // 3. dropKey 与 dropAll 正常执行
            sshClient.dropKey(saved.id)
            sshClient.dropAll()
            sshClient.shutdown()
        } finally {
            server.close()
        }
    }

    @Test
    fun quickCrashesAfterStartBackOffLikeStartFailures() {
        val recovered = LinkedBlockingQueue<Long>()
        val exits = HubExitLog()
        val client = newClient(exitLog = exits)
        client.addObserver(
            object : ZetaHubClient.ChildObserver {
                override fun onRecovered(pid: Long, restartCount: Int, snapshot: JsonObject) {
                    recovered.add(pid)
                }
            },
        )
        var pid = client.start()
        assertEquals(0L, client.nextRestartDelayMs)
        for (round in 1..3) {
            assertEquals(0, ProcessBuilder("kill", "-9", pid.toString()).start().waitFor())
            pid = checkNotNull(recovered.poll(15, TimeUnit.SECONDS)) { "第 $round 次没有恢复" }
            // 每次都是刚起来就退出：连续失败数累加，重启前等得越来越久
            assertEquals(ZetaHubClient.backoffMs(round), client.nextRestartDelayMs)
        }
        val state = exits.snapshot()
        // 头一次加三次自动重启都算启动；现在在跑的是最后恢复出来的那个
        assertEquals(4, state.starts)
        assertEquals(pid, exits.running()?.pid)
        assertEquals(3, state.exits)
        assertEquals(3, state.restarts)
        assertTrue(state.recent.all { it.kind == HubExitKind.Signal && it.started })
    }

    @Test
    fun goPanicKeepsStackTraceExitCodeAndReason() {
        val script =
            File(tempDir, "panic-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo "zeta: 启动日志一行" >&2
                    echo '{"type":"hello","pid":'$$'}'
                    read -r line
                    id=${'$'}(printf '%s' "${'$'}line" | sed -n 's/^{"method":"init","id":\([0-9]*\).*/\1/p')
                    echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1}}'
                    read -r line
                    printf 'panic: boom\n\ngoroutine 7 [running]:\nmain.crash()\n\t/src/main.go:10 +0x1d\ncreated by main.main\n' >&2
                    exit 2
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }
        val exited = CountDownLatch(1)
        val lost = AtomicReference<HubExit?>(null)
        val exitFile = File(tempDir, "diag/hub-exits.json")
        val client = newClient(autoRestart = false, exitLog = HubExitLog(exitFile)) { script }
        client.addObserver(
            object : ZetaHubClient.ChildObserver {
                override fun onExited(pid: Long, exit: HubExit) {
                    lost.set(exit)
                    exited.countDown()
                }
            },
        )
        val pid = client.start()
        client.dropAll() // 假子进程读到这一行就崩溃
        assertTrue("应收到退出事件", exited.await(10, TimeUnit.SECONDS))
        val exit = checkNotNull(lost.get())
        assertEquals(pid, exit.pid)
        assertEquals(2, exit.exitCode)
        assertEquals(HubExitKind.GoPanic, exit.kind)
        assertTrue(exit.started)
        assertEquals("panic: boom", exit.reason)
        assertTrue(exit.stderr, exit.stderr.startsWith("panic: boom\n\ngoroutine 7 [running]:"))
        assertTrue(exit.stderr, exit.stderr.endsWith("created by main.main"))
        assertFalse("崩溃前的日志不算堆栈", exit.stderr.contains("启动日志"))
        // 换一份读同一个文件（相当于 Zeta 重启后）：累计次数和全文都在
        val reread = HubExitLog(exitFile).snapshot()
        assertEquals(1, reread.exits)
        assertEquals(exit, reread.recent.single())
    }

    @Test
    fun backoffStartsImmediateAndCapsAtFiveSeconds() {
        assertEquals(0L, ZetaHubClient.backoffMs(0))
        assertEquals(250L, ZetaHubClient.backoffMs(1))
        assertEquals(500L, ZetaHubClient.backoffMs(2))
        assertEquals(1_000L, ZetaHubClient.backoffMs(3))
        assertEquals(2_000L, ZetaHubClient.backoffMs(4))
        assertEquals(4_000L, ZetaHubClient.backoffMs(5))
        assertEquals(5_000L, ZetaHubClient.backoffMs(6))
        assertEquals(5_000L, ZetaHubClient.backoffMs(20))
    }
}
