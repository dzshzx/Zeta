package com.dzshzx.zeta.ui.app

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.ui.components.ProvideAppModules

/**
 * 每个独立界面入口（主界面、数字助理浮窗、浏览器页、悬浮窗）的 Compose 根：提供运行时的各模块（[ProvideAppModules]），按设备设置给主题深浅，
 * 并挂载可选文件导出器。入口只认这一个根，就不会漏接某一项；显示偏好（自动加载网络图片、自动折行）由组件直接经 `rememberAutoLoadRemoteImages()` /
 * `rememberWrapLines()` / `rememberSetWrapLines()` 读取唯一的
 * [com.dzshzx.zeta.core.DeviceSettingsStore]。系统栏跟随主题只有 Activity 有，仍由各 Activity 自己调
 * `SystemBarsFollowTheme`。[fillMaxSize] 原样交给 [ZetaTheme]。
 */
@Composable
fun ZetaWindowRoot(
    runtime: ZetaRuntime,
    fillMaxSize: Boolean = true,
    content: @Composable () -> Unit,
) {
    val deviceSettings = runtime.deviceSettings
    ProvideAppModules(runtime) {
        ZetaTheme(
            darkTheme = deviceSettings.darkTheme,
            fillMaxSize = fillMaxSize,
        ) {
            CompositionLocalProvider(
                LocalFileExporter provides rememberOptionalFileExporter(),
                content = content,
            )
        }
    }
}
