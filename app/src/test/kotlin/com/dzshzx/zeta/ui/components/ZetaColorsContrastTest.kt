package com.dzshzx.zeta.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.compositeOver
import com.dzshzx.zeta.ui.chat.diffPalette
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.darkColorScheme
import top.yukonga.miuix.kmp.theme.lightColorScheme

/** 纯 JVM WCAG AA 对比度与表面明度阶梯校验（无 Robolectric，亚秒级执行）。 */
class ZetaColorsContrastTest {
    private val light = lightColorScheme()
    private val dark = darkColorScheme()

    @Test
    fun miuixBaselineSurfacesMatchExpectedUpstreamValues() {
        assertEquals(Color(0xFFF7F7F7), light.surface)
        assertEquals(Color(0xFF000000), dark.surface)
    }

    @Test
    fun surfaceLuminanceLadderAndOpacityInvariantsHold() {
        // 二级叠层菜单必须 100% 不透明以防双层叠透
        assertEquals(1f, light.solidSecondaryPopupFill.alpha, 0f)
        assertEquals(1f, dark.solidSecondaryPopupFill.alpha, 0f)

        // 深色 True OLED 表面阶梯：#000000 < panelFill < capsule/floatPanel < panelCard < searchCapsule
        val base = relativeLuminance(dark.surface)
        val panelFill = relativeLuminance(dark.solidPanelFill.compositeOver(dark.surface))
        val capsule = relativeLuminance(dark.solidCapsuleFill.compositeOver(dark.surface))
        val floatPanel = relativeLuminance(dark.solidFloatPanelFill.compositeOver(dark.surface))
        val panelCard = relativeLuminance(dark.solidPanelCardFill.compositeOver(dark.surface))
        val searchCapsule =
            relativeLuminance(dark.solidSearchCapsuleFill.compositeOver(dark.surface))

        assertTrue("panelFill($panelFill) > surface($base)", panelFill > base)
        assertTrue("capsule($capsule) > panelFill($panelFill)", capsule > panelFill)
        assertEquals(capsule, floatPanel, 0.0001)
        assertTrue("panelCard($panelCard) > capsule($capsule)", panelCard > capsule)
        assertTrue(
            "searchCapsule($searchCapsule) > panelCard($panelCard)",
            searchCapsule > panelCard,
        )

        // 浅色搜索胶囊须明显低于浮层白底
        val lightCapsule = relativeLuminance(light.solidCapsuleFill.compositeOver(light.surface))
        val lightSearch =
            relativeLuminance(light.solidSearchCapsuleFill.compositeOver(light.surface))
        assertTrue(
            "light searchCapsule($lightSearch) < capsule($lightCapsule)",
            lightSearch < lightCapsule,
        )
    }

    @Test
    fun zetaOwnedColorsPassWcagAaOnLightAndDarkSurfaces() {
        checkScheme("light", light)
        checkScheme("dark", dark)
    }

