package com.dzshzx.zeta.ui.components

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuItem
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuKeys
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuSession
import androidx.compose.foundation.text.contextmenu.provider.TextContextMenuDataProvider
import androidx.compose.foundation.text.contextmenu.provider.TextContextMenuProvider
import com.dzshzx.zeta.ui.ComposeUiTest
import kotlin.coroutines.resume
import kotlinx.coroutines.CancellableContinuation
import kotlinx.coroutines.suspendCancellableCoroutine
import org.junit.Assert.assertTrue

internal class RecordingToolbarProvider : TextContextMenuProvider {
    private var currentProvider: TextContextMenuDataProvider? = null
    private var currentContinuation: CancellableContinuation<Unit>? = null

    private fun findItem(key: Any): TextContextMenuItem? =
        currentProvider?.data()?.components?.filterIsInstance<TextContextMenuItem>()?.firstOrNull {
            it.key == key
        }

    val hasCopy: Boolean
        get() = findItem(TextContextMenuKeys.CopyKey) != null

    fun clickCopy(): Boolean = click(TextContextMenuKeys.CopyKey)

    fun clickSelectAll(): Boolean = click(TextContextMenuKeys.SelectAllKey)

    fun close() {
        currentContinuation?.takeIf { it.isActive }?.resume(Unit)
    }

    private fun click(key: Any): Boolean {
        val item = findItem(key) ?: return false
        val session =
            object : TextContextMenuSession {
                override fun close() {
                    this@RecordingToolbarProvider.close()
                }
            }
        item.onClick(session)
        return true
    }

    override suspend fun showTextContextMenu(dataProvider: TextContextMenuDataProvider) {
        currentProvider = dataProvider
        try {
            suspendCancellableCoroutine { cont -> currentContinuation = cont }
        } finally {
            if (currentProvider === dataProvider) {
                currentProvider = null
                currentContinuation = null
            }
        }
    }
}

internal fun ComposeUiTest.copySelection(
    toolbar: RecordingToolbarProvider,
    selectAll: Boolean = false,
): String {
    copyText(app, "", "")
    if (selectAll) {
        assertTrue("全选菜单应可用", toolbar.clickSelectAll())
        advanceUi(200)
    }
    assertTrue("复制菜单应可用", toolbar.clickCopy())
    advanceUi(200)
    val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    return clipboard.primaryClip?.getItemAt(0)?.coerceToText(app)?.toString().orEmpty()
}
