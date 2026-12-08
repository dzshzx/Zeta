package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.DiskImage
import com.dzshzx.zeta.devicetest.kit.DiskImage.GIB
import com.dzshzx.zeta.devicetest.kit.DiskImage.real
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.waitFor
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 磁盘镜像之二：在模拟器上真的镜像上检查并修复，调整大小（放大、缩回，缩到 1 GB 放不下时被拒、镜像原样挂回），每步后还能进 Debian； 开机那一步把标签不对的工作区按规则重贴。磁盘上的
 * image.sh 由测试换成这一版的（同 Zeta 每次调它之前做的），不靠测试版或前一个测试写。 结束时镜像上限、挂载和「磁盘镜像」页显示的上一项维护都改回原样。
 */
class DiskImageMaintainTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun checkAndResize() {
        DiskImage.installScript()
        DiskImage.restoringReal { orig ->
            val gb = orig.getValue("size").toLong() / GIB
            val s = real.maintain("check")
            assertEquals("检查后没挂回去：$s", "1", s["mounted"])
            DiskImage.debianOk("检查并修复")

            // 维护停掉 Debian 里的程序之后、卸下镜像之前挤进来一个入口（像 Zeta 重连核心）：它的命名空间里镜像还挂着，维护要把它也停掉
            val late = DiskImage.sneakIn()
            try {
                assertSize("没放大到 ${gb + 4} GB", gb + 4, real.maintain("resize", "${gb + 4}"))
                assertFalse("维护卸下镜像后才进 Debian 的程序没被停掉", Zeta.alive(late))
            } finally {
                Device.run("kill -9 $late")
            }
            assertSize("没缩回 $gb GB", gb, real.maintain("resize", "$gb"))
            DiskImage.debianOk("调整大小")

            // 缩到放不下的大小要拒绝，镜像原样挂回去
            val refused = real.maintain("resize", "1", want = "error")
            assertTrue(
                "缩到 1 GB 被拒后镜像不对：$refused",
                refused["size"] == "${gb * GIB}" && refused["mounted"] == "1",
            )
            DiskImage.debianOk("缩小被拒")
        }
    }

    /**
     * 开机那一步把标签不对的工作区按规则重贴：放一个文件，整棵改成 /data/local/tmp 的标签（从那里改名过来的就是这样），跑 boot。目录本身的标签对时
     * 什么也不做（只看目录本身，代价是里面个别文件不对时看不出来）。
     */
    @Test
    fun bootRelabelsTheWorkspace() {
        DiskImage.installScript()
        real.requireImage()
        try {
            Device.sh("mkdir -p $W && echo probe > $PROBE && chcon -R $WRONG $W")
            assertTrue("没能把工作区改成错的标签", DiskImage.label(PROBE).contains(":shell_data_file:"))
            real.image("boot")
            for (p in listOf(W, PROBE)) {
                assertTrue("开机那一步没重贴 $p", DiskImage.label(p).contains(":system_data_file:"))
            }
            Device.sh("chcon $WRONG $PROBE")
            real.image("boot")
            assertTrue("目录本身标签对的时候也重贴了", DiskImage.label(PROBE).contains(":shell_data_file:"))
        } finally {
            // 中途失败时也把工作区的标签改回规则里的样子
            Device.run(
                "rm -f $PROBE; ls -Zd $W | grep -q :system_data_file: || restorecon -R -F $W",
            )
        }
    }

    /**
     * 进 Debian 的挂载命名空间使用 slave 传播：宿主卸载挂载点（如系统 OTA 卸载非活动槽位复用分区）时，运行中的 Debian 进程会同步卸掉该挂载，不扣留底层块设备； 同时
     * Debian 命名空间里的新挂载不会反向泄漏回宿主。
     */
    @Test
    fun hostUnmountPropagatesIntoDebian() {
        val enter = DiskImage.enterScript
        val pidFile = "/data/local/tmp/zeta-devicetest-prop.pid"
        val mnt = "/data/local/tmp/zeta-devicetest-prop-mnt"
        val bb = DiskImage.BB
        val drainMnt = "while ${DiskImage.global("$bb umount $mnt 2>/dev/null")}; do :; done"
        var childPid: Int? = null
        try {
            if (
                Device.run(
                        "[ -f ${real.debian}/rootfs.img ] && ! $bb grep -qF ' ${real.rootfs} ' /proc/1/mounts",
                    )
                    .ok
            ) {
                DiskImage.installScript()
                real.image("mount")
            }
            Device.sh("$drainMnt; rm -f $pidFile && mkdir -p $mnt")
            val rootfsBefore =
                Device.run("$bb grep -cF ' ${real.rootfs} ' /proc/1/mountinfo").out.trim().toInt()
            Device.sh(DiskImage.global("$bb mount -t tmpfs tmpfs $mnt"))
            Device.sh(
                "setsid sh $enter /bin/sh -c 'echo \$\$ > $pidFile; exec /bin/sleep 60' </dev/null >/dev/null 2>&1 &",
            )
            val pid =
                waitFor("Debian 子进程写下进程号并切进 rootfs", 10_000, 100) {
                    Device.run(
                            "p=\$(cat $pidFile 2>/dev/null) && [ -n \"\$p\" ] && [ \"\$(readlink /proc/\$p/root 2>/dev/null)\" = ${real.rootfs} ] && echo \"\$p\"",
                        )
                        .out
                        .trim()
                        .toIntOrNull()
                }
            childPid = pid
            val rootfsDuring =
                Device.run("$bb grep -cF ' ${real.rootfs} ' /proc/1/mountinfo").out.trim().toInt()
            assertEquals("Debian rootfs 绑定挂载泄漏回了宿主", rootfsBefore, rootfsDuring)
            val leaked =
                Device.sh(
                        "$bb grep -qF ' ${real.rootfs}/' /proc/1/mountinfo && echo LEAKED || echo CLEAN",
                    )
                    .trim()
            assertEquals("Debian 命名空间的子挂载泄漏回了宿主", "CLEAN", leaked)
            assertEquals(
                "宿主卸载前，Debian 命名空间应先继承到测试挂载点",
                "PRESENT",
                mntStateInNamespace(bb, pid, mnt),
            )
            Device.sh(DiskImage.global("$bb umount $mnt"))
            assertTrue("检验卸载传播前 Debian 子进程意外退出", Zeta.alive(pid))
            assertEquals(
                "宿主卸载后，Debian 命名空间仍扣留着 $mnt",
                "ABSENT",
                mntStateInNamespace(bb, pid, mnt),
            )
        } finally {
            val kill =
                childPid?.let { "kill -9 $it 2>/dev/null" }
                    ?: "p=\$(cat $pidFile 2>/dev/null); [ -n \"\$p\" ] && [ \"\$(readlink /proc/\$p/root 2>/dev/null)\" = ${real.rootfs} ] && kill -9 \"\$p\" 2>/dev/null"
            Device.run("$kill; $drainMnt; rmdir $mnt 2>/dev/null; rm -f $pidFile")
        }
    }

    private fun mntStateInNamespace(bb: String, pid: Int, mnt: String): String =
        Device.sh(
                "$bb nsenter -t $pid -m -- $bb sh -c \"$bb grep -qF ' $mnt ' /proc/self/mountinfo && echo PRESENT || echo ABSENT\"",
            )
            .trim()

    private fun assertSize(message: String, gb: Long, s: Map<String, String>) {
        assertEquals("$message：$s", "${gb * GIB}", s["size"])
    }

    private companion object {
        const val W = DiskImage.WORKSPACE
        const val PROBE = "$W/.label-probe"
        const val WRONG = "u:object_r:shell_data_file:s0"
    }
}
