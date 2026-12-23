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

    @Test
    fun readsAreObservable() {
        val settings = Settings.of(app)
        val reads = HashSet<Any>()
        val snapshot = Snapshot.takeSnapshot(readObserver = { reads += it })
        try {
            snapshot.enter {
                settings.phoneTools
                settings.keepScreenOn
            }
        } finally {
            snapshot.dispose()
        }
        assertEquals(2, reads.size)
    }

    @Test
    fun writesGoToTheSettingsFile() {
        val settings = Settings.of(app)
        settings.writeDarkThemeSeed(true)
        settings.keepScreenOn = false
        assertTrue(prefs().getBoolean("dark", false))
        assertEquals(true, settings.readDarkThemeSeed())
        assertFalse(prefs().getBoolean("keepScreenOn", true))
        settings.writeDarkThemeSeed(null)
        assertFalse(prefs().contains("dark"))
        assertNull(settings.readDarkThemeSeed())
    }

    @Test
    fun restoreRereadsEveryPref() {
        val settings = Settings.of(app)
        settings.keepScreenOn = true
        assertTrue(
            settings.restore(
                mapOf(
                    "keepScreenOn" to false,
                    "interfaceScale" to 0.9f,
                ),
            ),
        )
        assertFalse(settings.keepScreenOn)
        assertEquals(0.9f, settings.interfaceScale)
        assertTrue(settings.restore(mapOf("keepScreenOn" to null)))
        assertTrue(settings.keepScreenOn)
    }
}
