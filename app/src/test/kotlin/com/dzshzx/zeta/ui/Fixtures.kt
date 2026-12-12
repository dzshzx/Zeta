package com.dzshzx.zeta.ui

import android.app.Application
import com.dzshzx.zeta.core.AccountStatus
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.coreItems
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.testRuntime
import java.security.KeyFactory
import java.security.spec.PKCS8EncodedKeySpec
import java.security.spec.X509EncodedKeySpec

/**
 * Compose 界面测试用的假数据。界面读的是真的 [ZetaRuntime] 独立模块：先把设置写成“环境已装好”的样子再建 runtime， 只有 root
 * 才查得到的状态（环境就绪、账号已登录）和对话内容直接摆进去，不起 Claude 与 `zeta-hub` 子进程。
 *
 * 单元测试的 PATH 里有一个总是失败的 `su`（app/src/test/no-root），所以界面里要经 root 查的东西 （共享文件夹的子目录、权限健康里的 root
 * 项）在界面上显示成查不到，不会碰到开发机自己的 su。
 */
object Fixtures {
    val env =
        LinuxEnvConfig(
            rootfs = "/data/local/zeta/debian/rootfs",
            user = "dzshzx",
            uid = 5000,
            gid = 5000,
            home = "/home/dzshzx",
            defaultCwd = "/workspace/claude",
        )

    val workstation =
        RemoteHost("r-00000001", "工作站", "dev-box", "/home/user", "/home/user/workspace")

    val modelChoices: HubModelChoices by lazy {
        val all = EffortLevels.map { it.first }
        HubModelChoices(
            source = HubModelChoices.SOURCE_HARNESS,
            models =
                listOf(
                    HubModelChoice(
                        "opus",
                        "Opus",
                        "claude-opus-5-5",
                        "Opus 5.5",
                        effortLevels = all,
                    ),
                    HubModelChoice(
                        "fable",
                        "Fable",
                        "claude-fable-5-2",
                        "Fable 5.2",
                        effortLevels = all,
                    ),
                    HubModelChoice(
                        "sonnet",
                        "Sonnet",
                        "claude-sonnet-5-5",
                        "Sonnet 5.5",
                        effortLevels = all,
                    ),
                    HubModelChoice(
                        "haiku",
                        "Haiku",
                        "claude-haiku-5-5",
                        "Haiku 5.5",
                        effortLevels = all,
                    ),
                ),
        )
    }

    /** Zeta 直连用的密钥：单元测试里没有 Android Keystore，换成内存里的。 */
    val sshKey: SshKey by lazy { fixedSshKey(RFC8032_TEST1) }

    /**
     * 用固定的一对 Ed25519 私钥、公钥（各 32 字节，十六进制写在 [pair] 里，取自 RFC 8032 第 7.1 节的测试向量）做密钥：
     * 每次运行都是同一把，界面上的公钥和指纹不变。
     */
    private fun fixedSshKey(pair: Pair<String, String>): SshKey {
        val factory = KeyFactory.getInstance("Ed25519")
        val private = factory.generatePrivate(PKCS8EncodedKeySpec(PKCS8_PREFIX + hex(pair.first)))
        val public = factory.generatePublic(X509EncodedKeySpec(SPKI_PREFIX + hex(pair.second)))
        return SshKey(private, public, "zeta-test")
    }

    private fun hex(text: String) = text.chunked(2).map { it.toInt(16).toByte() }.toByteArray()

    private val PKCS8_PREFIX = hex("302e020100300506032b657004220420")
    private val SPKI_PREFIX = hex("302a300506032b6570032100")
    private val RFC8032_TEST1 =
        "9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60" to
            "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a"

    /** 系统设置里的设备名（Robolectric 里没有，界面上手机会叫型号「robolectric」）：写成真机上的样子。 */
    private fun nameThePhone(app: Application) {
        android.provider.Settings.Global.putString(
            app.contentResolver,
            android.provider.Settings.Global.DEVICE_NAME,
            "Xiaomi 17",
        )
    }

    private fun createRuntime(
        app: Application,
        envConfig: LinuxEnvConfig?,
        setup: SetupState,
        transport: InMemoryHubTransport?,
        syncInitialSnapshot: Boolean,
    ): ZetaRuntime {
        nameThePhone(app)
        Settings.of(app).env = envConfig
        val runtime =
            testRuntime(
                app = app,
                transport = transport ?: InMemoryHubTransport(),
                attachHubBridge = transport != null,
                syncInitialSnapshot = syncInitialSnapshot,
                keyFactory = { sshKey },
                keyStore = MemorySshKeyStore(),
                registerProcess = true,
            )
        runtime.platform.environment.setup = setup
        return runtime
    }

    internal fun readyRuntime(
        app: Application,
        transport: InMemoryHubTransport? = null,
        syncInitialSnapshot: Boolean = true,
    ): ZetaRuntime =
        createRuntime(
                app = app,
                envConfig = env,
                setup = SetupState.Ready,
                transport = transport,
                syncInitialSnapshot = syncInitialSnapshot,
            )
            .apply {
                platform.environment.setAccount(
                    Harnesses.CLAUDE,
                    AccountStatus(loggedIn = true, email = "ui@example.invalid", plan = null),
                )
            }

    internal fun bareRuntime(
        app: Application,
        state: SetupState = SetupState.NoEnvironment,
    ): ZetaRuntime =
        createRuntime(
            app = app,
            envConfig = null,
            setup = state,
            transport = null,
            syncInitialSnapshot = true,
        )

    fun ZetaRuntime.showChat(title: String, items: List<ChatItem>) {
        conversations.current.core { it.copy(title = title) }
        conversations.current.coreItems(items)
    }
}
