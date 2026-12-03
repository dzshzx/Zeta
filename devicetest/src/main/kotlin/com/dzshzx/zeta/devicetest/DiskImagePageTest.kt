package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.DiskImage
import com.dzshzx.zeta.devicetest.kit.DiskImage.real
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 磁盘镜像之三：删除转换前的目录（模拟器上早就删过，测试放一个再删），测试版开着时做一次「检查并修复」（停掉 Debian 里的全部程序、卸下镜像再挂回）， 再用假 Claude
 * 跑一轮，确认做完维护后 Zeta 还能用这个环境（核心断开后自己重连）。「磁盘镜像」页显示什么由单元测试覆盖（app 的 DiskImagePageTest）。
 */
class DiskImagePageTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun zetaStillWorksAfterMaintenance() {
        DiskImage.installScript()
        DiskImage.restoringReal { orig ->
            val old = "${real.debian}/rootfs.old"
            if (orig["old"] != "1") Device.sh("mkdir -p $old/bin && touch $old/$PLANTED")
            try {
                real.maintain("delete-old")
                assertFalse("旧目录还在", Device.run("[ -e $old ]").ok)
            } finally {
                Device.run("[ ! -f $old/$PLANTED ] || rm -rf $old")
            }

            // ZetaRule 已经把测试版开着、停在空的新对话上：维护时它的核心被停掉，之后自己重连。等中枢日志里重连上、对话重新打开好再发：
            // 重连途中发的消息会被拒（字放回输入框，界面提示没发出去），那是另一件事
            val before = Device.sh("cat $HUB_LOG 2>/dev/null | wc -l").trim().toInt()
            real.maintain("check")
            waitUntil("维护后测试版重新连上核心、对话重新打开（中枢日志 $HUB_LOG）", 30_000, 300) {
                Device.run(
                        """
                        t=${'$'}(tail -n +${before + 1} $HUB_LOG)
                        echo "${'$'}t" | grep -q 'conn\[local\] state=connected' || exit 1
                        case "${'$'}(echo "${'$'}t" | grep -E 'conn\[local\] reopen (start|done)' | tail -n 1)" in *start*) exit 1 ;; esac
                        """
                            .trimIndent(),
                    )
                    .ok
            }
            FakeClaude.play(turn("假 Claude · 纯文字", Step.text("维护后照常回答。")))
            Zeta.send("fake-after-image")
            val result = FakeLog().awaitResult(1, 60_000)
            assertFalse("维护后这一轮出错：$result", result.getBoolean("is_error"))
            assertTrue("维护后这一轮的回答不对：$result", result.getString("result").contains("维护后照常回答"))
        }
    }

    private companion object {
        /** 测试放的旧目录里的记号：只删带这个记号的。 */
        const val PLANTED = ".zeta-devicetest"

        /** 测试版中枢的运行日志（hub/runlog，log.Printf 的「chat: conn[…]」那些行）。 */
        const val HUB_LOG = "${Zeta.DATA}/files/hub/diag/zeta.log"
    }
}
