package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.clearGlass
import com.dzshzx.zeta.ui.components.miuix.clearGlassShape
import com.dzshzx.zeta.ui.components.miuix.paneBaseColor
import com.dzshzx.zeta.ui.components.miuix.paneCardColor
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.blur.layerBackdrop
import top.yukonga.miuix.kmp.blur.rememberLayerBackdrop

/** 会话行玻璃取样的底板：只录列表下面那层侧栏底色，行本身不在里面（录进去就成了自己采自己）；毛玻璃关掉时为 null。 */
private val LocalRowGlassBackdrop = compositionLocalOf<Backdrop?> { null }

internal val RowGlassShape = clearGlassShape(CardDefaults.CornerRadius)

/**
 * 侧栏列表的底色层：铺 [base]，[enabled]（侧栏毛玻璃生效）时再把这层单独录下来给会话行玻璃取样，[content]（列表）画在它上面、不进这份录制。
 * 只给侧栏会话列表用；别的录制范围里也要玻璃控件时，把它挪到 `ui/components/miuix/MiuixBlur.kt`，并入 `currentGlassBackdrop()`
 * 的取样顺序。
 */
@Composable
internal fun RowGlassHost(enabled: Boolean, base: Color, content: @Composable BoxScope.() -> Unit) {
    // 开关只换修饰符和取样值、不换结构：enabled 跟着侧栏拉开收起翻转，换结构会把整个列表拆掉重建
    val backdrop = rememberLayerBackdrop()
    Box(Modifier.fillMaxSize()) {
        Box(
            Modifier.fillMaxSize()
                .then(if (enabled) Modifier.layerBackdrop(backdrop) else Modifier)
                .background(base),
        )
        CompositionLocalProvider(LocalRowGlassBackdrop provides backdrop.takeIf { enabled }) {
            content()
        }
    }
}

/** 会话行的玻璃底：取 [RowGlassHost] 录的底色；毛玻璃关掉时退回侧栏分组卡的实底。 */
@Composable
internal fun Modifier.rowGlass(): Modifier =
    clearGlass(
        backdrop = LocalRowGlassBackdrop.current,
        shape = RowGlassShape,
        fallback = { Modifier.cardSurface(paneCardColor()) },
    )

/** 行图标活态点外圈的颜色：有底（玻璃或实底卡片）取卡片色，没底取侧栏底色。玻璃底截图实测深色与卡片色相同，浅色只差几级灰。 */
@Composable
@ReadOnlyComposable
internal fun rowRingColor(filled: Boolean): Color = if (filled) paneCardColor() else paneBaseColor()
