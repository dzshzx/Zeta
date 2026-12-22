package com.dzshzx.zeta.ui.app

import android.util.DisplayMetrics
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.layout.LocalPlatformDensity
import org.junit.Assert.assertEquals
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ZetaThemeDisplayMetricsTest : ComposeUiTest() {
    @Test
    fun zetaThemeNeverMutatesSharedDisplayMetricsAcrossScaleChangesAndDispose() {
        val resources = compose.activity.resources
        val beforeDensity = resources.displayMetrics.density
        @Suppress("DEPRECATION") val beforeScaledDensity = resources.displayMetrics.scaledDensity
        val expectedBaseDensity =
            resources.configuration.densityDpi.toFloat() / DisplayMetrics.DENSITY_DEFAULT
        val settings = Settings.of(compose.activity)

        var mounted by mutableStateOf(true)
        var capturedAppDensity: Density? = null
        var capturedPlatformDensity: Density? = null
        var appSpToDp: Dp? = null
        var platformSpToDp: Dp? = null
        var appDpToSp: TextUnit? = null
        var platformDpToSp: TextUnit? = null

        compose.runOnUiThread { settings.interfaceScale = 1.10f }
        compose.setContent {
            if (mounted) {
                ZetaTheme {
                    val appD = LocalDensity.current
                    val platD = checkNotNull(LocalPlatformDensity.current)
                    capturedAppDensity = appD
                    capturedPlatformDensity = platD
                    appSpToDp = with(appD) { 16.sp.toDp() }
                    platformSpToDp = with(platD) { 16.sp.toDp() }
                    appDpToSp = with(appD) { 16.dp.toSp() }
                    platformDpToSp = with(platD) { 16.dp.toSp() }
                }
            }
        }
        compose.waitForIdle()

        fun assertMetricsUntouched(stage: String) {
            assertEquals(
                "$stage 不应改写 resources.displayMetrics.density",
                beforeDensity,
                resources.displayMetrics.density,
                0f,
            )
            @Suppress("DEPRECATION")
            assertEquals(
                "$stage 不应改写 resources.displayMetrics.scaledDensity",
                beforeScaledDensity,
                resources.displayMetrics.scaledDensity,
                0f,
            )
        }

        assertMetricsUntouched("1.10x 首次组合")
        assertEquals(expectedBaseDensity * 1.10f, capturedAppDensity!!.density, 1e-4f)
        assertEquals(expectedBaseDensity, capturedPlatformDensity!!.density, 1e-4f)
        assertEquals(capturedPlatformDensity.fontScale, capturedAppDensity.fontScale, 0f)
        assertEquals(platformSpToDp, appSpToDp)
        assertEquals(platformDpToSp, appDpToSp)

        compose.runOnUiThread { settings.interfaceScale = 0.85f }
        compose.waitForIdle()
        assertMetricsUntouched("切到 0.85x")
        assertEquals(expectedBaseDensity * 0.85f, capturedAppDensity.density, 1e-4f)
        assertEquals(expectedBaseDensity, capturedPlatformDensity.density, 1e-4f)

        compose.runOnUiThread { settings.interfaceScale = 1.0f }
        compose.waitForIdle()
        assertMetricsUntouched("切回 1.0x")
        assertEquals(expectedBaseDensity, capturedAppDensity.density, 1e-4f)

        compose.runOnUiThread { mounted = false }
        compose.waitForIdle()
        assertMetricsUntouched("卸载 ZetaTheme 后")
    }
}
