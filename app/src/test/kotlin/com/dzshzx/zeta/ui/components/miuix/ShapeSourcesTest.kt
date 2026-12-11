package com.dzshzx.zeta.ui.components.miuix

import com.dzshzx.zeta.sourcesMatching
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * Android 端禁止引入固定曲率圆角、折射着色器液态玻璃、关闭轻量化超椭圆限制或横向滚动边缘渐隐：
 * - Android 常规组件用 [SquircleShape] / [AbsoluteSquircleShape] / [drawSquircleRect] / Miuix
 *   `squircle*`，柔光玻璃层用 `GlassShape`（默认 `smoothing = 1f`）搭配 [ContinuousRoundedShape]；正圆与胶囊用
 *   `CircleShape`。
 */
class ShapeSourcesTest {
    private val fixedCurvature =
        Regex(
            """\b(RoundedCornerShape|AbsoluteRoundedCornerShape|drawRoundRect|addRoundRect)\b|smoothing\s*=\s*0(?:\.0+)?[fF]\b""",
        )

    private val directGlassDialogButton =
        Regex(
            """^import top\.yukonga\.miuix\.kmp\.glass\.(GlassDialogButton|\*)$|\bGlassDialogButton\s*\(""",
        )

    private val directGlassDialog =
        Regex("""^import top\.yukonga\.miuix\.kmp\.glass\.(GlassDialog|\*)$|\bGlassDialog\s*\(""")

    private val directGlassPanel =
        Regex("""^import top\.yukonga\.miuix\.kmp\.glass\.(glassPanel|\*)$|\.glassPanel\s*\(""")

    private val directGlassCard =
        Regex("""^import top\.yukonga\.miuix\.kmp\.glass\.(GlassCard|\*)$|\bGlassCard\s*\(""")

    private val refractiveGlass = Regex("""\bshading\s*=\s*true\b|\bblurWithFullBackdrop\b""")

    private val shaderSquircleEnabled = Regex("""\bLocalSquircleEnabled\s+provides\s+true\b""")

    private val horizontalOverflowFade =
        Regex("""\.overflowFade\s*\([^)]*Orientation\.Horizontal|\bfadeHorizontalEdge\b""")

    private val revealOffscreenLayer = Regex("""\bsaveLayer(?:Alpha)?\b""")

    @Test
    fun noFixedCurvatureShapesInAppSources() =
        assertEquals(
            "改用 SquircleShape / AbsoluteSquircleShape / ContinuousRoundedShape / drawSquircleRect 或 CircleShape",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", fixedCurvature),
        )

    @Test
    fun noDirectMiuixGlassDialogButton() =
        assertEquals(
            "玻璃对话框按钮统一走 ButtonBar（LocalSquircleEnabled 关闭时 Miuix GlassDialogButton 回退固定圆弧，开启时嵌套着色器蒙版）",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", directGlassDialogButton),
        )

    @Test
    fun noDirectMiuixGlassDialog() =
        assertEquals(
            "对话框统一走 PageDialog（由 Dialogs.kt 锁定 32dp 圆角、底栏对齐与连续曲率回退），不直接调 Miuix GlassDialog",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", directGlassDialog),
        )

    @Test
    fun noDirectMiuixGlassPanelOutsideClearGlass() =
        assertEquals(
            "玻璃面板统一走 ClearGlass 入口（固定深色 shading 与材质），不直接调 Miuix glassPanel",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", directGlassPanel, except = setOf("ClearGlass.kt")),
        )

    @Test
    fun noDirectMiuixGlassCard() =
        assertEquals(
            "玻璃面板内分组卡片统一走 GlassSectionCard（与玻璃外壳同曲率并下发嵌套圆角），不直接调 Miuix GlassCard",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", directGlassCard),
        )

    @Test
    fun noRefractiveShadingInAppSources() =
        assertEquals(
            "全应用已改用 Miuix 降采样柔光玻璃，禁止使用 shading = true 或 blurWithFullBackdrop",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", refractiveGlass),
        )

    @Test
    fun noShaderSquircleEnableInAppSources() =
        assertEquals(
            "ZetaTheme 默认关闭 LocalSquircleEnabled 走轻量路径圆角，禁止在主界面开启着色器超椭圆",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", shaderSquircleEnabled),
        )

    @Test
    fun noHorizontalOverflowFadeInAppSources() =
        assertEquals(
            "横向滚动区直接裁切、不画左右边缘渐隐（仅保留纵向 overflowFade）",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", horizontalOverflowFade),
        )

    @Test
    fun noOffscreenSaveLayerInRevealModifier() =
        assertEquals(
            "流式逐字显现走整字素单次裁剪，禁止在 markdown 显现修饰符分配 saveLayer / saveLayerAlpha",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin/com/dzshzx/zeta/ui/markdown", revealOffscreenLayer),
        )
}
