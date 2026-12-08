package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.Settings
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 控制队列上的同步调用与配置读：只读不排进控制队列但排在已提交的配置写之后、控制线程上发起同步调用不自锁、关闭时排队中的同步调用立即返回、 取客户端失败时把真实原因交给调用方。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubControlSyncTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private lateinit var transport: InMemoryHubTransport
    private lateinit var deviceSettings: DeviceSettingsStore
    private lateinit var bridge: HubBridge
    private val providerError = AtomicReference<Throwable?>(null)
    private val sortEntered = CountDownLatch(1)
    private val sortGate = CountDownLatch(1)
    private val controlBusy = AtomicBoolean(false)

    @Before
    fun setUp() {
        transport =
            InMemoryHubTransport().apply {
                onCall("prefs") { PREFS }
                onCall("refresh") {
                    controlBusy.set(true)
                    sortEntered.countDown()
                    sortGate.await(5, TimeUnit.SECONDS)
                    controlBusy.set(false)
                    InMemoryHubTransport.OK_REPLY
                }
            }
        deviceSettings = DeviceSettingsStore(Settings.of(app), bridgeProvider = { bridge })
        val sessions = SessionList(deviceSettings)
        bridge =
            HubBridge(deviceSettings = deviceSettings, sessionList = sessions) {
                providerError.get()?.let { throw it }
                transport
            }
        sessions.attachHubBridge(bridge)
    }

    @After
    fun tearDown() {
        sortGate.countDown()
        runCatching { bridge.close() }
        runCatching { transport.shutdown() }
    }

    @Test
    fun readPrefsDoesNotWaitBehindSlowControlTask() {
        val readWhileBlocked = AtomicBoolean(false)
        transport.onCall("prefs") {
            if (controlBusy.get()) readWhileBlocked.set(true)
            PREFS
        }
        holdControlQueue()

        assertNotNull(bridge.config.readPrefs())
        assertTrue("只读调用不应排在慢控制任务之后", readWhileBlocked.get())
    }

    @Test
    fun readPrefsWaitsForEarlierQueuedConfigWrite() {
        holdControlQueue()
        bridge.config.setPrefs(HubPrefsPatch(autoUpdateCheck = false))
        val reader = thread { bridge.config.readPrefs() }
        awaitBlocked(reader)
        sortGate.countDown()
        reader.join(5_000L)
        assertFalse(reader.isAlive)

        // 中枢启动时还会排一次异步刷新偏好，只看写入之后的部分
        val methods = transport.recordedCalls.map { it.method }.filter { it.startsWith("prefs") }
        assertEquals(
            "读要排在已提交的写之后：$methods",
            listOf("prefs.set", "prefs"),
            methods.dropWhile { it != "prefs.set" },
        )
    }

    @Test
    fun syncCallFromControlThreadRunsInline() {
        val pins = AtomicReference<Set<String>?>(null)
        transport.onCall("pins.list") {
            buildJsonObject { put("pins", buildJsonArray { add(JsonPrimitive("p1")) }) }
        }
        transport.onCall("refresh") {
            pins.set(bridge.sessions.listPins())
            InMemoryHubTransport.OK_REPLY
        }
        bridge.sessions.refresh()
        bridge.flush()

        assertEquals("控制线程上的同步调用应直接执行而不是排队等自己", setOf("p1"), pins.get())
    }

    @Test
    fun closeReleasesCallerWaitingOnQueuedSyncCall() {
        holdControlQueue()
        val result = AtomicReference<Boolean?>(null)
        val caller = thread { result.set(bridge.sessions.setDeviceCwdSync("local", "/workspace")) }
        awaitBlocked(caller)
        bridge.close()
        caller.join(5_000L)

        assertFalse("关闭后排队中的同步调用应立即返回", caller.isAlive)
        assertEquals(false, result.get())
    }

    @Test
    fun closeReleasesReaderWaitingOnQueuedConfigWrite() {
        holdControlQueue()
        // 排队一笔配置写，它会被占住控制队列的排序写挡在后面
        bridge.config.setPrefs(HubPrefsPatch(autoUpdateCheck = false))
        val returned = AtomicBoolean(false)
        val result = AtomicReference<Any?>(Unit)
        val reader = thread {
            result.set(bridge.config.readPrefs())
            returned.set(true)
        }
        awaitBlocked(reader)
        bridge.close()
        reader.join(5_000L)

        assertFalse("关闭后等待配置写的读取调用应立即返回而不是等满超时", reader.isAlive)
        assertTrue(returned.get())
        assertEquals(null, result.get())
    }

    @Test
    fun clientFailureReasonReachesCaller() {
        providerError.set(HubException("连不上主机：认证失败"))

        val modelsError = runCatching { bridge.config.fetchModels("local", Harnesses.CLAUDE) }
        assertTrue(modelsError.exceptionOrNull() is ServeError)
        assertEquals("连不上主机：认证失败", modelsError.exceptionOrNull()?.message)

        val logoutError = runCatching { bridge.accounts.logout("local", Harnesses.CLAUDE) }
        assertEquals("连不上主机：认证失败", logoutError.exceptionOrNull()?.message)
    }

    private fun holdControlQueue() {
        bridge.sessions.refresh()
        assertTrue("前置任务应已占住控制队列", sortEntered.await(5, TimeUnit.SECONDS))
    }

    /** 等 [worker] 进入等待（阻塞在 future 或写入标记上），确认它的请求已经发出。 */
    private fun awaitBlocked(worker: Thread) {
        val deadline = System.currentTimeMillis() + 5_000L
        while (System.currentTimeMillis() < deadline) {
            val state = worker.state
            if (state == Thread.State.WAITING || state == Thread.State.TIMED_WAITING) return
            if (state == Thread.State.TERMINATED) fail("调用在控制队列放行前就返回了")
            Thread.onSpinWait()
        }
        fail("调用没有进入等待")
    }

    private companion object {
        val PREFS = buildJsonObject {
            put("dark", false)
            put("auto_update_check", true)
        }
    }
}
