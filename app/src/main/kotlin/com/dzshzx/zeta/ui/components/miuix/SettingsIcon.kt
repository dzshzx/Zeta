package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 列表行的 24dp 行首图标：放进行的 `startAction`，`startAction = { SettingsIcon(ZetaIcons.Phone) }`。默认是全局强调色
 * （`MiuixTheme.colorScheme.primary`，和开关、按钮同一种），要区分条目种类时（文件列表里目录和文件）给 [tint]。用在设置首页这类入口列表和
 * 文件、目录列表上；子页里的设置行不放图标。行不能用时给 [enabled] = false，图标跟着标题变灰。
 */
@Composable
fun SettingsIcon(icon: ImageVector, enabled: Boolean = true, tint: Color = Color.Unspecified) {
    val colors = MiuixTheme.colorScheme
    Icon(
        imageVector = icon,
        contentDescription = null,
        modifier = Modifier.size(24.dp),
        tint = if (enabled) tint.takeOrElse { colors.primary } else colors.disabledOnSurface,
    )
}
