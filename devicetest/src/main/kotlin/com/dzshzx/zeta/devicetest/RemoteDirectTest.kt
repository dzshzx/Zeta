package com.dzshzx.zeta.devicetest

import android.graphics.Rect
import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import androidx.test.uiautomator.UiObject2
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.HubPrefs
import com.dzshzx.zeta.devicetest.kit.LoopbackHost
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaPrefs
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.tap
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.json.JSONArray
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 直连远程主机用 Android 密钥库里的私钥（只留手机系统这一段）：
 * 1. 主机页把经 Debian 连的主机改成 Zeta 直连：从 Debian 的 ~/.ssh/config 探通，把命中的 Debian 私钥用 AndroidKeyStore
 *    加密存进应用私有目录（files/ssh_keys/<编号>.enc，里面不是明文私钥），设备清单记下这把密钥；
 * 2. 删掉 Debian 里的原私钥、让测试版找不到 Debian（rootfs 指向不存在的目录），冷启动后 zeta-hub 经应用解密这把密钥直连、答完一轮，测试版底下没有 ssh
 *    进程（连接在应用里，不经 Debian 的 OpenSSH）。
 *
 * 远程主机是设备自己的 Debian（[LoopbackHost]）。测试在 Debian 里临时生成一把私钥，Linux 用户自己的 authorized_keys 里去掉测试版自带的公钥、
 * 只放行这把，结束时 authorized_keys 和 ~/.ssh/config 换回原样、删掉临时私钥和导入的密文。
 *
 * 由单元测试管的：直连断线重连后接回同一个托管进程、第二轮答完（Go 的 hub/remote_e2e_linux_test.go 的
 * TestDirectReconnectKeepsHostedProcess）；
 * 迁移时指纹不符弹「主机指纹与记录不符」、设备清单不动，探通后设置页把直连、地址、主机公钥、密钥写进中枢的设备清单（Robolectric 的 DebianDirectSwitchTest）；从
 * ~/.ssh/config 解析、known_hosts 核对、成功后才存私钥（DebianDirectMigrationTest）。
 */
@ColdStart
class RemoteDirectTest {
    @get:Rule val zeta = ZetaRule()

    private val sshDir = "${Zeta.home}/.ssh"
    private val keyStoreDir = "${Zeta.DATA}/files/ssh_keys"

    @Test
    fun importedKeyConnectsWithoutDebian() {
        FakeClaude.play(
            turn("假 Claude · 远程第一轮", Step.text("远程主机上的假 Claude 答第一轮。")),
        )
        LoopbackHost.ensureSshd()
        try {
            prepareDebianKey()
            val migrated = migrateToDirect()
            connectWithImportedKey(migrated)
        } finally {
            // 先结束测试版，再删它存的密文
            LoopbackHost.dropConnections()
            restoreSsh()
        }
    }

    /** 在 Debian 里生成临时测试私钥，~/.ssh/config 里加一台指向回环 sshd 的主机，known_hosts 记着 sshd 真的主机公钥。 */
    private fun prepareDebianKey() {
        // 上次超时中断留下备份目录时先恢复原始配置，避免二次备份覆盖原始 authorized_keys
        if (Device.run("[ -d $BACKUP ]").ok) restoreSsh()
        val hostKey =
            Device.run("cut -d' ' -f2 ${Zeta.ROOTFS}/etc/ssh/ssh_host_ed25519_key.pub").out.trim()
        assertTrue("读不到 sshd 的 Ed25519 主机密钥", hostKey.isNotEmpty())
        Device.sh(
            """
            rm -rf $BACKUP $keyStoreDir && mkdir -p $BACKUP
            [ -f $sshDir/config ] && cp -a $sshDir/config $BACKUP/config || true
            [ -f $sshDir/authorized_keys ] && cp -a $sshDir/authorized_keys $BACKUP/authorized_keys || true
            """
                .trimIndent(),
        )
        // authorized_keys 去掉测试版自带的公钥、只放行这把临时私钥：直连能通只能是用了导入的那把
        val zetaPub = Device.run("cat ${Zeta.DATA}/files/zeta_ssh.pub 2>/dev/null").out.trim()
        val user = Zeta.linuxUser
        LoopbackHost.debian(
            """
            set -e
            mkdir -p ~/.ssh && chmod 700 ~/.ssh
            rm -f ~/.ssh/$KEY ~/.ssh/$KEY.pub ~/.ssh/$KNOWN
            ssh-keygen -q -t ed25519 -N '' -f ~/.ssh/$KEY -C zeta-e2e-imported
            printf '[127.0.0.1]:8022 ssh-ed25519 %s\n' '$hostKey' > ~/.ssh/$KNOWN
            chmod 600 ~/.ssh/$KNOWN
            touch ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys
            grep -vxF '${zetaPub.ifEmpty { "no-test-key" }}' ~/.ssh/authorized_keys > ~/.ssh/authorized_keys.new || true
            cat ~/.ssh/$KEY.pub >> ~/.ssh/authorized_keys.new
            cat ~/.ssh/authorized_keys.new > ~/.ssh/authorized_keys
            rm -f ~/.ssh/authorized_keys.new
            {
              printf 'Host $ALIAS\n    HostName 127.0.0.1\n    Port 8022\n    User %s\n' '$user'
              printf '    IdentityFile ~/.ssh/$KEY\n    UserKnownHostsFile ~/.ssh/$KNOWN\n\n'
              [ -f ~/.ssh/config ] && cat ~/.ssh/config || true
            } > ~/.ssh/config.new
            mv ~/.ssh/config.new ~/.ssh/config
            chmod 600 ~/.ssh/config
            """
                .trimIndent(),
        )
        LoopbackHost.restartSshd()
    }

