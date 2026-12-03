package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.ConfigFile
import com.dzshzx.zeta.core.claude.MemoryEntry
import com.dzshzx.zeta.core.claude.MemoryOverview
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.settings.ValueRow
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.preference.SwitchPreference

/** 编辑器里打开的是哪个文件。 */
private data class MemoryTarget(
    val path: String,
    val title: String,
    val fileLabel: String,
    val placeholder: String,
    val entry: MemoryEntry? = null,
)

private fun typeLabel(type: String): String =
    when (type) {
        "user" -> Strings.setupMemoryTypeUser()
        "feedback" -> Strings.setupMemoryTypeFeedback()
        "project" -> Strings.setupMemoryTypeProject()
        "reference" -> Strings.setupMemoryTypeReference()
        else -> type
    }

/** 删一条记忆或规则前的说明：有记忆索引的工具顺带说会从索引里移除对应条目。 */
private fun deleteMessage(file: String, desc: HarnessDesc): String =
    if (desc.memoryIndexFile.isEmpty()) Strings.setupMemoryDeleteFile(file)
    else Strings.setupMemoryDeleteMessage(file, desc.memoryIndexFile)

/** 把家目录写成 ~，路径短一些。 */
private fun shortPath(path: String, home: String?): String =
    if (home != null && home.length > 1 && (path == home || path.startsWith("$home/")))
        "~" + path.removePrefix(home)
    else path

/**
 * “记忆”或“规则”：上面是所有项目通用的用户级指令或规则文件（工具描述的 files.global_rules），每次对话都载入；下面按项目或工作区列：
 * 有自动记忆的工具（caps.auto_memory）是它自己记的记忆和索引（files.memory_index），列规则文件的工具（caps.rule_files）是工作区根目录的
 * 指令文件和规则目录（files.instructions、instructions_alt、rules_dir）里的规则。读写、路径都在核心（config.memory.*），说明照工具描述拼。
 */
@Composable
internal fun ClaudeMemoryScreen(
    hub: ConversationHub,
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    val desc = Harnesses.desc(harness)
    val client = rememberConfigClient(hub, backend, harness)
    val scope = rememberCoroutineScope()
    val cwd = hub.defaultCwd(backend)
    val home = hub.home(backend)
    var overview by remember { mutableStateOf<MemoryOverview?>(null) }
    var project by rememberSaveable { mutableStateOf<String?>(null) }
    var working by remember { mutableStateOf(false) }
    var loadError by remember { mutableStateOf<String?>(null) }
    var notice by remember { mutableStateOf<ConfigNotice?>(null) }
    var editing by remember { mutableStateOf<MemoryTarget?>(null) }
    var reloads by remember { mutableStateOf(0) }

    LaunchedEffect(project, reloads, harness) {
        scope.runConfig({ client.memory(cwd, project) }) { result ->
            result.settleLoad(
                overview != null,
                Strings.setupMemoryLoadFailed(),
                onLoadError = { loadError = it },
                onNotice = { notice = it },
            ) {
                overview = it
            }
        }
    }
    val reload: () -> Unit = {
        loadError = null
        reloads++
    }

    val o = overview
    MiuixPage(
        title =
            if (desc.caps.ruleFiles) Strings.settingsHostRules() else Strings.setupMemoryTitle(),
        onBack = onBack,
        dialogs = { ConfigNoticeDialog(notice) { notice = null } },
    ) {
        item(key = "instructions") {
            InstructionsGroup(o, home, desc, loadError, onRetry = reload, onOpen = { editing = it })
        }
        // 读到之前只有上面一组里一行「正在读取…」或出错行，下面的组读到了再出来
        if (o == null) return@MiuixPage

        item(key = "auto") {
            AutoMemoryGroup(
                o = o,
                home = home,
                desc = desc,
                working = working,
                onToggle = { on ->
                    working = true
                    scope.runConfig({ client.setAutoMemory(on) }) { result ->
                        working = false
                        result.onFailure {
                            notice = ConfigNotice(Strings.setupClaudeChangeFailed(), it.problem())
                        }
                        reload()
                    }
                },
                onSelectProject = { project = it },
                onOpen = { editing = it },
            )
        }

        if (o.index != null || (desc.caps.ruleFiles && o.files.isNotEmpty())) {
            item(key = "files") { MemoryFilesGroup(o.files, desc, onOpen = { editing = it }) }
        }
    }

    SlideInPage(editing, onBack = { editing = null }) { t ->
        ConfigDocumentEditor(
            client = client,
            path = t.path,
            title = t.title,
            fileLabel = t.fileLabel,
            placeholder = t.placeholder,
            onBack = { editing = null },
            onSaved = reload,
            deleteTitle = Strings.setupMemoryDeleteTitle(),
            deleteMessage = deleteMessage(t.fileLabel, desc),
            onDelete =
                if (t.entry != null) {
                    {
                        scope.runConfig({ client.deleteMemory(t.path) }) { result ->
                            result
                                .onSuccess { editing = null }
                                .onFailure {
                                    notice =
                                        ConfigNotice(
                                            Strings.setupClaudeDeleteFailed(),
                                            it.problem(),
                                        )
                                }
                            reload()
                        }
                    }
                } else {
                    null
                },
        )
    }
}

