package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.isDark
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 6dp 高的用量条：底槽上按 [fraction] 填一段 [color]，为 0 时只画空槽。上下文和订阅额度共用。 */
@Composable
fun UsageBar(fraction: Float, color: Color) {
    val ink = MiuixTheme.colorScheme.onBackground
    val dark = MiuixTheme.colorScheme.isDark
    val clamped = if (fraction.isFinite()) fraction.coerceIn(0f, 1f) else 0f
    Box(
        Modifier.fillMaxWidth()
            .height(6.dp)
            .clip(CircleShape)
            .background(ink.copy(alpha = if (dark) 0.12f else 0.07f)),
    ) {
        if (clamped > 0f) {
            Box(
                Modifier.fillMaxWidth(clamped).height(6.dp).clip(CircleShape).background(color),
            )
        }
    }
}
