package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.MonoFont
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.InfiniteProgressIndicator
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.icon.MiuixIcons
import top.yukonga.miuix.kmp.icon.extended.Folder
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 对话框里一层层点选目录（添加共享文件夹、引用手机上的文件夹）：Miuix 没有对话框里的目录列表，自己排。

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
        // 次要操作做成链接，不在按钮栏上放第三个按钮：三个按钮挤在一行放不下字
        LinkText(
            text = Strings.setupSharedSystemPicker(),
            onClick = onSystemPicker,
            style = MiuixTheme.textStyles.footnote1,
            modifier = Modifier.padding(vertical = 8.dp),
        )
        browseError?.let { FolderPickerNote(it, error = true) }
        LazyColumn(
            modifier =
                Modifier.fillMaxWidth().heightIn(max = FolderListMaxHeight).padding(top = 8.dp),
        ) {
            folderEntries(path, entries, browseError, onNavigate)
        }
        footer()
    }
}

/** 子文件夹列表：不在根目录时先是返回上一层，然后是载入中、空目录的说明或各个子文件夹。 */
private fun LazyListScope.folderEntries(
    path: String,
    entries: List<String>?,
    browseError: String?,
    onNavigate: (String) -> Unit,
) {
    if (path != "/") {
        item(key = "..") {
            FolderPickerRow("../") { onNavigate(path.substringBeforeLast('/').ifEmpty { "/" }) }
        }
    }
    when {
        entries == null ->
            item(key = "loading") {
                Box(
                    modifier = Modifier.fillMaxWidth().padding(vertical = 24.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    InfiniteProgressIndicator(size = 20.dp)
                }
            }
        entries.isEmpty() && browseError == null ->
            item(key = "empty") { FolderPickerNote(Strings.setupSharedNoSubfolders()) }
        else ->
            items(entries, key = { it }) { entry ->
                FolderPickerRow(entry) { onNavigate(path.trimEnd('/') + "/" + entry) }
            }
    }
}

/** 目录列表的一行：主题色的文件夹图标加等宽的名字，点了进去。 */
@Composable
private fun FolderPickerRow(label: String, onClick: () -> Unit) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        modifier =
            Modifier.fillMaxWidth()
                .clip(RoundedCornerShape(10.dp))
                .clickable(onClick = onClick)
                .padding(vertical = 10.dp, horizontal = 6.dp),
    ) {
        Icon(
            imageVector = MiuixIcons.Folder,
            contentDescription = null,
            modifier = Modifier.size(18.dp),
            tint = MiuixTheme.colorScheme.primary,
        )
        Text(
            text = label,
            style = MiuixTheme.textStyles.body2.copy(fontFamily = MonoFont),
            color = MiuixTheme.colorScheme.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/** 目录列表上下的一句小字：没有子目录、读不出来、填得不对；[error] 时是错误色。 */
@Composable
fun FolderPickerNote(text: String, error: Boolean = false) {
    Text(
        text = text,
        style = MiuixTheme.textStyles.footnote1,
        color =
            if (error) MiuixTheme.colorScheme.error else MiuixTheme.colorScheme.onBackgroundVariant,
        modifier = Modifier.padding(vertical = 8.dp),
    )
}
