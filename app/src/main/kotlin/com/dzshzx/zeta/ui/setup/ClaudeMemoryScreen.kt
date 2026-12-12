package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.ConfigFile
import com.dzshzx.zeta.core.claude.MemoryEntry
import com.dzshzx.zeta.core.claude.MemoryOverview
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.preference.SwitchPreference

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

private fun deleteMessage(file: String, desc: HarnessDesc): String =
    if (desc.memoryIndexFile.isEmpty()) Strings.setupMemoryDeleteFile(file)
    else Strings.setupMemoryDeleteMessage(file, desc.memoryIndexFile)

private fun shortPath(path: String, home: String?): String =
    if (home != null && home.length > 1 && (path == home || path.startsWith("$home/")))
        "~" + path.removePrefix(home)
    else path

@Composable
internal fun ClaudeMemoryScreen(
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    val deviceSettings = LocalDeviceSettings.current
    val desc = Harnesses.desc(harness)
    val client = rememberConfigClient(backend, harness)
    val cwd = deviceSettings.defaultCwd(backend)
    val home = deviceSettings.home(backend)
    val state = rememberConfigState<MemoryOverview>()
    var project by rememberSaveable { mutableStateOf<String?>(null) }
    var editing by remember { mutableStateOf<MemoryTarget?>(null) }

    LaunchedEffect(project, harness) {
        state.load(Strings.setupMemoryLoadFailed()) { client.memory(cwd, project) }
    }

    val o = state.value
    MiuixPage(
        title =
            if (desc.caps.ruleFiles) Strings.settingsHostRules() else Strings.setupMemoryTitle(),
        onBack = onBack,
        dialogs = { ConfigNoticeDialog(state.notice) { state.notice = null } },
    ) {
        item(key = "instructions") {
            InstructionsGroup(
                o,
                home,
                desc,
                state.loadError,
                state::reload,
                onOpen = { editing = it },
            )
        }
        if (o == null) return@MiuixPage

        item(key = "auto") {
            AutoMemoryGroup(
                o = o,
                home = home,
                desc = desc,
                working = state.working,
                onToggle = { on -> state.act { client.setAutoMemory(on) } },
                onToggleDream = { on -> state.act { client.setAutoDream(on) } },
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
            onSaved = state::reload,
            deleteTitle = Strings.setupMemoryDeleteTitle(),
            deleteMessage = deleteMessage(t.fileLabel, desc),
            onDelete =
                if (t.entry != null) {
                    {
                        state.act(Strings.setupClaudeDeleteFailed(), done = { editing = null }) {
                            client.deleteMemory(t.path)
                        }
                    }
                } else {
                    null
                },
        )
    }
}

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

private fun projectFooter(desc: HarnessDesc): String? {
    val auto = Strings.setupMemoryAutoFooter(desc.short).takeIf { desc.caps.autoMemory }
    val file =
        if (desc.instructionsAltFile.isEmpty()) desc.instructionsFile
        else Strings.setupMemoryFileOr(desc.instructionsFile, desc.instructionsAltFile)
    val rules = desc.rulesDir.ifEmpty { null }?.let { Strings.setupMemoryRulesFooter(file, it) }
    return listOfNotNull(auto, rules).joinToString("\n\n").ifEmpty { null }
}

@Composable
private fun AutoMemoryGroup(
    o: MemoryOverview,
    home: String?,
    desc: HarnessDesc,
    working: Boolean,
    onToggle: (Boolean) -> Unit,
    onToggleDream: (Boolean) -> Unit,
    onSelectProject: (String) -> Unit,
    onOpen: (MemoryTarget) -> Unit,
) {
    PreferenceGroup(
        title = if (desc.caps.ruleFiles) Strings.settingsHostRules() else Strings.setupMemoryAuto(),
        footer = projectFooter(desc),
    ) {
        if (desc.caps.autoMemory) autoMemoryToggleRow(o, working, onToggle, onToggleDream)
        memoryLocationRows(o, home, onSelectProject)
        memoryIndexRow(o.index, desc, onOpen)
    }
}

private fun PreferenceGroupScope.autoMemoryToggleRow(
    o: MemoryOverview,
    working: Boolean,
    onToggle: (Boolean) -> Unit,
    onToggleDream: (Boolean) -> Unit,
) {
    item {
        SwitchPreference(
            checked = o.autoMemory && !o.forcedOff,
            onCheckedChange = onToggle,
            title = Strings.setupMemoryAutoEnable(),
            summary = if (o.forcedOff) Strings.setupMemoryAutoForcedOff() else null,
            enabled = !o.forcedOff && !working,
        )
    }
    item {
        SwitchPreference(
            checked = o.autoDream,
            onCheckedChange = onToggleDream,
            title = Strings.setupMemoryAutoDream(),
            summary = Strings.setupMemoryAutoDreamSummary(),
            enabled = !working,
        )
    }
}

private fun PreferenceGroupScope.memoryLocationRows(
    o: MemoryOverview,
    home: String?,
    onSelectProject: (String) -> Unit,
) {
    val customDir = o.customDir
    if (customDir != null) {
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
