package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.diag.HubExitKind
import com.dzshzx.zeta.core.diag.HubExitLog
import com.dzshzx.zeta.core.diag.HubExitState
import com.dzshzx.zeta.core.diag.HubExits
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.waitUntil
import com.dzshzx.zeta.i18n.Strings
import java.io.File
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Rule
import org.junit.Test

class ZetaHubClientTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-client-test")
    private val tempDir: File
        get() = tempDirRule.file

    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var key: SshKey
    private val clients = mutableListOf<ZetaHubClient>()

    private val appExits = LinkedBlockingQueue<HubExit>()

    @Before
    fun setUp() {
        hubDir = File(tempDir, "hub").apply { mkdirs() }
        assetsDir = fakeHubAssets(tempDir, "test-stamp")
        key = SshKey.generate("zeta-hub-test")
    }

    @After
    fun tearDown() {
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
    }

    private fun newClient(
        keyStore: ImportedKeyStore = MemorySshKeyStore(),
        helloTimeoutMs: Long = ZetaHubClient.DEFAULT_HELLO_TIMEOUT_MS,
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
        stableUptimeMs: Long = ZetaHubClient.STABLE_UPTIME_MS,
        exitWaitMs: Long = 100L,
        destroyWaitMs: Long = 100L,
        exitApp: (HubExit) -> Unit = { appExits.add(it) },
        deltaThrottleMs: Long = 0L,
        program: () -> File = ::hubBinary,
    ): ZetaHubClient =
        ZetaHubClient(
                ownKey = { key },
                keyStore = keyStore,
                initConfig = configProvider,
                helloTimeoutMs = helloTimeoutMs,
                resolver = resolver,
                exitLog = exitLog,
                stableUptimeMs = stableUptimeMs,
                exitWaitMs = exitWaitMs,
                destroyWaitMs = destroyWaitMs,
                exitApp = exitApp,
                deltaThrottleMs = deltaThrottleMs,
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

        val fullDelta = client.call("state.delta", buildJsonObject { put("since", 0L) }).jsonObject
        assertTrue(fullDelta.flag("full"))
        val snapSeq = checkNotNull(fullDelta.long("seq"))
        assertTrue(snapSeq > 0L)
        val cursor = fullDelta.str("cursor").orEmpty()
        assertTrue("全量 state.delta 应返回非空 cursor", cursor.isNotEmpty())
        assertNotNull(fullDelta["state"])

        val incremental =
            client
                .callAsync(
                    "state.delta",
                    buildJsonObject {
                        put("since", snapSeq)
                        put("cursor", cursor)
                    },
                )
                .get(10, TimeUnit.SECONDS)
                .jsonObject
        assertFalse(incremental.flag("full"))
        assertEquals(snapSeq, incremental.long("seq"))

        client.setAway(away = true, watching = true)
        client.setAway(away = false)

        client.dropAll()
        client.dropKey("k-none")

        client.shutdown()
        assertFalse(client.isRunning)
        assertNull(client.currentPid())
        assertTrue(
            "shutdown 后子进程应尽快退出",
            waitUntil(5) { ProcessHandle.of(pid).map { !it.isAlive }.orElse(true) },
        )

        try {
            client.call("state.delta", buildJsonObject { put("since", 0L) })
            fail("expected HubException after shutdown")
        } catch (_: HubException) {}
        assertTrue(
            client
                .callAsync("state.delta", buildJsonObject { put("since", 0L) })
                .isCompletedExceptionally,
        )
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
        val client = newClient(helloTimeoutMs = 300L, exitLog = exits) { script }
        val startedAt = System.nanoTime()
        try {
            client.start()
            fail("expected HubException on hello timeout")
        } catch (_: HubException) {}
        val elapsedMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - startedAt)
        assertTrue("hello 超时应在预期时间内返回（实际 ${elapsedMs}ms）", elapsedMs < 5_000L)
        assertFalse(client.isRunning)
        val exit = exits.snapshot().recent.single()
        assertFalse(exit.started)
        assertEquals(HubExitKind.KilledByZeta, exit.kind)
        assertEquals(1, exits.snapshot().failures)

        val spawnedPid = pidFile.takeIf { it.isFile }?.readText()?.trim()?.toLongOrNull()
        if (spawnedPid != null) {
            assertTrue(
                "超时回收后不应残留假子进程 pid=$spawnedPid",
                waitUntil(5) { ProcessHandle.of(spawnedPid).map { !it.isAlive }.orElse(true) },
            )
        }
    }

    private fun scriptedHub(): File =
        File(tempDir, "scripted-hub.sh").apply {
            writeText(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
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
                    *'"call":"state.delta"'*'"since":0'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":5,"base_seq":0,"full":true,"cursor":"c-5","state":{"seq":5,"foreground_conv_id":"","conversations":[]}}}' ;;
                    *'"call":"state.delta"'*)
                      echo x >> "${'$'}0.deltas"
                      echo '{"type":"reply","id":'${'$'}id',"result":"broken"}' ;;
                  esac
                done
                """
                    .trimIndent() + "\n",
            )
            setExecutable(true)
        }

    @Test
    fun malformedLinesAreLoggedAndSkippedWithoutDroppingThePipe() {
        val client = newClient { scriptedHub() }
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

    @Test
    fun malformedDeltaFallsBackToSnapshotInsteadOfSpinning() {
        val script = scriptedHub()
        val client = newClient { script }
        val delivered = LinkedBlockingQueue<HubDelta>()
        client.addDeltaListener { delivered.add(it) }
        client.start()
        client.call("push")
        val delta = delivered.poll(10, TimeUnit.SECONDS)
        assertNotNull("增量格式不对时应改交整份快照", delta)
        assertTrue(delta!!.full)
        assertEquals(5L, delta.seq)
        client.call("push")
        assertEquals(1, File(script.path + ".deltas").readLines().size)
    }

    private fun eventBeforeReplyHub(): File =
        File(tempDir, "event-first-hub.sh").apply {
            writeText(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                while IFS= read -r line; do
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"push"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                      echo '{"type":"changed","seq":2}' ;;
                    *'"call":"state.delta"'*)
                      echo '{"type":"event","seq":3,"event":{"type":"turnFinished","conv_id":"c1","backend":"local"}}'
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":1}}' ;;
                  esac
                done
                """
                    .trimIndent() + "\n",
            )
            setExecutable(true)
        }

    @Test
    fun eventWaitsForDeltaPulledBeforeIt() {
        val script = eventBeforeReplyHub()
        val client = newClient { script }
        val order = LinkedBlockingQueue<String>()
        client.addDeltaListener { order.add("delta:${it.seq}") }
        client.addEventListener { order.add("event:${it.type}:${it.seq}") }
        client.start()
        client.call("push")
        val first = order.poll(10, TimeUnit.SECONDS)
        val second = order.poll(10, TimeUnit.SECONDS)
        assertEquals("已经在拉的增量应先交出去", "delta:2", first)
        assertEquals("event:turnFinished:3", second)
    }

    @Test
    fun pushOrdersEventsByUnifiedSeqAndPreservesZeroSeqFifo() {
        val script =
            File(tempDir, "ordered-push-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"gate_delta"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          echo '{"type":"changed","seq":2}' ;;
                        *'"call":"burst"'*)
                          echo '{"type":"event","seq":5,"event":{"type":"turnFinished","conv_id":"c1","backend":"local","text":"e5"}}'
                          echo '{"type":"event","seq":0,"event":{"type":"turnFinished","conv_id":"c1","backend":"local","text":"e0a"}}'
                          echo '{"type":"event","seq":3,"event":{"type":"turnFinished","conv_id":"c1","backend":"local","text":"e3"}}'
                          echo '{"type":"event","seq":0,"event":{"type":"turnFinished","conv_id":"c1","backend":"local","text":"e0b"}}'
                          echo '{"type":"event","seq":2,"event":{"type":"turnFinished","conv_id":"c1","backend":"local","text":"e2"}}'
                          echo '{"type":"changed","seq":4}'
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                        *'"call":"state.delta"'*)
                          if [ ! -e "${'$'}0.d1" ]; then
                            touch "${'$'}0.d1"
                            echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":1}}'
                          else
                            echo '{"type":"reply","id":'${'$'}id',"result":{"seq":4,"base_seq":2}}'
                          fi ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }
        val client = newClient { script }
        val gateEntered = CountDownLatch(1)
        val releaseGate = CountDownLatch(1)
        val timeline = CopyOnWriteArrayList<String>()
        client.addDeltaListener { delta ->
            timeline += "delta:${delta.seq}"
            if (delta.seq == 2L) {
                gateEntered.countDown()
                releaseGate.await(10, TimeUnit.SECONDS)
            }
        }
        client.addEventListener { ev -> timeline += "event:${ev.seq}:${ev.text}" }
        client.start()
        client.call("gate_delta")
        assertTrue("应停在第一个增量门处", gateEntered.await(10, TimeUnit.SECONDS))
        client.call("burst")
        releaseGate.countDown()
        assertTrue("所有事件和增量都应派发完毕", waitUntil(10) { timeline.size == 7 })
        assertEquals(
            listOf(
                "delta:2",
                "event:2:e2",
                "delta:4",
                "event:3:e3",
                "event:5:e5",
                "event:0:e0a",
                "event:0:e0b",
            ),
            timeline.toList(),
        )
    }

    @Test
    fun eventsDoNotAdvanceSyncedSeqOrDeltaSince() {
        val sinceFile = File(tempDir, "since.log")
        val script =
            File(tempDir, "event-since-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"emit_events"'*)
                          echo '{"type":"event","seq":5,"event":{"type":"pendingChanged","conv_id":"c1","backend":"local"}}'
                          echo '{"type":"event","seq":6,"event":{"type":"turnFinished","conv_id":"c1","backend":"local"}}'
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                        *'"call":"emit_changed"'*)
                          echo '{"type":"changed","seq":7}'
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                        *'"call":"state.delta"'*)
                          since=$(printf '%s' "${'$'}line" | sed -n 's/.*"since":\([0-9]*\).*/\1/p')
                          echo "${'$'}since" >> "${sinceFile.path}"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"seq":7,"base_seq":1}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }
        val client = newClient { script }
        val events = LinkedBlockingQueue<HubEvent>()
        val deltas = LinkedBlockingQueue<HubDelta>()
        client.addEventListener { events.add(it) }
        client.addDeltaListener { deltas.add(it) }
        client.start()
        assertEquals(1L, client.stateSeq)

        client.call("emit_events")
        assertNotNull(events.poll(10, TimeUnit.SECONDS))
        assertNotNull(events.poll(10, TimeUnit.SECONDS))
        assertEquals("事件不得推高 stateSeq / syncedSeq", 1L, client.stateSeq)

        client.call("emit_changed")
        val delta = checkNotNull(deltas.poll(10, TimeUnit.SECONDS))
        assertEquals(7L, delta.seq)
        assertEquals(7L, client.stateSeq)
        assertEquals(listOf("1"), sinceFile.readLines())
    }

    @Test
    fun requestSnapshotSerializesWithPushesAndRespectsNewerChanged() {
        val deltaParamsLog = File(tempDir, "delta-params.log")
        val script =
            File(tempDir, "snapshot-serialize-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"emit_more"'*)
                          echo '{"type":"event","seq":5,"event":{"type":"turnFinished","conv_id":"c1","backend":"local"}}'
                          echo '{"type":"changed","seq":4}'
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                        *'"call":"state.delta"'*'"since":0'*)
                          echo "${'$'}line" >> "${deltaParamsLog.path}"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"seq":3,"base_seq":0,"full":true,"cursor":"cur-3","state":{"seq":3,"foreground_conv_id":"","conversations":[]}}}' ;;
                        *'"call":"state.delta"'*)
                          echo "${'$'}line" >> "${deltaParamsLog.path}"
                          since=$(printf '%s' "${'$'}line" | sed -n 's/.*"since":\([0-9]*\).*/\1/p')
                          echo '{"type":"reply","id":'${'$'}id',"result":{"seq":4,"base_seq":'${'$'}since',"cursor":"cur-4"}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }
        val client = newClient { script }
        val snapGate = CountDownLatch(1)
        val releaseSnap = CountDownLatch(1)
        val timeline = CopyOnWriteArrayList<String>()
        client.addDeltaListener { delta ->
            timeline += "delta:${delta.full}:${delta.seq}"
            if (delta.full) {
                snapGate.countDown()
                releaseSnap.await(10, TimeUnit.SECONDS)
            }
        }
        client.addEventListener { ev -> timeline += "event:${ev.seq}" }
        client.start()
        client.requestSnapshot()
        assertTrue(snapGate.await(10, TimeUnit.SECONDS))
        client.call("emit_more")
        releaseSnap.countDown()
        assertTrue(waitUntil(10) { timeline.size == 3 })
        assertEquals(listOf("delta:true:3", "delta:false:4", "event:5"), timeline.toList())
        assertEquals(4L, client.stateSeq)
        val calls = deltaParamsLog.readLines()
        assertEquals(2, calls.size)
        assertTrue("全量拉取不应携带 cursor", !calls[0].contains("cursor"))
        assertTrue("增量拉取应回传上次 cursor", calls[1].contains("\"cursor\":\"cur-3\""))
    }

    @Test
    fun callOnResultRunsSynchronouslyBeforeFollowingPushLines() {
        val script =
            File(tempDir, "onresult-order-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"open"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"conv_id":"c-sync"}}'
                          echo '{"type":"event","seq":2,"event":{"type":"turnFinished","conv_id":"c-sync","backend":"local"}}'
                          echo '{"type":"changed","seq":3}' ;;
                        *'"call":"open_fail"'*)
                          echo '{"type":"reply","id":'${'$'}id',"error":"open failed"}' ;;
                        *'"call":"state.delta"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"seq":3,"base_seq":1}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }
        val client = newClient { script }
        val timeline = CopyOnWriteArrayList<String>()
        client.addEventListener { ev -> timeline += "event:${ev.convId}:${ev.seq}" }
        client.addDeltaListener { delta -> timeline += "delta:${delta.seq}" }
        client.start()
        client.call("open") { res ->
            assertTrue("onResult 必须先于后续推送行执行", timeline.isEmpty())
            val convId = (res as? JsonObject)?.str("conv_id").orEmpty()
            timeline += "onResult:$convId"
        }
        assertTrue(waitUntil(10) { timeline.size == 3 })
        assertEquals("onResult:c-sync", timeline.first())
        assertEquals(setOf("delta:3", "event:c-sync:2"), timeline.drop(1).toSet())

        var failCallbackRan = false
        val err = runCatching {
            client.call("open_fail") { failCallbackRan = true }
        }
            .exceptionOrNull()
        assertTrue(err is HubException)
        assertFalse("error 应答不应触发 onResult", failCallbackRan)
    }

    @Test
    fun deltaFailureDoesNotStarveQueuedEventsAndRecoversOnNextChanged() {
        val script =
            File(tempDir, "delta-stalled-recovery-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"fail_delta_then_event"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          echo '{"type":"changed","seq":2}'
                          echo '{"type":"event","seq":3,"event":{"type":"turnFinished","conv_id":"c1","backend":"local"}}' ;;
                        *'"call":"recover_delta"'*)
                          touch "${'$'}0.ok"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          echo '{"type":"changed","seq":4}' ;;
                        *'"call":"state.delta"'*)
                          if [ -e "${'$'}0.ok" ]; then
                            echo '{"type":"reply","id":'${'$'}id',"result":{"seq":4,"base_seq":1}}'
                          else
                            echo '{"type":"reply","id":'${'$'}id',"error":"delta error"}'
                          fi ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }
        val client = newClient { script }
        val events = LinkedBlockingQueue<HubEvent>()
        val deltas = LinkedBlockingQueue<HubDelta>()
        client.addEventListener { events.add(it) }
        client.addDeltaListener { deltas.add(it) }
        client.start()

        client.call("fail_delta_then_event")
        val ev = checkNotNull(events.poll(10, TimeUnit.SECONDS)) { "拉取增量失败时不得饿死事件" }
        assertEquals(3L, ev.seq)
        assertEquals(1L, client.stateSeq)

        client.call("recover_delta")
        val recovered = checkNotNull(deltas.poll(10, TimeUnit.SECONDS)) { "后续 changed 应恢复增量拉取" }
        assertEquals(4L, recovered.seq)
        assertEquals(4L, client.stateSeq)
    }

    @Test
    fun callTimeoutSaysTheHubDidNotRespond() {
        val client = newClient { scriptedHub() }
        client.start()
        val err = runCatching { client.call("never", timeoutMs = 200L) }.exceptionOrNull()
        assertTrue(err is HubException)
        assertEquals(Strings.sshNoResponse(), err!!.message)
    }

    @Test
    fun exitAfterRunningEndsTheAppAfterTheRecordIsOnDisk() {
        val exitFile = File(tempDir, "diag/hub-exits.json")
        val ended = LinkedBlockingQueue<HubExit>()
        val onDiskAtExit = AtomicReference<HubExitState?>(null)
        val client =
            newClient(
                exitLog = HubExitLog(exitFile),
                stableUptimeMs = 0L,
                exitWaitMs = ZetaHubClient.EXIT_WAIT_MS,
                exitApp = { exit ->
                    onDiskAtExit.set(HubExitLog(exitFile).snapshot())
                    ended.add(exit)
                },
            )
        val pid = client.start()
        assertEquals(0, ProcessBuilder("kill", "-9", pid.toString()).start().waitFor())
        val exit = checkNotNull(ended.poll(15, TimeUnit.SECONDS)) { "应结束应用进程" }
        assertEquals(pid, exit.pid)
        assertEquals(HubExitKind.Signal, exit.kind)
        assertEquals(9, exit.signal)
        assertEquals(137, exit.exitCode)
        assertTrue(exit.started)
        assertFalse(exit.killedByZeta)
        val onDisk = checkNotNull(onDiskAtExit.get())
        assertEquals(1, onDisk.exits)
        assertEquals(0, onDisk.failures)
        assertEquals(exit, onDisk.recent.single())
        assertFalse(client.isRunning)
        assertNull("只结束应用一次", ended.poll(200, TimeUnit.MILLISECONDS))
    }

    @Test
    fun quickExitCountsAFailedStartAndStillEndsTheApp() {
        val exits = HubExitLog()
        val failed = LinkedBlockingQueue<Int>()
        val client = newClient(exitLog = exits)
        client.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    failed.add(failures)
                }
            },
        )
        val pid = client.start()
        assertEquals(0, ProcessBuilder("kill", "-9", pid.toString()).start().waitFor())
        val exit = checkNotNull(appExits.poll(15, TimeUnit.SECONDS)) { "应结束应用进程" }
        assertEquals(pid, exit.pid)
        assertTrue(exit.started)
        val state = exits.snapshot()
        assertEquals(1, state.exits)
        assertEquals(1, state.failures)
        assertTrue("结束应用时不报启动失败", failed.isEmpty())
    }

    @Test
    fun quickExitAtTheFailureLimitStaysAndStopsStarting() {
        val exits = HubExitLog()
        val earlier = HubExit(1L, 1L, 100L, 137, false, true, "", "")
        repeat(ZetaHubClient.MAX_START_FAILURES - 1) { exits.failed(earlier) }
        val failed = LinkedBlockingQueue<Pair<HubExit, Int>>()
        val client = newClient(exitLog = exits)
        client.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    failed.add(exit to failures)
                }
            },
        )
        val pid = client.start()
        assertEquals(0, ProcessBuilder("kill", "-9", pid.toString()).start().waitFor())
        val (exit, failures) = checkNotNull(failed.poll(15, TimeUnit.SECONDS)) { "应报启动失败" }
        assertEquals(pid, exit.pid)
        assertEquals(ZetaHubClient.MAX_START_FAILURES, failures)
        assertTrue("到上限后不应结束应用进程", appExits.isEmpty())
        val err = runCatching {
            client.call("state.delta", buildJsonObject { put("since", 0L) })
        }
            .exceptionOrNull()
        assertTrue(err is HubException)
        assertEquals(
            Strings.hubStartFailed(failures, exit.reason.ifEmpty { HubExits.cause(exit) }),
            err!!.message,
        )
        assertFalse(client.isRunning)
        assertEquals(1, exits.snapshot().starts)
    }

    @Test
    fun failedSpawnIsRetriedOnTheNextCallAndAStableRunResetsTheCount() {
        val exits = HubExitLog()
        val missing = AtomicBoolean(true)
        val seen = LinkedBlockingQueue<Int>()
        val client =
            newClient(exitLog = exits, stableUptimeMs = 0L) {
                if (missing.get()) File(tempDir, "no-such-hub") else hubBinary()
            }
        client.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    seen.add(failures)
                }
            },
        )
        assertTrue(runCatching { client.start() }.exceptionOrNull() is HubException)
        assertEquals(1, seen.poll(5, TimeUnit.SECONDS))
        val first = exits.snapshot()
        assertEquals(1, first.failures)
        assertFalse(first.recent.single().started)
        missing.set(false)
        assertTrue(client.start() > 0L)
        assertTrue("稳定运行后连续失败次数应归零", waitUntil(10) { exits.snapshot().failures == 0 })
        assertTrue(appExits.isEmpty())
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
            val fetched =
                runBlocking { sshClient.fetchHostKey(target) } as RemoteHosts.HostKeyFetch.Ok
            assertEquals(target, fetched.info.target)
            assertEquals(SshKey.ALGORITHM, fetched.info.algorithm)
            assertEquals(server.hostKey, fetched.info.hostKey)
            assertEquals(RemoteHosts.fingerprint(server.hostKey), fetched.info.fingerprint)
            assertFalse("fetchHostKey 零认证不应触发 list_keys 反向回调", listKeysCalled.get())
            assertFalse("fetchHostKey 零认证不应触发 imported_key 反向回调", importedKeyCalled.get())
            assertEquals("应触发 resolve 反向回调", targetHost, resolvedHost.get())

            sshClient.probe(target = target, expectedHostKey = fetched.info.hostKey)
            assertTrue("应触发 list_keys 反向回调", listKeysCalled.get())
            assertTrue("应触发 imported_key 反向回调", importedKeyCalled.get())
            assertEquals("应触发 resolve 反向回调", targetHost, resolvedHost.get())

            sshClient.dropKey(saved.id)
            sshClient.dropAll()
            sshClient.shutdown()
        } finally {
            server.close()
        }
    }

    @Test
    fun goPanicKeepsStackTraceExitCodeAndReason() {
        val script =
            File(tempDir, "panic-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo "zeta: 启动日志一行" >&2
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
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
        val exitFile = File(tempDir, "diag/hub-exits.json")
        val client =
            newClient(exitLog = HubExitLog(exitFile), exitWaitMs = ZetaHubClient.EXIT_WAIT_MS) {
                script
            }
        val pid = client.start()
        client.dropAll()
        val exit = checkNotNull(appExits.poll(10, TimeUnit.SECONDS)) { "崩溃后应结束应用进程" }
        assertEquals(pid, exit.pid)
        assertEquals(2, exit.exitCode)
        assertEquals(HubExitKind.GoPanic, exit.kind)
        assertTrue(exit.started)
        assertEquals("panic: boom", exit.reason)
        assertTrue(exit.stderr, exit.stderr.startsWith("panic: boom\n\ngoroutine 7 [running]:"))
        assertTrue(exit.stderr, exit.stderr.endsWith("created by main.main"))
        assertFalse("崩溃前的日志不算堆栈", exit.stderr.contains("启动日志"))
        val reread = HubExitLog(exitFile).snapshot()
        assertEquals(1, reread.exits)
        assertEquals(exit, reread.recent.single())
    }

    @Test
    fun ensureInitialSnapshotDeduplicatesAndRetriesAfterFailure() {
        val countFile = File(tempDir, "initial-snap-count.log")
        val script =
            File(tempDir, "initial-snap-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    snaps=0
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"state.delta"'*'"since":0'*)
                          snaps=$((snaps + 1))
                          echo "${'$'}snaps" >> "${countFile.path}"
                          if [ "${'$'}snaps" -eq 1 ]; then
                            echo '{"type":"reply","id":'${'$'}id',"error":"initial-snap-temp-err"}'
                          else
                            echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":0,"full":true,"cursor":"c-2","state":{"seq":2,"foreground_conv_id":"","conversations":[]}}}'
                          fi ;;
                        *'"call":"ping"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }
        val client = newClient { script }
        val delivered = LinkedBlockingQueue<HubDelta>()
        client.addDeltaListener { delivered.add(it) }
        client.start()

        val beforeFails = DiagLog.entries().count { it.message.contains("initial-snap-temp-err") }
        client.ensureInitialSnapshot()
        assertTrue(
            "首次快照失败应记录诊断日志并回滚标记",
            waitUntil(10) {
                DiagLog.entries().count { it.message.contains("initial-snap-temp-err") } >
                    beforeFails
            },
        )

        client.ensureInitialSnapshot()
        client.ensureInitialSnapshot()
        val snap = checkNotNull(delivered.poll(10, TimeUnit.SECONDS)) { "重试后应收到首份快照" }
        assertTrue(snap.full)
        assertEquals(2L, snap.seq)

        client.ensureInitialSnapshot()
        client.call("ping")
        assertEquals("全生命周期只应拉取 2 次（1 次失败 + 1 次成功）", listOf("1", "2"), countFile.readLines())
        assertNull("不应重复派发第二份初始快照", delivered.poll(200, TimeUnit.MILLISECONDS))
    }

    @Test
    fun protocolV3HandshakeSendsProtocolInInitAndSucceeds() {
        assertEquals(3, ZetaHubProtocol.PROTOCOL_VERSION)
        val initLog = File(tempDir, "init-v3.log")
        val script =
            File(tempDir, "v3-ok-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo "${'$'}line" > "${initLog.path}"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":3}}' ;;
                        *'"call":"ping"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"pong":true}}' ;;
                        *'"method":"shutdown"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          exit 0 ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val client = newClient { script }
        val pid = client.start()
        assertTrue(pid > 0L)
        assertTrue(client.isRunning)
        assertEquals(3L, client.stateSeq)
        val initLine = initLog.readText().trim()
        assertTrue("init 必须显式携带 protocol:3（实际：$initLine）", initLine.contains("\"protocol\":3"))
        assertTrue(client.call("ping").jsonObject.flag("pong"))
        assertTrue(appExits.isEmpty())
    }

    @Test
    fun helloMissingProtocolEntersTerminalFailureWithoutExitAppOrRespawn() {
        assertHelloProtocolMismatchTerminal(
            name = "missing-protocol",
            helloLine = """echo '{"type":"hello","pid":'$$'}'""",
        )
    }

    @Test
    fun helloNonIntegerProtocolEntersTerminalFailureWithoutExitAppOrRespawn() {
        assertHelloProtocolMismatchTerminal(
            name = "string-protocol",
            helloLine = """echo '{"type":"hello","protocol":"3","pid":'$$'}'""",
        )
    }

    @Test
    fun helloWrongProtocolVersionV1V2AndV99EnterTerminalFailureWithoutExitAppOrRespawn() {
        assertHelloProtocolMismatchTerminal(
            name = "v1-protocol",
            helloLine = """echo '{"type":"hello","protocol":1,"pid":'$$'}'""",
        )
        assertHelloProtocolMismatchTerminal(
            name = "v2-protocol",
            helloLine = """echo '{"type":"hello","protocol":2,"pid":'$$'}'""",
        )
        assertHelloProtocolMismatchTerminal(
            name = "v99-protocol",
            helloLine = """echo '{"type":"hello","protocol":99,"pid":'$$'}'""",
        )
    }

    @Test
    fun initProtocolMismatchReplyEntersTerminalFailureWithoutExitAppOrRespawn() {
        listOf(false, true).forEach { exitImmediately ->
            val tag = if (exitImmediately) "exit" else "stay"
            val spawns = File(tempDir, "init-mismatch-$tag.spawns")
            val script =
                File(tempDir, "init-mismatch-$tag.sh").apply {
                    writeText(
                        """
                        #!/bin/sh
                        echo $$ >> "${spawns.path}"
                        echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                        read -r line
                        id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                        echo '{"type":"reply","id":'${'$'}id',"code":"protocol_mismatch","error":"protocol_mismatch: expected 3"}'
                        ${if (exitImmediately) "exit 1" else "exec sleep 30"}
                        """
                            .trimIndent() + "\n",
                    )
                    setExecutable(true)
                }

            val exits = HubExitLog()
            val failed = LinkedBlockingQueue<Pair<HubExit, Int>>()
            val client = newClient(exitLog = exits) { script }
            client.addObserver(
                object : HubTransport.LifecycleObserver {
                    override fun onStartFailed(exit: HubExit, failures: Int) {
                        failed.add(exit to failures)
                    }
                },
            )

            val firstErr = runCatching { client.start() }.exceptionOrNull() as? HubException
            assertNotNull("init 返回 protocol_mismatch 应抛 HubException ($tag)", firstErr)
            assertTrue(firstErr!!.isProtocolMismatch)
            assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, firstErr.code)
            assertFalse(client.isRunning)
            assertTrue("protocol_mismatch 绝不触发 exitApp ($tag)", appExits.isEmpty())

            val (exit, failures) =
                checkNotNull(failed.poll(5, TimeUnit.SECONDS)) { "应通知 onStartFailed ($tag)" }
            assertEquals(1, failures)
            assertTrue(exit.reason.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH))

            val secondStart = runCatching { client.start() }.exceptionOrNull() as? HubException
            assertNotNull(secondStart)
            assertTrue(secondStart!!.isProtocolMismatch)
            assertEquals(firstErr.message, secondStart.message)

            val secondCall = runCatching { client.call("ping") }.exceptionOrNull() as? HubException
            assertNotNull(secondCall)
            assertTrue(secondCall!!.isProtocolMismatch)

            val asyncErr = runCatching {
                client.callAsync("ping").get(5, TimeUnit.SECONDS)
            }
                .exceptionOrNull()
            assertNotNull(asyncErr)
            assertTrue(asyncErr?.cause is HubException)
            assertTrue((asyncErr?.cause as HubException).isProtocolMismatch)

            assertEquals("终态后不得再 respawn 子进程 ($tag)", 1, spawns.readLines().size)
            assertTrue("绝不触发 exitApp ($tag)", appExits.isEmpty())
            assertNull("只通知一次 onStartFailed ($tag)", failed.poll(100, TimeUnit.MILLISECONDS))
        }
    }

    @Test
    fun callProtocolMismatchReplyEntersTerminalFailureWithoutExitAppOrRespawn() {
        val spawns = File(tempDir, "call-mismatch.spawns")
        val script =
            File(tempDir, "call-mismatch.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo $$ >> "${spawns.path}"
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"boom"'*)
                          echo '{"type":"reply","id":'${'$'}id',"code":"protocol_mismatch","error":"protocol_mismatch: runtime mismatch"}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val exits = HubExitLog()
        val failed = LinkedBlockingQueue<Pair<HubExit, Int>>()
        val client = newClient(exitLog = exits) { script }
        client.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    failed.add(exit to failures)
                }
            },
        )
        val pid = client.start()
        assertTrue(pid > 0L)

        val err = runCatching { client.call("boom") }.exceptionOrNull() as? HubException
        assertNotNull(err)
        assertTrue(err!!.isProtocolMismatch)
        assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, err.code)
        assertFalse(client.isRunning)
        assertTrue("就绪后遇到 protocol_mismatch 绝不触发 exitApp", appExits.isEmpty())

        val (exit, failures) = checkNotNull(failed.poll(5, TimeUnit.SECONDS))
        assertEquals(1, failures)
        assertTrue(exit.reason.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH))

        val nextStart = runCatching { client.start() }.exceptionOrNull() as? HubException
        assertNotNull(nextStart)
        assertTrue(nextStart!!.isProtocolMismatch)
        val nextCall = runCatching { client.call("boom") }.exceptionOrNull() as? HubException
        assertNotNull(nextCall)
        assertTrue(nextCall!!.isProtocolMismatch)
        assertEquals("终态后不得再 respawn 子进程", 1, spawns.readLines().size)
        assertTrue("绝不触发 exitApp", appExits.isEmpty())
    }

    private fun assertHelloProtocolMismatchTerminal(name: String, helloLine: String) {
        val spawns = File(tempDir, "$name.spawns")
        val script =
            File(tempDir, "$name.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo $$ >> "${spawns.path}"
                    $helloLine
                    exec sleep 30
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val exits = HubExitLog()
        val failed = LinkedBlockingQueue<Pair<HubExit, Int>>()
        val client = newClient(exitLog = exits) { script }
        client.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    failed.add(exit to failures)
                }
            },
        )

        val firstErr = runCatching { client.start() }.exceptionOrNull() as? HubException
        assertNotNull("$name 握手应抛 HubException", firstErr)
        assertTrue("$name 应标记为 protocol_mismatch", firstErr!!.isProtocolMismatch)
        assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, firstErr.code)
        assertTrue(
            "异常消息应包含 protocol_mismatch（实际：${firstErr.message}）",
            firstErr.message.orEmpty().contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH),
        )
        assertFalse(client.isRunning)
        assertTrue("$name 绝不调用 exitApp", appExits.isEmpty())

        val (exit, failures) =
            checkNotNull(failed.poll(5, TimeUnit.SECONDS)) { "$name 应通知 onStartFailed" }
        assertEquals(1, failures)
        assertFalse(exit.started)
        assertTrue(exit.reason.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH))

        val spawnedPid = spawns.readLines().single().trim().toLong()
        assertTrue(
            "$name 拒连后应结束子进程 pid=$spawnedPid",
            waitUntil(5) { ProcessHandle.of(spawnedPid).map { !it.isAlive }.orElse(true) },
        )

        val secondStart = runCatching { client.start() }.exceptionOrNull() as? HubException
        assertNotNull("$name 第二次 start 应直接返回终态错误", secondStart)
        assertTrue(secondStart!!.isProtocolMismatch)
        assertEquals(firstErr.message, secondStart.message)

        val secondCall = runCatching { client.call("ping") }.exceptionOrNull() as? HubException
        assertNotNull("$name 后续 call 应直接返回终态错误", secondCall)
        assertTrue(secondCall!!.isProtocolMismatch)
        assertEquals(firstErr.message, secondCall.message)

        val asyncErr = runCatching {
            client.callAsync("ping").get(5, TimeUnit.SECONDS)
        }
            .exceptionOrNull()
        assertNotNull("$name 后续 callAsync 应直接返回终态错误", asyncErr)
        assertTrue(asyncErr?.cause is HubException)
        assertTrue((asyncErr?.cause as HubException).isProtocolMismatch)

        assertEquals("$name 终态后不得再起子进程", 1, spawns.readLines().size)
        assertEquals(0, exits.snapshot().starts)
        assertEquals(1, exits.snapshot().exits)
        assertTrue("$name 绝不调用 exitApp", appExits.isEmpty())
        assertNull("$name 只通知一次 onStartFailed", failed.poll(100, TimeUnit.MILLISECONDS))
    }

    @Test
    fun callFreeTextMentioningProtocolMismatchWithoutCodeDoesNotEnterTerminalFailure() {
        val script =
            File(tempDir, "free-text-mismatch.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"echo_err"'*)
                          echo '{"type":"reply","id":'${'$'}id',"error":"user text mentions PROTOCOL_MISMATCH"}' ;;
                        *'"call":"ping"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"pong":true}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val failed = LinkedBlockingQueue<Pair<HubExit, Int>>()
        val client = newClient { script }
        client.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    failed.add(exit to failures)
                }
            },
        )
        assertTrue(client.start() > 0L)

        val err = runCatching { client.call("echo_err") }.exceptionOrNull() as? HubException
        assertNotNull(err)
        assertFalse("无结构化 code 时自由文本不得触发 protocol_mismatch 停连", err!!.isProtocolMismatch)
        assertEquals("", err.code)
        assertTrue("子进程应保持存活", client.isRunning)
        assertTrue(client.call("ping").jsonObject.flag("pong"))
        assertTrue(appExits.isEmpty())
        assertNull(failed.poll(100, TimeUnit.MILLISECONDS))
    }

    @Test
    fun callAsyncProtocolMismatchDoesNotNotifyObserverOnReadThreadAndKeepsFailureStable() {
        val spawns = File(tempDir, "call-async-mismatch.spawns")
        val script =
            File(tempDir, "call-async-mismatch.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo $$ >> "${spawns.path}"
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"boom"'*)
                          echo '{"type":"reply","id":'${'$'}id',"code":"protocol_mismatch","error":"protocol_mismatch: async runtime mismatch"}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val failed = LinkedBlockingQueue<Triple<HubExit, Int, String>>()
        val client = newClient { script }
        client.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    failed.add(Triple(exit, failures, Thread.currentThread().name))
                }
            },
        )
        assertTrue(client.start() > 0L)

        val asyncErr = runCatching {
            client.callAsync("boom").get(5, TimeUnit.SECONDS)
        }
            .exceptionOrNull()
        val firstErr = asyncErr?.cause as? HubException
        assertNotNull("callAsync 收到 protocol_mismatch 应返回 HubException", firstErr)
        assertTrue(firstErr!!.isProtocolMismatch)
        assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, firstErr.code)

        val (exit, failures, threadName) =
            checkNotNull(failed.poll(5, TimeUnit.SECONDS)) { "应通知 onStartFailed" }
        assertEquals(1, failures)
        assertTrue(exit.reason.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH))
        assertFalse("严禁在 zeta-hub-read 读循环线程回调观察者（实际：$threadName）", threadName == "zeta-hub-read")

        val expectedMessage = Strings.hubStartFailed(1, "protocol_mismatch: async runtime mismatch")
        assertEquals("终态 failure 文案首次返回就应已成型", expectedMessage, firstErr.message)

        val nextStart = runCatching { client.start() }.exceptionOrNull() as? HubException
        val nextCall = runCatching { client.call("ping") }.exceptionOrNull() as? HubException
        val nextAsync =
            runCatching { client.callAsync("ping").get(5, TimeUnit.SECONDS) }
                .exceptionOrNull()
                ?.cause as? HubException
        assertEquals(expectedMessage, nextStart?.message)
        assertEquals(expectedMessage, nextCall?.message)
        assertEquals(expectedMessage, nextAsync?.message)
        assertEquals(1, spawns.readLines().size)
        assertTrue(appExits.isEmpty())
        assertNull("只通知一次 onStartFailed", failed.poll(100, TimeUnit.MILLISECONDS))
    }

    @Test
    fun failProtocolMismatchWindowDoesNotRespawnOnConcurrentEnsureRunning() {
        val spawns = File(tempDir, "mismatch-window.spawns")
        val termFlag = File(tempDir, "mismatch-window.term")
        val sleepPidFile = File(tempDir, "mismatch-window.sleep.pid")
        val script =
            File(tempDir, "mismatch-window.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    trap 'echo term >> "${termFlag.path}"' TERM
                    echo $$ >> "${spawns.path}"
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"boom"'*)
                          echo '{"type":"reply","id":'${'$'}id',"code":"protocol_mismatch","error":"protocol_mismatch: window test"}'
                          sleep 30 </dev/null >/dev/null 2>&1 &
                          sp=$!
                          echo "${'$'}sp" > "${sleepPidFile.path}"
                          while kill -0 "${'$'}sp" 2>/dev/null; do
                            wait "${'$'}sp" 2>/dev/null
                          done ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        try {
            val failed = LinkedBlockingQueue<Pair<HubExit, Int>>()
            val client = newClient(destroyWaitMs = 500L) { script }
            client.addObserver(
                object : HubTransport.LifecycleObserver {
                    override fun onStartFailed(exit: HubExit, failures: Int) {
                        failed.add(exit to failures)
                    }
                },
            )
            assertTrue(client.start() > 0L)

            val firstErrRef = AtomicReference<HubException?>(null)
            val triggerDone = CountDownLatch(1)
            val triggerThread = Thread {
                try {
                    client.call("boom")
                } catch (e: HubException) {
                    firstErrRef.set(e)
                } finally {
                    triggerDone.countDown()
                }
            }
                .apply { start() }

            assertTrue(
                "应进入 failProtocolMismatch 的子进程终止窗口期",
                waitUntil(5, pollMs = 10L) { termFlag.isFile },
            )
            assertFalse(
                "窗口期内终止调用尚未完成（子进程仍在忽略 SIGTERM）",
                triggerDone.await(50, TimeUnit.MILLISECONDS),
            )

            val concurrentStart = runCatching { client.start() }.exceptionOrNull() as? HubException
            val concurrentCall =
                runCatching { client.call("ping") }.exceptionOrNull() as? HubException
            val concurrentAsync =
                runCatching { client.callAsync("ping").get(5, TimeUnit.SECONDS) }
                    .exceptionOrNull()
                    ?.cause as? HubException
            assertNotNull("窗口期并发 start 应立即抛 HubException", concurrentStart)
            assertTrue(concurrentStart!!.isProtocolMismatch)
            assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, concurrentStart.code)
            assertNotNull("窗口期并发 call 应立即抛 HubException", concurrentCall)
            assertTrue(concurrentCall!!.isProtocolMismatch)
            assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, concurrentCall.code)
            assertNotNull("窗口期并发 callAsync 应立即抛 HubException", concurrentAsync)
            assertTrue(concurrentAsync!!.isProtocolMismatch)
            assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, concurrentAsync.code)
            assertEquals("窗口期内绝不能再次拉起子进程", 1, spawns.readLines().size)

            triggerThread.join(10_000L)
            assertEquals(0L, triggerDone.count)
            val firstErr = checkNotNull(firstErrRef.get())
            assertTrue(firstErr.isProtocolMismatch)
            assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, firstErr.code)
            val (exit, failures) = checkNotNull(failed.poll(5, TimeUnit.SECONDS))
            assertEquals(1, failures)
            assertTrue(exit.reason.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH))
            assertEquals("终态完成后仍不得再次拉起子进程", 1, spawns.readLines().size)
            assertTrue(appExits.isEmpty())
            assertNull("只通知一次 onStartFailed", failed.poll(100, TimeUnit.MILLISECONDS))
        } finally {
            sleepPidFile
                .takeIf { it.isFile }
                ?.readText()
                ?.trim()
                ?.toLongOrNull()
                ?.let { pid ->
                    ProcessHandle.of(pid).ifPresent { it.destroyForcibly() }
                }
        }
    }

    @Test
    fun startAndInitProtocolMismatchWithIgnoredTermAlwaysReportsCodeAndDoesNotRespawn() {
        val spawns = File(tempDir, "start-mismatch-code.spawns")
        val termFlag = File(tempDir, "start-mismatch-code.term")
        val sleepPidFile = File(tempDir, "start-mismatch-code.sleep.pid")
        val script =
            File(tempDir, "start-mismatch-code.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    trap 'echo term >> "${termFlag.path}"' TERM
                    echo $$ >> "${spawns.path}"
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    read -r line
                    id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                    echo '{"type":"reply","id":'${'$'}id',"code":"protocol_mismatch","error":"protocol_mismatch: init mismatch"}'
                    sleep 30 </dev/null >/dev/null 2>&1 &
                    sp=$!
                    echo "${'$'}sp" > "${sleepPidFile.path}"
                    while kill -0 "${'$'}sp" 2>/dev/null; do
                      wait "${'$'}sp" 2>/dev/null
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        try {
            val failed = LinkedBlockingQueue<Pair<HubExit, Int>>()
            val client = newClient(destroyWaitMs = 500L) { script }
            client.addObserver(
                object : HubTransport.LifecycleObserver {
                    override fun onStartFailed(exit: HubExit, failures: Int) {
                        failed.add(exit to failures)
                    }
                },
            )

            val errRef = AtomicReference<HubException?>(null)
            val done = CountDownLatch(1)
            val starter = Thread {
                try {
                    client.start()
                } catch (e: HubException) {
                    errRef.set(e)
                } finally {
                    done.countDown()
                }
            }
                .apply { start() }

            assertTrue("startAndInit 应触发终止子进程", waitUntil(5, pollMs = 10L) { termFlag.isFile })
            val concurrentStart = runCatching { client.start() }.exceptionOrNull() as? HubException
            assertNotNull(concurrentStart)
            assertTrue(concurrentStart!!.isProtocolMismatch)
            assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, concurrentStart.code)
            assertEquals(1, spawns.readLines().size)

            starter.join(10_000L)
            assertEquals(0L, done.count)
            val err = checkNotNull(errRef.get())
            assertTrue(err.isProtocolMismatch)
            assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, err.code)
            val (exit, failures) = checkNotNull(failed.poll(5, TimeUnit.SECONDS))
            assertEquals(1, failures)
            assertTrue(exit.reason.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH))
            assertEquals(1, spawns.readLines().size)
            assertTrue(appExits.isEmpty())
            assertNull("只通知一次 onStartFailed", failed.poll(100, TimeUnit.MILLISECONDS))
        } finally {
            sleepPidFile
                .takeIf { it.isFile }
                ?.readText()
                ?.trim()
                ?.toLongOrNull()
                ?.let { pid ->
                    ProcessHandle.of(pid).ifPresent { it.destroyForcibly() }
                }
        }
    }

    @Test
    fun concurrentProtocolMismatchRaceNotifiesOnceWithoutDeadlockOrRespawn() {
        val spawns = File(tempDir, "concurrent-mismatch.spawns")
        val holdLog = File(tempDir, "concurrent-mismatch.holds")
        val termFlag = File(tempDir, "concurrent-mismatch.term")
        val sleepPidFile = File(tempDir, "concurrent-mismatch.sleep.pid")
        val script =
            File(tempDir, "concurrent-mismatch.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    trap 'echo term >> "${termFlag.path}"' TERM
                    echo $$ >> "${spawns.path}"
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"hold"'*)
                          echo "${'$'}id" >> "${holdLog.path}" ;;
                        *'"call":"boom"'*)
                          echo '{"type":"reply","id":'${'$'}id',"code":"protocol_mismatch","error":"protocol_mismatch: concurrent race"}'
                          sleep 30 </dev/null >/dev/null 2>&1 &
                          sp=$!
                          echo "${'$'}sp" > "${sleepPidFile.path}"
                          while kill -0 "${'$'}sp" 2>/dev/null; do
                            wait "${'$'}sp" 2>/dev/null
                          done ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        try {
            val failed = LinkedBlockingQueue<Triple<HubExit, Int, String>>()
            val client = newClient(destroyWaitMs = 500L) { script }
            client.addObserver(
                object : HubTransport.LifecycleObserver {
                    override fun onStartFailed(exit: HubExit, failures: Int) {
                        failed.add(Triple(exit, failures, Thread.currentThread().name))
                    }
                },
            )
            val initialPid = client.start()
            assertTrue(initialPid > 0L)

            val errors = CopyOnWriteArrayList<Pair<String, Throwable>>()
            val earlyStartPids = CopyOnWriteArrayList<Long>()
            val workers = mutableListOf<Thread>()
            val inflightDone = CountDownLatch(4)

            repeat(2) { idx ->
                workers +=
                    Thread {
                        try {
                            client.call("hold")
                            errors += "hold-sync-$idx" to AssertionError("expected mismatch")
                        } catch (e: Throwable) {
                            errors += "hold-sync-$idx" to e
                        } finally {
                            inflightDone.countDown()
                        }
                    }
                        .apply { start() }
                workers +=
                    Thread {
                        try {
                            client.callAsync("hold").get(15, TimeUnit.SECONDS)
                            errors += "hold-async-$idx" to AssertionError("expected mismatch")
                        } catch (e: Throwable) {
                            errors += "hold-async-$idx" to (e.cause ?: e)
                        } finally {
                            inflightDone.countDown()
                        }
                    }
                        .apply { start() }
            }

            assertTrue(
                "应有 4 个在途请求到达子进程",
                waitUntil(5) { holdLog.isFile && holdLog.readLines().size == 4 },
            )

            val raceGate = CountDownLatch(1)
            val raceDone = CountDownLatch(7)
            workers +=
                Thread {
                    raceGate.await(5, TimeUnit.SECONDS)
                    try {
                        client.call("boom")
                        errors += "boom" to AssertionError("expected mismatch")
                    } catch (e: Throwable) {
                        errors += "boom" to e
                    } finally {
                        raceDone.countDown()
                    }
                }
                    .apply { start() }

            repeat(2) { idx ->
                workers +=
                    Thread {
                        raceGate.await(5, TimeUnit.SECONDS)
                        try {
                            earlyStartPids += client.start()
                        } catch (e: Throwable) {
                            errors += "start-$idx" to e
                        } finally {
                            raceDone.countDown()
                        }
                    }
                        .apply { start() }
                workers +=
                    Thread {
                        raceGate.await(5, TimeUnit.SECONDS)
                        try {
                            client.call("ping")
                            errors += "ping-sync-$idx" to AssertionError("expected mismatch")
                        } catch (e: Throwable) {
                            errors += "ping-sync-$idx" to e
                        } finally {
                            raceDone.countDown()
                        }
                    }
                        .apply { start() }
                workers +=
                    Thread {
                        raceGate.await(5, TimeUnit.SECONDS)
                        try {
                            client.callAsync("ping").get(15, TimeUnit.SECONDS)
                            errors += "ping-async-$idx" to AssertionError("expected mismatch")
                        } catch (e: Throwable) {
                            errors += "ping-async-$idx" to (e.cause ?: e)
                        } finally {
                            raceDone.countDown()
                        }
                    }
                        .apply { start() }
            }

            raceGate.countDown()
            assertTrue("应触发清理窗口 SIGTERM", waitUntil(5, pollMs = 10L) { termFlag.isFile })

            val windowErrors = CopyOnWriteArrayList<Pair<String, Throwable>>()
            val windowDone = CountDownLatch(3)
            workers +=
                Thread {
                    try {
                        client.start()
                        windowErrors += "window-start" to AssertionError("expected mismatch")
                    } catch (e: Throwable) {
                        windowErrors += "window-start" to e
                    } finally {
                        windowDone.countDown()
                    }
                }
                    .apply { start() }
            workers +=
                Thread {
                    try {
                        client.call("ping")
                        windowErrors += "window-call" to AssertionError("expected mismatch")
                    } catch (e: Throwable) {
                        windowErrors += "window-call" to e
                    } finally {
                        windowDone.countDown()
                    }
                }
                    .apply { start() }
            workers +=
                Thread {
                    try {
                        client.callAsync("ping").get(5, TimeUnit.SECONDS)
                        windowErrors += "window-async" to AssertionError("expected mismatch")
                    } catch (e: Throwable) {
                        windowErrors += "window-async" to (e.cause ?: e)
                    } finally {
                        windowDone.countDown()
                    }
                }
                    .apply { start() }

            assertTrue("清理窗口内并发请求应立即以 mismatch 返回", windowDone.await(5, TimeUnit.SECONDS))
            assertTrue("所有在途请求均应在超时前以 mismatch 失败", inflightDone.await(15, TimeUnit.SECONDS))
            assertTrue("所有并发交错请求均应完成无死锁", raceDone.await(15, TimeUnit.SECONDS))
            workers.forEach { it.join(5_000L) }

            assertTrue(
                "应答到达前并发 start 只允许复用原进程 pid=$initialPid（实际：$earlyStartPids）",
                earlyStartPids.all { it == initialPid },
            )
            assertEquals(
                "全部 11 个并发调用应由复用原 PID 或 mismatch 收尾",
                11,
                errors.size + earlyStartPids.size,
            )
            (errors + windowErrors).forEach { (tag, err) ->
                val hubErr = err as? HubException
                assertNotNull("$tag 应抛出 HubException（实际：$err）", hubErr)
                assertTrue("$tag 应标记为 protocol_mismatch", hubErr!!.isProtocolMismatch)
                assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, hubErr.code)
            }
            assertEquals("清理窗口内 3 个并发调用必须全部抛出 mismatch", 3, windowErrors.size)

            val (exit, failures, threadName) =
                checkNotNull(failed.poll(5, TimeUnit.SECONDS)) { "应通知一次 onStartFailed" }
            assertEquals(1, failures)
            assertTrue(exit.reason.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH))
            assertFalse("观察者不得在 zeta-hub-read 线程回调（实际：$threadName）", threadName == "zeta-hub-read")
            assertNull("只通知一次 onStartFailed", failed.poll(150, TimeUnit.MILLISECONDS))

            val expectedMessage = Strings.hubStartFailed(1, "protocol_mismatch: concurrent race")
            val afterStart = runCatching { client.start() }.exceptionOrNull() as? HubException
            val afterCall = runCatching { client.call("ping") }.exceptionOrNull() as? HubException
            val afterAsync =
                runCatching { client.callAsync("ping").get(5, TimeUnit.SECONDS) }
                    .exceptionOrNull()
                    ?.cause as? HubException
            assertEquals(expectedMessage, afterStart?.message)
            assertEquals(expectedMessage, afterCall?.message)
            assertEquals(expectedMessage, afterAsync?.message)
            assertEquals("全程不得再次拉起子进程", 1, spawns.readLines().size)
            assertTrue("绝不触发 exitApp", appExits.isEmpty())
        } finally {
            sleepPidFile
                .takeIf { it.isFile }
                ?.readText()
                ?.trim()
                ?.toLongOrNull()
                ?.let { pid ->
                    ProcessHandle.of(pid).ifPresent { it.destroyForcibly() }
                }
        }
    }

    @Test
    fun startAndInitDiscardsHealthyChildWhenNonMismatchTerminalStateWinsRace() {
        val spawns = File(tempDir, "discard-race.spawns")
        val dropStdout = File(tempDir, "discard-race.drop")
        val secondInitStarted = File(tempDir, "discard-race.init2")
        val releaseSecondInit = File(tempDir, "discard-race.release2")
        val script =
            File(tempDir, "discard-race.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo $$ >> "${spawns.path}"
                    n=$(wc -l < "${spawns.path}" | tr -d ' ')
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    read -r line
                    id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                    if [ "${'$'}n" -eq 1 ]; then
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}'
                      while [ ! -e "${dropStdout.path}" ]; do
                        sleep 0.02
                      done
                      exec 1>&-
                      i=0
                      while [ ! -e "${secondInitStarted.path}" ] && [ "${'$'}i" -lt 60 ]; do
                        sleep 0.02
                        i=$((i + 1))
                      done
                      exit 1
                    fi
                    touch "${secondInitStarted.path}"
                    while [ ! -e "${releaseSecondInit.path}" ]; do
                      sleep 0.02
                    done
                    echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}'
                    read -r _hold || exit 0
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val exits = HubExitLog()
        val earlier = HubExit(1L, 1L, 100L, 137, false, true, "", "")
        repeat(ZetaHubClient.MAX_START_FAILURES - 1) { exits.failed(earlier) }
        val exitsBefore = exits.snapshot().exits
        val failed = LinkedBlockingQueue<Pair<HubExit, Int>>()
        val client = newClient(exitLog = exits, exitWaitMs = ZetaHubClient.EXIT_WAIT_MS) { script }
        client.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    failed.add(exit to failures)
                }
            },
        )
        val firstPid = client.start()
        assertTrue(firstPid > 0L)

        dropStdout.writeText("go")
        assertTrue("关闭 stdout 后首进程应很快退出就绪态", waitUntil(5) { !client.isRunning })

        val secondErrRef = AtomicReference<HubException?>(null)
        val secondDone = CountDownLatch(1)
        val secondStarter = Thread {
            try {
                client.start()
            } catch (e: HubException) {
                secondErrRef.set(e)
            } finally {
                secondDone.countDown()
            }
        }
            .apply { start() }

        assertTrue("第二个子进程应已进入 init", waitUntil(5) { secondInitStarted.isFile })
        val (exit, failures) =
            checkNotNull(failed.poll(5, TimeUnit.SECONDS)) { "首进程退出应触发非 protocol_mismatch 终态" }
        assertEquals(firstPid, exit.pid)
        assertEquals(ZetaHubClient.MAX_START_FAILURES, failures)

        releaseSecondInit.writeText("go")
        assertTrue("第二个 start 应在抛终态错误后返回", secondDone.await(5, TimeUnit.SECONDS))
        secondStarter.join(5_000L)

        val secondErr = checkNotNull(secondErrRef.get())
        assertFalse(secondErr.isProtocolMismatch)
        assertEquals(
            Strings.hubStartFailed(failures, exit.reason.ifEmpty { HubExits.cause(exit) }),
            secondErr.message,
        )
        val pidLines = spawns.readLines().map { it.trim().toLong() }
        assertEquals(2, pidLines.size)
        val secondPid = pidLines[1]
        assertTrue(
            "被丢弃的健康子进程 pid=$secondPid 应已结束",
            waitUntil(5) { ProcessHandle.of(secondPid).map { !it.isAlive }.orElse(true) },
        )
        assertEquals("被丢弃的健康子进程不得多记退出", exitsBefore + 1, exits.snapshot().exits)
        assertEquals(
            "被丢弃的健康子进程不得多记连续启动失败",
            ZetaHubClient.MAX_START_FAILURES,
            exits.snapshot().failures,
        )
        assertNull("不得误发第二次 onStartFailed", failed.poll(150, TimeUnit.MILLISECONDS))
        assertTrue(appExits.isEmpty())
    }

    @Test
    fun startAndCallFailureDeliverOnStartFailedSynchronouslyBeforeImmediateShutdown() {
        val spawnExits = HubExitLog()
        val spawnNotified = AtomicBoolean(false)
        val spawnThread = AtomicReference<Thread?>(null)
        val spawnClient = newClient(exitLog = spawnExits) { File(tempDir, "missing-hub-sync") }
        spawnClient.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    spawnThread.set(Thread.currentThread())
                    spawnNotified.set(failures == 1 && !exit.started)
                }
            },
        )
        val spawnErr = runCatching { spawnClient.start() }.exceptionOrNull()
        spawnClient.shutdown()
        assertTrue(spawnErr is HubException)
        assertTrue("start 失败抛错后立即 shutdown 不得丢失 onStartFailed", spawnNotified.get())
        assertEquals(Thread.currentThread(), spawnThread.get())

        val silent =
            File(tempDir, "silent-sync.sh").apply {
                writeText("#!/bin/sh\nexec sleep 30\n")
                setExecutable(true)
            }
        val callExits = HubExitLog()
        val callNotified = AtomicBoolean(false)
        val callThread = AtomicReference<Thread?>(null)
        val callClient = newClient(helloTimeoutMs = 200L, exitLog = callExits) { silent }
        callClient.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    callThread.set(Thread.currentThread())
                    callNotified.set(failures == 1 && !exit.started)
                }
            },
        )
        val callErr = runCatching { callClient.call("ping") }.exceptionOrNull()
        callClient.shutdown()
        assertTrue(callErr is HubException)
        assertTrue("call 握手失败抛错后立即 shutdown 不得丢失 onStartFailed", callNotified.get())
        assertEquals(Thread.currentThread(), callThread.get())
    }

    @Test
    fun fetchHostKeyWithBlankFieldsReturnsFingerprintMismatch() {
        val script =
            File(tempDir, "blank-hostkey-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"hostkey.fetch"'*'"target":"me@empty-both"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"target":"me@empty-both","host_key":"","fingerprint":""}}' ;;
                        *'"call":"hostkey.fetch"'*'"target":"me@empty-fp"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"target":"me@empty-fp","host_key":"ssh-ed25519 AAAA","fingerprint":"   "}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }
        val client = newClient { script }
        assertTrue(client.start() > 0L)

        val bothBlank = runBlocking { client.fetchHostKey("me@empty-both") }
        assertEquals(
            RemoteHosts.HostKeyFetch.Failed(Strings.setupRemoteFingerprintMismatch()),
            bothBlank,
        )
        val fpBlank = runBlocking { client.fetchHostKey("me@empty-fp") }
        assertEquals(
            RemoteHosts.HostKeyFetch.Failed(Strings.setupRemoteFingerprintMismatch()),
            fpBlank,
        )
    }

    @Test
    fun lateProtocolMismatchReplyAfterTimeoutTerminatesChildAndEntersTerminalState() {
        val spawns = File(tempDir, "late-mismatch.spawns")
        val script =
            File(tempDir, "late-mismatch.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo $$ >> "${spawns.path}"
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"late_mismatch"'*)
                          sleep 0.4
                          echo '{"type":"reply","id":'${'$'}id',"code":"protocol_mismatch","error":"protocol_mismatch: late reply"}'
                          exec sleep 30 ;;
                        *'"call":"ping"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"pong":true}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val failed = LinkedBlockingQueue<Pair<HubExit, Int>>()
        val client = newClient { script }
        client.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    failed.add(exit to failures)
                }
            },
        )
        val pid = client.start()
        assertTrue(pid > 0L)

        val timeoutErr =
            runCatching { client.call("late_mismatch", timeoutMs = 150L) }.exceptionOrNull()
                as? HubException
        assertNotNull("请求应先在调用端超时", timeoutErr)
        assertEquals(Strings.sshNoResponse(), timeoutErr!!.message)

        val (exit, failures) =
            checkNotNull(failed.poll(5, TimeUnit.SECONDS)) {
                "迟到 protocol_mismatch 应通知 onStartFailed"
            }
        assertEquals(1, failures)
        assertEquals("protocol_mismatch: late reply", exit.reason)
        assertFalse("命中迟到 protocol_mismatch 后应停止运行", client.isRunning)
        assertTrue(
            "迟到 protocol_mismatch 应终止子进程 pid=$pid",
            waitUntil(5) { ProcessHandle.of(pid).map { !it.isAlive }.orElse(true) },
        )

        val nextCall = runCatching { client.call("ping") }.exceptionOrNull() as? HubException
        assertNotNull("终态后后续 call 应立即抛 HubException", nextCall)
        assertTrue(nextCall!!.isProtocolMismatch)
        assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, nextCall.code)
        assertEquals(
            Strings.hubStartFailed(1, "protocol_mismatch: late reply"),
            nextCall.message,
        )

        val nextStart = runCatching { client.start() }.exceptionOrNull() as? HubException
        assertNotNull(nextStart)
        assertTrue(nextStart!!.isProtocolMismatch)
        assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, nextStart.code)

        assertEquals("终态后不得再 respawn 子进程", 1, spawns.readLines().size)
        assertTrue("绝不触发 exitApp", appExits.isEmpty())
        assertNull("只通知一次 onStartFailed", failed.poll(150, TimeUnit.MILLISECONDS))
    }

    @Test
    fun stderrProtocolMismatchFollowedByPlainLineKeepsDiagnosticReasonInTerminalFailure() {
        val spawns = File(tempDir, "stderr-mismatch.spawns")
        val script =
            File(tempDir, "stderr-mismatch.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo $$ >> "${spawns.path}"
                    echo "protocol_mismatch: hub=2" >&2
                    echo "plain trailing stderr line" >&2
                    exit 1
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val failed = LinkedBlockingQueue<Pair<HubExit, Int>>()
        val client = newClient { script }
        client.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    failed.add(exit to failures)
                }
            },
        )

        val marker = "协议版本不匹配，已停止重连"
        val beforeLogs =
            DiagLog.entries().count {
                it.message.contains("protocol_mismatch: hub=2") && it.message.contains(marker)
            }
        val firstErr = runCatching { client.start() }.exceptionOrNull() as? HubException
        assertNotNull("hello 前 stderr 含 protocol_mismatch 应抛 HubException", firstErr)
        assertTrue(firstErr!!.isProtocolMismatch)
        assertEquals(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH, firstErr.code)
        assertTrue(
            "异常文案应保留 protocol_mismatch 诊断说明（实际：${firstErr.message}）",
            firstErr.message.orEmpty().contains("protocol_mismatch: hub=2"),
        )
        assertFalse(client.isRunning)

        val (exit, failures) =
            checkNotNull(failed.poll(5, TimeUnit.SECONDS)) { "应通知 onStartFailed" }
        assertEquals(1, failures)
        assertFalse(exit.started)
        assertEquals("protocol_mismatch: hub=2", exit.reason)
        assertTrue(exit.stderr.contains("plain trailing stderr line"))

        assertEquals(
            "诊断日志应保留 protocol_mismatch 诊断说明",
            beforeLogs + 1,
            DiagLog.entries().count {
                it.message.contains("protocol_mismatch: hub=2") && it.message.contains(marker)
            },
        )

        val nextStart = runCatching { client.start() }.exceptionOrNull() as? HubException
        assertNotNull(nextStart)
        assertTrue(nextStart!!.isProtocolMismatch)
        assertEquals(firstErr.message, nextStart.message)

        val nextCall = runCatching { client.call("ping") }.exceptionOrNull() as? HubException
        assertNotNull(nextCall)
        assertTrue(nextCall!!.isProtocolMismatch)
        assertEquals(firstErr.message, nextCall.message)

        assertEquals("终态后不得再 respawn 子进程", 1, spawns.readLines().size)
        assertTrue("绝不触发 exitApp", appExits.isEmpty())
        assertNull("只通知一次 onStartFailed", failed.poll(150, TimeUnit.MILLISECONDS))
    }

    @Test
    fun callAsyncCancelRemovesPendingImmediatelyAndLateReplyIsIgnored() {
        val seen = File(tempDir, "slow-seen")
        val release = File(tempDir, "slow-release")
        val lateSent = File(tempDir, "slow-late-sent")
        val script =
            File(tempDir, "cancel-async-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"slow"'*)
                          echo "${'$'}id" > "${seen.path}"
                          (
                            while [ ! -f "${release.path}" ] && kill -0 "${'$'}${'$'}" 2>/dev/null; do sleep 0.02; done
                            [ -f "${release.path}" ] || exit 0
                            echo '{"type":"reply","id":'${'$'}id',"result":{"late":true}}'
                            echo 1 > "${lateSent.path}"
                          ) & ;;
                        *'"call":"ping"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"pong":true}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val client = newClient { script }
        assertTrue(client.start() > 0L)

        try {
            val future = client.callAsync("slow", timeoutMs = 30_000L)
            assertTrue("应发出 slow 请求", waitUntil(5) { seen.isFile })
            assertEquals(1, client.pendingRequestCount())

            assertTrue(future.cancel(true))
            assertTrue(future.isCancelled)
            assertEquals("取消 callAsync 应立即清理 pending", 0, client.pendingRequestCount())

            release.writeText("go")
            assertTrue("迟到应答未按预期写出", waitUntil(5) { lateSent.isFile })
            val pong = client.call("ping", timeoutMs = 5_000L).jsonObject
            assertEquals(true, pong.flag("pong"))
            assertEquals(0, client.pendingRequestCount())
        } finally {
            if (!release.exists()) runCatching { release.writeText("go") }
        }
    }

    @Test
    fun callAsyncColdStartCancelSkipsRpcAndLeavesPendingClean() {
        val initSeen = File(tempDir, "cold-init-seen")
        val releaseInit = File(tempDir, "cold-init-release")
        val slowCalls = File(tempDir, "cold-slow-calls")
        val script =
            File(tempDir, "cancel-cold-start-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo 1 > "${initSeen.path}"
                          while [ ! -f "${releaseInit.path}" ]; do sleep 0.02; done
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"slow"'*)
                          echo "${'$'}id" >> "${slowCalls.path}"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"unexpected":true}}' ;;
                        *'"call":"ping"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"pong":true}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val client = newClient { script }
        val future = client.callAsync("slow", timeoutMs = 30_000L)
        assertTrue("冷启动应进入 init 握手", waitUntil(5) { initSeen.isFile })

        assertTrue(future.cancel(true))
        assertTrue(future.isCancelled)

        releaseInit.writeText("go")
        assertTrue("子进程握手应能正常完成", waitUntil(5) { client.isRunning })
        val pong = client.call("ping", timeoutMs = 5_000L).jsonObject
        assertEquals(true, pong.flag("pong"))
        assertFalse("冷启动期间已取消的 callAsync 不应再发出 RPC", slowCalls.exists())
        assertEquals(0, client.pendingRequestCount())
    }

    @Test
    fun callAsyncCancelStillCatchesLateProtocolMismatchReply() {
        val seen = File(tempDir, "cancel-mismatch-seen")
        val release = File(tempDir, "cancel-mismatch-release")
        val spawns = File(tempDir, "cancel-mismatch.spawns")
        val script =
            File(tempDir, "cancel-mismatch-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo $$ >> "${spawns.path}"
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"slow"'*)
                          echo "${'$'}id" > "${seen.path}"
                          (
                            while [ ! -f "${release.path}" ] && kill -0 "${'$'}${'$'}" 2>/dev/null; do sleep 0.02; done
                            [ -f "${release.path}" ] || exit 0
                            echo '{"type":"reply","id":'${'$'}id',"code":"protocol_mismatch","error":"protocol_mismatch: cancelled late reply"}'
                          ) & ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val failed = LinkedBlockingQueue<Pair<HubExit, Int>>()
        val client = newClient { script }
        client.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStartFailed(exit: HubExit, failures: Int) {
                    failed.add(exit to failures)
                }
            },
        )
        val pid = client.start()
        assertTrue(pid > 0L)

        try {
            val future = client.callAsync("slow", timeoutMs = 30_000L)
            assertTrue(waitUntil(5) { seen.isFile })
            assertEquals(1, client.pendingRequestCount())
            assertTrue(future.cancel(true))
            assertEquals(0, client.pendingRequestCount())

            release.writeText("go")
            val (exit, failures) =
                checkNotNull(failed.poll(5, TimeUnit.SECONDS)) {
                    "取消后迟到的 protocol_mismatch 仍应通知 onStartFailed"
                }
            assertEquals(1, failures)
            assertEquals("protocol_mismatch: cancelled late reply", exit.reason)
            assertFalse(client.isRunning)
            assertTrue(
                waitUntil(5) { ProcessHandle.of(pid).map { !it.isAlive }.orElse(true) },
            )
            assertEquals(1, spawns.readLines().size)
            assertTrue(appExits.isEmpty())
        } finally {
            if (!release.exists()) runCatching { release.writeText("go") }
        }
    }

    @Test
    fun fetchHostKeyCancelsPromptlyOnCoroutineCancellationAndCleansPending() = runBlocking {
        val seen = File(tempDir, "fetch-hang-seen")
        val script =
            File(tempDir, "fetch-cancel-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"hostkey.fetch"'*'"target":"me@hang"'*)
                          echo "${'$'}id" > "${seen.path}" ;;
                        *'"call":"hostkey.fetch"'*'"target":"me@ok"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"target":"me@ok","host_key":"AAAAC3NzaC1lZDI1NTE5AAAA","fingerprint":"SHA256:testfp","algorithm":"ssh-ed25519"}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val client = newClient { script }
        assertTrue(client.start() > 0L)

        val cancelled = AtomicBoolean(false)
        val unexpectedResult = AtomicReference<RemoteHosts.HostKeyFetch?>(null)
        val job =
            launch(Dispatchers.Default) {
                try {
                    unexpectedResult.set(client.fetchHostKey("me@hang"))
                } catch (err: CancellationException) {
                    cancelled.set(true)
                    throw err
                }
            }

        assertTrue("fetchHostKey 应已发送 hostkey.fetch 请求", waitUntil(5) { seen.isFile })
        assertEquals(1, client.pendingRequestCount())

        withTimeout(2_000L) { job.cancelAndJoin() }
        assertTrue("fetchHostKey 应响应协程取消并抛出 CancellationException", cancelled.get())
        assertNull("取消后不应吞掉异常返回 HostKeyFetch", unexpectedResult.get())
        assertEquals("协程取消后应立即清理 pending", 0, client.pendingRequestCount())

        val ok = client.fetchHostKey("me@ok") as? RemoteHosts.HostKeyFetch.Ok
        assertNotNull("取消后后续 fetchHostKey 应正常成功", ok)
        assertEquals("me@ok", ok!!.info.target)
        assertEquals("SHA256:testfp", ok.info.fingerprint)
        assertEquals("ssh-ed25519", ok.info.algorithm)
        assertEquals(0, client.pendingRequestCount())
    }

    @Test
    fun deltaThrottleCoalescesRapidChangedPushes() {
        val latestFile = File(tempDir, "throttle-latest.seq")
        val script =
            File(tempDir, "throttle-coalesce-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo 1 > "${latestFile.path}"
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"warmup"'*)
                          echo 2 > "${latestFile.path}"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          echo '{"type":"changed","seq":2}' ;;
                        *'"call":"burst"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          i=3
                          while [ "${'$'}i" -le 10 ]; do
                            echo "${'$'}i" > "${latestFile.path}"
                            echo '{"type":"changed","seq":'${'$'}i'}'
                            i=$((i + 1))
                            sleep 0.005
                          done ;;
                        *'"call":"state.delta"'*)
                          cur=$(cat "${latestFile.path}")
                          echo '{"type":"reply","id":'${'$'}id',"result":{"seq":'${'$'}cur',"base_seq":1}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }
        val client = newClient(deltaThrottleMs = 80L) { script }
        val deltas = CopyOnWriteArrayList<Long>()
        client.addDeltaListener { deltas.add(it.seq) }
        client.start()

        client.call("warmup")
        assertTrue("首个 changed 应立即送达", waitUntil(5) { client.stateSeq == 2L })
        val afterWarmup = deltas.size

        client.call("burst")
        assertTrue("最终 seq 应对齐到 10", waitUntil(5) { client.stateSeq == 10L })
        val burstPulls = deltas.size - afterWarmup
        assertTrue(
            "高频 8 次 changed 应被节流合并（实际拉取 $burstPulls 次：$deltas）",
            burstPulls in 1..4,
        )
        assertEquals(10L, deltas.last())
    }

    @Test
    fun deltaThrottleWakesImmediatelyOnEventAndSnapshot() {
        val latestFile = File(tempDir, "wake-latest.seq")
        val script =
            File(tempDir, "throttle-wake-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo 1 > "${latestFile.path}"
                    echo '{"type":"hello","protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"changed2"'*)
                          echo 2 > "${latestFile.path}"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          echo '{"type":"changed","seq":2}' ;;
                        *'"call":"changed3"'*)
                          echo 3 > "${latestFile.path}"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          echo '{"type":"changed","seq":3}' ;;
                        *'"call":"event4"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          echo '{"type":"event","seq":4,"event":{"type":"turnFinished","conv_id":"c1","backend":"local"}}' ;;
                        *'"call":"changed5"'*)
                          echo 5 > "${latestFile.path}"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          echo '{"type":"changed","seq":5}' ;;
                        *'"call":"state.delta"'*'"since":0'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"seq":6,"base_seq":0,"full":true,"cursor":"c-6","state":{"seq":6,"foreground_conv_id":"","conversations":[]}}}' ;;
                        *'"call":"state.delta"'*)
                          cur=$(cat "${latestFile.path}")
                          echo '{"type":"reply","id":'${'$'}id',"result":{"seq":'${'$'}cur',"base_seq":1}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }
        val client = newClient(deltaThrottleMs = 500L) { script }
        val timeline = CopyOnWriteArrayList<String>()
        val eventDelivered = LinkedBlockingQueue<String>()
        val fullDelivered = LinkedBlockingQueue<Long>()
        client.addDeltaListener { delta ->
            timeline += if (delta.full) "full:${delta.seq}" else "delta:${delta.seq}"
            if (delta.full) fullDelivered.add(delta.seq)
        }
        client.addEventListener { ev ->
            val tag = "event:${ev.seq}"
            timeline += tag
            eventDelivered.add(tag)
        }
        client.start()

        client.call("changed2")
        assertTrue(waitUntil(5) { client.stateSeq == 2L })
        timeline.clear()

        // 进入 500ms 节流等待期后推送 event(seq=4)
        client.call("changed3")
        Thread.sleep(30L)
        val eventSentNs = System.nanoTime()
        client.call("event4")
        assertEquals("event:4", eventDelivered.poll(5, TimeUnit.SECONDS))
        val eventElapsedMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - eventSentNs)
        assertTrue("event 必须立即唤醒节流等待（实际耗时 ${eventElapsedMs}ms）", eventElapsedMs < 250L)
        assertEquals("delta(3) 必须严格先于 event(4) 送达", listOf("delta:3", "event:4"), timeline.toList())

        // 再次进入 500ms 节流等待期后调用 requestSnapshot()
        client.call("changed5")
        Thread.sleep(30L)
        val snapSentNs = System.nanoTime()
        client.requestSnapshot()
        assertEquals(6L, fullDelivered.poll(5, TimeUnit.SECONDS))
        val snapElapsedMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - snapSentNs)
        assertTrue("requestSnapshot 必须立即唤醒节流等待（实际耗时 ${snapElapsedMs}ms）", snapElapsedMs < 250L)
    }
}
