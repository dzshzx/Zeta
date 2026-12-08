package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable

/** 需要界面二次确认的操作提示（对应 `hub.ActionConfirm`），标题、说明与确认按钮文案均由中枢按当前界面语言算出。 */
@Immutable
data class ActionConfirm(
    val title: String,
    val summary: String,
    val button: String,
)
