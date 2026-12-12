package com.dzshzx.zeta.ui

import android.content.Intent
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ui.settings.SettingsLink
import com.dzshzx.zeta.ui.settings.SettingsSubPage
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class TestBuildExtrasTest {
    @After
    fun clear() {
        SettingsLink.pending = null
        SettingsLink.pendingHost = null
    }

    @Test
    fun testBuildOpensANewChat() {
        assertTrue(BuildConfig.TEST_BUILD)
        val intent = Intent().putExtra(MainActivity.EXTRA_NEW_CHAT, true)
        assertTrue(MainActivity.wantsNewChat(intent))
        assertFalse(intent.hasExtra(MainActivity.EXTRA_NEW_CHAT))
    }

    @Test
    fun releaseBuildIgnoresTheTestOnlyExtras() {
        val chat = Intent().putExtra(MainActivity.EXTRA_NEW_CHAT, true)
        assertFalse(MainActivity.wantsNewChat(chat, testBuild = false))

        val host =
            Intent()
                .putExtra(SettingsLink.HOST_EXTRA, "r-1")
                .putExtra(SettingsLink.EXTRA, SettingsSubPage.PermissionHealth.link)
        SettingsLink.accept(host, testBuild = false)
        assertNull(SettingsLink.pendingHost)
        assertEquals(SettingsSubPage.PermissionHealth, SettingsLink.pending)
    }
}
