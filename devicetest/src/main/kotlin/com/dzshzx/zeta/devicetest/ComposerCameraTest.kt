package com.dzshzx.zeta.devicetest

import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.tap
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import com.dzshzx.zeta.devicetest.kit.within
import java.util.regex.Pattern
import org.junit.Assert.assertFalse
import org.junit.Rule
import org.junit.Test

/**
 * 附件菜单的「拍照」交给系统相机：点了打开模拟器自带的相机，拍一张、确认，回到聊天页，核对照片的缩略图进了输入栏、原文件复制进了
 * Debian（~/.cache/zeta-dev/files/<目录>/IMG_<时间>.jpg）。最后把照片从输入栏移掉，不留在草稿里。不发消息，不起对话；不要求刚冷启动。
 *
 * 菜单里有「拍照」、取消拍照后输入栏不多东西、照片文件删掉、移除时删掉 Debian 里那份由 ComposerPhotosTest 测（相机由测试接手）；这里只留真的系统相机。
 * 相机界面的控件名（快门、完成）是模拟器自带相机（com.android.camera2）的。
 */
class ComposerCameraTest {
    @get:Rule val zeta = ZetaRule()

    private val files: String
        get() = "${Zeta.home}/.cache/zeta-dev/files"

    private fun copies(): String =
        Device.run("ls -d $files/*/IMG_*.jpg 2>/dev/null")
            .out
            .lines()
            .filter { it.isNotBlank() }
            .joinToString("\n")

    // 每次新建：BySelector 的 text()、desc() 改它自己再返回自己
    private fun zeta(): BySelector = By.pkg(Zeta.PKG)

    private fun camera(): BySelector = By.pkg(CAMERA)

    /** 缩小图做好之前输入栏里先是带文件名的小标签（名字是文字），做好了才是缩略图（名字是读屏说明）。 */
    private fun thumbnail(): BySelector = zeta().desc(Pattern.compile("^IMG_[0-9_]+\\.jpg$"))

    @Test
    fun systemCameraPhotoLandsInComposer() {
        // 以前的测试留下的先清掉，下面按「有没有」判断
        Device.sh(
            """
            for f in $files/*/IMG_*.jpg; do [ -f "${'$'}f" ] && rm -rf "${'$'}{f%/*}"; done
            rm -rf ${Zeta.DATA}/cache/camera
            true
            """
                .trimIndent(),
        )
        // 不要求刚冷启动，也不另开新对话：照片进哪个对话的输入栏都一样。不点顶栏：别的应用的横幅通知会盖住顶栏，点上去会点开横幅
        Zeta.launch()
        Zeta.composer()
        assertFalse("开始时输入栏里已经有照片（上个测试留下的）", Device.ui.hasObject(thumbnail()))

        waitFor("输入栏的 + 号", 10_000) { Device.ui.findObject(zeta().desc("添加附件")) }.tap("+ 号")
        waitFor("附件菜单里的「拍照」", 5_000) { Device.ui.findObject(zeta().text("拍照")) }.tap("拍照")
        val shutter =
            waitFor("点了「拍照」相机打开（快门）", 20_000) {
                Device.ui.findObject(camera().desc("快门"))?.visibleCenter
            }
        // 快门露出来时相机还可能没准备好，头一两下点按会丢：点到出现确认这一步为止。按记下的位置点，不每次重找：
        // 模拟器忙时相机的主线程顾不上回读屏查询，一次查找要等好几秒、还常常什么都找不到
        waitUntil("按了快门到确认这一步（完成）", 24_000, pollMs = 0) {
            Device.sh("input tap ${shutter.x} ${shutter.y}")
            within("相机的「完成」", 3_000) { Device.ui.hasObject(camera().desc("完成")) }
        }
        Device.ui.findObject(camera().desc("完成")).tap("相机的完成")

        waitUntil("回到聊天页后输入栏里出现照片的缩略图", 20_000) { Device.ui.hasObject(thumbnail()) }
        waitUntil("照片复制进 Debian（$files/<目录>/IMG_*.jpg）", 15_000) { copies().isNotEmpty() }

        // 收尾：把照片从输入栏拿掉，不留在草稿里（移除时 Zeta 也删掉 Debian 里那份）
        waitUntil("输入栏里的照片移掉", 10_000, pollMs = 0) {
            val remove = Device.ui.findObject(zeta().desc("移除")) ?: return@waitUntil true
            remove.tap("移除")
            within("点了移除后照片不在输入栏", 2_000) { !Device.ui.hasObject(thumbnail()) }
        }
    }

    private companion object {
        const val CAMERA = "com.android.camera2"
    }
}
