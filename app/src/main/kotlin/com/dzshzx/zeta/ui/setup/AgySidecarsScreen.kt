package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.AgyConfigCore
import com.dzshzx.zeta.core.claude.AgySidecar
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SwitchLoadingPreference

/** Sidecars 页（工具 [harness] 描述里有这一页时才有）：启停发现的 Sidecar 服务，写的配置文件照工具描述说。 */
@Composable
internal fun AgySidecarsScreen(
    hub: ConversationHub,
    backend: String,
    harness: String,
    onBack: () -> Unit,
) {
    val file = Harnesses.desc(harness).sidecarsFile
    val client = remember(hub, backend) { AgyConfigCore.of(hub, backend) }
    val state = rememberConfigState<List<AgySidecar>>()
    var busyKeys by remember { mutableStateOf(emptySet<String>()) }

    LaunchedEffect(backend) {
        state.load(Strings.setupAgySidecarsLoadFailed()) { client.sidecars() }
    }

    MiuixPage(
        title = "Sidecars",
        onBack = onBack,
        dialogs = { ConfigNoticeDialog(state.notice) { state.notice = null } },
    ) {
        val current = state.value
        item(key = "sidecars") {
            PreferenceGroup(
                title = "Sidecars",
                footer = file.ifEmpty { null }?.let(Strings::setupAgySidecarsFooter),
            ) {
                when {
                    current == null ->
                        loadPendingItem(
                            state.loadError,
                            Strings.setupAgySidecarsLoadFailed(),
                            state::reload,
                        )
                    current.isEmpty() -> item { EmptyRow(Strings.setupAgySidecarsEmpty()) }
                    else ->
                        current.forEach { sc ->
                            item(key = sc.id) {
                                val busy = sc.id in busyKeys
                                SwitchLoadingPreference(
                                    checked = sc.enabled,
                                    onCheckedChange = { on ->
                                        busyKeys = busyKeys + sc.id
                                        state.change(
                                            key = sc.id,
                                            done = { busyKeys = busyKeys - sc.id },
                                            onError = { problem ->
                                                busyKeys = busyKeys - sc.id
                                                state.notice =
                                                    ConfigNotice(
                                                        Strings.setupClaudeChangeFailed(),
                                                        problem,
                                                    )
                                            },
                                        ) {
                                            client.setSidecarEnabled(sc.id, on)
                                        }
                                    },
                                    title = sc.displayName,
                                    summary = sc.description.ifBlank { sc.id },
                                    isLoading = busy,
                                    enabled = !busy,
                                )
                            }
                        }
                }
            }
        }
    }
}
