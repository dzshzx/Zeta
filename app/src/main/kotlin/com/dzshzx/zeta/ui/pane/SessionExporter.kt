package com.dzshzx.zeta.ui.pane

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.discardDocument
import com.dzshzx.zeta.ui.app.writeText
import com.dzshzx.zeta.ui.components.LocalHubBridge
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** 分享走 Intent 传文字，太长会超出系统一次跨进程传输的上限（约 1 MB，按 UTF-16 算），留足余量。 */
internal const val MaxShareChars = 200_000

/** 侧栏菜单里的“导出”和“分享”，两样都先让助手把会话记录转成 Markdown。 [saveAll] 是多选时的导出：几个会话存进同一个 .md 文件。 */
class SessionExporter(
    val save: (SessionSummary) -> Unit,
    val share: (SessionSummary) -> Unit,
    val saveAll: (List<SessionSummary>) -> Unit,
)

/** 侧栏的导出和分享：导出打开系统的“存储到”界面存成 .md 文件，分享交给系统分享面板。多选导出选好了保存位置时调 [onSavedMany]。 */
@Composable
fun rememberSessionExporter(onSavedMany: () -> Unit = {}): SessionExporter {
    val bridge = LocalHubBridge.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    // 选保存位置时界面可能被系统重建：要导出的会话号（一行一个）和是不是多选导出记在可保存的状态里
    var savingSessions by rememberSaveable { mutableStateOf<String?>(null) }
    var savingBackend by rememberSaveable { mutableStateOf(Backends.LOCAL) }
    var savingBatch by rememberSaveable { mutableStateOf(false) }
    val saveLauncher =
        rememberLauncherForActivityResult(
            ActivityResultContracts.CreateDocument("text/markdown"),
        ) { uri ->
            val sessions = savingSessions?.split('\n')?.filter { it.isNotEmpty() }
            val batch = savingBatch
            savingSessions = null
            savingBatch = false
            if (uri == null || sessions.isNullOrEmpty()) return@rememberLauncherForActivityResult
            if (batch) onSavedMany()
            scope.launch {
                val saved =
                    withContext(Dispatchers.IO) {
                        saveExport(context, bridge, savingBackend, sessions, uri)
                    }
                context.showToast(
                    exportedMessage(saved, sessions.size),
                    long = saved != sessions.size,
                )
            }
        }
    fun launch(sessions: List<SessionSummary>, batch: Boolean) {
        if (sessions.isEmpty()) return
        // 一次导出的都在侧栏同一台主机上
        savingSessions = sessions.joinToString("\n") { it.id }
        savingBackend = sessions[0].backend
        savingBatch = batch
        runCatching { saveLauncher.launch(exportName(sessions)) }
            .onFailure { savingSessions = null }
    }
    return remember(context, bridge, scope, saveLauncher) {
        SessionExporter(
            save = { session -> launch(listOf(session), batch = false) },
            share = { session -> scope.launch { shareExport(context, bridge, session) } },
            saveAll = { sessions -> launch(sessions, batch = true) },
        )
    }
}

/** 导出完的提示：[saved] 个导出成了，一共 [total] 个。 */
fun exportedMessage(saved: Int, total: Int): String =
    when {
        saved == 0 -> Strings.sidebarExportFailed()
        total == 1 -> Strings.sidebarExported()
        saved < total -> Strings.sidebarExportedSome(saved, total - saved)
        else -> Strings.sidebarExportedMany(saved)
    }

/** 存成的文件名：一个对话用它的标题（没有就用开头的话），多个是“N个对话”。 */
fun exportName(sessions: List<SessionSummary>): String =
    if (sessions.size == 1) {
        exportFileName(
            sessions[0]
                .title
                .ifBlank { sessions[0].shownPreview.take(40) }
                .ifBlank { Strings.sidebarUntitled() },
        )
    } else {
        exportFileName(Strings.sidebarExportManyName(sessions.size))
    }

/** 导出会话 [sessions] 写进 [uri]，返回导出成的会话数；一个都没成（或没写进文件）返回 0。 */
internal fun saveExport(
    context: Context,
    bridge: HubBridge?,
    backend: String,
    sessions: List<String>,
    uri: Uri,
): Int {
    val exported = exportMarkdowns(bridge, backend, sessions)
    if (exported.isEmpty()) {
        // 一个都没导出来：系统已经建好的那个空文件也删掉，免得留下一个空的 .md
        context.discardDocument(uri)
        return 0
    }
    val text = combineExports(exported)
    return if (context.writeText(uri, text)) exported.size else 0
}

internal suspend fun shareExport(context: Context, bridge: HubBridge?, session: SessionSummary) {
    val exported =
        withContext(Dispatchers.IO) { exportMarkdown(bridge, session.backend, session.id) }
    when {
        exported == null -> context.showToast(Strings.sidebarExportFailed(), long = true)
        exported.markdown.length > MaxShareChars ->
            context.showToast(Strings.sidebarShareTooLong(), long = true)
        else -> {
            val send =
                Intent(Intent.ACTION_SEND)
                    .setType("text/plain")
                    .putExtra(Intent.EXTRA_SUBJECT, exported.title)
                    .putExtra(Intent.EXTRA_TEXT, exported.markdown)
            val chooser = Intent.createChooser(send, Strings.sidebarShareChooser())
            if (context !is Activity) chooser.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            runCatching { context.startActivity(chooser) }
                .onFailure { context.showToast(Strings.sidebarExportFailed(), long = true) }
        }
    }
}
