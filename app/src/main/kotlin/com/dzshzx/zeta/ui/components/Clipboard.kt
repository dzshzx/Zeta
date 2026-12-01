package com.dzshzx.zeta.ui.components

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context

/** 把一段文字 [text] 放进剪贴板（Android 13 起系统自己会提示已复制）。[label] 是交给系统的说明，界面上不显示。 */
internal fun copyText(context: Context, label: String, text: String) {
    (context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager).setPrimaryClip(
        ClipData.newPlainText(label, text),
    )
}
