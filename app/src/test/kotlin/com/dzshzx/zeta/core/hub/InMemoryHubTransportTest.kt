package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.OptionalField
import com.dzshzx.zeta.core.hub.wire.SessionWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 纯 JVM 验证 [InMemoryHubTransport] 契约（零子进程、零 Robolectric）：
 * - 生命周期（启动、观察者回调、启动失败与恢复、关闭后拒绝调用）；
 * - 同步 [HubTransport.call]（含 `onResult` 早于返回）与异步 [HubTransport.callAsync]；
 * - [HubTransport.ensureInitialSnapshot] 去重与失败重试、[HubTransport.setAway]；
 * - `delta` 推送更新 [HubTransport.stateSeq]、监听者抛错自动触发 `requestSnapshot`、`event` 不推高 `stateSeq`；
 * - [HubClientBinding] 经 [HubTransport] 接缝绑定、切换、摘除监听与 `obtainSynced` 首帧同步。
 */
class InMemoryHubTransportTest {

    @Test
    fun lifecycleStartFailureRecoveryAndShutdown() {
        val transport = InMemoryHubTransport(syntheticPid = 4242L, initialSeq = 3L)
        val startedPids = CopyOnWriteArrayList<Long>()
        val failedCounts = CopyOnWriteArrayList<Int>()
        transport.addObserver(
            object : HubTransport.LifecycleObserver {
                override fun onStarted(pid: Long) {
                    startedPids += pid
                }

                override fun onStartFailed(exit: HubExit, failures: Int) {
                    failedCounts += failures
                }
            },
        )

        val exit =
            HubExit(
                at = 1_000L,
                pid = 0L,
                uptimeMs = 0L,
                exitCode = 1,
                killedByZeta = false,
                started = false,
                reason = "boom",
                stderr = "",
            )
        transport.failStart(exit, failures = 2)
        assertThrows(HubException::class.java) { transport.start() }
        assertFalse(transport.isRunning)
        assertNull(transport.currentPid())
        assertEquals(listOf(2), failedCounts.toList())

        transport.clearStartFailure()
        assertEquals(4242L, transport.start())
        assertEquals(4242L, transport.start())
        assertTrue(transport.isRunning)
        assertEquals(4242L, transport.currentPid())
        assertEquals(listOf(4242L), startedPids.toList())
        assertEquals(3L, transport.stateSeq)

        transport.shutdown()
        assertFalse(transport.isRunning)
        assertNull(transport.currentPid())
        assertThrows(HubException::class.java) { transport.call("ping") }
    }

    @Test
    fun syncAndAsyncCallWithOnResultAndAwayRecording() {
        val transport = InMemoryHubTransport()
        val timeline = mutableListOf<String>()
        transport.onCall("open") { params ->
            buildJsonObject {
                put("conv_id", "c-${params["id"]?.jsonPrimitive?.content}")
            }
        }
        transport.failCall("broken", "rpc boom")

        val reply =
            transport.call("open", buildJsonObject { put("id", "s1") }) { res ->
                timeline += "onResult:${res.jsonObject["conv_id"]?.jsonPrimitive?.content}"
            }
        timeline += "returned:${reply.jsonObject["conv_id"]?.jsonPrimitive?.content}"
        assertEquals(listOf("onResult:c-s1", "returned:c-s1"), timeline)

        val asyncRes = transport.callAsync("open", buildJsonObject { put("id", "s2") }).get()
        assertEquals("c-s2", asyncRes.jsonObject["conv_id"]?.jsonPrimitive?.content)

        val asyncFail = transport.callAsync("broken")
        assertTrue(asyncFail.isCompletedExceptionally)
        assertThrows(HubException::class.java) { transport.call("broken") }

        transport.setAway(away = true, watching = true)
        val awayCall = transport.lastCall("away")!!
        assertEquals(JsonPrimitive(true), awayCall.params["away"])
        assertEquals(JsonPrimitive(true), awayCall.params["watching"])
        assertEquals(2, transport.calls("open").size)
    }

