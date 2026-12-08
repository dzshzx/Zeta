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
