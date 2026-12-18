package com.dzshzx.zeta.ui.components

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings

/** 把一段文字 [text] 放进剪贴板（Android 13 起系统自己会提示已复制）。[label] 是交给系统的说明，界面上不显示。 */
internal fun copyText(context: Context, label: String, text: String) {
    val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    // 跨进程传递有约 1 MB 的上限，超过时系统直接抛异常
    runCatching { clipboard.setPrimaryClip(ClipData.newPlainText(label, text)) }
        .onFailure { context.showToast(Strings.copyTextTooLong(), long = true) }
}
