package com.dzshzx.zeta.core.hub

import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.AndroidHubPlatform
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.settings.SettingsScreen
import java.io.File
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 从上一个正式版（v0.7.35）升上来：它的测试版在手机上存下的数据（hub/settings/testdata/upgrade-v0.7.35，来历见那里 Go 测试的
 * UpgradeFixture）照原样放进应用的数据目录，现在的应用和真的 `zeta-hub` 读得出 Android 自己的设置（zeta.xml：Linux 环境、
 * 屏幕常亮）、设备清单、本机的自定义名称、归中枢的设置、常用指令和草稿，设置首页上的设备列表和外观照着画。置顶记在 Debian 里 核心的文件中，由 helper 的 Go 测试读。借截图测试的
 * Robolectric 环境，不出图。
 */
class UpgradeFixtureTest : ShotTest() {
    private val fixture = File("../hub/settings/testdata/upgrade-v0.7.35")
    private val platforms = mutableListOf<AndroidHubPlatform>()

    @After
    fun tearDown() {
        platforms.forEach { runCatching { it.shutdownHub() } }
    }

    @Test
    fun currentAppReadsDataFromPreviousRelease() {
        assertTrue("${fixture.absolutePath} 不在", fixture.isDirectory)
        // 应用起来以前放好：zeta.xml 进 shared_prefs，files/hub 整个进应用的 files 目录
        File(fixture, "shared_prefs/zeta.xml")
            .copyTo(File(app.dataDir, "shared_prefs/${Settings.FILE}.xml"))
        File(fixture, "files").copyRecursively(app.filesDir)

        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { SshKey.generate("zeta-upgrade-test") },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = ::hubBinary,
                )
                .also(platforms::add)
        val hub = ConversationHub(platform)

        // Android 自己的设置
        val env = hub.settings.env!!
        assertEquals(LinuxEnv.OWN_ROOTFS, env.rootfs)
        assertEquals("zeta", env.user)
        assertEquals(5000, env.uid)
        assertEquals(5000, env.gid)
        assertEquals("/home/zeta", env.home)
        assertEquals("/workspace", env.defaultCwd)
        assertFalse(hub.settings.keepScreenOn)

        assertTrue(platform.zetaHub.start() > 0L)

        // 设备清单
        awaitMain { hub.remoteHost("r-upgrade") != null }
        val host = hub.remoteHost("r-upgrade")!!
        assertEquals("升级测试主机", host.name)
        assertEquals("ssh://zeta-upgrade@127.0.0.1:1", host.target)
        assertEquals(RemoteHost.Via.Debian, host.via)
        assertFalse("连接开关关着", host.connected)

        // 本机的自定义名称
        awaitMain { hub.customName(Backends.LOCAL) == "升级测试手机" }
        assertEquals("升级测试手机", hub.backendName(Backends.LOCAL))

        // 归中枢的设置
        awaitMain { hub.darkTheme == true }
        assertEquals(Backends.LOCAL, hub.backend)
        assertTrue(hub.allHosts)
        assertEquals(SessionSort.Created, hub.sessionList.sort)
        assertTrue(hub.autoLoadRemoteImages)
        assertFalse(hub.autoUpdateCheck)
        assertEquals(1_767_225_600_000L, hub.updateCheckedAt)
        assertEquals(990, hub.updateNotified)
        // 各台的 Claude 选项：设置页打开时向中枢要（HostSettingsScreen）
        hub.configBridge!!.refreshLocalClaude(Backends.LOCAL)
        hub.configBridge!!.refreshLocalClaude("r-upgrade")
        awaitMain { hub.claudeLocal(Backends.LOCAL).compactPercent == 42 }
        awaitMain { !hub.claudeLocal("r-upgrade").autoTitle }
        val local = hub.claudeLocal(Backends.LOCAL)
        assertFalse(local.autoTitle)
        assertEquals(42, local.compactPercent)
        assertFalse(hub.claudeLocal("r-upgrade").autoTitle)
        assertEquals("agy", hub.defaultHarness(Backends.LOCAL))

        // 常用指令
        assertEquals(
            listOf(SavedPrompt("upgrade-prompt-1", "升级测试指令", "upgrade test prompt")),
            hub.prompts.load(),
        )

        // 草稿：新对话的那一份，和会话里带图的那一份
        val blank = Conversation(hub, "/tmp", sessionId = null, title = "", historyFile = null)
        awaitMain { hub.drafts.of(blank).input.text.toString() == "upgrade new draft" }
        val session =
            Conversation(
                hub,
                "/tmp",
                sessionId = "0a7c3e5d-1b2f-4c6a-9d8e-7f6a5b4c3d2e",
                title = "",
                historyFile = null,
            )
        val draft = hub.drafts.of(session)
        assertEquals("upgrade session draft", draft.input.text.toString())
        // 草稿里的图片在后台从中枢读出来再补上
        awaitMain { draft.attachments.size == 1 }
        assertEquals("upgrade-image-1", draft.attachments.single().id)

        // 界面上：设置首页的设备列表里是本机的自定义名称和那台远程主机，外观写着深色
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                SettingsScreen(hub = hub, onBack = {}, onOpenLinux = {})
            }
        }
        awaitMain {
            compose.onAllNodesWithText("升级测试手机").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("升级测试主机").assertExists()
        compose.onNodeWithText(Strings.settingsTitleAppearance()).scrollIntoView()
        compose.onNodeWithText(Strings.commonThemeDark()).assertExists()
    }
}
