package com.dzshzx.zeta.ui.app

import android.content.Context
import android.content.res.Configuration
import android.util.DisplayMetrics
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.normalizeInterfaceScale
import com.dzshzx.zeta.ui.components.ProvideIndicatorClock
import com.dzshzx.zeta.ui.components.ZetaSansFont
import com.dzshzx.zeta.ui.components.miuix.LocalMiuixBlurEnabled
import com.dzshzx.zeta.ui.layout.LocalPlatformDensity
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled
import top.yukonga.miuix.kmp.theme.ColorSchemeMode
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.theme.TextStyles
import top.yukonga.miuix.kmp.theme.ThemeController
import top.yukonga.miuix.kmp.theme.defaultTextStyles

/**
 * Zeta 的主题：Miuix（HyperOS）的配色和文字样式。
 *
 * 主题色用 Miuix 默认的蓝。界面缩放从 [Settings] 读，改了立即生效。 Miuix 深色的页面底色本来就是纯黑，Zeta 不另设纯黑开关。 界面缩放和屏幕常亮只作用于
 * Activity：悬浮窗（无障碍服务的窗口）保持系统大小，也不碰屏幕常亮。
 *
 * [windowBackdrop] 为 false 时关掉毛玻璃，弹出的东西用不透明底色（供非截图的行为单元测试或需核对回退外观时使用）。
 */
@Composable
fun ZetaTheme(
    darkTheme: Boolean? = null,
    windowBackdrop: Boolean = true,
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

    val controller =
        remember(isDark) {
            ThemeController(
                colorSchemeMode = if (isDark) ColorSchemeMode.Dark else ColorSchemeMode.Light,
            )
        }
    val textStyles = remember { zetaTextStyles() }
    CompositionLocalProvider(
        LocalPlatformDensity provides platformDensity,
        LocalDensity provides appDensity,
    ) {
        MiuixTheme(controller = controller, textStyles = textStyles) {
            CompositionLocalProvider(
                LocalMiuixBlurEnabled provides windowBackdrop,
                LocalSquircleEnabled provides false,
            ) {
                ProvideIndicatorClock {
                    if (fillMaxSize) Box(Modifier.fillMaxSize()) { content() } else content()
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
    val initialDensity = remember(context) { context.resources.displayMetrics.density }
    val baseDensity = baseDensity(configuration.densityDpi, initialDensity)
    val targetDensity =
        baseDensity * (if (scaled) normalizeInterfaceScale(settings.interfaceScale) else 1f)
    val platformDensity =
        remember(context, baseDensity, configuration.fontScale) {
            val metrics = context.resources.displayMetrics
            val saved = metrics.density
            metrics.density = baseDensity
            Density(context).also { metrics.density = saved }
        }
    if (scaled) {
        // 对话框、弹出菜单是另起的窗口，新窗口从宿主 Context 的 resources 取密度；同步写进去，两边缩放才一致
        applyDensity(context, targetDensity, configuration.fontScale)
    }
    // 离开时恢复成系统密度；只跟着 context 走，免得键变化时旧的 onDispose 把刚写进去的新值又改回去
    val restore by rememberUpdatedState(baseDensity to configuration.fontScale)
    DisposableEffect(context, scaled) {
        onDispose { if (scaled) applyDensity(context, restore.first, restore.second) }
    }
    // 悬浮窗也显式给出系统密度：即使 resources 的 DisplayMetrics 与 Activity 共用、被上面改过，悬浮窗也不跟着缩放
    val appDensity =
        remember(context, targetDensity, configuration.fontScale, platformDensity) {
            if (scaled) Density(context) else platformDensity
        }
    return platformDensity to appDensity
}

private fun baseDensity(densityDpi: Int, initialDensity: Float) =
    if (densityDpi > 0) densityDpi.toFloat() / DisplayMetrics.DENSITY_DEFAULT else initialDensity

private fun zetaTextStyles(): TextStyles {
    val base = defaultTextStyles()
    return base.copy(
        main = base.main.copy(fontFamily = ZetaSansFont),
        paragraph = base.paragraph.copy(fontFamily = ZetaSansFont),
        body1 = base.body1.copy(fontFamily = ZetaSansFont),
        body2 = base.body2.copy(fontFamily = ZetaSansFont),
        button = base.button.copy(fontFamily = ZetaSansFont),
        footnote1 = base.footnote1.copy(fontFamily = ZetaSansFont),
        footnote2 = base.footnote2.copy(fontFamily = ZetaSansFont),
        headline1 = base.headline1.copy(fontFamily = ZetaSansFont),
        headline2 = base.headline2.copy(fontFamily = ZetaSansFont),
        subtitle = base.subtitle.copy(fontFamily = ZetaSansFont),
        title1 = base.title1.copy(fontFamily = ZetaSansFont),
        title2 = base.title2.copy(fontFamily = ZetaSansFont),
        title3 = base.title3.copy(fontFamily = ZetaSansFont),
        title4 = base.title4.copy(fontFamily = ZetaSansFont),
    )
}

@Suppress("DEPRECATION")
private fun applyDensity(context: android.content.Context, density: Float, fontScale: Float) {
    val metrics = context.resources.displayMetrics
    metrics.density = density
    metrics.scaledDensity = density * fontScale
}
