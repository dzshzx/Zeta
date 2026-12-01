package com.dzshzx.zeta.core.hub

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AndroidHubPlatform
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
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
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** 中枢没起来（[HubConversationBridge] 取不到客户端）时，带回调的对话调用回一次失败，空白新对话下一次还会重试打开。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubConversationBridgeUnavailableTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val providerCalls = AtomicInteger()
    private lateinit var platform: AndroidHubPlatform
    private lateinit var hub: ConversationHub
    private lateinit var bridge: HubConversationBridge

    @Before
    fun setUp() {
        val key = SshKey.generate("zeta-conv-unavailable-test")
        platform =
            AndroidHubPlatform(
                app = app,
                keyFactory = { key },
                keyStore = MemorySshKeyStore(),
                attachHubBridges = false,
            )
        hub = ConversationHub(platform)
        bridge =
            HubConversationBridge(
                hub,
                {
                    providerCalls.incrementAndGet()
                    error("zeta-hub 没起来")
                },
            )
        hub.attachConversationBridge(bridge)
    }

    @After
    fun tearDown() {
        runCatching { bridge.close() }
        runCatching { platform.shutdownHub() }
    }

    @Test
    fun sendWithoutHubFailsAndPutsMessageBack() {
        val conv = hub.current
        conv.send("你好")
        awaitMain { !conv.busy }
        val notice = conv.items.filterIsInstance<NoticeItem>().single()
        assertEquals(Strings.coreConvNotSent(Strings.coreConvHostLost()), notice.text)
        assertEquals("你好", runBlocking { conv.takeRecalled() }?.text)
    }

    @Test
    fun backgroundSendsWithoutHubReportFailure() {
        val conv = hub.current
        val sendErr = AtomicReference<String?>()
        bridge.sendBackground(conv, "后台", null, null, null) { sendErr.set(it ?: "ok") }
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
        bridge.openBackgroundAndSend(conv, spec) { id, err ->
            openId.set(id)
            openErr.set(err ?: "ok")
        }
        val earlier = AtomicReference<Throwable?>()
        bridge.loadEarlier(conv, rest = false) { earlier.set(it ?: Throwable("ok")) }
        awaitMain { sendErr.get() != null && openErr.get() != null && earlier.get() != null }
        assertEquals(Strings.coreConvHostLost(), sendErr.get())
        assertEquals(Strings.coreConvHostLost(), openErr.get())
        assertNull(openId.get())
        assertEquals(Strings.coreConvHostLost(), earlier.get()?.message)
    }

    @Test
    fun closedBridgeStillAnswersCallbacks() {
        val conv = hub.current
        bridge.close()
        var failed: String? = null
        bridge.send(conv, "x", emptyList(), emptyList(), onFailed = { failed = it }, onDone = {})
        awaitMain { failed != null }
        assertEquals(Strings.coreConvHostLost(), failed)
    }

    @Test
    fun blankConversationRetriesOpenAfterFailedNew() {
        val conv = hub.current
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
