package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.SavedPromptStore
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.ToastSink
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.isWide
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalPrompts
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogSummaryText
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PickerRow
import com.dzshzx.zeta.ui.components.miuix.RowMoreMenu
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.rememberRetained

/*
 * 常用指令：用户存下来的提问，点一下填进输入框，改一改再发。入口在输入框的“+”菜单里；
 * 长按自己发过的消息可以“收藏”。列表里新建、编辑、上移下移、删除。不进 `/` 菜单，那里是 Claude Code 的斜杠命令。
 */

/** 正在编辑的一条；[id] 为 null 是新建。 */
class PromptDraft(val id: String?, val name: String, val text: String)

/** 聊天页上常用指令的界面状态：列表开没开、在编辑哪条、在等哪条的删除确认。三个对话框一次只开一个，编辑和删除完回到列表。 */
@Stable
class PromptsUi(
    private val store: SavedPromptStore,
    private val toast: ToastSink,
    private val input: TextFieldState,
) {
    var listOpen by mutableStateOf(false)
        private set

    var editing by mutableStateOf<PromptDraft?>(null)
        private set

    var deleting by mutableStateOf<SavedPrompt?>(null)
        private set

    val prompts: List<SavedPrompt>
        get() = store.observed

    fun open() {
        store.load()
        listOpen = true
    }

    fun close() {
        listOpen = false
    }

    /** 填进输入框：空着就整个换上，有字就插在光标处（选中了字就替换选中的）。 */
    fun pick(prompt: SavedPrompt) {
        listOpen = false
        insertPrompt(input, prompt.text)
    }

    /** 新建：输入框里正好有字时先填上，方便把正在写的存下来。 */
    fun startNew() {
        listOpen = false
        editing = PromptDraft(null, "", input.text.toString().takeIf { it.isNotBlank() }.orEmpty())
    }

    fun startEdit(prompt: SavedPrompt) {
        listOpen = false
        editing = PromptDraft(prompt.id, prompt.name, prompt.text)
    }

    fun problem(name: String, text: String): String? =
        SavedPrompts.problem(prompts, name, text, editing?.id)

    fun save(name: String, text: String) {
        val draft = editing ?: return
        if (problem(name, text) != null) return
        val id = draft.id
        if (id == null) store.add(name, text) else store.edit(id, name, text)
        editing = null
        listOpen = true
    }

    fun cancelEdit() {
        editing = null
        listOpen = true
    }

    fun move(prompt: SavedPrompt, delta: Int) = store.move(prompt.id, delta)

    fun askDelete(prompt: SavedPrompt) {
        listOpen = false
        deleting = prompt
    }

    fun confirmDelete() {
        val prompt = deleting ?: return
        store.remove(prompt.id)
        deleting = null
        listOpen = true
    }

    fun dismissDelete() {
        deleting = null
        listOpen = true
    }

    /** 长按消息里的“收藏”：直接存，不弹编辑框；同样的内容存过就不再存。 */
    fun saveMessage(text: String) {
        val list = store.load()
        if (SavedPrompts.findSame(list, text) != null) {
            toast(Strings.composerPromptAlreadySaved())
            return
        }
        val problem = SavedPrompts.problem(list, "", text)
        if (problem != null) {
            toast(problem, long = true)
            return
        }
        store.add("", text, dedupe = true)
        toast(Strings.composerPromptSaved())
    }
}

@Composable
fun rememberPromptsUi(input: TextFieldState): PromptsUi {
    val prompts = LocalPrompts.current
    val platform = LocalPlatform.current
    return remember(input, prompts, platform) { PromptsUi(prompts, platform::toast, input) }
}

/** 把常用指令放进输入框：空着就整个换上；有字就插在光标处，替换选中的字，光标停在插入内容的后面。 */
fun insertPrompt(input: TextFieldState, text: String) {
    if (input.text.isBlank()) {
        input.setTextAndPlaceCursorAtEnd(text)
        return
    }
    input.edit {
        val start = selection.min.coerceIn(0, length)
        val end = selection.max.coerceIn(start, length)
        replace(start, end, text)
        selection = TextRange(start + text.length)
    }
}

/** 常用指令的列表、编辑和删除确认。Miuix 的对话框，要在它的 Scaffold 里才显示。 */
@Composable
fun SavedPromptsDialogs(ui: PromptsUi) {
    SavedPromptsListDialog(ui)
    PromptEditorDialog(ui)
    val deleting = ui.deleting
    val shown = rememberRetained(deleting)
    ConfirmDialog(
        show = deleting != null,
        title = Strings.composerPromptDeleteTitle(),
        summary = shown?.let { Strings.composerPromptDeleteSummary(SavedPrompts.displayName(it)) },
        confirmText = Strings.composerDelete(),
        destructive = true,
        onConfirm = ui::confirmDelete,
        onDismissRequest = ui::dismissDelete,
    )
}

