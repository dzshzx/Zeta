package com.dzshzx.zeta.devicetest

import androidx.test.uiautomator.By
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaAccessibility
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.waitUntil
import com.dzshzx.zeta.devicetest.kit.within
import java.util.UUID
import java.util.regex.Pattern
import org.junit.Assert.assertEquals
import org.junit.Assert.fail
import org.junit.Rule
import org.junit.Test

/**
 * 升级测试（只留手机系统这一段）：装上一个正式版、打开它，再覆盖安装当前构建，核对覆盖安装保住了应用的数据目录（测试前放进 files 的一个记号文件还在、所有者不变）、
 * uid、通知权限、默认数字助理和无障碍里的测试版，当前构建能打开。
 *
 * 上一个正式版：模拟器上只有测试版，所以是当前提交之前最近一个 vX.Y.Z tag 的代码按测试版构建的包。tools/devicetest 跑到这个测试时先经 tools/tag-apk
 * 准备好（ZETA_UPGRADE_FROM=vX.Y.Z 指定别的 tag），推到设备上，经参数 upgradeFromApk、upgradeFrom
 * 传进来；当前构建是测试开头从设备上装着的那份 拷出来的。测试包自己给自己插桩，换装测试版不会结束测试进程。
 *
 * 由单元测试管的：上一个正式版存下的五类数据（设备清单、设置、置顶、草稿、常用指令）和 Android 自己的设置现在的代码读不读得出，由固定样例
 * hub/settings/testdata/upgrade-v0.7.35 测：Go 的 TestReadsDataFromPreviousRelease（hub/settings）、
 * TestReadsPinsFromPreviousRelease（helper），Robolectric 的 UpgradeFixtureTest。
 *
 * 不破坏环境：测试前把测试版的 shared_prefs、files/hub、files/drafts 挪到 /data/local/tmp 下（同一个分区里改名，所有者和 SELinux
 * 标签不变），旧版本起来时读不到、 改不了它们，测完挪回原样。不卸载、不 pm clear：uid 不变，root 授权和密钥库里 Zeta 的 ssh
 * 密钥都还在。测试开头只把测试版追加进无障碍启用列表（升级前开着无障碍的 用户）；换装旧版本时系统会把它从启用列表里拿掉，装上旧版本后、收尾时都只把它这一项追加回去。前后各记一次
 * uid、通知权限、默认数字助理、无障碍，收尾后和测试前不同就算失败。 上次中途被打断留下的备份，开头先挪回去。
 *
 * 读界面用 UiAutomator，不经测试版自己的无障碍服务：换装后它要等系统重新绑上，读控件不该等它。
 */
// 要停着挪开数据、换装旧版本，规则先打开测试版是白开
@ColdStart
class UpgradeTest {
    @get:Rule val zeta = ZetaRule(timeoutSec = 240)

    private val from = Device.arg("upgradeFrom") ?: "上一个正式版"

    @Test
    fun overInstallKeepsDataAndSystemState() {
        val oldApk =
            Device.arg("upgradeFromApk")
                ?: throw AssertionError(
                    "没有上一个正式版的包：用 tools/devicetest 跑（它经 tools/tag-apk 准备好、推到设备上）",
                )
        restoreBackup()
        Zeta.forceStop()
        ZetaAccessibility.enable()
        val before = envState()
        Device.sh("cp $(pm path ${Zeta.PKG} | sed -n 's/^package://p' | head -n 1) $CURRENT_APK")
        val current = sha256(CURRENT_APK)
        try {
            upgrade(oldApk, before, current)
        } finally {
            cleanUp(before, current)
        }
    }

    private fun upgrade(oldApk: String, before: String, current: String) {
        moveDataAway()
        val mark = UUID.randomUUID().toString()
        // 以测试版自己的身份写：所有者和 SELinux 标签就是应用自己写出来的样子
        Device.sh("run-as ${Zeta.PKG} sh -c 'echo $mark > $MARK_FILE'")
        val owner = Device.sh("stat -c %u:%g ${Zeta.DATA}/$MARK_FILE").trim()

        install(oldApk)
        assertEquals("装上的不是 $from（${installedVersion()}）", sha256(oldApk), installedSha())
        // 换装旧版本（降级）时系统拿掉了无障碍里的测试版：照用户升级前的样子开着
        ZetaAccessibility.enable()
        Zeta.launch()
        waitUntil("$from 打开后有界面", 40_000) { Device.ui.hasObject(anyText()) }

        install(CURRENT_APK)
        assertEquals("覆盖安装后装上的不是当前构建（${installedVersion()}）", current, installedSha())
        val problems = mutableListOf<String>()
        val upgraded = envState()
        if (upgraded != before) problems += "uid、权限、助理或无障碍和升级前不一样：升级前 $before，升级后 $upgraded"
        val got = Device.run("cat ${Zeta.DATA}/$MARK_FILE").out.trim()
        val ownerAfter = Device.run("stat -c %u:%g ${Zeta.DATA}/$MARK_FILE").out.trim()
        if (got != mark || ownerAfter != owner)
            problems += "数据目录里的记号文件不对：内容「$got」、所有者 $ownerAfter（原来 $owner）"
        Zeta.launch()
        if (!within("覆盖安装后当前构建有界面", 40_000) { Device.ui.hasObject(anyText()) })
            problems += "覆盖安装后当前构建打开一直没有界面"
        if (problems.isNotEmpty()) fail("从 $from 覆盖安装到当前构建没保住系统状态：\n" + problems.joinToString("\n"))
    }

