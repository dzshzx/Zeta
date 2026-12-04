package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.claude.AgyConfigCore
import com.dzshzx.zeta.core.claude.AgyPlugin
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.RowMoreMenu
import com.dzshzx.zeta.ui.components.miuix.SwitchLoadingPreference
import com.dzshzx.zeta.ui.components.rememberRetained

@Composable
internal fun AgyPluginsScreen(hub: ConversationHub, backend: String, onBack: () -> Unit) {
    val client = remember(hub, backend) { AgyConfigCore.of(hub, backend) }
    val state = rememberConfigState<List<AgyPlugin>>()
    val list = state.value
    val working = state.working
    var busy by remember { mutableStateOf<String?>(null) }
    var showInstall by remember { mutableStateOf(false) }
    var target by remember { mutableStateOf("") }
    var removing by remember { mutableStateOf<AgyPlugin?>(null) }

    LaunchedEffect(backend) {
        state.load(Strings.setupAgyPluginsLoadFailed()) { client.plugins() }
    }

    val shownRemoving = rememberRetained(removing)
    MiuixPage(
        title = Strings.setupAgyPluginsTitle(),
        onBack = onBack,
        actions = {
            IconActionButton(
                MiuixSymbolIcons.Add,
                Strings.setupAgyPluginInstall(),
                enabled = !working,
            ) {
                target = ""
                showInstall = true
            }
        },
        dialogs = {
            ConfigNoticeDialog(state.notice) { state.notice = null }
            ConfirmDialog(
                show = showInstall,
                title = Strings.setupAgyPluginInstall(),
                summary = null,
                confirmText = Strings.setupAgyPluginInstall(),
                confirmEnabled = target.isNotBlank() && !working,
                onConfirm = {
                    val t = target.trim()
                    showInstall = false
                    busy = null
                    state.change { client.installPlugin(t) }
                },
                onDismissRequest = { showInstall = false },
            ) {
                DialogTextField(
                    value = target,
                    onValueChange = { target = it },
                    title = Strings.setupAgyPluginInstall(),
                    hint = "plugin-name / path / URL",
                    enabled = !working,
                )
            }
            ConfirmDialog(
                show = removing != null,
                title = Strings.setupAgyPluginUninstall(),
                summary = shownRemoving?.name,
                confirmText = Strings.setupClaudeDelete(),
                confirmEnabled = !working,
                destructive = true,
                onConfirm = {
                    val name = removing?.name
                    removing = null
                    if (name != null) {
                        busy = name
                        state.change { client.uninstallPlugin(name) }
                    }
                },
                onDismissRequest = { removing = null },
            )
        },
    ) {
        val current = list
        item(key = "plugins") {
            PreferenceGroup(
                title = Strings.setupAgyPluginsTitle(),
                footer = Strings.setupAgyPluginsFooter(),
            ) {
                when {
                    current == null ->
                        loadPendingItem(
                            state.loadError,
                            Strings.setupAgyPluginsLoadFailed(),
                            state::reload,
                        )
                    current.isEmpty() -> item { EmptyRow(Strings.setupAgyPluginsEmpty()) }
                    else ->
                        current.forEach { plugin ->
                            item(key = plugin.name) {
                                PluginRow(
                                    plugin = plugin,
                                    working = working,
                                    busy = working && busy == plugin.name,
                                    onToggle = { on ->
                                        busy = plugin.name
                                        state.change { client.setPluginEnabled(plugin.name, on) }
                                    },
                                    onUninstall = { removing = plugin },
                                )
                            }
                        }
                }
            }
        }
    }
}

@Composable
private fun PluginRow(
    plugin: AgyPlugin,
    working: Boolean,
    busy: Boolean,
    onToggle: (Boolean) -> Unit,
    onUninstall: () -> Unit,
) {
    val summary =
        listOf(plugin.version, plugin.description)
            .filter { it.isNotBlank() }
            .joinToString(" · ")
            .ifBlank { null }
    SwitchLoadingPreference(
        checked = plugin.enabled,
        onCheckedChange = onToggle,
        title = plugin.name,
        summary = summary,
        isLoading = busy,
        enabled = !working,
        endActions = {
            RowMoreMenu(
                contentDescription = Strings.setupClaudeMoreFor(plugin.name),
                entries =
                    listOf(
                        MenuEntry(
                            items =
                                listOf(
                                    MenuItem(
                                        text = Strings.setupClaudeDelete(),
                                        enabled = !working,
                                        onClick = onUninstall,
                                        alert = true,
                                    ),
                                ),
                        ),
                    ),
            )
        },
    )
}
