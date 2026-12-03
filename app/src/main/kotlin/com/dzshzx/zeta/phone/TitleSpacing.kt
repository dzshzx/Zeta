package com.dzshzx.zeta.phone

import com.dzshzx.zeta.i18n.UiLanguage

// 手机操作步骤标题里拼进去的名字（控件、应用、开关）和中文之间的空格：屏幕操作、设备操作的标题共用。

/** 中文和紧跟着的英文、数字、括号之间空一格（「点按 id=search」「打开 Wi-Fi」），和中文之间不空（「点按控件 3」）。只在界面是中文时有：英文的句子里本来就带空格。 */
internal fun titleGap(next: String): String =
    if (
        UiLanguage.current == UiLanguage.SOURCE && next.firstOrNull()?.let { it.code < 128 } == true
    )
        " "
    else ""

/** 夹在两段中文之间：两头是英文、数字时各空一格（「等 com.android.settings 打开」「等微信打开」）。 */
internal fun titleSpaced(word: String): String = titleGap(word) + word + titleGap(word.takeLast(1))
