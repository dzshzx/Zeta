package com.dzshzx.zeta.core

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class PhoneLinuxLeftoversTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun bootScriptsAreRemovedOnceAndRetriedWithoutRoot() {
        app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)
            .edit()
            .putString(PhoneLinuxLeftovers.LEGACY_KEY, "/data/local/zeta/debian/rootfs")
            .putBoolean("keepScreenOn", false)
            .commit()
        val settings = Settings.of(app)
        val ran = mutableListOf<String>()

        PhoneLinuxLeftovers.clear(settings) { command, _ ->
            ran += command
            CommandResult(1, "", "su: not found")
        }
        assertTrue("没删成要留着下次再试", PhoneLinuxLeftovers.LEGACY_KEY in settings.stored)

        PhoneLinuxLeftovers.clear(settings) { command, _ ->
            ran += command
            CommandResult(0, "", "")
        }
        assertFalse(PhoneLinuxLeftovers.LEGACY_KEY in settings.stored)
        assertEquals(false, settings.stored["keepScreenOn"])
        assertEquals(List(2) { PhoneLinuxLeftovers.REMOVE_BOOT_SCRIPTS }, ran)
    }
}
