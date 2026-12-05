package com.dzshzx.zeta.ui.components

import androidx.compose.ui.text.font.FontFamily

/** 平台提供的字体。手机上由 [AndroidFonts] 从 res/font 取。 */
interface Fonts {
    /** 等宽字体：代码、命令、路径、日志用。 */
    val mono: FontFamily
}

/**
 * 随包的等宽字体 JetBrains Mono NL（无连字版：命令里的 `->`、`!=` 照原样一个字一个字显示），只有常规和粗体两档，别的字重和斜体按 Compose
 * 的字体匹配规则合成；等宽字体里没有的字（中日韩文字等）由系统字体逐字回退。不用 `FontFamily.Monospace`：部分系统把它映射成比例字体。 第一次读取时才建，之前不碰资源。
 */
val MonoFont: FontFamily by lazy { AndroidFonts().mono }
