package com.dzshzx.zeta.ui.setup

import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.hasScrollToKeyAction
import androidx.compose.ui.test.isRoot
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToKey
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.hubBinary
import com.dzshzx.zeta.core.ssh.DebianDirectMigration.Outcome
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.settings.HostSettingsScreen
import java.io.File
import java.util.Collections
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 主机页把经 Debian 连的主机改成 Zeta 直连（从 Debian 的 ~/.ssh/config 迁移）：指纹和 known_hosts 里记的不符时弹「主机指纹与记录不符」，
 * 中枢存的设备清单（files/hub/zeta.json 的 remoteHosts）不动；探通以后设置页把结果交给中枢，设备清单里这台改成直连，记下解析出的地址、
 * 主机公钥和导入的私钥。中枢是真的 zeta-hub；单元测试里进不了 Debian，探测换成假的（[LocalDebianDirectProbe]）。 借截图测试的 Robolectric
 * 环境，不出图。
 */
class DebianDirectSwitchTest : ComposeUiTest() {
    private val keyStore = MemorySshKeyStore()
    private val runtime by lazy {
        ZetaRuntime(
            context = app,
            keyFactory = { SshKey.generate("zeta-switch-test") },
            keyStore = keyStore,
            startAndroidServices = false,
            hubProgram = ::hubBinary,
        )
    }

    @After
    fun tearDown() {
        runCatching { runtime.host.shutdown() }
    }

    /** 中枢存在 files/hub/zeta.json 里的设备清单。 */
    private fun storedHosts(): List<JsonObject> {
        val file = File(runtime.host.hubDir, "zeta.json")
        if (!file.exists()) return emptyList()
        val raw =
            Json.parseToJsonElement(file.readText()).jsonObject["remoteHosts"] ?: return emptyList()
        val list = raw.jsonObject["v"]?.jsonPrimitive?.content ?: return emptyList()
        return (Json.parseToJsonElement(list) as JsonArray).map { it.jsonObject }
    }

    private fun JsonObject.str(key: String): String? = this[key]?.jsonPrimitive?.content

    @Test
    fun mismatchStopsAndReadyWritesDirectHostIntoHub() {
        runtime.settings.env =
            LinuxEnvConfig(LinuxEnv.OWN_ROOTFS, "zeta", 1000, 1000, "/home/zeta", "/home/zeta")
        runtime.platform.environment.setup = SetupState.Ready
        assertTrue(runtime.host.zetaHub.start() > 0L)

        // 经 Debian 连的一台，地址是 ~/.ssh/config 里的别名
        val added =
            runtime.deviceSettings
                .addRemoteHost(
                    "zeta-e2e-loopback",
                    RemoteHost.Via.Debian,
                    RemoteHosts.Probe.Ok(home = "/home/zeta", claude = "", system = ""),
                )
                .getOrThrow()
                .also(runtime.deviceSettings::onRemoteHostAdded)
                .host
        val id = added.id
        // 探测后的接续跑在页面的协程作用域里，等它的结果用 awaitUi（推 Compose 时钟），见 ComposeUiTest.awaitUi
        awaitUi(20_000) { storedHosts().any { it.str("id") == id } }
        assertEquals("debian", storedHosts().single().str("via"))

        // 探通时用的是 Debian 里的私钥：迁移时导入进 Zeta 的密钥库
        val imported =
            keyStore.save(
                "id_box",
                "PEM",
                "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestKey",
                "SHA256:abcdefghijklmnop",
                "ssh-ed25519",
            )
        val hostKey = RemoteHosts.encodeKey(SshKey.generate("host").blob)
        val resolved = "zeta@127.0.0.1:8022"
        val outcomes =
            ArrayDeque(
                listOf(
                    Outcome.ConfirmTrust(
                        resolved,
                        hostKey,
                        mismatch = true,
                        knownFingerprints = listOf("SHA256:recorded"),
                    ),
                    Outcome.Ready(
                        resolved,
                        RemoteHosts.Probe.Ok(
                            home = "/home/zeta",
                            claude = "",
                            system = "",
                            hostKey = hostKey,
                            matchedKey = imported.id,
                        ),
                        keyId = imported.id,
                    ),
                ),
            )
        val probed = Collections.synchronizedList(mutableListOf<String>())
        compose.setContent {
            ProvideAppModules(
                runtime,
                LocalDebianDirectProbe provides
                    { _, _, target, _, _ ->
                        probed += target
                        outcomes.removeFirst()
                    },
            ) {
                ZetaTheme(windowBackdrop = false) {
                    HostSettingsScreen(
                        backend = id,
                        onBack = {},
                        onOpenLinux = {},
                        onShowChat = {},
                    )
                }
            }
        }

        fun chooseDirect() {
            settle()
            compose.onAllNodes(hasScrollToKeyAction()).onFirst().performScrollToKey("host")
            settle()
            compose.onNodeWithText(Strings.setupRemoteVia()).performClick()
            settle()
            compose.onNodeWithText(RemoteHost.Via.Direct.label).performClick()
        }

        // 1. 指纹不符：停下来问，设备清单不动
        chooseDirect()
        awaitMain(10_000) {
            compose
                .onAllNodesWithText(Strings.setupRemoteTrustMismatchTitle())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(listOf("zeta-e2e-loopback"), probed)
        assertEquals("debian", storedHosts().single().str("via"))
        assertEquals(RemoteHost.Via.Debian, runtime.deviceSettings.remoteHost(id)?.via)
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        settle()
        assertEquals("取消后不该接着探测", 1, probed.size)
        assertEquals("debian", storedHosts().single().str("via"))

        // 2. 再选一次直连，探通了：设备清单里这台改成直连
        chooseDirect()
        try {
            awaitUi(20_000) { storedHosts().singleOrNull()?.str("via") == "direct" }
        } catch (e: AssertionError) {
            // 没等到时说清停在哪一步：探测调了几次、中枢里这台现在怎样、屏幕上有什么字（拒绝切换或写回失败时是一个提示框）
            val screen =
                compose
                    .onAllNodes(isRoot())
                    .fetchSemanticsNodes()
                    .joinToString("\n", transform = ::textsOf)
            throw AssertionError(
                "设备清单没有改成直连：探测了 ${probed.size} 次，本机环境可用=${runtime.deviceSettings.usable(Backends.LOCAL)}，" +
                    "主机有对话在进行=${runtime.conversations.hostWorking(id)}，清单=${storedHosts()}\n屏幕上的字：\n$screen",
                e,
            )
        }
        val stored = storedHosts().single()
        assertEquals(id, stored.str("id"))
        assertEquals(resolved, stored.str("target"))
        assertEquals(hostKey, stored.str("hostKey"))
        assertEquals(imported.id, stored.str("key"))
        awaitUi(10_000) { runtime.deviceSettings.remoteHost(id)?.via == RemoteHost.Via.Direct }
        val shown = runtime.deviceSettings.remoteHost(id)!!
        assertEquals(resolved, shown.target)
        assertEquals(hostKey, shown.hostKey)
        assertEquals(imported.id, shown.key)
    }
}

/** [node] 和它下面各节点的文字，用「 | 」连起来。 */
private fun textsOf(node: SemanticsNode): String {
    val own = node.config.getOrNull(SemanticsProperties.Text)?.joinToString(" ") { it.text }
    return (listOfNotNull(own) + node.children.map(::textsOf))
        .filter { it.isNotBlank() }
        .joinToString(" | ")
}
