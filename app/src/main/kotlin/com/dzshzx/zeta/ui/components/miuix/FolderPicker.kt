package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 子文件夹列表的最大高度：列表放在对话框底座的滚动区域里，LazyColumn 必须有高度上限。 */
private val FolderListMaxHeight = 240.dp

/**
 * 目录浏览对话框的内容：路径输入框（标题 [pathLabel]）、系统选择器链接、[path] 下的子文件夹列表（[entries] 为 null 时是载入中）， 下面接
 * [footer]（各对话框自己的说明行、输入框）。点子文件夹、返回上一层、在输入框按前往都走 [onNavigate]。
 */
@Composable
fun FolderBrowserContent(
    path: String,
    input: String,
    onInputChange: (String) -> Unit,
    entries: List<String>?,
    browseError: String?,
    pathLabel: String,
    onNavigate: (String) -> Unit,
    onSystemPicker: () -> Unit,
    footer: @Composable ColumnScope.() -> Unit,
) {
    Column(Modifier.fillMaxWidth()) {
        DialogTextField(
            value = input,
            onValueChange = onInputChange,
            title = pathLabel,
            showClearButton = true,
            keyboardOptions =
                KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
            keyboardActions = KeyboardActions(onGo = { onNavigate(input) }),
        )
        LinkText(
            text = Strings.setupSharedSystemPicker(),
            onClick = onSystemPicker,
            style = MiuixTheme.textStyles.footnote1,
            modifier = Modifier.padding(vertical = 8.dp),
        )
        browseError?.let { SmallNote(it, Modifier.padding(vertical = 8.dp), error = true) }
        PickerList(
            modifier =
                Modifier.fillMaxWidth().heightIn(max = FolderListMaxHeight).padding(top = 8.dp),
        ) {
            folderEntries(path, entries, browseError, onNavigate)
        }
        footer()
    }
}

private fun LazyListScope.folderEntries(
    path: String,
    entries: List<String>?,
    browseError: String?,
    onNavigate: (String) -> Unit,
) {
    if (path != "/") {
        item(key = "..") {
            FolderRow("../") { onNavigate(path.substringBeforeLast('/').ifEmpty { "/" }) }
        }
    }
    when {
        entries == null -> item(key = "loading") { LoadingPlaceholder() }
        entries.isEmpty() && browseError == null ->
            item(key = "empty") {
                SmallNote(Strings.setupSharedNoSubfolders(), Modifier.padding(vertical = 8.dp))
            }
        else ->
            items(entries, key = { it }) { entry ->
                FolderRow(entry) { onNavigate(path.trimEnd('/') + "/" + entry) }
            }
    }
}

@Composable
private fun FolderRow(label: String, onClick: () -> Unit) {
    PickerRow(title = label, onClick = onClick, icon = MiuixSymbolIcons.Folder, monospace = true)
}