/** 「用户指令」一组：所有项目通用的用户级指令或规则文件（工具描述的 files.global_rules）。 */
@Composable
private fun InstructionsGroup(
    o: MemoryOverview?,
    home: String?,
    desc: HarnessDesc,
    loadError: String?,
    onRetry: () -> Unit,
    onOpen: (MemoryTarget) -> Unit,
) {
    val path = o?.instructions?.path?.takeIf { it.isNotBlank() }
    val fileLabel = (path ?: desc.globalRulesFile).substringAfterLast('/')
    PreferenceGroup(
        title = Strings.setupMemoryInstructions(),
        footer =
            Strings.setupMemoryInstructionsFooter(
                path?.let { shortPath(it, home) } ?: desc.globalRulesFile,
                desc.short,
            ),
    ) {
        if (o == null) {
            loadPendingItem(loadError, Strings.setupMemoryLoadFailed(), onRetry)
            return@PreferenceGroup
        }
        item {
            ArrowPreference(
                title = fileLabel,
                summary =
                    if (o.instructions.exists) sizeText(o.instructions.size)
                    else Strings.setupMemoryInstructionsMissing(),
                onClick = {
                    onOpen(
                        MemoryTarget(
                            o.instructions.path,
                            Strings.setupMemoryInstructions(),
                            fileLabel,
                            Strings.setupMemoryInstructionsHint(),
                        ),
                    )
                },
            )
        }
    }
}

/** 下面那组的说明，照工具描述拼：有自动记忆的说开关管什么，有规则目录的说工作区里哪些文件是规则（根目录的指令文件和也认的另一个名字、规则目录）。 都没有时为 null。 */
private fun projectFooter(desc: HarnessDesc): String? {
    val auto = Strings.setupMemoryAutoFooter(desc.short).takeIf { desc.caps.autoMemory }
    val file =
        if (desc.instructionsAltFile.isEmpty()) desc.instructionsFile
        else Strings.setupMemoryFileOr(desc.instructionsFile, desc.instructionsAltFile)
    val rules = desc.rulesDir.ifEmpty { null }?.let { Strings.setupMemoryRulesFooter(file, it) }
    return listOfNotNull(auto, rules).joinToString("\n\n").ifEmpty { null }
}

/** 「自动记忆」或「规则」一组：自动记忆的开关、记忆目录或项目（工作区）、索引或工作区根目录的指令文件。 */
@Composable
private fun AutoMemoryGroup(
    o: MemoryOverview,
    home: String?,
    desc: HarnessDesc,
    working: Boolean,
    onToggle: (Boolean) -> Unit,
    onSelectProject: (String) -> Unit,
    onOpen: (MemoryTarget) -> Unit,
) {
    PreferenceGroup(
        title = if (desc.caps.ruleFiles) Strings.settingsHostRules() else Strings.setupMemoryAuto(),
        footer = projectFooter(desc),
    ) {
        if (desc.caps.autoMemory) autoMemoryToggleRow(o, working, onToggle)
        memoryLocationRows(o, home, onSelectProject)
        memoryIndexRow(o.index, desc, onOpen)
    }
}

private fun PreferenceGroupScope.autoMemoryToggleRow(
    o: MemoryOverview,
    working: Boolean,
    onToggle: (Boolean) -> Unit,
) {
    item {
        SwitchPreference(
            checked = o.autoMemory && !o.forcedOff,
            onCheckedChange = onToggle,
            title = Strings.setupMemoryAutoEnable(),
            // forcedOff：settings.json 的 env 里设了
            // CLAUDE_CODE_DISABLE_AUTO_MEMORY，它压过开关
            summary = if (o.forcedOff) Strings.setupMemoryAutoForcedOff() else null,
            enabled = !o.forcedOff && !working,
        )
    }
}

