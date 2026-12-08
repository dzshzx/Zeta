package com.dzshzx.zeta.core.hub

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** 中枢没起来（[HubConversationOps] 取不到传输层）时，带回调的对话调用回一次失败，空白新对话下一次还会重试打开。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubConversationBridgeUnavailableTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val providerCalls = AtomicInteger()
    private lateinit var conversations: ConversationStore
    private lateinit var bridge: HubBridge

    @Before
    fun setUp() {
        val settings = Settings.of(app)
        val deviceSettings = DeviceSettingsStore(settings = settings, bridgeProvider = { bridge })
        conversations =
            ConversationStore(deviceSettings = deviceSettings, bridgeProvider = { bridge })
        bridge =
            HubBridge(deviceSettings = deviceSettings, conversations = conversations) {
                providerCalls.incrementAndGet()
                error("zeta-hub 没起来")
            }
    }

    @After
    fun tearDown() {
        runCatching { bridge.close() }
    }

    @Test
    fun sendWithoutHubFailsAndPutsMessageBack() {
        val conv = conversations.current
        conv.send("你好")
        awaitMain { !conv.busy }
        val notice = conv.items.filterIsInstance<NoticeItem>().single()
        assertEquals(Strings.coreConvNotSent(Strings.coreConvHostLost()), notice.text)
        assertEquals("你好", runBlocking { conv.takeRecalled() }?.text)
    }

    @Test
    fun backgroundSendsWithoutHubReportFailure() {
        val conv = conversations.current
        // 发送入口 send 在中枢起不来时回报「主机断开」，不再有单独的后台发送入口
        val sendErr = AtomicReference<String?>()
        bridge.conversations.send(
            conv,
            "后台",
            emptyList(),
            emptyList(),
            onFailed = { sendErr.set(it) },
            onDone = { sendErr.set("ok") },
        )
        val openErr = AtomicReference<String?>()
        val openId = AtomicReference<String?>("unset")
        val spec =
            HubBackgroundSendSpec(
                backend = conv.backend,
                cwd = conv.cwd,
                sessionId = "",
                harness = conv.harness,
                text = "定时任务",
            )
        bridge.conversations.openBackgroundAndSend(conv, spec) { id, err ->
            openId.set(id)
            openErr.set(err ?: "ok")
        }
        val earlier = AtomicReference<Throwable?>()
        bridge.conversations.loadEarlier(conv, rest = false) {
            earlier.set(it ?: Throwable("ok"))
        }
        awaitMain { sendErr.get() != null && openErr.get() != null && earlier.get() != null }
        assertEquals(Strings.coreConvHostLost(), sendErr.get())
        assertEquals(Strings.coreConvHostLost(), openErr.get())
        assertNull(openId.get())
        assertEquals(Strings.coreConvHostLost(), earlier.get()?.message)
    }

    @Test
    fun closedBridgeStillAnswersCallbacks() {
        val conv = conversations.current
        bridge.close()
        var failed: String? = null
        bridge.conversations.send(
            conv,
            "x",
            emptyList(),
            emptyList(),
            onFailed = { failed = it },
            onDone = {},
        )
        awaitMain { failed != null }
        assertEquals(Strings.coreConvHostLost(), failed)
    }

    @Test
    fun blankConversationRetriesOpenAfterFailedNew() {
        val conv = conversations.current
        assertTrue(conv.sessionId == null)
        val before = providerCalls.get()
        conv.ensureOpened()
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(before + 1, providerCalls.get())
        conv.ensureOpened()
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(before + 2, providerCalls.get())
        assertFalse(conv.busy)
    }
}
