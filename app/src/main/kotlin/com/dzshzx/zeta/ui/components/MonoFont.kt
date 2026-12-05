package com.dzshzx.zeta.ui.components

import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import com.dzshzx.zeta.R

/**
 * 随包的等宽字体 JetBrains Mono NL（无连字版：命令里的 `->`、`!=` 照原样一个字一个字显示），只有常规和粗体两档，别的字重和斜体按 Compose
 * 的字体匹配规则合成；等宽字体里没有的字（中日韩文字等）由系统字体逐字回退。不用 `FontFamily.Monospace`：部分系统把它映射成比例字体。 第一次读取时才建，之前不碰资源。
 */
val MonoFont: FontFamily by lazy {
    FontFamily(
        Font(R.font.jetbrains_mono_regular, FontWeight.Normal),
        Font(R.font.jetbrains_mono_bold, FontWeight.Bold),
    )
}
