package com.dzshzx.zeta.devicetest

import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.tap
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import org.json.JSONArray
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 直连远程主机用 Android 密钥库里的导入私钥（不依赖手机 Debian）：
 * 1. 在远端测试主机临时生成一把 Ed25519 私钥，远端 `authorized_keys` 仅放行这把公钥（移除 Zeta 自带密钥），重启临时 `sshd`；
 * 2. 把私钥放到模拟器下载目录，打开「SSH 密钥」页经「从文件导入」导入，核对应用私有目录 `files/ssh_keys/<编号>.enc` 已用 AndroidKeyStore
 *    加密落盘（不含明文 `PRIVATE KEY`）；
 * 3. 删除模拟器上的明文私钥，配置直连远程主机指向该导入密钥并冷启动，发消息答完一轮，且测试版进程树下没有外部 `ssh` 子进程。
 */
@ColdStart
class RemoteDirectTest {
    @get:Rule val zeta = ZetaRule()

    private val keyStoreDir = "${Zeta.DATA}/files/ssh_keys"
    private val remoteKeyBase: String
        get() = "${RemoteHost.home}/.ssh/$KEY"

    private val remoteMark: String
        get() = "${RemoteHost.home}/.cache/zeta-dev/remote-direct.mark"

    @Test
    fun importedKeyConnectsDirectly() {
        FakeClaude.play(
            turn("假 Claude · 远程第一轮", Step.text("远程主机上的假 Claude 答第一轮。")),
        )
        try {
            prepareImportedKey()
            val keyId = importKeyFromFile()
            connectWithImportedKey(keyId)
        } finally {
            RemoteHost.dropConnections()
            cleanup()
        }
    }

    private fun prepareImportedKey() {
        RemoteHost.preflight()
        RemoteHost.backupAuthorizedKeys()
        Device.sh("rm -rf $keyStoreDir $DOWNLOAD_KEY")
        val keyQ = Device.q(remoteKeyBase)
        val authQ = Device.q("${RemoteHost.home}/.ssh/authorized_keys")
        RemoteHost.sh(
            """
            set -e
            rm -f $keyQ $keyQ.pub
            ssh-keygen -q -t ed25519 -N '' -f $keyQ -C zeta-e2e-imported
            cat $keyQ.pub > $authQ
            chmod 600 $authQ
            """
                .trimIndent(),
        )
        val pem = RemoteHost.readFile(remoteKeyBase)
        Device.writeFile(DOWNLOAD_KEY, pem, mode = "644")
        Device.run(
            "am broadcast -a android.intent.action.MEDIA_SCANNER_SCAN_FILE -d file://$DOWNLOAD_KEY >/dev/null",
        )
        RemoteHost.restartSshd()
    }

    private fun importKeyFromFile(): String {
        Zeta.coldStart()
        Zeta.launch(Zeta.EXTRA_SETTINGS_PAGE to "SshKeys")
        waitFor("SSH 密钥页的「从文件导入」", 15_000) { Device.ui.findObject(text("从文件导入")) }.tap("从文件导入")
        waitFor("系统文件选择器里的 $KEY", 15_000) {
                Device.ui.findObject(By.text(KEY)) ?: Device.ui.findObject(By.textContains(KEY))
            }
            .tap(KEY)

        val keyId =
            waitFor("密钥导入完成（files/ssh_keys/index.json 出现 k- 编号）", 20_000, 300) {
                val raw = Device.run("cat $keyStoreDir/index.json 2>/dev/null").out.trim()
                if (raw.isEmpty()) return@waitFor null
                runCatching {
                    val arr = JSONArray(raw)
                    (0 until arr.length())
                        .map { arr.getJSONObject(it).optString("id") }
                        .firstOrNull { it.startsWith("k-") }
                }
                    .getOrNull()
            }
        val enc = "$keyStoreDir/$keyId.enc"
        assertTrue("密钥库密文文件不存在或是空的：$enc", Device.run("[ -s $enc ]").ok)
        assertFalse("$enc 里是明文私钥，没经密钥库加密", Device.run("grep -q 'PRIVATE KEY' $enc").ok)
        return keyId
    }

    private fun connectWithImportedKey(keyId: String) {
        Device.sh("rm -f $DOWNLOAD_KEY")
        RemoteHost.sh("rm -f ${Device.q(remoteKeyBase)} ${Device.q("$remoteKeyBase.pub")}")
        RemoteHost.touchMark(remoteMark)
        RemoteHost.use(HOST_ID, HOST_NAME, key = keyId)
        Zeta.coldStart()

        Zeta.send("imported-1")
        val result = FakeLog(since = remoteMark).awaitResult(1, 40_000)
        val ssh = RemoteHost.appSshPids()
        assertTrue("直连模式下测试版底下不应有外部 ssh 子进程：$ssh", ssh.isEmpty())
        assertFalse("用导入密钥直连不该出错：$result", result.getBoolean("is_error"))
        assertTrue("用导入密钥直连的回答不对：$result", result.optString("result").contains("第一轮"))
    }

    private fun text(label: String): BySelector = By.pkg(Zeta.PKG).text(label)

    private fun cleanup() {
        RemoteHost.restoreAuthorizedKeys()
        if (RemoteHost.configured) {
            RemoteHost.run(
                "rm -f ${Device.q(remoteMark)} ${Device.q(remoteKeyBase)} ${Device.q("$remoteKeyBase.pub")}",
            )
        }
        Device.run("rm -f $DOWNLOAD_KEY && rm -rf $keyStoreDir")
    }

    private companion object {
        const val HOST_ID = "r-e2edirect"
        const val HOST_NAME = "直连密钥测试"
        const val KEY = "zeta_e2e_ed25519"
        const val DOWNLOAD_KEY = "/sdcard/Download/$KEY"
    }
}
