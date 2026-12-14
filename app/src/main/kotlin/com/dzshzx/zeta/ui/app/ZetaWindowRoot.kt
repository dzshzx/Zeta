package com.dzshzx.zeta.ui.app

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.ui.components.LocalAutoLoadRemoteImages
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.ProvideAppModules

/**
 * 每个独立界面入口（主界面、数字助理浮窗、浏览器页、悬浮窗）的 Compose 根：提供运行时的各模块（[ProvideAppModules]），按设备设置给主题深浅，
 * 并提供跟着设备设置走的显示偏好（自动加载网络图片、自动折行）。入口只认这一个根，就不会漏接某一项；漏了多半不报错，只会退回默认值，
 * 例如回答里的文件图片取不到中枢桥接、一直显示取图失败，用户关掉的折行照样折。系统栏跟随主题只有 Activity 有，仍由各 Activity 自己调
 * `SystemBarsFollowTheme`。[windowBackdrop]、[fillMaxSize] 原样交给 [ZetaTheme]。
 */
@Composable
fun ZetaWindowRoot(
    runtime: ZetaRuntime,
    windowBackdrop: Boolean = true,
    fillMaxSize: Boolean = true,
    content: @Composable () -> Unit,
) {
    val deviceSettings = runtime.deviceSettings
    ProvideAppModules(runtime) {
        ZetaTheme(
            darkTheme = deviceSettings.darkTheme,
            windowBackdrop = windowBackdrop,
            fillMaxSize = fillMaxSize,
        ) {
            CompositionLocalProvider(
                LocalFileExporter provides rememberOptionalFileExporter(),
                LocalAutoLoadRemoteImages provides deviceSettings.autoLoadRemoteImages,
                LocalWrapLines provides deviceSettings.wrapLines,
                LocalSetWrapLines provides deviceSettings::setWrapLines,
                content = content,
            )
        }
    }
}
