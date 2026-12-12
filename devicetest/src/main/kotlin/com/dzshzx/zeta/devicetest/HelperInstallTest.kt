package com.dzshzx.zeta.devicetest

import android.util.Log
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * zeta-helper 装进设备的 Debian：删掉测试版已装的、放一个旧版本的假文件，冷启动后中枢第一次用它（订阅会话列表）时经 su 进 Debian、按那边的 uname -m
 * 把对应的一份经标准输入传进去装上（client/hostlink 的 Program.Ensure）。核对：装上了新版本、能执行；按现在的设计留最近装的两份 （旧的那份还在）、不带版本的
 * zeta-helper 链接指向新装的；装好的程序在 Debian 里以 Linux 用户直接跑 ls（列家目录）退出码是 0。
 *
 * 装法的细节（留几份、删哪份、链接怎么换）由 Go 的 TestInstallKeepsLatestVersions 等测试管，这里只看设备上真的走了这条路、装出来的能跑。
 */
// 验的就是冷启动后中枢第一次用 zeta-helper 时装上它：要先停着换掉 bin 目录再冷启动
@ColdStart
class HelperInstallTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun hubInstallsARunnableHelperIntoDebian() {
        val bin = "${Zeta.home}/.cache/zeta-dev/bin"
        Log.i(
            "ZetaDeviceTest",
            "Debian 的 CPU：${Device.sh("chroot ${Zeta.ROOTFS} /usr/bin/uname -m").trim()}",
        )
        // 停着时换掉 bin 目录，再冷启动：读会话列表时才第一次用到 zeta-helper
        Zeta.whileStopped(
            """
            rm -rf $bin && mkdir -m 755 $bin && printf old > $bin/$OLD && chmod 644 $bin/$OLD
            chown -R $(stat -c %u:%g ${Zeta.home}) $bin
            """
                .trimIndent(),
        )
        Zeta.coldStart()

        val installed =
            waitFor("冷启动后装上 zeta-helper（$bin 里多出 zeta-helper-<16 位十六进制>）", 30_000, 300) {
                Device.run("ls $bin")
                    .out
                    .lines()
                    .map { it.trim() }
                    .firstOrNull {
                        it != OLD && it.matches(Regex("zeta-helper-[0-9a-f]{16}"))
                    }
            }
        // 装的那条命令删旧版本、换链接在改名之后，等三条链接都指过来再看
        waitUntil("链接 ${LINKS.joinToString("、")} 均指向 $installed", 10_000) {
            LINKS.all { Device.run("readlink $bin/$it").out.trim() == installed }
        }
        val left =
            Device.sh("ls -A $bin").lines().map { it.trim() }.filter { it.isNotEmpty() }.sorted()
        assertEquals(
            "$bin 里应是最近两份加三条链接",
            (LINKS + OLD + installed).sorted(),
            left,
        )
        assertTrue("$installed 没有执行权限", Device.run("test -x $bin/$installed").ok)

        val user = Zeta.linuxUser
        val ran =
            Device.run(
                "chroot ${Zeta.ROOTFS} /usr/bin/setpriv --reuid=$(stat -c %u ${Zeta.home}) --regid=$(stat -c %g ${Zeta.home}) --init-groups " +
                    "/usr/bin/env -i HOME=/home/$user ZETA_NAME=zeta-dev ${bin.removePrefix(Zeta.ROOTFS)}/$installed ls /home/$user >/dev/null",
            )
        assertTrue("在 Debian 里以 $user 直接跑 $installed ls 失败：$ran", ran.ok)
    }

    private companion object {
        /** 冒充旧版本的假文件。 */
        const val OLD = "zeta-helper-0000000000000000"

        /** 指向最新版的链接名（client/hostlink 的 HelperLinks，由 Go 的 TestHelperLinksMatchDeviceTest 核对）。 */
        val LINKS = listOf("zeta-helper", "zeta-phone-use", "zeta-peers")
    }
}
