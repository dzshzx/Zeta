package com.dzshzx.zeta.ui.markdown

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import com.dzshzx.zeta.core.fileUrlPath
import com.dzshzx.zeta.ui.components.copyText

private const val FILE_SCHEME = "file:"
private const val PATH_LABEL = "path"

/**
 * Markdown 内容里的链接点击：`file://` 链接不打开，能还原出主机路径的把路径放进剪贴板（Android 13 起系统自己会提示已复制），
 * 还原不出的什么都不做；其余交给外层原来的处理器打开（悬浮窗里由悬浮窗换上自己的处理器），没有能处理的应用等打开失败静默忽略。
 */
internal class MarkdownUriHandler(private val outer: UriHandler, private val context: Context) :
    UriHandler {
    override fun openUri(uri: String) {
        if (uri.trimStart().startsWith(FILE_SCHEME, ignoreCase = true)) {
            fileUrlPath(uri)?.let { copyText(context, PATH_LABEL, it) }
            return
        }
        runCatching { outer.openUri(uri) }
    }
}

/** 在 [content] 范围内换上 Markdown 的链接处理器。 */
@Composable
internal fun ProvideMarkdownLinks(content: @Composable () -> Unit) {
    val outer = LocalUriHandler.current
    val context = LocalContext.current
    val handler = remember(outer, context) { MarkdownUriHandler(outer, context) }
    CompositionLocalProvider(LocalUriHandler provides handler, content = content)
}
