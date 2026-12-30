package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.MonoFont
import org.junit.Assert.assertEquals
import org.junit.Test
import top.yukonga.miuix.kmp.theme.defaultTextStyles

/** 锁定 MonoBlock 与 FoldHeader 等宽分支的 18sp 行高契约，防止回归到 CodeCompact(17sp) 或 Micro(14sp)。 */
class MonoTypographyRegressionTest {
    private val footnote2 = defaultTextStyles().footnote2
    private val caption =
        footnote2.copy(
            fontSize = 12.sp,
            lineHeight = 16.sp,
            lineHeightStyle = EditorialLineHeightStyle,
            fontFeatureSettings = "tnum",
        )
    private val micro =
        footnote2.copy(
            lineHeight = 14.sp,
            lineHeightStyle = EditorialLineHeightStyle,
            fontFeatureSettings = "tnum",
        )

    @Test
    fun monoBlockNonPageStyleKeeps18spLineHeight() {
        val style = monoBlockTextStyle(onPage = false, captionStyle = caption)
        assertEquals(12.sp, style.fontSize)
        assertEquals(18.sp, style.lineHeight)
        assertEquals(MonoFont, style.fontFamily)
        assertEquals(EditorialLineHeightStyle, style.lineHeightStyle)
    }

    @Test
    fun monoBlockOnPageStyleKeeps16spLineHeight() {
        val style = monoBlockTextStyle(onPage = true, captionStyle = caption)
        assertEquals(12.sp, style.fontSize)
        assertEquals(16.sp, style.lineHeight)
        assertEquals(MonoFont, style.fontFamily)
        assertEquals(EditorialLineHeightStyle, style.lineHeightStyle)
    }

    @Test
    fun foldHeaderMonoHintKeeps18spLineHeightAnd11spFontSize() {
        val hintColor = Color(0xFF666666)
        val style =
            foldHintTextStyle(
                hintMono = true,
                smallStyle = caption,
                microStyle = micro,
                color = hintColor,
            )
        assertEquals(11.sp, style.fontSize)
        assertEquals(18.sp, style.lineHeight)
        assertEquals(MonoFont, style.fontFamily)
        assertEquals(EditorialLineHeightStyle, style.lineHeightStyle)
        assertEquals(hintColor, style.color)
    }

    @Test
    fun foldHeaderPlainHintPreservesCaptionStyle() {
        val hintColor = Color(0xFF666666)
        val style =
            foldHintTextStyle(
                hintMono = false,
                smallStyle = caption,
                microStyle = micro,
                color = hintColor,
            )
        assertEquals(12.sp, style.fontSize)
        assertEquals(16.sp, style.lineHeight)
        assertEquals(hintColor, style.color)
    }
}
