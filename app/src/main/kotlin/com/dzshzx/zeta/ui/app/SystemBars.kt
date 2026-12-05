package com.dzshzx.zeta.ui.app

import android.graphics.Color
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect

/**
 * 状态栏、导航栏透明、内容铺到屏幕边缘，图标深浅跟着应用自己选的深浅色 [darkTheme] 走（null 是跟随系统），而不是只看系统的。各个 Activity 在 setContent
 * 里、[ZetaTheme] 外面调用一次。
 */
@Composable
fun ComponentActivity.SystemBarsFollowTheme(darkTheme: Boolean?) {
    val dark = darkTheme ?: isSystemInDarkTheme()
    DisposableEffect(dark) {
        val style =
            if (dark) SystemBarStyle.dark(Color.TRANSPARENT)
            else SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT)
        enableEdgeToEdge(statusBarStyle = style, navigationBarStyle = style)
        onDispose {}
    }
}