    @Test
    fun diffSyntaxAndTextPassWcagAaOnLineAndWordHighlights() {
        val failures = mutableListOf<String>()
        for ((scheme, colors) in listOf("light" to light, "dark" to dark)) {
            val palette =
                diffPalette(
                    dark = colors.isDark,
                    ink = colors.onBackground,
                    error = colors.diffRemoved,
                    success = colors.success,
                    added = colors.diffAdded,
                )
            val syntaxTokens =
                listOf(
                    "syntaxKeyword" to colors.syntaxKeyword,
                    "syntaxString" to colors.syntaxString,
                    "syntaxComment" to colors.syntaxComment,
                    "syntaxNumber" to colors.syntaxNumber,
                    "syntaxType" to colors.syntaxType,
                    "syntaxFunction" to colors.syntaxFunction,
                    "syntaxAnnotation" to colors.syntaxAnnotation,
                )
            for ((baseName, base) in
                listOf("surface" to colors.surface, "card" to colors.surfaceContainer)) {
                val addedBg = palette.addedBackground.compositeOver(base)
                val removedBg = palette.removedBackground.compositeOver(base)
                val addedWordBg = palette.addedWordBackground.compositeOver(addedBg)
                val removedWordBg = palette.removedWordBackground.compositeOver(removedBg)
                val diffBgs =
                    listOf(
                        "addedBg@$baseName" to addedBg,
                        "removedBg@$baseName" to removedBg,
                        "addedWordBg@$baseName" to addedWordBg,
                        "removedWordBg@$baseName" to removedWordBg,
                    )
                for ((token, fg) in syntaxTokens + ("diffPalette.text" to palette.text)) {
                    for ((bgName, bg) in diffBgs) {
                        val ratio = contrastRatio(fg.compositeOver(bg), bg)
                        if (ratio < 4.5) {
                            failures +=
                                "[$scheme] $token on $bgName: ${"%.3f".format(ratio)}:1 < 4.5:1 " +
                                    "(fg=${hex(fg)}, bg=${hex(bg)})"
                        }
                    }
                }
                for ((token, fg, bgName, bg) in
                    listOf(
                        Quad("diffPalette.added", palette.added, "addedBg@$baseName", addedBg),
                        Quad(
                            "diffPalette.removed",
                            palette.removed,
                            "removedBg@$baseName",
                            removedBg,
                        ),
                    )) {
                    val ratio = contrastRatio(fg.compositeOver(bg), bg)
                    if (ratio < 4.5) {
                        failures +=
                            "[$scheme] $token on $bgName: ${"%.3f".format(ratio)}:1 < 4.5:1 " +
                                "(fg=${hex(fg)}, bg=${hex(bg)})"
                    }
                }
            }
        }
        assertTrue(
            "Diff WCAG AA 对比度不足（${failures.size} 处）：\n${failures.joinToString("\n")}",
            failures.isEmpty(),
        )
    }

    private data class Quad(val token: String, val fg: Color, val bgName: String, val bg: Color)

