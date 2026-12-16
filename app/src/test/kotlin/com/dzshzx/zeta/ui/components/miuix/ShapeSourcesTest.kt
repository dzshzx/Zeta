package com.dzshzx.zeta.ui.components.miuix

import com.dzshzx.zeta.sourcesMatching
import org.junit.Assert.assertEquals
import org.junit.Test

class ShapeSourcesTest {
    private val directGlassDialogButton =
        Regex(
            """^import top\.yukonga\.miuix\.kmp\.glass\.(GlassDialogButton|\*)$|\bGlassDialogButton\s*\(""",
        )

    private val directGlassDialog =
        Regex("""^import top\.yukonga\.miuix\.kmp\.glass\.(GlassDialog|\*)$|\bGlassDialog\s*\(""")

    private val directGlassPanel =
        Regex(
            """^import top\.yukonga\.miuix\.kmp\.glass\.(glassPanel|glassDialogSurface|\*)$|\.(glassPanel|glassDialogSurface)\s*\(|\bglassDialogSurface\s*\(""",
        )

    private val directGlassCard =
        Regex("""^import top\.yukonga\.miuix\.kmp\.glass\.(GlassCard|\*)$|\bGlassCard\s*\(""")

    private val liveBackdropSampling =
        Regex(
            """^import top\.yukonga\.miuix\.kmp\.blur\.|\b(rememberLayerBackdrop|layerBackdrop|drawBackdrop|PageLayerBackdrop|pageBlurSource|rememberPageBackdrop)\b""",
        )

    private val refractiveGlass = Regex("""\bshading\s*=\s*true\b|\bblurWithFullBackdrop\b""")

    private val shaderSquircleEnabled = Regex("""\bLocalSquircleEnabled\s+provides\s+true\b""")

    private val horizontalOverflowFade =
        Regex("""\.overflowFade\s*\([^)]*Orientation\.Horizontal|\bfadeHorizontalEdge\b""")

    private val revealOffscreenLayer = Regex("""\bsaveLayer(?:Alpha)?\b""")

    @Test
    fun noDirectMiuixGlassDialogButton() =
        assertEquals(
            "玻璃对话框按钮统一走 ButtonBar，不直接调 Miuix GlassDialogButton",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", directGlassDialogButton),
        )

    @Test
    fun noDirectMiuixGlassDialog() =
        assertEquals(
            "对话框统一走 PageDialog（由 Dialogs.kt 锁定 32dp 圆角与底栏对齐），不直接调 Miuix GlassDialog",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", directGlassDialog),
        )

    @Test
    fun noDirectMiuixGlassPanel() =
        assertEquals(
            "全应用已改用轻量半透明玻璃 ClearGlass，禁止直接调 Miuix glassPanel / glassDialogSurface",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", directGlassPanel),
        )

    @Test
    fun noLiveBackdropSamplingInAppSources() =
        assertEquals(
            "全应用禁止实时背景录制与毛玻璃采样，统一走 ClearGlass 轻量半透明底色 + 描边 + 缓存阴影",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", liveBackdropSampling),
        )

    @Test
    fun noDirectMiuixGlassCard() =
        assertEquals(
            "玻璃面板内分组卡片统一走 GlassSectionCard，不直接调 Miuix GlassCard",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", directGlassCard),
        )

    @Test
    fun noRefractiveShadingInAppSources() =
        assertEquals(
            "全应用禁止使用 shading = true 或 blurWithFullBackdrop",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", refractiveGlass),
        )

    @Test
    fun noShaderSquircleEnableInAppSources() =
        assertEquals(
            "ZetaTheme 默认关闭 LocalSquircleEnabled 走硬件解析圆角，禁止开启着色器超椭圆",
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
