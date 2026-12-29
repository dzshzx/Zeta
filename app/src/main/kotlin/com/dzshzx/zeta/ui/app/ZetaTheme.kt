package com.dzshzx.zeta.ui.app

import android.content.Context
import android.content.res.Configuration
import android.util.DisplayMetrics
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.normalizeInterfaceScale
import com.dzshzx.zeta.ui.components.ProvideIndicatorClock
import com.dzshzx.zeta.ui.layout.LocalPlatformDensity
import com.dzshzx.zeta.ui.layout.LocalWindowLayout
import com.dzshzx.zeta.ui.layout.rememberTrackedWindowLayout
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled
import top.yukonga.miuix.kmp.theme.ColorSchemeMode
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.theme.ThemeController

/**
 * Zeta 的主题：Miuix（HyperOS）的配色和文字样式。
 *
 * 主题色用 Miuix 默认的蓝。界面缩放从 [Settings] 读，改了立即生效。 Miuix 深色的页面底色本来就是纯黑，Zeta 不另设纯黑开关。 界面缩放和屏幕常亮只作用于
 * Activity：悬浮窗（无障碍服务的窗口）保持系统大小，也不碰屏幕常亮。
 */
@OptIn(ExperimentalComposeUiApi::class)
@Composable
fun ZetaTheme(
    darkTheme: Boolean? = null,
    fillMaxSize: Boolean = true,
    content: @Composable () -> Unit,
) {
    val context = LocalContext.current
    val configuration = LocalConfiguration.current
    val settings = remember(context) { Settings.of(context) }
    val activity = remember(context) { context.findActivity() }
    val isDark = darkTheme ?: isSystemInDarkTheme()
    val (platformDensity, appDensity) =
        rememberScaledDensity(
            context = context,
            configuration = configuration,
            settings = settings,
            scaled = activity != null,
        )

    val windowLayout = LocalWindowLayout.current ?: rememberTrackedWindowLayout(platformDensity)
    val controller =
        remember(isDark) {
            ThemeController(
                colorSchemeMode = if (isDark) ColorSchemeMode.Dark else ColorSchemeMode.Light,
            )
        }
    CompositionLocalProvider(
        LocalPlatformDensity provides platformDensity,
        LocalDensity provides appDensity,
        LocalWindowLayout provides windowLayout,
    ) {
        MiuixTheme(controller = controller) {
            // 启用 Miuix 原生 G2 连续超椭圆曲线，并由 ZetaTheme 统一收口、禁止业务文件零散关闭。
            CompositionLocalProvider(LocalSquircleEnabled provides true) {
                ProvideIndicatorClock {
                    // 仅在测试版把 Compose testTag 透出为无障碍 viewIdResourceName，正式版保持零额外节点。
                    val isDev = AppVariant.current.isDev
                    val rootSemantics =
                        if (isDev) Modifier.semantics { testTagsAsResourceId = true } else Modifier
                    when {
                        fillMaxSize -> Box(Modifier.fillMaxSize().then(rootSemantics)) { content() }
                        isDev -> Box(rootSemantics) { content() }
                        else -> content()
                    }
                }
            }
        }
    }
    if (activity != null) KeepScreenOnWhileRunning(activity, settings)
}

@Composable
private fun rememberScaledDensity(
    context: Context,
    configuration: Configuration,
    settings: Settings,
    scaled: Boolean,
): Pair<Density, Density> {
    // 只读构造系统 Density（保留 Android 14+ 非线性 FontScaleConverter），绝不改写共享 resources.displayMetrics
    val systemDensity = remember(context, configuration) { Density(context) }
    val baseDensity = baseDensity(configuration.densityDpi, systemDensity.density)
    val scale = if (scaled) normalizeInterfaceScale(settings.interfaceScale) else 1f
    val targetDensity = baseDensity * scale
    val platformDensity =
        remember(systemDensity, baseDensity) {
            if (systemDensity.density == baseDensity) systemDensity
            else ScaledDensity(systemDensity, baseDensity)
        }
    val appDensity =
        remember(platformDensity, targetDensity) {
            if (platformDensity.density == targetDensity) platformDensity
            else ScaledDensity(platformDensity, targetDensity)
        }
    return platformDensity to appDensity
}

@Immutable
private data class ScaledDensity(
    private val base: Density,
    override val density: Float,
) : Density {
    override val fontScale: Float
        get() = base.fontScale

    override fun Dp.toSp(): TextUnit = with(base) { this@toSp.toSp() }

    override fun TextUnit.toDp(): Dp = with(base) { this@toDp.toDp() }
}

private fun baseDensity(densityDpi: Int, initialDensity: Float) =
    if (densityDpi > 0) densityDpi.toFloat() / DisplayMetrics.DENSITY_DEFAULT else initialDensity
