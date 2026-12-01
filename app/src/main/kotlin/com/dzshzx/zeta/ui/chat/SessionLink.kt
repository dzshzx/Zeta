package com.dzshzx.zeta.ui.chat

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context

/**
 * 「更多」菜单里「复制会话链接」的动作：把中枢给的会话链接 [link] 放进剪贴板（Android 13 起系统自己会提示已复制）。 [link] 为空（还没有会话号的空白新对话）时为
 * null，菜单里没有这一项。
 */
internal fun copySessionLinkAction(context: Context, link: String): (() -> Unit)? =
    if (link.isEmpty()) null
    else {
        {
            (context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager)
                .setPrimaryClip(
                    ClipData.newPlainText("session link", link),
                )
        }
    }
