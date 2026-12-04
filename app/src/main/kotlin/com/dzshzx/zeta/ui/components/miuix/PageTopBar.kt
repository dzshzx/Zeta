package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Stable
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.LinearGradientShader
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shader
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.layer.drawLayer
import androidx.compose.ui.graphics.rememberGraphicsLayer
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import top.yukonga.miuix.kmp.basic.ScrollBehavior
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.glass.GlassTopAppBar
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 页面的玻璃顶栏（HyperOS 4，Miuix 的 GlassTopAppBar），页面骨架（[MiuixPageScaffold]）、聊天页和看图页都用它：
 * - 页面录了背景（[backdrop]）时是渐进模糊的玻璃，内容从下面滚过去透出来。
 * - 毛玻璃用不了（系统不支持运行时着色器、截图测试）时，[isContentScrolled] 后铺一条不透明的页面底色，只在下缘外那一截淡掉，标题不和下面滚上来的字叠在一起。Miuix
 *   的玻璃件在不能模糊时也是换成实底。[band] 换掉这条底：看图页给透明的，后面自己画往图片中间淡掉的压暗。
 * - 只有按钮槽（[navigationIcon]、[actions]）和 [bottomContent] 接触摸，空白处和标题透给下面的页面：露在顶栏下面的条目点得到。
 * - 按钮槽里的 [IconActionButton] 画成玻璃圆钮。
 */
@Composable
fun PageTopBar(
    title: String,
    isContentScrolled: Boolean,
    backdrop: Backdrop?,
    modifier: Modifier = Modifier,
    expandable: Boolean = false,
    scrollBehavior: ScrollBehavior? = null,
    navigationIcon: @Composable () -> Unit = {},
    actions: @Composable RowScope.() -> Unit = {},
    bottomContent: @Composable () -> Unit = {},
    band: Brush? = null,
) {
    val hits = remember { TopBarHitAreas() }
    val drawn = rememberGraphicsLayer()
    val surface = MiuixTheme.colorScheme.surface
    val overhang = with(LocalDensity.current) { GlassTopAppBarDefaults.BandOverhang.toPx() }
    val solidBand = remember(surface, overhang) { SolidBandBrush(surface, overhang) }
    PageBlurHost(backdrop) {
        CompositionLocalProvider(LocalInGlassTopBar provides true) {
            // Miuix 的顶栏整条接点按（TopAppBarLayout 上一个什么都不做的 detectTapGestures），Compose 又没有「这一块透过去」的写法：
            // 外面套一层裁切的图层，能点中的范围只剩下按钮槽；顶栏本身录成一张图，在裁切之外画，样子不变。
            Box(
                modifier.drawWithContent {
                    drawContent()
                    drawLayer(drawn)
                },
            ) {
                Box(Modifier.touchOnlyIn(hits)) {
                    GlassTopAppBar(
                        title = title,
                        isContentScrolled = isContentScrolled,
                        modifier =
                            Modifier.drawWithContent {
                                drawn.record { this@drawWithContent.drawContent() }
                            },
                        expandable = expandable,
                        progressiveBlur = backdrop != null,
                        backdrop = backdrop,
                        scrollBehavior = scrollBehavior,
                        bandBrush = band ?: solidBand,
                        navigationIcon = {
                            Box(Modifier.hitArea(hits, HitSlot.Navigation)) { navigationIcon() }
                        },
                        actions = {
                            Row(
                                Modifier.hitArea(hits, HitSlot.Actions),
                                verticalAlignment = Alignment.CenterVertically,
                                content = actions,
                            )
                        },
                        bottomContent = {
                            Box(Modifier.hitArea(hits, HitSlot.Bottom)) { bottomContent() }
                        },
                    )
                }
            }
        }
    }
}

private enum class HitSlot {
    Navigation,
    Actions,
    Bottom,
}

/** 顶栏里接触摸的几块：在 [root]（裁切层）里的位置。 */
@Stable
private class TopBarHitAreas {
    var root: LayoutCoordinates? = null
    val rects = mutableStateMapOf<HitSlot, Rect>()
}

private fun Modifier.touchOnlyIn(hits: TopBarHitAreas): Modifier = onPlaced {
    hits.root = it
}
    .graphicsLayer {
        clip = true
        shape = RectsShape(hits.rects.values.toList())
    }

private fun Modifier.hitArea(hits: TopBarHitAreas, slot: HitSlot): Modifier =
    onGloballyPositioned { coordinates ->
        val root = hits.root?.takeIf { it.isAttached } ?: return@onGloballyPositioned
        val rect = root.localBoundingBoxOf(coordinates, clipBounds = false)
        if (hits.rects[slot] != rect) hits.rects[slot] = rect
    }

/** 几块矩形拼成的形状：裁切层只让落在这几块里的触摸往下走。 */
private class RectsShape(private val rects: List<Rect>) : Shape {
    override fun createOutline(size: Size, layoutDirection: LayoutDirection, density: Density) =
        Outline.Generic(Path().apply { rects.forEach { addRect(it) } })
}

/**
 * 没有毛玻璃时顶栏的底：整条顶栏是不透明的 [color]，下缘外 [overhang] 那一截淡到透明。Miuix 拿这把刷子画顶栏高的一块，再纵向拉长 [overhang]（见
 * GlassTopAppBar 不模糊的那一支），所以顶栏下缘在刷子里的位置是 高×高/(高+[overhang])。
 */
private class SolidBandBrush(private val color: Color, private val overhang: Float) :
    ShaderBrush() {
    override fun createShader(size: Size): Shader {
        val height = size.height.coerceAtLeast(1f)
        val barBottom = height * height / (height + overhang)
        return LinearGradientShader(
            from = Offset(0f, barBottom),
            to = Offset(0f, height),
            colors = listOf(color, color.copy(alpha = 0f)),
        )
    }

    override fun equals(other: Any?) =
        other is SolidBandBrush && other.color == color && other.overhang == overhang

    override fun hashCode() = 31 * color.hashCode() + overhang.hashCode()
}