/** 记忆放在哪：设了 autoMemoryDirectory 时是那个目录，否则是可选的项目。 */
private fun PreferenceGroupScope.memoryLocationRows(
    o: MemoryOverview,
    home: String?,
    onSelectProject: (String) -> Unit,
) {
    val customDir = o.customDir
    if (customDir != null) {
        // settings.json 里设了 autoMemoryDirectory：所有项目共用这一个目录，没有项目可选
        item {
            ValueRow(
                Strings.setupMemoryDir(),
                Strings.setupMemorySharedDir(),
                summary = shortPath(customDir, home),
            )
        }
    } else if (o.projects.isNotEmpty()) {
        item {
            val current = o.projects.firstOrNull { it.key == o.selected }
            DropdownPreference(
                title = Strings.setupMemoryProject(),
                summary =
                    current?.let {
                        shortPath(it.label, home).let { p ->
                            if (it.isDefault) Strings.setupMemoryProjectDefault(p) else p
                        }
                    },
                value = current?.let { Strings.setupMemoryCount(it.count) },
                entries =
                    listOf(
                        MenuEntry(
                            items =
                                o.projects.map {
                                    MenuItem(
                                        text =
                                            shortPath(it.label, home).let { p ->
                                                if (it.isDefault)
                                                    Strings.setupMemoryProjectItemDefault(p)
                                                else Strings.setupMemoryProjectItem(p, it.count)
                                            },
                                        selected = it.key == o.selected,
                                        onClick = { onSelectProject(it.key) },
                                    )
                                },
                        ),
                    ),
            )
        }
    }
}

/** 索引那一行说的是什么：有记忆索引的工具（[HarnessDesc.memoryIndexFile]）是记忆的索引，没有的是工作区根目录的指令文件。 */
private fun indexSummary(index: ConfigFile, desc: HarnessDesc): String =
    when {
        desc.memoryIndexFile.isEmpty() && index.exists -> Strings.setupMemoryWorkspaceInstructions()
        desc.memoryIndexFile.isEmpty() -> Strings.setupMemoryWorkspaceInstructionsMissing()
        index.exists -> Strings.setupMemoryIndex()
        else -> Strings.setupMemoryIndexMissing()
    }

private fun PreferenceGroupScope.memoryIndexRow(
    index: ConfigFile?,
    desc: HarnessDesc,
    onOpen: (MemoryTarget) -> Unit,
) {
    if (index == null) return
    val fileLabel =
        index.path.substringAfterLast('/').takeIf { it.isNotBlank() }
            ?: desc.memoryIndexFile.ifEmpty { desc.instructionsFile }
    val hint =
        if (desc.memoryIndexFile.isEmpty()) Strings.setupMemoryInstructionsHint()
        else Strings.setupMemoryIndexHint()
    item {
        ArrowPreference(
            title = fileLabel,
            summary = indexSummary(index, desc),
            endActions = { if (index.exists) PreferenceValue(sizeText(index.size)) },
            onClick = { onOpen(MemoryTarget(index.path, fileLabel, fileLabel, hint)) },
        )
    }
}

/** 「记忆」一组：这个项目的每条记忆（列规则文件的工具是规则目录里的每个文件）。 */
@Composable
private fun MemoryFilesGroup(
    files: List<MemoryEntry>,
    desc: HarnessDesc,
    onOpen: (MemoryTarget) -> Unit,
) {
    PreferenceGroup(title = Strings.setupMemoryFiles(files.size)) {
        if (files.isEmpty()) {
            item {
                EmptyRow(
                    Strings.setupMemoryNone(),
                    Strings.setupMemoryNoneSummary(desc.short),
                )
            }
        }
        files.forEach { entry ->
            item(key = entry.file) {
                ArrowPreference(
                    title = entry.name.ifBlank { entry.fileName },
                    summary = entry.description.ifBlank { entry.fileName }.clipLine(90),
                    endActions = {
                        typeLabel(entry.type)
                            .takeIf { it.isNotBlank() }
                            ?.let { PreferenceValue(it) }
                    },
                    onClick = {
                        onOpen(
                            MemoryTarget(
                                entry.file,
                                entry.name.ifBlank { entry.fileName },
                                entry.fileName,
                                "",
                                entry,
                            ),
                        )
                    },
                )
            }
        }
    }
}
