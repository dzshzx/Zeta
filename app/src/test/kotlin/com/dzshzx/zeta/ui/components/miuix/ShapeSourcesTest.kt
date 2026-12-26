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

    private val rawDisableSelection = Regex("""\bDisableSelection\b""")

    private val horizontalOverflowFade =
        Regex("""\.overflowFade\s*\([^)]*Orientation\.Horizontal|\bfadeHorizontalEdge\b""")

    private val revealOffscreenLayer = Regex("""\bsaveLayer(?:Alpha)?\b""")

    private val legacySquircleModifiers = Regex("""\b(squircleSurface|squircleClip)\b""")

    private val miuixCardImport = Regex("""^import top\.yukonga\.miuix\.kmp\.basic\.Card\b""")

    @Test
    fun noMiuixGlassOrBackdropSamplingInAppSources() =
        assertEquals(
            "全应用已采用 HyperOS 4.0 轻量半透明陶瓷表面（SolidSurface），禁止引入 miuix-glass / miuix-blur / ClearGlass 或实时背景录制",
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
    fun localSquircleNotDisabledInAppSources() =
        assertEquals(
            "全应用已在 ZetaTheme.kt 统一启用 Miuix 原生超椭圆，禁止在源码中关闭 LocalSquircleEnabled",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", squircleDisabled),
        )

    @Test
    fun rawDisableSelectionOnlyInTextSelectionWrapper() =
        assertEquals(
            "业务代码禁直接调用裸 DisableSelection（会漏清 LocalSelectableBlockRegistry 导致串选），统一改用 DisableTextSelection",
            listOf("TextSelection.kt"),
            sourcesMatching("src/main/kotlin", rawDisableSelection),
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

    @Test
    fun noLegacySquircleModifiersInAppSources() =
        assertEquals(
            "全仓禁止使用离屏 squircleSurface / squircleClip，改用 squircleBackground / clip(rememberSquircleShape(...)) / rememberSquircleIndication",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", legacySquircleModifiers),
        )

    @Test
    fun noMiuixCardImportInAppSources() =
        assertEquals(
            "全仓禁止直接导入离屏 Miuix Card，改用零离屏 ZetaCard",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", miuixCardImport),
        )
}
