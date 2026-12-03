package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.core.TestTimer
import com.dzshzx.zeta.devicetest.kit.BridgeClient
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.shortenTimers
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 手机工具的外部入口（phone/PhoneBridge.kt）：工作站上的 Claude Code 经 `sudo zeta-helper phone-mcp <包名> <标识>` 用手机工具。
 * 以 root 跑测试版 APK 里带的那份 zeta-helper（这棵树编出的），一次调用连一次（像工作站上那样）：打开应用、重连后读屏，读到的是后台屏幕上的那个应用； Debian
 * 里的普通用户连，套接字按对方身份（peerCredentials）拒绝。
 * 按客户端标识各给一份手机工具、后台屏幕满了腾哪块由单元测试覆盖（BridgeClientsTest、ScreenRoomTest）， 一行一条的转发由 PhoneBridgeTest（app
 * 的单元测试）覆盖。
 */
@ColdStart
class PhoneBridgeTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun rootClientUsesBackgroundScreenAndOthersAreRefused() {
        // 外部入口的胶囊在最后一个调用结束后停留 30 秒：调短，测完等它收起（这个计时器在测试版启动时读，所以改完冷启动）
        shortenTimers(TestTimer.BridgeLinger to 1_000)
        Zeta.coldStart()
        try {
            usesBackgroundScreen()
            refusesOrdinaryUser()
            waitUntil("最后一个调用结束、停留过后胶囊收起", 10_000) { !Zeta.hasWindow("ZetaCapsule") }
        } finally {
            Device.run(
                "am force-stop $SETTINGS_APP; rm -f ${Zeta.ROOTFS}$DEBIAN_HELPER",
            )
        }
    }

    /** root 连（像工作站上 sudo 那样）：在后台屏幕上打开设置；断开再连、同一个标识，读屏读到的还是它。 */
    private fun usesBackgroundScreen() {
        BridgeClient.install()

        val first =
            talk(
                BridgeClient.listTools(2),
                BridgeClient.call(3, "open_app", "app" to SETTINGS_APP),
            )
        val server = first.byId[1]?.optJSONObject("result")?.optJSONObject("serverInfo")
        assertTrue(
            "initialize 答的不是 Zeta 的手机工具：${first.byId[1]}",
            !server?.optString("name").isNullOrEmpty(),
        )
        val tools = first.byId[2]?.optJSONObject("result")?.optJSONArray("tools")
        val names =
            (0 until (tools?.length() ?: 0)).map { tools!!.getJSONObject(it).optString("name") }
        assertTrue("tools/list 里没有读屏和点按：$names", "screen" in names && "tap" in names)
        assertTrue("在后台屏幕打开设置失败：${first.byId[3]}", first.ok(3))
        val displays = Zeta.displaysWith("$SETTINGS_APP/")
        assertTrue("设置没开在后台屏幕上：开在屏 $displays", displays.isNotEmpty() && 0 !in displays)

        // 断开再连、同一个标识：后台屏幕还是那块，设置还开着
        val second = talk(BridgeClient.call(4, "screen"))
        val screen =
            second.byId[4]
                ?.optJSONObject("result")
                ?.optJSONArray("content")
                ?.optJSONObject(0)
                ?.optString("text")
        assertTrue(
            "重连后读屏读到的不是后台屏幕上的设置：${second.byId[4]}",
            screen.orEmpty().contains(SETTINGS_APP),
        )
    }

    /** Debian 里不带 sudo 的进程：入口不认，连上就断，什么也收不到。 */
    private fun refusesOrdinaryUser() {
        val user = Zeta.linuxUser
        BridgeClient.install()
        Device.sh(
            "cp ${BridgeClient.BIN} ${Zeta.ROOTFS}$DEBIAN_HELPER && chmod 755 ${Zeta.ROOTFS}$DEBIAN_HELPER",
        )
        // 先打出自己的 uid 再换成 zeta-helper：核对确实是普通用户连的
        val r =
            BridgeClient.talkWith(
                    "chroot ${Zeta.ROOTFS} /usr/sbin/runuser -u $user -- /bin/sh -c '/usr/bin/id -u >&2; exec $DEBIAN_HELPER phone-mcp ${Zeta.PKG}'",
                    BridgeClient.listTools(2),
                )
                .helper
        val uid = r.err.lineSequence().firstOrNull()?.trim()
        assertTrue("没能以 Linux 用户 $user 的身份跑 zeta-helper：$r", uid?.toIntOrNull() != null)
        assertNotEquals("普通用户这一次是以 root 跑的：$r", "0", uid)
        assertFalse("普通用户这一次没连上入口，测不到拒绝：$r", r.err.contains("连不上"))
        assertEquals("普通用户连上入口还收到了应答：$r", "", r.out.trim())
    }

    /** 以 root、标识 [KEY] 连一次入口，发 initialize 和 [calls]：zeta-helper 要正常结束、initialize 要有应答。 */
    private fun talk(vararg calls: JSONObject): BridgeClient.Replies =
        BridgeClient.talk(KEY, *calls).also {
            assertEquals("zeta-helper phone-mcp 没有正常结束：$it", 0, it.helper.code)
            assertTrue("连一次入口，initialize 没有应答：$it", 1 in it.byId)
        }

    private companion object {
        /** Debian 里的路径（Android 一侧在 rootfs 下）。 */
        const val DEBIAN_HELPER = "/tmp/zeta-bridge-helper"
        const val KEY = "bridge-test"
    }
}
