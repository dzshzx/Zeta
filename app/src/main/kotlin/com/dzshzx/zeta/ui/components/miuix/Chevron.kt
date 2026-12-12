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

@Composable
fun Chevron(expanded: Boolean, modifier: Modifier = Modifier.padding(start = 6.dp)) {
    val rotation =
        animateFloatAsState(if (expanded) 0f else -90f, ChevronRotationSpec, label = "chevron")
    Icon(
        imageVector = ZetaIcons.ChevronDown,
        contentDescription = null,
        modifier = modifier.size(17.dp).graphicsLayer { rotationZ = rotation.value },
        tint = MiuixTheme.colorScheme.onSurfaceVariantActions,
    )
}
