package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.DiskImage
import com.dzshzx.zeta.devicetest.kit.DiskImage.BB
import com.dzshzx.zeta.devicetest.kit.DiskImage.global
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 磁盘镜像之一：转换。测试版起来后磁盘上的 image.sh 是这一版的；在临时目录 [T] 下搭一个小环境（Debian 自己的 bash、tar 和它们要的库）， 用同一份
 * image.sh（只把它写死的几个路径换到 [T] 下）把它转成 2 GB 的镜像，核对转换后的状态、文件数、标签、开机脚本，镜像里还能执行环境里的程序； 开机脚本缺了由 mount
 * 补上；在镜像里写入又删掉 64 MB，释放空间要放出空间。模拟器上真的环境不动（它已经是镜像，维护和对话的测试都在用它）。
 */
class DiskImageConvertTest {
    @get:Rule val zeta = ZetaRule()

    private val tmp = DiskImage.Env(T)

    @Test
    fun convertsATemporaryEnvironment() {
        val bundled = DiskImage.bundledSha()
        // ZetaRule 已经把测试版开着：它就绪（设置里认出环境）时把脚本写到磁盘上
        waitUntil("测试版就绪后把这一版的 image.sh 写到磁盘上", 30_000, 500) {
            Device.run("sha256sum ${DiskImage.SCRIPT}").out.startsWith(bundled)
        }
        DiskImage.real.requireImage()
        cleanUp()
        try {
            buildTemporaryEnvironment()
            val files = DiskImage.files(tmp.rootfs)
            val before = tmp.status()
            assertTrue("临时环境不能转换：$before", before["image"] == "0" && before["convertible"] == "1")
            tmp.maintain("convert", "2")
            converted(2, files)
            bootScripts()
            trimFrees()
        } finally {
            cleanUp()
        }
        assertTrue(
            "临时环境没收拾干净：$T 还在或还挂着",
            Device.run("[ ! -e $T ] && ! $BB grep -q ' $T/' /proc/1/mounts").ok,
        )
    }

    /** 同一份脚本，只把写死的路径换到 [T] 下：环境、锁和状态（BASE）、脚本自己（SELF）、开机脚本（BOOT）、工作区（WORKSPACE）。 */
    private fun buildTemporaryEnvironment() {
        Device.sh(
            "mkdir -p $T/debian/rootfs && sed -e 's#^BASE=/data/local/zeta/debian$#BASE=$T/debian#' " +
                "-e 's#^SELF=/data/local/zeta/image.sh$#SELF=$T/image.sh#' " +
                "-e 's#^BOOT=/data/adb/service.d/89-zeta-image.sh$#BOOT=$T/89-zeta-image.sh#' " +
                "-e 's#^WORKSPACE=/data/local/zeta/workspace$#WORKSPACE=$T/workspace#' ${DiskImage.SCRIPT} > $T/image.sh",
        )
        val patched = Device.sh("cat $T/image.sh").lines()
        for (line in
            listOf(
                "BASE=$T/debian",
                "SELF=$T/image.sh",
                "BOOT=$T/89-zeta-image.sh",
                "WORKSPACE=$T/workspace",
            )) {
            assertEquals("临时脚本里没换好：$line", 1, patched.count { it == line })
        }
        // 换完除注释外不该再有真环境的路径
        val left = patched.filter {
            !Regex("^(BASE|SELF|BOOT|WORKSPACE)=|^ *#").containsMatchIn(it) &&
                Regex("/data/local/zeta/(debian|image\\.sh|workspace)|89-zeta-image")
                    .containsMatchIn(it)
        }
        assertTrue("临时脚本里还有真环境的路径：$left", left.isEmpty())
        // 小环境：Debian 的 bash、tar 和 ldd 列出的库（符号链接取实际文件；ldd 给几个文件时每个前面有一行「文件名:」，不算），
        // 用 Debian 自己的 tar 打包、BusyBox 的 tar 解开
        Device.sh(
            """
            set -e -o pipefail
            libs=${'$'}(${global("$BB chroot ${Zeta.ROOTFS} /usr/bin/ldd /bin/bash /bin/tar")} |
              $BB awk '/=> \// {print $3} $1 ~ /^\// && $1 !~ /:$/ {print $1}' | $BB sort -u)
            ${global("$BB chroot ${Zeta.ROOTFS} /bin/tar -chf - /bin/bash /bin/tar")} ${'$'}libs | $BB tar -xf - -C ${tmp.rootfs}
            """
                .trimIndent(),
        )
    }

