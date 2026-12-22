package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.markdown.markdownToPlainText
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 打开消息自由选字面板的会话级回调；未提供时隐藏入口。 */
internal val LocalSelectText = staticCompositionLocalOf<((String) -> Unit)?> { null }

/**
 * 自由选字面板：脱离聊天列表垂直滚动竞争，用原生 [SelectionContainer] 支持任意片段拖选， 顶部常驻「纯文本 / Markdown」分段切换，底部常驻「关闭 /
 * 复制全部」操作栏。
 */
@Composable
internal fun SelectTextSheet(
    text: String?,
    onDismiss: () -> Unit,
) {
    val shown = rememberRetained(text)
    val context = LocalContext.current
    var modeIndex by remember(shown) { mutableIntStateOf(0) }
    LaunchedEffect(text != null) {
        if (text != null) modeIndex = 0
    }
    val plain = remember(shown) { shown?.let(::markdownToPlainText).orEmpty() }
    val displayed = if (modeIndex == 0) plain else shown.orEmpty()
    PageBottomSheet(
        show = text != null,
        onDismissRequest = onDismiss,
        title = Strings.chatSelectText(),
        headerBottomContent = {
            SegmentedTabs(
                tabs =
                    listOf(
                        Strings.chatSelectTextModePlain(),
                        Strings.chatSelectTextModeMarkdown(),
                    ),
                selectedIndex = modeIndex,
                onSelect = { modeIndex = it },
            )
        },
        bottomBar = {
            ButtonBar(
                ButtonBarAction(Strings.commonClose(), onClick = onDismiss),
                ButtonBarAction(Strings.chatCopyAll(), role = ButtonRole.Primary) {
                    copyText(context, "text", displayed)
                    onDismiss()
                },
            )
        },
    ) {
        if (shown != null) {
            SelectionContainer(modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = displayed,
                    style = MiuixTheme.textStyles.body1,
                    color = MiuixTheme.colorScheme.onBackground,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }
}