@Composable
private fun SavedPromptsListDialog(ui: PromptsUi) {
    val prompts = ui.prompts
    PageBottomSheet(
        show = ui.listOpen,
        onDismissRequest = ui::close,
        title = Strings.composerMenuPrompts(),
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.composerPromptNew(),
                    enabled = prompts.size < SavedPrompts.MAX,
                    role = ButtonRole.Primary,
                    onClick = ui::startNew,
                ),
            )
        },
    ) {
        if (prompts.isEmpty()) {
            DialogSummaryText(Strings.composerPromptsEmpty())
        } else {
            GlassSectionCard(insideMargin = PaddingValues(horizontal = 16.dp, vertical = 4.dp)) {
                prompts.forEachIndexed { index, prompt ->
                    PromptRow(
                        prompt,
                        first = index == 0,
                        last = index == prompts.lastIndex,
                        ui = ui,
                    )
                }
            }
        }
    }
}

@Composable
private fun PromptRow(prompt: SavedPrompt, first: Boolean, last: Boolean, ui: PromptsUi) {
    val current by rememberUpdatedState(prompt)
    val entries =
        remember(first, last, ui) {
            listOf(
                MenuEntry(
                    items =
                        listOf(
                            MenuItem(
                                Strings.composerEdit(),
                                MiuixSymbolIcons.Edit,
                                { ui.startEdit(current) },
                            ),
                            MenuItem(
                                Strings.composerMoveUp(),
                                ZetaIcons.ArrowUp,
                                { ui.move(current, -1) },
                                enabled = !first,
                            ),
                            MenuItem(
                                Strings.composerMoveDown(),
                                ZetaIcons.ArrowDown,
                                { ui.move(current, 1) },
                                enabled = !last,
                            ),
                        ),
                ),
                MenuEntry(
                    items =
                        listOf(
                            MenuItem(
                                Strings.composerDelete(),
                                MiuixSymbolIcons.Delete,
                                { ui.askDelete(current) },
                                alert = true,
                            ),
                        ),
                ),
            )
        }
    // 起了名字的：名字加两行内容；没起名字的直接显示内容，不把开头重复一遍
    val named = prompt.name.isNotBlank()
    PickerRow(
        title = if (named) prompt.name.trim() else flowed(prompt.text),
        onClick = { ui.pick(prompt) },
        subtitle = if (named) flowed(prompt.text) else null,
        titleMaxLines = if (named) 1 else 2,
    ) {
        // 按钮比图标四周各大一圈：往右挪回去，图标的右缘和对话框里按钮栏的右缘对齐
        RowMoreMenu(
            Strings.composerMoreActions(),
            entries,
            modifier = Modifier.offset(x = 8.dp),
            size = IconButtonSize.Medium,
        )
    }
}

/** 清单里显示的内容：多行的指令接成一段，不然只显示两行时第二行停在原文的换行处，末尾成了「。…」。 接口两边有一边是中日韩文字或全角标点时直接接上，两边都是西文时空一格。 */
private fun flowed(text: String): String =
    text
        .lines()
        .map { it.trim() }
        .filter { it.isNotEmpty() }
        .reduceOrNull { acc, line ->
            if (acc.last().isWide() || line.first().isWide()) acc + line else "$acc $line"
        }
        .orEmpty()

@Composable
private fun PromptEditorDialog(ui: PromptsUi) {
    val draft = ui.editing
    // 对话框收起的动画里还要显示原来的内容
    val current = rememberRetained(draft)
    var name by remember(current) { mutableStateOf(current?.name.orEmpty()) }
    var text by remember(current) { mutableStateOf(current?.text.orEmpty()) }
    val problem = ui.problem(name, text)
    PageBottomSheet(
        show = draft != null,
        onDismissRequest = ui::cancelEdit,
        title =
            if (current?.id == null) Strings.composerPromptNewTitle()
            else Strings.composerPromptEditTitle(),
        bottomBar = {
            ButtonBar(
                ButtonBarAction(Strings.commonCancel(), onClick = ui::cancelEdit),
                ButtonBarAction(
                    Strings.composerSave(),
                    enabled = problem == null,
                    role = ButtonRole.Primary,
                    onClick = { ui.save(name, text) },
                ),
            )
        },
    ) {
        DialogTextField(
            value = name,
            onValueChange = { name = it.clipChars(SavedPrompts.MAX_NAME) },
            title = Strings.composerPromptNameLabel(),
            showClearButton = true,
        )
        DialogTextField(
            value = text,
            onValueChange = { text = it },
            title = Strings.composerPromptTextLabel(),
            singleLine = false,
            minLines = 3,
            maxLines = 8,
        )
        // 空着时不报错，“保存”变灰就够了
        if (problem != null && text.isNotEmpty()) {
            SmallNote(problem, error = true)
        }
    }
}
