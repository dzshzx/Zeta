package com.dzshzx.zeta.core.hub

import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.migration.MigrationResult
import com.dzshzx.zeta.core.migration.ZetaPrefsMigration
import com.dzshzx.zeta.core.schedule.ScheduleStore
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
        assertEquals(
            MigrationResult.Migrated,
            ZetaPrefsMigration.migrateOnStartup(app).getOrThrow(),
        )
        ScheduleStore.reload(app) // 进程级缓存，同一个 JVM 里别的测试可能读过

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

        assertFalse(runtime.settings.keepScreenOn)
        assertFalse("旧版 zeta.json 关闭的自动检查更新应迁入 zeta.xml", runtime.settings.autoUpdateCheck)
        assertEquals(1_767_225_600_000L, runtime.settings.updateCheckedAt)
        assertEquals(990, runtime.settings.updateNotified)

        assertTrue(runtime.host.zetaHub.start() > 0L)

        awaitMain { deviceSettings.darkTheme == true && deviceSettings.devicesSynced }
        assertEquals(
            "只丢旧版 via=debian 主机",
            listOf("r-direct"),
            deviceSettings.remoteHosts.map { it.id },
        )
        assertEquals(
            "旧版无 harness 定时任务迁移后不得进入活跃调度列表",
            emptyList<String>(),
            ScheduleStore.load(app).map { it.id },
        )
        val archivedTasks = ScheduleStore.archivedTasks(app)
        assertEquals(
            "只丢旧版手机 Linux 里的定时任务，直连主机旧任务只读归档为 claude",
            listOf("upgrade-remote"),
            archivedTasks.map { it.id },
        )
        assertEquals("claude", archivedTasks.single().harness)
        assertFalse(archivedTasks.single().enabled)
        assertTrue(archivedTasks.single().archived)
        assertTrue(deviceSettings.autoLoadRemoteImages)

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
                ZetaTheme {
                    SettingsScreen(onBack = {})
                }
            }
        }
        compose.onNodeWithText(Strings.settingsTitleAppearance()).scrollIntoView()
        compose.onNodeWithText(Strings.commonThemeDark()).assertExists()
    }
}