    private fun checkScheme(name: String, colors: Colors) {
        val surface = colors.surface
        val card = colors.surfaceContainer
        val panelCard = colors.solidPanelCardFill.compositeOver(colors.surface)
        val capsule = colors.solidCapsuleFill.compositeOver(colors.surface)
        val floatPanel = colors.solidFloatPanelFill.compositeOver(colors.surface)
        val searchCapsule = colors.solidSearchCapsuleFill.compositeOver(colors.surface)

        val coreSurfaces =
            listOf(
                "surface" to surface,
                "card" to card,
                "panelCard" to panelCard,
                "capsule" to capsule,
                "searchCapsule" to searchCapsule,
            )
        val tintSurfaces =
            listOf(
                "surface" to surface,
                "card" to card,
                "panelCard" to panelCard,
            )
        val codeSurfaces =
            listOf(
                "surface" to surface,
                "card" to card,
                "fill8@surface" to colors.fill8.compositeOver(surface),
                "fill8@card" to colors.fill8.compositeOver(card),
            )
        val placeholderSurfaces =
            listOf(
                "surface" to surface,
                "card" to card,
                "floatPanel" to floatPanel,
                "searchCapsule" to searchCapsule,
                "tonal@card" to colors.tonalFill.compositeOver(card),
            )

        // 图形语义色 ≥ 3.0:1
        val graphicTokens =
            listOf(
                "success" to colors.success,
                "StatusTone.Success(graphic)" to statusColor(StatusTone.Success, colors),
                "StatusTone.Warning(graphic)" to statusColor(StatusTone.Warning, colors),
                "StatusTone.AwaitingUser(graphic)" to statusColor(StatusTone.AwaitingUser, colors),
                "StatusTone.UserControl(graphic)" to statusColor(StatusTone.UserControl, colors),
            )
        for ((token, fg) in graphicTokens) {
            for ((bgName, bg) in coreSurfaces) {
                assertContrast(name, token, fg, bgName, bg, 3.0)
            }
        }

        // 文字语义色（含 tintFill(0.14) 淡底）≥ 4.5:1
        val textTones =
            listOf(
                "StatusTone.Success(text)" to statusTextColor(StatusTone.Success, colors),
                "StatusTone.Warning(text)" to statusTextColor(StatusTone.Warning, colors),
                "StatusTone.AwaitingUser(text)" to statusTextColor(StatusTone.AwaitingUser, colors),
                "StatusTone.UserControl(text)" to statusTextColor(StatusTone.UserControl, colors),
            )
        for ((token, fg) in textTones) {
            for ((bgName, bg) in coreSurfaces) {
                assertContrast(name, token, fg, bgName, bg, 4.5)
            }
            for ((bgName, bg) in tintSurfaces) {
                val tinted = colors.tintFill(fg, 0.14f).compositeOver(bg)
                assertContrast(name, token, fg, "tint(0.14)@$bgName", tinted, 4.5)
            }
        }

        // diffAdded（含 tintFill(0.12) 淡底）≥ 4.5:1
        val diffAdd = colors.diffAdded
        for ((bgName, bg) in listOf("surface" to surface, "card" to card)) {
            assertContrast(name, "diffAdded", diffAdd, bgName, bg, 4.5)
            val tinted = colors.tintFill(diffAdd, 0.12f).compositeOver(bg)
            assertContrast(name, "diffAdded", diffAdd, "tint(0.12)@$bgName", tinted, 4.5)
        }

        // fieldPlaceholder ≥ 4.5:1
        for ((bgName, bg) in placeholderSurfaces) {
            val fg = colors.fieldPlaceholder.compositeOver(bg)
            assertContrast(name, "fieldPlaceholder", fg, bgName, bg, 4.5)
        }

        // 7 个语法高亮色在 surface / card 及 fill8 叠底上 ≥ 4.5:1
        val syntaxTokens =
            listOf(
                "syntaxKeyword" to colors.syntaxKeyword,
                "syntaxString" to colors.syntaxString,
                "syntaxComment" to colors.syntaxComment,
                "syntaxNumber" to colors.syntaxNumber,
                "syntaxType" to colors.syntaxType,
                "syntaxFunction" to colors.syntaxFunction,
                "syntaxAnnotation" to colors.syntaxAnnotation,
            )
        for ((token, fg) in syntaxTokens) {
            for ((bgName, bg) in codeSurfaces) {
                assertContrast(name, token, fg, bgName, bg, 4.5)
            }
        }
    }

    private fun assertContrast(
        scheme: String,
        token: String,
        fg: Color,
        bgName: String,
        bg: Color,
        minRatio: Double,
    ) {
        val ratio = contrastRatio(fg.compositeOver(bg), bg)
        assertTrue(
            "[$scheme] $token on $bgName 对比度不足：${"%.2f".format(ratio)}:1 < $minRatio:1 " +
                "(fg=${hex(fg)}, bg=${hex(bg)})",
            ratio >= minRatio,
        )
    }

    private fun contrastRatio(c1: Color, c2: Color): Double {
        val l1 = relativeLuminance(c1)
        val l2 = relativeLuminance(c2)
        return (max(l1, l2) + 0.05) / (min(l1, l2) + 0.05)
    }

    private fun relativeLuminance(c: Color): Double =
        0.2126 * linearize(c.red.toDouble()) +
            0.7152 * linearize(c.green.toDouble()) +
            0.0722 * linearize(c.blue.toDouble())

    private fun linearize(channel: Double): Double =
        if (channel <= 0.04045) channel / 12.92 else ((channel + 0.055) / 1.055).pow(2.4)

    private fun hex(c: Color): String {
        val a = (c.alpha * 255f + 0.5f).toInt().coerceIn(0, 255)
        val r = (c.red * 255f + 0.5f).toInt().coerceIn(0, 255)
        val g = (c.green * 255f + 0.5f).toInt().coerceIn(0, 255)
        val b = (c.blue * 255f + 0.5f).toInt().coerceIn(0, 255)
        return "#%02X%02X%02X%02X".format(a, r, g, b)
    }
}
