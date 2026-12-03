package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.TestTimer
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
                "am force-stop com.android.settings; rm -f $HELPER $REQUEST $REPLY $EXITED ${Zeta.ROOTFS}$DEBIAN_HELPER",
            )
        }
    }

    /** root 连（像工作站上 sudo 那样）：在后台屏幕上打开设置；断开再连、同一个标识，读屏读到的还是它。 */
    private fun usesBackgroundScreen() {
        installHelper()

        val first = talk(listTools(2), call(3, "open_app", """{"app":"com.android.settings"}"""))
        val server = first[1]?.optJSONObject("result")?.optJSONObject("serverInfo")
        assertTrue(
            "initialize 答的不是 Zeta 的手机工具：${first[1]}",
            !server?.optString("name").isNullOrEmpty(),
        )
        val tools = first[2]?.optJSONObject("result")?.optJSONArray("tools")
        val names =
            (0 until (tools?.length() ?: 0)).map { tools!!.getJSONObject(it).optString("name") }
        assertTrue("tools/list 里没有读屏和点按：$names", "screen" in names && "tap" in names)
        val opened = first[3]?.optJSONObject("result")
        assertTrue("在后台屏幕打开设置失败：${first[3]}", opened != null && !opened.optBoolean("isError"))
        val displays = Zeta.displaysWith("com.android.settings/")
        assertTrue("设置没开在后台屏幕上：开在屏 $displays", displays.isNotEmpty() && 0 !in displays)

        // 断开再连、同一个标识：后台屏幕还是那块，设置还开着
        val second = talk(call(4, "screen", "{}"))
        val screen =
            second[4]
                ?.optJSONObject("result")
                ?.optJSONArray("content")
                ?.optJSONObject(0)
                ?.optString("text")
        assertTrue(
            "重连后读屏读到的不是后台屏幕上的设置：${second[4]}",
            screen.orEmpty().contains("com.android.settings"),
        )
    }

    /** Debian 里不带 sudo 的进程：入口不认，连上就断，什么也收不到。 */
    private fun refusesOrdinaryUser() {
        val user = Zeta.linuxUser
        Device.sh(
            "cp $HELPER ${Zeta.ROOTFS}$DEBIAN_HELPER && chmod 755 ${Zeta.ROOTFS}$DEBIAN_HELPER",
        )
        // 先打出自己的 uid 再换成 zeta-helper：核对确实是普通用户连的
        val r =
            connect(
                "chroot ${Zeta.ROOTFS} /usr/sbin/runuser -u $user -- /bin/sh -c '/usr/bin/id -u >&2; exec $DEBIAN_HELPER phone-mcp ${Zeta.PKG}'",
                listOf(listTools(1)),
            )
        val uid = r.err.lineSequence().firstOrNull()?.trim()
        assertTrue("没能以 Linux 用户 $user 的身份跑 zeta-helper：$r", uid?.toIntOrNull() != null)
        assertNotEquals("普通用户这一次是以 root 跑的：$r", "0", uid)
        assertFalse("普通用户这一次没连上入口，测不到拒绝：$r", r.err.contains("连不上"))
        assertEquals("普通用户连上入口还收到了应答：$r", "", r.out.trim())
    }

    /** 把测试版 APK 里本机架构的 zeta-helper 取到 [HELPER]。 */
    private fun installHelper() {
        Device.sh(
            """
            case ${'$'}(uname -m) in aarch64) arch=arm64 ;; x86_64) arch=amd64 ;; *) echo "不认识的架构"; exit 1 ;; esac
            apk=${'$'}(pm path ${Zeta.PKG} | sed -n 's/^package://p' | head -n 1)
            unzip -p "${'$'}apk" assets/zeta-helper/linux-${'$'}arch > $HELPER
            chmod 755 $HELPER
            [ -s $HELPER ]
            """
                .trimIndent(),
        )
    }

    /** 以 root 连一次入口（标识 [KEY]）：发 initialize 和这些请求，收齐应答再断开，按 id 返回各应答。 */
    private fun talk(vararg requests: String): Map<Int, JSONObject> {
        val r = connect("$HELPER phone-mcp ${Zeta.PKG} $KEY", listOf(INIT, INITIALIZED, *requests))
        assertEquals("zeta-helper phone-mcp 没有正常结束：$r", 0, r.code)
        return r.out
            .lines()
            .filter { it.isNotBlank() }
            .map(::JSONObject)
            .associateBy { it.optInt("id") }
            .also { assertTrue("连一次入口，initialize 没有应答：$r", 1 in it) }
    }

    /**
     * 跑 [command]（连入口的 zeta-helper），把 [lines] 一行一条发过去，标准输出是收到的应答；退出码是 [command] 的。 发完不马上关输入（像工作站上的
     * Claude Code 那样一直连着）：等带 id 的请求都有了应答，或 [command] 自己退出了（被入口断开），再关。
     * 入口读到输入结束就把整个连接关掉，还没写回的应答会丢，所以不能直接把文件接到标准输入上。
     */
    private fun connect(command: String, lines: List<String>): Device.Result {
        val want = lines.count { it.contains("\"id\":") }
        Device.writeFile(REQUEST, lines.joinToString("") { "$it\n" }.toByteArray())
        return Device.run(
            """
            rm -f $REPLY $EXITED
            : > $REPLY
            (cat $REQUEST; i=0; while [ ${'$'}(grep -c . $REPLY) -lt $want ] && [ ! -e $EXITED ] && [ ${'$'}i -lt 400 ]; do sleep 0.1; i=${'$'}((i+1)); done) |
              { $command > $REPLY; echo ${'$'}? > $EXITED; }
            cat $REPLY
            exit ${'$'}(cat $EXITED)
            """
                .trimIndent(),
            timeoutSec = 60,
        )
    }

    private fun listTools(id: Int) = """{"jsonrpc":"2.0","id":$id,"method":"tools/list"}"""

    private fun call(id: Int, name: String, arguments: String) =
        """{"jsonrpc":"2.0","id":$id,"method":"tools/call","params":{"name":"$name","arguments":$arguments}}"""

    private companion object {
        const val HELPER = "/data/local/tmp/zeta-bridge-helper"
        const val REQUEST = "/data/local/tmp/zeta-bridge-request.jsonl"
        const val REPLY = "/data/local/tmp/zeta-bridge-reply.jsonl"
        const val EXITED = "/data/local/tmp/zeta-bridge-exited"

        /** Debian 里的路径（Android 一侧在 rootfs 下）。 */
        const val DEBIAN_HELPER = "/tmp/zeta-bridge-helper"
        const val KEY = "bridge-test"
        const val INIT =
            """{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"devicetest","version":"1"}}}"""
        const val INITIALIZED = """{"jsonrpc":"2.0","method":"notifications/initialized"}"""
    }
}
