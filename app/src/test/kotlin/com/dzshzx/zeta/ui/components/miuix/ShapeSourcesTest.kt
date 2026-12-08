package com.dzshzx.zeta.ui.components.miuix

import com.dzshzx.zeta.sourcesMatching
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Android 与 iOS 端禁止引入固定曲率圆角、关闭液态玻璃连续曲率平滑或在页面里绕开语义圆角档位：
 * - Android 常规组件用 [SquircleShape] / [AbsoluteSquircleShape] / [drawSquircleRect] / Miuix
 *   `squircle*`， 液态玻璃层用 `GlassShape`（默认 `smoothing = 1f`）搭配 [ContinuousRoundedShape]；正圆与胶囊用
 *   `CircleShape`。
 * - iOS 统一使用 `ZetaCorner` 与 `.zetaRect(...)` / `.zetaCapsule`（`ios/Zeta/Views/ZetaCorner.swift`）。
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

    private val rawSwiftCorners =
        Regex(
            """\b(RoundedRectangle\(|UnevenRoundedRectangle\b|Capsule\()|\.rect\(cornerRadius:|\.capsule\b|\.circular\b""",
        )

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
            "Miuix GlassDialogButton 使用固定圆弧，改用 ButtonBar",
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
    fun noRawOrCircularCornerShapesInIosSources() {
        val iosDir = File("../ios/Zeta")
        assertTrue("找不到 iOS 源码目录：${iosDir.path}", iosDir.isDirectory)
        val offending =
            iosDir
                .walk()
                .filter { f -> f.extension == "swift" && f.name != "ZetaCorner.swift" }
                .filter { f -> f.useLines { lines -> lines.any(rawSwiftCorners::containsMatchIn) } }
                .map { it.name }
                .toList()
        assertEquals(
            "iOS 视图统一使用 ZetaCorner 与 .zetaRect(...) / .zetaCapsule",
            emptyList<String>(),
            offending,
        )
    }
}
