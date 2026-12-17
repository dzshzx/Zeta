package com.dzshzx.zeta.devicetest

import android.util.Log
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * zeta-helper 装进远程测试主机：删掉远端临时 HOME 里已装的、放一个旧版本的假文件，冷启动后中枢第一次直连它（订阅会话列表）时按远端 `uname -m`
 * 把对应的一份经标准输入传进去装上（client/hostlink 的 Program.Ensure）。核对：装上了新版本、能执行；按现在的设计留最近装的两份（旧的那份还在）、不带版本的
 * zeta-helper/zeta-phone-use/zeta-peers 链接指向新装的；装好的程序在远端直接跑 `ls`（列临时家目录）退出码是 0。
 *
 * 装法的细节（留几份、删哪份、链接怎么换）由 Go 的 TestInstallKeepsLatestVersions 等测试管，这里只看设备上真的走了直连安装路径、装出来的能跑。
 */
@ColdStart
class HelperInstallTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun hubInstallsARunnableHelperOnRemoteHost() {
        val bin = RemoteHost.binDir
        val binQ = Device.q(bin)
        Log.i("ZetaDeviceTest", "远程主机的 CPU：${RemoteHost.sh("uname -m").trim()}")
        Zeta.forceStop()
        RemoteHost.sh(
            "rm -rf $binQ && mkdir -m 755 -p $binQ && printf old > $binQ/$OLD && chmod 644 $binQ/$OLD",
        )
        Zeta.coldStart()
        RemoteHost.authorizeZetaKey()

        val installed =
            waitFor("冷启动后在远端装上 zeta-helper（$bin 里多出 zeta-helper-<16 位十六进制>）", 30_000, 300) {
                RemoteHost.run("ls $binQ")
                    .out
                    .lines()
                    .map { it.trim() }
                    .firstOrNull {
                        it != OLD && it.matches(Regex("zeta-helper-[0-9a-f]{16}"))
                    }
            }
        waitUntil("链接 ${LINKS.joinToString("、")} 均指向 $installed", 10_000) {
            LINKS.all { RemoteHost.run("readlink $binQ/$it").out.trim() == installed }
        }
        val left =
            RemoteHost.sh("ls -A $binQ")
                .lines()
                .map { it.trim() }
                .filter { it.isNotEmpty() }
                .sorted()
        assertEquals(
            "$bin 里应是最近两份加三条链接",
            (LINKS + OLD + installed).sorted(),
            left,
        )
        assertTrue("$installed 没有执行权限", RemoteHost.run("test -x $binQ/$installed").ok)

        val ran =
            RemoteHost.run(
                "ZETA_NAME=zeta-dev $binQ/$installed ls ${Device.q(RemoteHost.home)} >/dev/null",
            )
        assertTrue("在远程主机直接跑 $installed ls 失败：$ran", ran.ok)
    }

    private companion object {
        const val OLD = "zeta-helper-0000000000000000"

        val LINKS = listOf("zeta-helper", "zeta-phone-use", "zeta-peers")
    }
}
