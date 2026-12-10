package com.dzshzx.zeta.ui.layout

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 宽屏判断按系统密度换算窗口宽度，不跟界面缩放走；宽屏内容限在居中的 800dp。 */
class AdaptivePageLayoutTest : ComposeUiTest() {
    @Test
    fun wideScreenUsesTheGivenDensity() {
        assertFalse(isWideScreen(1080, Density(2.75f)))
        assertTrue(isWideScreen(1800, Density(2.75f)))
    }

    @Test
    fun interfaceScaleDoesNotFlipWideScreen() {
        var widthPx = 0
        var wide: Boolean? = null
        compose.setContent {
            widthPx = LocalWindowInfo.current.containerSize.width
            // 系统密度下不到 600dp；界面缩放把 LocalDensity 调小后按它算会超过 600dp
            val platform = Density(widthPx / 500f)
            val scaled = Density(widthPx / 700f)
            CompositionLocalProvider(
                LocalPlatformDensity provides platform,
                LocalDensity provides scaled,
            ) {
                wide = rememberIsWideScreen()
            }
        }
        compose.waitForIdle()
        assertTrue(widthPx > 0)
        assertEquals(false, wide)
    }

    @Test
    fun sidePaddingCentersAt800dp() {
        assertEquals(100.dp, wideSidePadding(wide = true, available = 1000.dp))
        assertEquals(0.dp, wideSidePadding(wide = true, available = 700.dp))
        assertEquals(0.dp, wideSidePadding(wide = false, available = 1000.dp))
    }
}
