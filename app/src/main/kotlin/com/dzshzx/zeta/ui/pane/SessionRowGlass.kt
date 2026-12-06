package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.clearGlass
import com.dzshzx.zeta.ui.components.miuix.clearGlassShape
import com.dzshzx.zeta.ui.components.miuix.paneCardColor
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.blur.layerBackdrop
import top.yukonga.miuix.kmp.blur.rememberLayerBackdrop

/** 会话行玻璃取样的底板：只录列表下面那层侧栏底色，行本身不在里面（录进去就成了自己采自己）；毛玻璃关掉时为 null。 */
private val LocalRowGlassBackdrop = staticCompositionLocalOf<Backdrop?> { null }

private val RowGlassShape = clearGlassShape(CardDefaults.CornerRadius)

/** 会话行的底：不铺，或透明玻璃。 */
internal enum class RowLook {
    Plain,
    Glass,
}

/** 一行的底：平时正看着的那条是玻璃；多选时改成勾上的那些是玻璃，正看着的不再单独标出。 */
internal fun rowLook(current: Boolean, selecting: Boolean, checked: Boolean): RowLook =
    if (if (selecting) checked else current) RowLook.Glass else RowLook.Plain

/** 侧栏列表的底板层：铺 [base] 色并录给会话行玻璃取样，[content]（列表）画在它上面、不进录制。 */
@Composable
internal fun RowGlassHost(
    enabled: Boolean,
    base: Color,
    modifier: Modifier = Modifier,
    content: @Composable BoxScope.() -> Unit,
) {
    val backdrop = rememberLayerBackdrop()
    Box(modifier) {
        Box(Modifier.fillMaxSize().layerBackdrop(backdrop).background(base))
        CompositionLocalProvider(
            LocalRowGlassBackdrop provides backdrop.takeIf { enabled },
            content = { content() },
        )
    }
}

/** 会话行的玻璃底：取 [RowGlassHost] 录的底板；毛玻璃关掉时退回侧栏分组卡的实底。 */
@Composable
internal fun Modifier.rowGlass(): Modifier =
    clearGlass(
        backdrop = LocalRowGlassBackdrop.current,
        shape = RowGlassShape,
        fallback = { Modifier.cardSurface(paneCardColor()) },
    )
