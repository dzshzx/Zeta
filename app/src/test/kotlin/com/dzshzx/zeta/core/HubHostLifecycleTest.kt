package com.dzshzx.zeta.core

import android.app.Activity
import android.app.Application
import android.content.Intent
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File
import java.time.LocalTime
import java.util.TimeZone
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowNetwork
import org.robolectric.shadows.ShadowNetworkCapabilities
import org.robolectric.shadows.ShadowNetworkInfo

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubHostLifecycleTest {
    @get:Rule val tempDirRule = TestDir("hub-host-lifecycle")

    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val hosts = mutableListOf<HubHost>()
    private val runtimes = mutableListOf<ZetaRuntime>()

    @Before
    fun setUp() {
        resetSharedState()
    }

    @After
    fun tearDown() {
        hosts.forEach { runCatching { it.shutdown() } }
        hosts.clear()
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
        resetSharedState()
    }

    private fun resetSharedState() {
        ScheduleStore().update(app) { emptyList() }
        NotifyRuleStore().update(app) { emptyList() }
        Settings.of(app).apply {
            phoneTools = true
            phoneKeepAliveCharging = false
            phoneKeepAliveWifi = false
            assistantBackend = null
        }
    }

    @Test
    fun multiActivityLifecycleRefCountKeepsForegroundUntilLastActivityStops() {
        val key = SshKey.generate("zeta-lifecycle-test")
        val transport = InMemoryHubTransport()
        val runtime =
            testRuntime(
                    app = app,
                    transport = transport,
                    startAndroidServices = true,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                )
                .also(runtimes::add)

        assertFalse(runtime.conversations.foreground)
        transport.clearCalls()

        val first = Robolectric.buildActivity(Activity::class.java).create().start()
        assertTrue(runtime.conversations.foreground)
        runtime.host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertEquals(false, transport.lastCall("away")?.params?.bool("away"))

        val second = Robolectric.buildActivity(Activity::class.java).create().start()
        assertTrue(runtime.conversations.foreground)
        transport.clearCalls()

        first.stop()
        runtime.host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertTrue("仍有活跃 Activity 时应保持前台", runtime.conversations.foreground)
        assertTrue(
            "未全部退出前台前不得发送 away=true",
            transport.calls("away").none { it.params.bool("away") == true },
        )

        second.stop()
        runtime.host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertFalse("最后一个 Activity 停止后应进入后台", runtime.conversations.foreground)
        assertEquals(true, transport.lastCall("away")?.params?.bool("away"))

        first.start()
        runtime.host.flushSync()
        shadowOf(app.mainLooper).idle()
        assertTrue(runtime.conversations.foreground)
        assertEquals(false, transport.lastCall("away")?.params?.bool("away"))

        first.stop().destroy()
        second.destroy()
        assertFalse(runtime.conversations.foreground)
    }

    @Test
    fun networkCallbackTriggersDropAllOnRunningHubAndSkipsWhenStopped() {
        val key = SshKey.generate("zeta-network-test")
        val rpcLog = File(tempDirRule.file, "hub-rpc.log")
        val script = writeFakeHubScript(rpcLog)
        val runtime =
            testRuntime(
                    app = app,
                    attachHubBridge = false,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                )
                .also(runtimes::add)
        val host =
            HubHost(
                    app = app,
                    settings = runtime.settings,
                    deviceSettingsProvider = { runtime.deviceSettings },
                    conversationsProvider = { runtime.conversations },
                    sessionListProvider = { runtime.sessionList },
                    draftsProvider = { runtime.drafts },
                    accountsProvider = { runtime.accounts },
                    platformProvider = { runtime.platform },
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = { script },
                    attachHubBridge = false,
                    startAndroidServices = true,
                )
                .also(hosts::add)

        val connectivity = app.getSystemService(ConnectivityManager::class.java)!!
        val beforeCallbacks = shadowOf(connectivity).networkCallbacks.toSet()
        host.start()
        val callback = (shadowOf(connectivity).networkCallbacks - beforeCallbacks).single()

        val wifi = ShadowNetwork.newInstance(101)
        val cellular = ShadowNetwork.newInstance(102)

        callback.onAvailable(wifi)
        callback.onAvailable(cellular)
        assertFalse("中枢未运行时切网不应触发子进程", rpcLog.exists())

        assertTrue(host.zetaHub.start() > 0L)
        assertTrue(host.zetaHub.isRunning)

        callback.onAvailable(wifi)
        joinThreadsNamed("zeta-hub-drop")
        assertEquals("切网应触发一次 drop_all", 1, dropAllCount(rpcLog))

        callback.onLost(wifi)
        callback.onAvailable(wifi)
        joinThreadsNamed("zeta-hub-drop")
        assertEquals("断网重连应触发第二次 drop_all", 2, dropAllCount(rpcLog))

        callback.onAvailable(wifi)
        joinThreadsNamed("zeta-hub-drop")
        assertEquals(2, dropAllCount(rpcLog))

        host.shutdown()
        assertFalse(
            "shutdown 后应注销默认网络回调",
            shadowOf(connectivity).networkCallbacks.contains(callback),
        )
    }

    @Suppress("DEPRECATION")
    @Test
    fun singleDefaultNetworkCallbackDrivesKeepAliveWifiState() {
        Settings.of(app).apply {
            phoneTools = true
            phoneKeepAliveCharging = false
            phoneKeepAliveWifi = true
        }
        fun connectedNetworkInfo(type: Int) =
            ShadowNetworkInfo.newInstance(
                android.net.NetworkInfo.DetailedState.CONNECTED,
                type,
                0,
                true,
                android.net.NetworkInfo.State.CONNECTED,
            )
        fun transportCaps(transport: Int) =
            ShadowNetworkCapabilities.newInstance().also {
                shadowOf(it).addTransportType(transport)
            }
        val connectivity = app.getSystemService(ConnectivityManager::class.java)!!
        val wifi = ShadowNetwork.newInstance(ConnectivityManager.TYPE_WIFI)
        val cellular = ShadowNetwork.newInstance(ConnectivityManager.TYPE_MOBILE)
        val wifiInfo = connectedNetworkInfo(ConnectivityManager.TYPE_WIFI)
        val cellularInfo = connectedNetworkInfo(ConnectivityManager.TYPE_MOBILE)
        val wifiCaps = transportCaps(NetworkCapabilities.TRANSPORT_WIFI)
        val cellularCaps = transportCaps(NetworkCapabilities.TRANSPORT_CELLULAR)
        shadowOf(connectivity).apply {
            clearAllNetworks()
            setDefaultNetworkActive(true)
            addNetwork(wifi, wifiInfo)
            addNetwork(cellular, cellularInfo)
            setActiveNetworkInfo(wifiInfo)
            setNetworkCapabilities(wifi, wifiCaps)
            setNetworkCapabilities(cellular, cellularCaps)
        }
        assertEquals(wifi, connectivity.activeNetwork)
        val beforeCallbacks = shadowOf(connectivity).networkCallbacks.toSet()
        val transport = InMemoryHubTransport()
        val runtime =
            testRuntime(
                    app = app,
                    transport = transport,
                    startAndroidServices = true,
                    keyFactory = { SshKey.generate("zeta-wifi-sync") },
                    keyStore = MemorySshKeyStore(),
                )
                .also(runtimes::add)
        val registered = shadowOf(connectivity).networkCallbacks - beforeCallbacks
        assertEquals("应只注册一个默认网络回调", 1, registered.size)
        val callback = registered.single()

        assertTrue("启动时应读取初始 WiFi 默认网络", runtime.keepAlive.isActive)

        callback.onCapabilitiesChanged(wifi, cellularCaps)
        assertFalse("能力变为蜂窝网络时应关闭 WiFi 保活", runtime.keepAlive.isActive)

        callback.onCapabilitiesChanged(wifi, wifiCaps)
        assertTrue("能力恢复 WiFi 时应开启保活", runtime.keepAlive.isActive)

        // 模拟注册默认网络回调后系统上报初始默认网络；即使 activeNetwork 短暂仍指向刚断开的 wifi，onLost 也应关闭保活
        callback.onAvailable(wifi)
        callback.onLost(wifi)
        assertFalse(
            "activeNetwork 仍陈旧指向刚断开的 wifi 时，onLost 也应关闭 WiFi 保活",
            runtime.keepAlive.isActive,
        )

        // 已断开网络的滞后 onCapabilitiesChanged 不应把 WiFi 保活误翻回 true
        callback.onCapabilitiesChanged(wifi, wifiCaps)
        assertFalse("已断开 wifi 的滞后能力回调不应重新开启保活", runtime.keepAlive.isActive)

        shadowOf(connectivity).setActiveNetworkInfo(wifiInfo)
        callback.onAvailable(wifi)
        callback.onCapabilitiesChanged(wifi, wifiCaps)
        assertTrue("重新连接 WiFi 默认网络时应开启保活", runtime.keepAlive.isActive)

        // 非当前默认网络的过期回调不得覆盖当前 WiFi 保活状态
        callback.onCapabilitiesChanged(cellular, cellularCaps)
        assertTrue("过期非默认网络的 onCapabilitiesChanged 不应关闭 WiFi 保活", runtime.keepAlive.isActive)

        shadowOf(connectivity).setActiveNetworkInfo(cellularInfo)
        callback.onLost(cellular)
        assertTrue("过期非默认网络的 onLost 不应重读并关闭 WiFi 保活", runtime.keepAlive.isActive)

        callback.onAvailable(cellular)
        callback.onCapabilitiesChanged(cellular, cellularCaps)
        assertFalse("切到蜂窝默认网络时应关闭 WiFi 保活", runtime.keepAlive.isActive)

        callback.onCapabilitiesChanged(wifi, wifiCaps)
        assertFalse("切到蜂窝后过期 WiFi 的 onCapabilitiesChanged 不应重新开启保活", runtime.keepAlive.isActive)

        runtime.host.shutdown()
        assertFalse(
            "shutdown 后应注销网络回调",
            shadowOf(connectivity).networkCallbacks.contains(callback),
        )
    }

    @Test
    fun phoneToolsSwitchReachesRunningHub() {
        val transport = InMemoryHubTransport()
        val runtime =
            testRuntime(
                    app = app,
                    transport = transport,
                    keyFactory = { SshKey.generate("zeta-cfg-sync") },
                    keyStore = MemorySshKeyStore(),
                )
                .also(runtimes::add)
        transport.clearCalls()

        runtime.settings.phoneTools = false
        runtime.host.flushSync()
        val offCall = transport.calls("phone.set_config").single()
        assertEquals(false, offCall.params.bool("enabled"))
        assertEquals(runtime.host.deviceName, offCall.params.str("device"))
        assertEquals(runtime.host.deviceId, offCall.params.str("device_id"))
        assertEquals(12, runtime.host.deviceId.length)

        runtime.settings.phoneTools = true
        runtime.host.flushSync()
        val onCall = transport.calls("phone.set_config").last()
        assertEquals(true, onCall.params.bool("enabled"))
        assertEquals(runtime.host.deviceName, onCall.params.str("device"))
        assertEquals(runtime.host.deviceId, onCall.params.str("device_id"))
    }

    @Test
    fun systemTimeZoneChangeReachesRunningHubUntilShutdown() {
        val transport = InMemoryHubTransport()
        val runtime = testRuntime(app, transport, startAndroidServices = true).also(runtimes::add)
        val zone =
            if (TimeZone.getDefault().id == "Asia/Shanghai") "America/New_York" else "Asia/Shanghai"
        val change = Intent(Intent.ACTION_TIMEZONE_CHANGED).putExtra(Intent.EXTRA_TIMEZONE, zone)
        transport.clearCalls()
        app.sendBroadcast(change)
        shadowOf(app.mainLooper).idle()
        runtime.host.flushSync()
        assertEquals(zone, transport.calls("app.set_timezone").single().params.str("timezone"))

        runtime.host.shutdown()
        app.sendBroadcast(change)
        shadowOf(app.mainLooper).idle()
        assertEquals(1, transport.calls("app.set_timezone").size)
    }

    @Test
    fun hostsRemovedPrunesSchedulesAndNotifyRulesForRemovedBackends() {
        val transport = InMemoryHubTransport()
        val runtime =
            testRuntime(
                    app = app,
                    transport = transport,
                    keyFactory = { SshKey.generate("zeta-hosts-removed") },
                    keyStore = MemorySshKeyStore(),
                )
                .also(runtimes::add)

        runtime.schedules.update(app) {
            listOf(
                sampleTask("t-keep-a", "r-keep-a"),
                sampleTask("t-keep", "r-keep"),
                sampleTask("t-gone", "r-gone"),
            )
        }
        runtime.notifyRules.update(app) {
            listOf(
                sampleRule("n-keep-a", "r-keep-a"),
                sampleRule("n-keep", "r-keep"),
                sampleRule("n-gone", "r-gone"),
            )
        }

        runtime.host.hostsRemoved(setOf("r-keep-a", "r-keep"))

        assertEquals(listOf("t-keep-a", "t-keep"), runtime.schedules.load(app).map { it.id })
        assertEquals(listOf("n-keep-a", "n-keep"), runtime.notifyRules.load(app).map { it.id })
    }

    @Test
    fun degradedHubDevicesSnapshotDoesNotPruneSchedulesOrNotifyRules() {
        ScheduleStore().update(app) { listOf(sampleTask("t-keep", "r-work")) }
        NotifyRuleStore().update(app) { listOf(sampleRule("n-keep", "r-work")) }
        Settings.of(app).assistantBackend = "r-work"
        val transport =
            InMemoryHubTransport()
                .setSnapshot(StateWire(seq = 1L, devices = emptyList(), devicesDegraded = true))
        val runtime =
            testRuntime(
                    app = app,
                    transport = transport,
                    keyFactory = { SshKey.generate("zeta-degraded") },
                    keyStore = MemorySshKeyStore(),
                )
                .also(runtimes::add)
        runtime.host.flushSync()
        shadowOf(app.mainLooper).idle()

        assertEquals(listOf("t-keep"), runtime.schedules.load(app).map { it.id })
        assertEquals(listOf("n-keep"), runtime.notifyRules.load(app).map { it.id })
        assertEquals("r-work", runtime.settings.assistantBackend)
    }

    private fun writeFakeHubScript(rpcLog: File): File =
        File(tempDirRule.file, "fake-hub.sh").apply {
            writeText(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":2,"pid":'$$'}'
                while IFS= read -r line; do
                  echo "${'$'}line" >> "${rpcLog.path}"
                  id=${'$'}(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"method":"shutdown"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'; exit 0 ;;
                    *) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                  esac
                done
                """
                    .trimIndent() + "\n",
            )
            setExecutable(true)
        }

    private fun dropAllCount(rpcLog: File): Int =
        if (!rpcLog.isFile) 0
        else rpcLog.readLines().count { it.contains("\"method\":\"drop_all\"") }

    private fun sampleTask(id: String, backend: String) =
        ScheduledTask(
            id = id,
            name = id,
            prompt = "hi",
            rule = ScheduleRule.Daily(LocalTime.of(8, 0)),
            backend = backend,
        )

    private fun sampleRule(id: String, backend: String) =
        NotifyRule(
            id = id,
            name = id,
            packageName = "com.example",
            appLabel = "示例应用",
            prompt = "hi",
            backend = backend,
        )
}
