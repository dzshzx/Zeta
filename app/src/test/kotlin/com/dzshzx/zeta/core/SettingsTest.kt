package com.dzshzx.zeta.core

import android.app.Application
import android.content.Context
import androidx.compose.runtime.snapshots.Snapshot
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** [Settings]：全进程一份，每项可观察，写了存进设置文件，备份导入后按存下来的值重读。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SettingsTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun prefs() = app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)

    @Test
    fun oneInstancePerProcess() {
        assertSame(Settings.of(app), Settings.of(app.applicationContext))
    }

    /** 界面读设置时记下了它读的状态：值变了就会重画。 */
    @Test
    fun readsAreObservable() {
        val settings = Settings.of(app)
        val reads = HashSet<Any>()
        val snapshot = Snapshot.takeSnapshot(readObserver = { reads += it })
        try {
            snapshot.enter {
                settings.phoneTools
                settings.darkThemeCache
                settings.keepScreenOn
                settings.env
            }
        } finally {
            snapshot.dispose()
        }
        assertEquals(4, reads.size)
    }

    @Test
    fun writesGoToTheSettingsFile() {
        val settings = Settings.of(app)
        settings.updateDarkThemeCache(true)
        settings.keepScreenOn = false
        settings.assistantModel = "opus"
        assertTrue(prefs().getBoolean("dark", false))
        assertFalse(prefs().getBoolean("keepScreenOn", true))
        assertEquals("opus", prefs().getString("assistantModel", null))
        // 写 null 是删掉这一项，回到默认
        settings.updateDarkThemeCache(null)
        settings.assistantModel = null
        assertFalse(prefs().contains("dark"))
        assertFalse(prefs().contains("assistantModel"))
    }

    /** 存着的默认工作目录原样读出；存的环境里没有这一项时用 Linux 用户的家目录。 */
    @Test
    fun defaultCwdFallsBackToHome() {
        val settings = Settings.of(app)
        settings.env =
            LinuxEnvConfig(
                LinuxEnv.OWN_ROOTFS,
                "dzshzx",
                5000,
                5000,
                "/home/dzshzx",
                "/workspace/claude",
            )
        assertEquals("/workspace/claude", settings.env?.defaultCwd)
        assertTrue(settings.restore(mapOf("cwd" to null)))
        assertEquals("/home/dzshzx", settings.env?.defaultCwd)
    }

    /** 导入备份：写完存储，各项（连同交给 LinuxEnv 的共享文件夹清单）按导入的值重读。 */
    @Test
    fun restoreRereadsEveryPref() {
        val settings = Settings.of(app)
        settings.keepScreenOn = true
        val folders = listOf(SharedFolder("Download", "/storage/emulated/0/Download"))
        assertTrue(
            settings.restore(
                mapOf(
                    "keepScreenOn" to false,
                    "interfaceScale" to 0.9f,
                    "assistantModel" to "opus",
                    "sharedFolders" to SharedFolders.encode(folders),
                ),
            ),
        )
        assertFalse(settings.keepScreenOn)
        assertEquals(0.9f, settings.interfaceScale)
        assertEquals("opus", settings.assistantModel)
        assertEquals(folders, settings.sharedFolders)
        assertEquals(folders, SharedFolders.current)
        assertTrue(settings.restore(mapOf("assistantModel" to null)))
        assertNull(settings.assistantModel)
    }
}
