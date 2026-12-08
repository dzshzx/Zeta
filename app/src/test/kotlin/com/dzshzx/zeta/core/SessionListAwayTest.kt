package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 界面退到后台、回到前台（[ConversationStore.foreground] 经 [SessionList.pause]、[SessionList.resume]）告诉中枢： 退到后台
 * setAway(true)，中枢断开会话列表订阅、设备那边的 zeta-helper serve 随之退出（hub 的 TestAwayEndsTheServeOnTheDevice）；
 * 回到前台 setAway(false) 重新订阅；本来就在前台时不再说。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SessionListAwayTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun backgroundAndForegroundTellTheHub() {
        val transport = InMemoryHubTransport()
        val settings = Settings.of(app)
        val deviceSettings = DeviceSettingsStore(settings = settings, isLocalDebianReady = { true })
        val sessionList = SessionList(deviceSettings = deviceSettings)
        val conversations =
            ConversationStore(
                deviceSettings = deviceSettings,
                sessionListProvider = { sessionList },
                onForegroundChanged = { fg ->
                    if (fg) sessionList.resume() else sessionList.pause()
                },
            )
        val bridge =
            HubBridge(
                deviceSettings = deviceSettings,
                conversations = conversations,
                sessionList = sessionList,
            ) {
                transport
            }
        bridge.bindClient(transport)
        sessionList.attachHubBridge(bridge)
        try {
            transport.start()
            conversations.foreground = true
            conversations.foreground = true
            conversations.foreground = false
            conversations.foreground = true
            bridge.flush()
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(
                listOf(false, true, false),
                transport.calls("away").map { it.params.bool("away") },
            )
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }
}
