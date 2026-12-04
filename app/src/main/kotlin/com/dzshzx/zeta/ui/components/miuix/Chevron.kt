package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val ChevronRotationSpec = tween<Float>(180)

/**
 * 展开箭头：全应用只有这一种，收着朝右，展开时转到朝下（图标朝下，收着时转 -90 度）。它标着一行能点，颜色是读得清的灰。[modifier] 默认在左边留 6dp。
 * 只是记号、不带读屏说明：展开、收起由它所在那一行的 `onClickLabel` 或看得见的字说，箭头再说一遍读屏会念两遍。
 */
@Composable
fun Chevron(expanded: Boolean, modifier: Modifier = Modifier.padding(start = 6.dp)) {
    val rotation =
        animateFloatAsState(if (expanded) 0f else -90f, ChevronRotationSpec, label = "chevron")
    Icon(
        imageVector = ZetaIcons.ChevronDown,
        contentDescription = null,
        modifier = modifier.size(17.dp).graphicsLayer { rotationZ = rotation.value },
        tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    )
}
