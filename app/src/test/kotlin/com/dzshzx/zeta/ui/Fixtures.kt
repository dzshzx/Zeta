package com.dzshzx.zeta.ui

import android.app.Application
import androidx.compose.runtime.MutableState
import com.dzshzx.zeta.core.AccountStatus
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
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
 * 项）在图上显示成查不到，不会碰到开发机自己的 su。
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

    /** 一台经手机 Debian 连的远程主机。 */
    val workstation =
        RemoteHost("r-00000001", "工作站", "dev-box", "/home/user", "/home/user/workspace")

    /** 中枢 `claudecfg.models` 返回的模型清单样例：别名、完整 ID 与它的可读名，每个都能选全部几档思考强度。 */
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

    /** 中枢 `composer.model` 推送的聊天页模型菜单样例。 */
    val composerModelMenu: ComposerModelMenu by lazy {
        ComposerModelMenu(
            available = true,
            canOpen = true,
            harness = true,
            inUse = "Opus 5.5",
            inUseDefault = true,
            latest =
                listOf(
                    ComposerModelChoice("opus", "Opus 5.5"),
                    ComposerModelChoice("fable", "Fable 5.2"),
                    ComposerModelChoice("sonnet", "Sonnet 5.5"),
                    ComposerModelChoice("haiku", "Haiku 5.5"),
                ),
        )
    }

    /** Zeta 直连用的密钥：单元测试里没有 Android Keystore，换成内存里的。 */
    val sshKey: SshKey by lazy { fixedSshKey(RFC8032_TEST1, "zeta@shots") }

    /** 远程主机的主机公钥。 */
    val hostKey: SshKey by lazy { fixedSshKey(RFC8032_TEST2) }

    /**
     * 用固定的一对 Ed25519 私钥、公钥（各 32 字节，十六进制写在 [pair] 里，取自 RFC 8032 第 7.1 节的测试向量）做密钥：
     * 每次运行都是同一把，图上的公钥和指纹不变。
     */
    private fun fixedSshKey(pair: Pair<String, String>, comment: String = "zeta-test"): SshKey {
        val factory = KeyFactory.getInstance("Ed25519")
        val private = factory.generatePrivate(PKCS8EncodedKeySpec(PKCS8_PREFIX + hex(pair.first)))
        val public = factory.generatePublic(X509EncodedKeySpec(SPKI_PREFIX + hex(pair.second)))
        return SshKey(private, public, comment)
    }

    private fun hex(text: String) = text.chunked(2).map { it.toInt(16).toByte() }.toByteArray()

    private val PKCS8_PREFIX = hex("302e020100300506032b657004220420")
    private val SPKI_PREFIX = hex("302a300506032b6570032100")
    private val RFC8032_TEST1 =
        "9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60" to
            "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a"
    private val RFC8032_TEST2 =
        "4ccd089b28ff96da9db6c346ec114e0f5b8a319f35aba624da8cf6ed4fb8a6fb" to
            "3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c"

    /** 系统设置里的设备名（Robolectric 里没有，图上手机就叫型号「robolectric」）：写成真机上的样子。 */
    private fun nameThePhone(app: Application) {
        android.provider.Settings.Global.putString(
            app.contentResolver,
            android.provider.Settings.Global.DEVICE_NAME,
            "Xiaomi 17",
        )
    }

    /**
     * 一个环境已就绪、账号已登录的 [ZetaRuntime]，默认登记成进程级实例。传入 [transport] 时挂载统一中枢桥接并走内存传输；默认不挂桥接，避免静态测试触发后台调用。
     */
    internal fun readyRuntime(
        app: Application,
        transport: InMemoryHubTransport? = null,
        registerProcess: Boolean = true,
        syncInitialSnapshot: Boolean = true,
    ): ZetaRuntime {
        nameThePhone(app)
        Settings.of(app).env = env
        val runtime =
            testRuntime(
                app = app,
                transport = transport ?: InMemoryHubTransport(),
                attachHubBridge = transport != null,
                syncInitialSnapshot = syncInitialSnapshot,
                keyFactory = { sshKey },
                keyStore = MemorySshKeyStore(),
                registerProcess = registerProcess,
            )
        runtime.platform.environment.setup = SetupState.Ready
        runtime.platform.environment.setAccount(
            Harnesses.CLAUDE,
            AccountStatus(loggedIn = true, email = "shots@example.invalid", plan = null),
        )
        return runtime
    }

    /** 手机上没有 Debian 环境的 [ZetaRuntime]（[state] 是检查的结果），默认登记成进程级实例。 */
    internal fun bareRuntime(
        app: Application,
        state: SetupState = SetupState.NoEnvironment,
        transport: InMemoryHubTransport? = null,
        registerProcess: Boolean = true,
        syncInitialSnapshot: Boolean = true,
    ): ZetaRuntime {
        nameThePhone(app)
        Settings.of(app).env = null
        val runtime =
            testRuntime(
                app = app,
                transport = transport ?: InMemoryHubTransport(),
                attachHubBridge = transport != null,
                syncInitialSnapshot = syncInitialSnapshot,
                keyFactory = { sshKey },
                keyStore = MemorySshKeyStore(),
                registerProcess = registerProcess,
            )
        runtime.platform.environment.setup = state
        return runtime
    }

    /** 把当前对话换成这些聊天内容（标题 [title]）。 */
    fun ZetaRuntime.showChat(title: String, items: List<ChatItem>) {
        conversations.current.core { it.copy(title = title) }
        conversations.current.coreItems(items)
    }

    /**
     * 改 setter 是 private 的属性：`var x by mutableStateOf(...)` 写它背后的 MutableState，普通字段直接写。
     * 属性改名后这里会报找不到字段，照新名字改测试即可。
     */
    fun Any.force(property: String, value: Any?) {
        val types = generateSequence<Class<*>>(javaClass) { it.superclass }
        types
            .firstNotNullOfOrNull { type ->
                type.declaredFields.firstOrNull { it.name == "$property\$delegate" }
            }
            ?.let { field ->
                field.isAccessible = true
                @Suppress("UNCHECKED_CAST")
                (field.get(this) as MutableState<Any?>).value = value
                return
            }
        val field =
            types.firstNotNullOfOrNull { type ->
                type.declaredFields.firstOrNull { it.name == property }
            } ?: error("${javaClass.simpleName} 没有属性 $property")
        field.isAccessible = true
        field.set(this, value)
    }
}
