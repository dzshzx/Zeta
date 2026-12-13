package com.dzshzx.zeta.core.hub

import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.settings.SettingsScreen
import java.io.File
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class UpgradeFixtureTest : ComposeUiTest() {
    private val fixture = File("../hub/settings/testdata/upgrade-v0.7.35")
    private val runtimes = mutableListOf<ZetaRuntime>()

    @After
    fun tearDown() {
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
    }

    @Test
    fun currentAppReadsDataFromPreviousRelease() {
        assertTrue("${fixture.absolutePath} 不在", fixture.isDirectory)
        File(fixture, "shared_prefs/zeta.xml")
            .copyTo(File(app.dataDir, "shared_prefs/${Settings.FILE}.xml"))
        File(fixture, "files").copyRecursively(app.filesDir)

        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { SshKey.generate("zeta-upgrade-test") },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridge = true,
                    startAndroidServices = false,
                    transportOverride = null,
                    hubProgram = ::hubBinary,
                )
                .also(runtimes::add)
        val deviceSettings = runtime.deviceSettings

        val env = runtime.settings.env!!
        assertEquals(LinuxEnv.OWN_ROOTFS, env.rootfs)
        assertEquals("zeta", env.user)
        assertEquals(5000, env.uid)
        assertEquals(5000, env.gid)
        assertEquals("/home/zeta", env.home)
        assertEquals("/home/zeta", env.defaultCwd)
        assertFalse(runtime.settings.keepScreenOn)
        assertFalse("旧版 zeta.json 关闭的自动检查更新应迁入 zeta.xml", runtime.settings.autoUpdateCheck)
        assertEquals(1_767_225_600_000L, runtime.settings.updateCheckedAt)
        assertEquals(990, runtime.settings.updateNotified)

        assertTrue(runtime.host.zetaHub.start() > 0L)

        awaitMain { deviceSettings.remoteHost("r-upgrade") != null }
        val host = deviceSettings.remoteHost("r-upgrade")!!
        assertEquals("升级测试主机", host.name)
        assertEquals("ssh://zeta-upgrade@127.0.0.1:1", host.target)
        assertEquals(RemoteHost.Via.Debian, host.via)
        assertFalse("连接开关关着", host.connected)

        awaitMain { deviceSettings.customName(Backends.LOCAL) == "升级测试手机" }
        assertEquals("升级测试手机", deviceSettings.backendName(Backends.LOCAL))

        awaitMain { deviceSettings.darkTheme == true }
        assertEquals(Backends.LOCAL, deviceSettings.backend)
        assertTrue(deviceSettings.allHosts)
        assertTrue(deviceSettings.autoLoadRemoteImages)
        runtime.bridge.config.refreshLocalClaude(Backends.LOCAL)
        runtime.bridge.config.refreshLocalClaude("r-upgrade")
        awaitMain { deviceSettings.claudeLocal(Backends.LOCAL).compactPercent == 42 }
        awaitMain { !deviceSettings.claudeLocal("r-upgrade").autoTitle }
        val local = deviceSettings.claudeLocal(Backends.LOCAL)
        assertFalse(local.autoTitle)
        assertEquals(42, local.compactPercent)
        assertFalse(deviceSettings.claudeLocal("r-upgrade").autoTitle)
        assertEquals("agy", deviceSettings.defaultHarness(Backends.LOCAL))

        assertEquals(
            listOf(SavedPrompt("upgrade-prompt-1", "升级测试指令", "upgrade test prompt")),
            runtime.prompts.load(),
        )

        val blank = Conversation(runtime.conversations, "/tmp", sessionId = null, title = "")
        awaitMain { runtime.drafts.of(blank).input.text.toString() == "upgrade new draft" }
        val session =
            Conversation(
                runtime.conversations,
                "/tmp",
                sessionId = "0a7c3e5d-1b2f-4c6a-9d8e-7f6a5b4c3d2e",
                title = "",
            )
        val draft = runtime.drafts.of(session)
        assertEquals("upgrade session draft", draft.input.text.toString())
        awaitMain { draft.attachments.size == 1 }
        assertEquals("upgrade-image-1", draft.attachments.single().id)

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    SettingsScreen(onBack = {}, onOpenLinux = {})
                }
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
