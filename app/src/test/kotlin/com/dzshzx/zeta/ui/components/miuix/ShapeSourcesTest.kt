package com.dzshzx.zeta.ui.components.miuix

import com.dzshzx.zeta.sourcesMatching
import org.junit.Assert.assertEquals
import org.junit.Test

class ShapeSourcesTest {
    private val miuixGlassOrBlur =
        Regex(
            """^import top\.yukonga\.miuix\.kmp\.(glass|blur)\.|\b(ClearGlass|clearGlass|clearPanelGlass|ClearGlassButton|rememberLayerBackdrop|layerBackdrop|drawBackdrop|PageLayerBackdrop|pageBlurSource|rememberPageBackdrop)\b""",
        )

    private val refractiveGlass = Regex("""\bshading\s*=\s*true\b|\bblurWithFullBackdrop\b""")

    private val squircleDisabled = Regex("""\bLocalSquircleEnabled\s+provides\s+false\b""")

    private val horizontalOverflowFade =
        Regex("""\.overflowFade\s*\([^)]*Orientation\.Horizontal|\bfadeHorizontalEdge\b""")

    private val revealOffscreenLayer = Regex("""\bsaveLayer(?:Alpha)?\b""")

    @Test
    fun noMiuixGlassOrBackdropSamplingInAppSources() =
        assertEquals(
            "全应用已采用 B2 纯实色 + 0.5dp 描边，禁止引入 miuix-glass / miuix-blur / ClearGlass 或实时背景录制",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", miuixGlassOrBlur),
        )

    @Test
    fun noRefractiveShadingInAppSources() =
        assertEquals(
            "全应用禁止使用 shading = true 或 blurWithFullBackdrop",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", refractiveGlass),
        )

    @Test
    fun localSquircleDisabledOnlyInZetaTheme() =
        assertEquals(
            "Miuix 0.9.5-rc06 的超椭圆裁切会触发离屏 RenderTarget，须统一由 ZetaTheme.kt 关闭并禁止在业务文件零散覆写",
            listOf("ZetaTheme.kt"),
            sourcesMatching("src/main/kotlin", squircleDisabled),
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