    /** 装回当前构建、删记号、挪回数据、追加回无障碍，再核对环境和测试前一样。 */
    private fun cleanUp(before: String, current: String) {
        if (installedSha() != current) install(CURRENT_APK)
        Device.sh("rm -f ${Zeta.DATA}/$MARK_FILE $CURRENT_APK")
        restoreBackup()
        ZetaAccessibility.enable()
        val after = envState()
        assertEquals("收尾后环境和测试前不一样", before, after)
    }

    // 每次新建：BySelector 会改自己
    private fun anyText() = By.pkg(Zeta.PKG).text(Pattern.compile("(?s).+"))

    /** 测试版停着时（同一条命令里先停）挪开 shared_prefs、files/hub、files/drafts。 */
    private fun moveDataAway() {
        val d = Zeta.DATA
        Device.sh(
            """
            am force-stop ${Zeta.PKG}
            rm -rf $BACKUP && mkdir -p $BACKUP/files
            for p in $PARTS; do [ -e $d/${'$'}p ] && mv $d/${'$'}p $BACKUP/${'$'}p; done
            am force-stop ${Zeta.PKG}
            true
            """
                .trimIndent(),
        )
    }

    /** 有备份时：测试版停着时删掉别的版本写的三处，把备份挪回去。 */
    private fun restoreBackup() {
        val d = Zeta.DATA
        Device.sh(
            """
            [ -d $BACKUP ] || exit 0
            am force-stop ${Zeta.PKG}
            for p in $PARTS; do rm -rf $d/${'$'}p; [ -e $BACKUP/${'$'}p ] && mv $BACKUP/${'$'}p $d/${'$'}p; done
            am force-stop ${Zeta.PKG}
            rm -rf $BACKUP
            """
                .trimIndent(),
        )
    }

    /** 覆盖安装（可以比装着的旧），经标准输入把包交给 pm。 */
    private fun install(apk: String) {
        Device.sh("cat $apk | pm install -r -d -S $(stat -c %s $apk)", timeoutSec = 180)
    }

    private fun sha256(path: String): String = Device.sh("sha256sum $path").substringBefore(' ')

    private fun installedSha(): String =
        Device.sh("sha256sum $(pm path ${Zeta.PKG} | sed -n 's/^package://p' | head -n 1)")
            .substringBefore(' ')

    private fun installedVersion(): String =
        Device.sh("dumpsys package ${Zeta.PKG} | grep -m1 versionName=").trim()

    /** 覆盖安装不该改动的：测试版的 uid（root 授权按它认）、通知权限、默认数字助理、无障碍里有没有测试版。 */
    private fun envState(): String =
        Device.sh(
                """
                echo uid=${'$'}(stat -c %u ${Zeta.DATA})
                echo notify=${'$'}(dumpsys package ${Zeta.PKG} | grep -m1 'POST_NOTIFICATIONS: granted' | grep -o 'granted=[a-z]*')
                echo assistant=${'$'}(cmd role get-role-holders --user 0 android.app.role.ASSISTANT)
                case ${'$'}(settings get secure enabled_accessibility_services) in *${Zeta.PKG}/*) echo a11y=on ;; *) echo a11y=off ;; esac
                """
                    .trimIndent(),
            )
            .trim()
            .lines()
            .joinToString(" ")

    private companion object {
        const val BACKUP = "/data/local/tmp/zeta-upgrade-backup"
        const val PARTS = "shared_prefs files/hub files/drafts"
        const val MARK_FILE = "files/upgrade-mark"
        const val CURRENT_APK = "/data/local/tmp/zeta-devicetest-current.apk"
    }
}
