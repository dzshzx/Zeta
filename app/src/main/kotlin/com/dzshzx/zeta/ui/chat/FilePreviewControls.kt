package com.dzshzx.zeta.ui.chat

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.copyableFileName
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.FileExporter
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import java.io.File

/** 预览页按当前内容和文件可用性排列操作。没有可用操作时不显示「更多」。 */
@Composable
internal fun FilePreviewMenu(content: FilePreviewMenuScope.() -> Unit) {
    val context = LocalContext.current
    val items = buildList<MenuItem> { FilePreviewMenuScope(context, this).content() }
    if (items.isNotEmpty()) TopBarMoreMenu(listOf(MenuEntry(items = items)))
}

internal class FilePreviewMenuScope(
    private val clipboardContext: Context,
    private val items: MutableList<MenuItem>,
) {
    fun action(text: String, icon: ImageVector, onClick: () -> Unit) {
        items += MenuItem(text, icon, onClick = onClick)
    }

    fun copyPath(path: String) {
        if (path.isBlank()) return
        items +=
            MenuItem(
                Strings.chatCopyFilePath(),
                MiuixSymbolIcons.Copy,
                onClick = { copyText(clipboardContext, "path", path) },
            )
        val fileName = copyableFileName(path) ?: return
        items +=
            MenuItem(
                Strings.chatCopyFileName(),
                MiuixSymbolIcons.Copy,
                onClick = { copyText(clipboardContext, "filename", fileName) },
            )
    }

    fun copyAll(label: String, text: String) {
        items +=
            MenuItem(
                Strings.markdownCopyAll(),
                MiuixSymbolIcons.Copy,
                onClick = { copyText(clipboardContext, label, text) },
            )
    }

    fun wrapToggle(selected: Boolean, onToggle: () -> Unit) {
        toggle(Strings.markdownWrapLines(), ZetaIcons.WrapText, selected, onToggle)
    }

    fun toggle(text: String, icon: ImageVector, selected: Boolean, onToggle: () -> Unit) {
        items += MenuItem(text, icon, selected = selected, onClick = onToggle)
    }

    fun export(
        onSaveLocal: () -> Unit,
        onOpenOther: () -> Unit,
        onShare: () -> Unit,
        openIcon: ImageVector = MiuixSymbolIcons.File,
    ) {
        items += MenuItem(Strings.fileSaveToDevice(), MiuixSymbolIcons.Download, onSaveLocal)
        items += MenuItem(Strings.fileOpenWithOtherApp(), openIcon, onOpenOther)
        items += MenuItem(Strings.chatShare(), MiuixSymbolIcons.Share, onShare)
    }

    /** 统一处理「保存到本地 / 其他应用打开 / 分享」的三路文件来源分派（本地缓存 > 远端文件 > 内存文本）。 */
    fun exportDocument(
        exporter: FileExporter,
        backend: String,
        path: String,
        fileName: String,
        mime: String,
        title: String,
        text: String,
        localFile: File? = null,
    ) {
        export(
            onSaveLocal = {
                val existing = localFile?.takeIf { it.isFile }
                when {
                    existing != null -> exporter.saveLocalFile(existing, fileName, mime)
                    path.isNotEmpty() -> exporter.saveRemoteFile(backend, path, fileName, mime)
                    else ->
                        exporter.withDocumentFile(backend, path, fileName, text) {
                            exporter.saveLocalFile(it, fileName, mime)
                        }
                }
            },
            onOpenOther = {
                exporter.withDocumentFile(backend, path, fileName, text, localFile) {
                    exporter.openLocalWithOtherApp(it, mime, title)
                }
            },
            onShare = {
                exporter.withDocumentFile(backend, path, fileName, text, localFile) {
                    exporter.shareLocalFile(it, mime, title)
                }
            },
        )
    }
}