    @Test
    fun initialSnapshotDeduplicatesRetriesAndDeltaErrorTriggersResync() {
        val transport = InMemoryHubTransport(initialSeq = 1L)
        val attempts = AtomicInteger(0)
        transport.setSnapshotProvider {
            if (attempts.incrementAndGet() == 1) throw HubException("temp snap err")
            ZetaHubProtocol.decodeDelta(
                buildJsonObject {
                    put("seq", 5L)
                    put("base_seq", 0L)
                    put("full", true)
                    put(
                        "state",
                        HubWireJson.encodeObject(
                            StateWire.serializer(),
                            StateWire(seq = 5L, foregroundConvId = "c-1"),
                        ),
                    )
                },
            )
        }

        val deltas = mutableListOf<HubDelta>()
        val events = mutableListOf<HubEvent>()
        var failNextIncremental = false
        transport.addDeltaListener { delta ->
            deltas += delta
            if (!delta.full && failNextIncremental) {
                failNextIncremental = false
                throw IllegalStateException("simulated decode failure")
            }
        }
        transport.addEventListener { events += it }

        assertThrows(HubException::class.java) { transport.ensureInitialSnapshot() }
        transport.ensureInitialSnapshot()
        transport.ensureInitialSnapshot()
        assertEquals("失败后重试应成功且后续调用去重", 2, transport.snapshotRequests)
        assertEquals(5L, transport.stateSeq)
        assertEquals(1, deltas.size)
        assertTrue(deltas.single().full)

        // 事件不得推高 stateSeq
        transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-1")
                put("backend", "local")
            },
            eventSeq = 9L,
        )
        assertEquals(1, events.size)
        assertEquals(9L, events.single().seq)
        assertEquals("事件不得改动 stateSeq", 5L, transport.stateSeq)

        // 增量监听者抛错时自动触发整份快照重同步
        failNextIncremental = true
        transport.pushDelta(
            StateDeltaWire(
                seq = 6L,
                baseSeq = 5L,
                full = false,
                sessions = OptionalField.Present(listOf(SessionWire(backend = "local", id = "s1"))),
            ),
        )
        assertEquals(6L, transport.stateSeq)
        assertEquals(3, transport.snapshotRequests)
        assertEquals(3, deltas.size)
        assertTrue(deltas.last().full)
    }

    @Test
    fun clientBindingSwitchesAndSyncsAcrossHubTransports() {
        val first = InMemoryHubTransport(syntheticPid = 101L, initialSeq = 2L)
        val second = InMemoryHubTransport(syntheticPid = 202L, initialSeq = 4L)
        first.setSnapshot(StateWire(seq = 2L, foregroundConvId = "c-1"))
        second.setSnapshot(StateWire(seq = 4L, foregroundConvId = "c-2"))

        var active: HubTransport = first
        val closed = AtomicBoolean(false)
        val synced = AtomicBoolean(false)
        val started = mutableListOf<Long>()
        val receivedDeltas = mutableListOf<HubDelta>()
        val receivedEvents = mutableListOf<HubEvent>()

        val binding =
            HubClientBinding(
                closed = closed,
                provider = { active },
                observer =
                    object : HubTransport.LifecycleObserver {
                        override fun onStarted(pid: Long) {
                            started += pid
                        }
                    },
                deltaListener = { receivedDeltas += it },
                eventListener = { receivedEvents += it },
            )

        assertSame(first, binding.obtainSynced(synced, "test"))
        assertTrue(synced.get())
        assertEquals(listOf(101L), started)
        assertEquals(1, receivedDeltas.size)
        assertEquals("c-1", receivedDeltas.single().foregroundConvId)

        // 切换到新传输实例后，旧实例监听必须摘除，新实例监听生效
        active = second
        assertSame(second, binding.obtain())
        first.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-1")
                put("backend", "local")
            },
        )
        assertTrue("旧传输实例事件不应再送达", receivedEvents.isEmpty())

        second.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-2")
                put("backend", "local")
            },
            eventSeq = 5L,
        )
        assertEquals("c-2", receivedEvents.single().convId)

        binding.unbind()
        assertNull(binding.client)
        assertNull(binding.running)
        second.pushEvent(
            buildJsonObject {
                put("type", "turnEnding")
                put("conv_id", "c-2")
                put("backend", "local")
            },
        )
        assertEquals("unbind 后不应再收到事件", 1, receivedEvents.size)
    }
}
