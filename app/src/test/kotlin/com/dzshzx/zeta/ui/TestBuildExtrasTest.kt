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

/**
 * 只给仪器测试用的两个启动参数：开新对话（[MainActivity.EXTRA_NEW_CHAT]）和打开主机页（[SettingsLink.HOST_EXTRA]）。 MainActivity
 * 是导出的，任何应用都能带着它们打开 Zeta：测试版认，正式版（开关 [BuildConfig.TEST_BUILD] 是常量 false）不认。
 */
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
        // 取完就去掉：界面重建时不再开一次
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
        // 通知用的设置页参数是产品功能，正式版照认
        assertEquals(SettingsSubPage.PermissionHealth, SettingsLink.pending)
    }
}