    /** 在主机页把「迁移测试」的连接方式改成 Zeta 直连，等设备清单里它变成直连，核对导入的密钥是密钥库加密过的密文。返回迁移后的设备清单。 */
    private fun migrateToDirect(): String {
        HubPrefs.set(
            "remoteHosts" to
                JSONArray()
                    .put(LoopbackHost.host(HOST_ID, HOST_NAME, ALIAS, via = "debian"))
                    .toString(),
            "backend" to "local",
        )
        openHostPage()
        scrollTo("连接方式").tap("连接方式")
        waitFor("连接方式菜单里的「Zeta 直连」", 5_000) { Device.ui.findObject(text("Zeta 直连")) }.tap("Zeta 直连")

        val migrated =
            waitFor("Debian → 直连迁移完成（设备清单里这台的 via 变成 direct）", 30_000, 500) {
                (HubPrefs.get("remoteHosts") as? String)?.takeIf {
                    JSONArray(it).optJSONObject(0)?.optString("via") == "direct"
                }
            }
        val key = JSONArray(migrated).getJSONObject(0).optString("key")
        assertTrue("迁移后没记下导入密钥的编号：$migrated", key.startsWith("k-"))
        val enc = "$keyStoreDir/$key.enc"
        assertTrue("密钥库密文文件不存在或是空的：$enc", Device.run("[ -s $enc ]").ok)
        // 存的是 AndroidKeyStore 加密过的密文：里面没有 OpenSSH 私钥的明文标记
        assertFalse("$enc 里是明文私钥，没经密钥库加密", Device.run("grep -q 'PRIVATE KEY' $enc").ok)
        return migrated
    }

    /** 直接打开「迁移测试」的主机页（设置页认的主机深链 SETTINGS_HOST）。 */
    private fun openHostPage() {
        Zeta.launch(Zeta.EXTRA_SETTINGS_HOST to HOST_ID)
        shown("新对话默认工具", "添加远程设备", "「$HOST_NAME」的主机页")
    }

    /** 读得到 [present]、读不到 [absent]：新页面滑进来盖住了旧页面（滑入动画没放完时旧页面的控件还读得到，这时点下去可能落在旧页面上）。 */
    private fun shown(present: String, absent: String?, what: String) {
        waitUntil(what, 15_000) {
            Device.ui.hasObject(text(present)) &&
                (absent == null || !Device.ui.hasObject(text(absent)))
        }
    }

    /**
     * 在主机页上往下滑到读得到 [label]，等它停稳再交出去点。滑用 `input swipe`：UiDevice.swipe 每一步都同步注入、等滚动动画， 量到一次滑要 3 到 6
     * 秒；`input swipe` 不等，列表甩出去的惯性由后面的「停稳」等掉。
     */
    private fun scrollTo(label: String): UiObject2 {
        waitUntil("主机页上的「$label」", 15_000, 0) {
            Device.ui.hasObject(text(label)) ||
                run {
                    Device.sh("input swipe 600 2300 600 700 300")
                    false
                }
        }
        var last: Rect? = null
        return waitFor("主机页上的「$label」停稳", 5_000) {
            val target = Device.ui.findObject(text(label))
            val bounds = target?.visibleBounds
            target.takeIf { bounds != null && bounds == last }.also { last = bounds }
        }
    }

    // 每次新建：BySelector 的 text() 会改它自己
    private fun text(label: String): BySelector = By.pkg(Zeta.PKG).text(label)

    /** 删掉 Debian 里的原私钥、让测试版找不到 Debian，冷启动后用导入的密钥直连答完一轮，测试版底下没有 ssh 进程。 */
    private fun connectWithImportedKey(migrated: String) {
        LoopbackHost.debian("rm -f ~/.ssh/$KEY ~/.ssh/$KEY.pub")
        Device.sh("touch $MARK")
        HubPrefs.set("remoteHosts" to migrated, "backend" to HOST_ID)
        ZetaPrefs.set("rootfs" to "/data/local/zeta/no-debian-for-this-test")
        Zeta.coldStart()

        Zeta.send("imported-1")
        val result = FakeLog(since = MARK).awaitResult(1, 40_000)
        val ssh = LoopbackHost.appSshPids()
        assertTrue("测试版底下有 ssh 进程 $ssh：走的是 Debian 的 OpenSSH，不是直连", ssh.isEmpty())
        assertTrue("用导入密钥直连的回答不对：$result", result.optString("result").contains("第一轮"))
    }

    /** 换回 ~/.ssh/config 和 authorized_keys，删掉临时私钥、known_hosts 和导入的密文。 */
    private fun restoreSsh() {
        Device.run(
            """
            rm -f $MARK
            if [ -d $BACKUP ]; then
              if [ -f $BACKUP/config ]; then cat $BACKUP/config > $sshDir/config; else rm -f $sshDir/config; fi
              if [ -f $BACKUP/authorized_keys ]; then cat $BACKUP/authorized_keys > $sshDir/authorized_keys; fi
              rm -rf $BACKUP
            fi
            rm -f $sshDir/$KEY $sshDir/$KEY.pub $sshDir/$KNOWN
            rm -rf $keyStoreDir
            """
                .trimIndent(),
        )
    }

    private companion object {
        const val HOST_ID = "r-e2emigrate"
        const val HOST_NAME = "迁移测试"
        const val ALIAS = "zeta-e2e-loopback"
        const val KEY = "zeta_e2e_ed25519"
        const val KNOWN = "zeta_e2e_kh"
        const val BACKUP = "/data/local/tmp/zeta-rd-ssh-bak"
        const val MARK = "/data/local/tmp/zeta-remote-direct.mark"
    }
}
