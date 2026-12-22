package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.disabledButton

/**
 * 底栏图标钮透明热区扩展量：视觉圆钮保持原大小（`36dp`/`20dp`），仅向外扩展透明可点区域以降低误触。 独立圆钮默认四周各扩 6dp（48×48dp）；输入栏内由
 * `ComposerActionRow` 按按钮间距将横向扩展收为半间距（3dp，42×48dp） 并把外层留白折入透明热区，既保证 0 视觉偏移、0
 * 相邻重叠，又让每一像素外扩热区都在真实命中范围内。
 */
@Immutable
internal data class TouchTargetExpansion(
    val horizontal: Dp = 6.dp,
    val vertical: Dp = 6.dp,
)

internal val LocalBarButtonTouchExpansion = compositionLocalOf { TouchTargetExpansion() }

/**
 * 透明外扩热区的点击修饰器：只负责在完整外扩热区（`42×48dp` / `48×48dp`）上接住点击与禁用态拦截， 不把按压缩放绑在热区外层——缩放只作用于内层视觉 `36dp`
 * 圆钮，避免按下瞬间外层热区向内收缩 10% 导致靠近边缘（`0..2.4dp`）的真实点击在抬手时被判定出界取消。
 */
@OptIn(ExperimentalFoundationApi::class)
internal fun Modifier.touchTargetClickable(
    enabled: Boolean,
    interactionSource: MutableInteractionSource,
    onClick: () -> Unit,
    onLongClick: (() -> Unit)? = null,
): Modifier =
    if (!enabled) {
        disabledButton(active = false)
    } else if (onLongClick != null) {
        combinedClickable(
            interactionSource = interactionSource,
            indication = null,
            role = Role.Button,
            onLongClick = onLongClick,
            onClick = onClick,
        )
    } else {
        clickable(
            interactionSource = interactionSource,
            indication = null,
            role = Role.Button,
            onClick = onClick,
        )
    }

/**
 * 透明热区扩展包装：外层透明容器按 `(visualSize + 2*horizontalExpansion) × (visualSize + 2*verticalExpansion)`
 * 占据真实交互命中与语义范围，内层居中渲染严格固定为 [visualSize]×[visualSize] 的视觉内容，绝不放大原视觉尺寸。
 */
@Composable
internal fun TransparentTouchTarget(
    visualSize: Dp,
    horizontalExpansion: Dp,
    verticalExpansion: Dp,
    modifier: Modifier = Modifier,
    hitModifier: Modifier = Modifier,
    visualContent: @Composable () -> Unit,
) {
    val hitWidth = visualSize + horizontalExpansion.coerceAtLeast(0.dp) * 2
    val hitHeight = visualSize + verticalExpansion.coerceAtLeast(0.dp) * 2
    Box(
        modifier = modifier.size(width = hitWidth, height = hitHeight).then(hitModifier),
        contentAlignment = Alignment.Center,
    ) {
        visualContent()
    }
}