    /** 转换做完后的状态、文件数、标签，镜像里能执行环境的 bash。 */
    private fun converted(gb: Long, files: Int) {
        val s = tmp.status()
        assertTrue("转换后的状态不对：$s", s["image"] == "1" && s["mounted"] == "1" && s["old"] == "1")
        assertEquals("镜像上限不是 $gb GB", (gb * DiskImage.GIB).toString(), s["size"])
        // 原来的每个文件都在（镜像根目录多一个 lost+found）
        val copied = DiskImage.files(tmp.rootfs)
        assertTrue("转换前 $files 个文件，镜像里只有 $copied 个", copied >= files)
        // 文件跟着上级目录标成和原来一样的 system_data_file
        for (p in listOf("${tmp.rootfs}/bin", "${tmp.rootfs}/bin/bash")) {
            assertEquals("镜像里 $p 的标签不对", LABEL, DiskImage.label(p))
        }
        assertTrue(
            "镜像文件或环境的 bash 不在",
            Device.run("[ -f ${tmp.debian}/rootfs.img ] && [ -x ${tmp.rootfs}/bin/bash ]").ok,
        )
        assertEquals(
            "镜像里执行不了环境的 bash",
            "ok",
            Device.sh(global("$BB chroot ${tmp.rootfs} /bin/bash -c 'echo ok'")).trim(),
        )
    }

    /** 转换时写开机脚本；早先转的、缺了的由 mount 补上（临时环境上删掉再补，真的环境上核对还在）。 */
    private fun bootScripts() {
        val written = "[ -f ${tmp.boot} ] && grep -qF '$T/image.sh' ${tmp.boot}"
        assertTrue("临时环境没有写开机脚本", Device.run(written).ok)
        Device.sh("rm ${tmp.boot}")
        tmp.image("mount")
        assertTrue("开机脚本缺了，mount 没补上", Device.run(written).ok)
        DiskImage.real.image("mount")
        assertTrue("真的环境没有开机脚本", Device.run("[ -f ${DiskImage.BOOT} ]").ok)
    }

    private fun trimFrees() {
        Device.sh(
            "$BB dd if=/dev/urandom of=${tmp.rootfs}/zeta-image-test bs=1048576 count=64 2>/dev/null && sync && " +
                "rm ${tmp.rootfs}/zeta-image-test && sync",
        )
        val out = tmp.image("trim")
        val trimmed = Regex("trimmed=(\\d+)").find(out)?.groupValues?.get(1)?.toLong() ?: 0
        assertTrue("fstrim 没放出空间：$out", trimmed > 0)
    }

    /** 先卸下临时镜像（转换中途的新镜像挂在环境里面），再删目录；还有东西挂在 [T] 下时不删。路径写死，不会删到别处。 */
    private fun cleanUp() {
        Device.run(
            """
            for m in ${tmp.rootfs}/.zeta-image-new ${tmp.rootfs}; do
              $BB grep -q " ${'$'}m " /proc/1/mounts && ${global("$BB umount ${'$'}m")}
            done
            $BB grep -q ' $T/' /proc/1/mounts || rm -rf $T
            """
                .trimIndent(),
        )
    }

    private companion object {
        /** 临时环境的目录：和真的环境在同一个上级目录下（同样的 SELinux 标签）。 */
        const val T = "/data/local/zeta/image-convert-test"
        const val LABEL = "u:object_r:system_data_file:s0"
    }
}
