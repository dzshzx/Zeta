package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.vector.ImageVector
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ToolDetailCacheKey
import com.dzshzx.zeta.core.ToolDetailData
import com.dzshzx.zeta.core.ToolLocation
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.toolDetail
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.phone.PhoneToolCatalog
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.fileTypeIcon
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.serialization.json.JsonObject

fun ToolLook.iconVector(): ImageVector =
    fileTypeIcon(icon)
        ?: when (icon) {
            "folder" -> MiuixSymbolIcons.Folder
            "terminal" -> ZetaIcons.Terminal
            "edit" -> MiuixSymbolIcons.Edit
            "search" -> ZetaIcons.SearchText
            "globe" -> ZetaIcons.Globe
            "agent" -> MiuixSymbolIcons.MindMap
            "checklist" -> MiuixSymbolIcons.SelectAll
            "question" -> MiuixSymbolIcons.ReplyAll
            "sparkle" -> MiuixSymbolIcons.Ai
            "timer" -> MiuixSymbolIcons.Stopwatch
            "puzzle" -> ZetaIcons.Puzzle
            "phone" -> MiuixSymbolIcons.Phone
            "tap" -> ZetaIcons.Tap
            "swipe" -> ZetaIcons.Swipe
            "link" -> MiuixSymbolIcons.Link
            "settings" -> MiuixSymbolIcons.Settings
            "info" -> MiuixSymbolIcons.Info
            "clipboard" -> MiuixSymbolIcons.Copy
            "delete" -> MiuixSymbolIcons.Delete
            else -> MiuixSymbolIcons.Repair1
        }

/** 一行标题：手机工具用手机工具目录里那一句（[PhoneToolCatalog.title]），参数取 [ToolLook.phoneArgs]、没有时取 [input]；别的照核心给的。 */
fun ToolLook.titleFor(input: JsonObject?): String =
    phoneTool.takeIf { it.isNotEmpty() }?.let { PhoneToolCatalog.title(it, phoneInput(input)) }
        ?: titleSaid()

fun ToolStep.titleSaid(): String =
    if (hidesTyping()) Strings.phoneToolTypeText() else look.titleFor(input)

/** 往手机上输入的字，等结果回来才知道是不是密码（核心那时已经抹掉）：还在输的时候标题里先不写出来。 */
private fun ToolStep.hidesTyping(): Boolean {
    if (!running) return false
    val typing =
        look.phoneTool == "type_text" ||
            (look.phoneTool == "browser" && look.phoneInput(input).str("action") == "type")
    return typing && !look.phoneInput(input).str("text").isNullOrEmpty()
}

internal fun ToolStep.hasDiff(): Boolean = diff != null || diffs.isNotEmpty()

internal fun ToolStep.allDiffs(): List<FileDiff> = diffs.ifEmpty { listOfNotNull(diff) }

internal fun formatToolLocation(location: ToolLocation): String =
    if (location.line != null && location.line > 0) "${location.path}:${location.line}"
    else location.path

fun PermissionRequest.titleSaid(): String = look.titleFor(input)

data class ToolDetailContext(
    val conversation: Conversation? = null,
    val subagentId: String = "",
)

val LocalToolDetailContext = staticCompositionLocalOf { ToolDetailContext() }

@Immutable
data class ResolvedToolDiff(
    val diff: FileDiff,
    val loading: Boolean = false,
)

@Composable
fun rememberToolDetailData(
    step: ToolStep,
    load: Boolean = true,
    full: Boolean = false,
): ToolDetailData? =
    rememberCachedToolDetailData(
        stepId = step.id,
        promptId = "",
        name = step.name,
        input = step.input,
        hasDetail = step.look.hasDetail,
        resultInDetail = step.look.resultInDetail,
        detailVer = step.look.detailVer,
        running = step.running,
        load = load,
        full = full,
    )

@Composable
fun rememberToolDiff(
    stepId: String,
    diff: FileDiff,
    running: Boolean = false,
    load: Boolean = true,
    detailVer: String = "",
): ResolvedToolDiff {
    if (!diff.deferred || stepId.isEmpty()) {
        return ResolvedToolDiff(diff)
    }
    val data =
        rememberCachedToolDetailData(
            stepId = stepId,
            promptId = "",
            name = "",
            input = null,
            hasDetail = true,
            detailVer = detailVer,
            running = running,
            load = load,
            requireDiff = true,
        )
    val loaded = data?.diff?.takeIf { !it.deferred }
    if (loaded != null) {
        return ResolvedToolDiff(loaded, loading = false)
    }
    val loading = load && data == null && LocalHubBridge.current != null
    return ResolvedToolDiff(diff, loading = loading)
}

@Composable
internal fun rememberPromptDetailData(
    request: PermissionRequest,
    load: Boolean = true,
): ToolDetailData? =
    rememberCachedToolDetailData(
        stepId = "",
        promptId = request.requestId,
        name = request.toolName,
        input = request.input,
        hasDetail = request.look.hasDetail,
        running = false,
        load = load,
    )

@Composable
fun rememberPromptDetail(request: PermissionRequest, load: Boolean = true): String? =
    rememberPromptDetailData(request, load)?.text

/**
 * 工具调用展开后的详情：[load] 为真时经中枢取（[toolDetail]），按界面语言算。还没取到时是 null；取不到（中枢正在重连、出错）时隔 [DETAIL_RETRY_MS]
 * 再取，不把失败当成没有详情留着。取到的留着，收起再展开不再取。[name]、[input] 是步骤或工具确认里的，原样交回。
 */
@Composable
private fun rememberCachedToolDetailData(
    stepId: String,
    promptId: String,
    name: String,
    input: JsonObject?,
    hasDetail: Boolean,
    running: Boolean,
    load: Boolean,
    resultInDetail: Boolean = false,
    detailVer: String = "",
    requireDiff: Boolean = false,
    full: Boolean = false,
): ToolDetailData? {
    val ctx = LocalToolDetailContext.current
    val langTag = UiLanguage.current
    val cacheKey =
        toolDetailCacheKey(
            langTag = langTag,
            subagentId = ctx.subagentId,
            stepId = stepId,
            promptId = promptId,
            resultInDetail = resultInDetail,
            detailVer = detailVer,
            full = full,
        )
    val cached =
        if (running) null
        else
            cacheKey
                ?.let { ctx.conversation?.toolDetailCache?.peek(it) }
                ?.takeIf { !requireDiff || it.diff != null }
    val noDetail = !full && !hasDetail && input.isNullOrEmpty()
    val bridge = LocalHubBridge.current
    val targetVersion =
        remember(cacheKey, running, hasDetail, full) {
            ToolDetailVersion(cacheKey, running, hasDetail, full)
        }
    val loaded =
        remember(
            ctx.conversation,
            ctx.subagentId,
            stepId,
            promptId,
            name,
            input,
            resultInDetail,
            langTag,
            requireDiff,
            full,
        ) {
            mutableStateOf(cached?.let { LoadedToolDetail(it, targetVersion) })
        }
    val direct =
        when {
            cached != null -> cached
            noDetail -> EmptyToolDetail
            else -> null
        }
    val currentLoaded = loaded.value
    val canKeepStale =
        direct == null &&
            load &&
            bridge != null &&
            currentLoaded != null &&
            currentLoaded.version.hasDetail &&
            currentLoaded.version.full == full
    if (
        cached != null && (currentLoaded?.data != cached || currentLoaded.version != targetVersion)
    ) {
        SideEffect { loaded.value = LoadedToolDetail(cached, targetVersion) }
    } else if (
        direct == null &&
            !canKeepStale &&
            currentLoaded != null &&
            currentLoaded.version != targetVersion
    ) {
        SideEffect { loaded.value = null }
    }
    if (cached != null && cacheKey != null) {
        LaunchedEffect(ctx.conversation, cacheKey) {
            ctx.conversation?.toolDetailCache?.touch(cacheKey)
        }
    }
    if (load && bridge != null && direct == null && currentLoaded?.version != targetVersion) {
        LaunchedEffect(
            loaded,
            targetVersion,
            bridge,
            ctx,
            stepId,
            promptId,
            name,
            input,
            requireDiff,
            full,
        ) {
            loadToolDetailLoop(
                bridge = bridge,
                loaded = loaded,
                targetVersion = targetVersion,
                ctx = ctx,
                stepId = stepId,
                promptId = promptId,
                name = name,
                input = input,
                requireDiff = requireDiff,
                full = full,
            )
        }
    }
    return direct
        ?: if (currentLoaded != null && (currentLoaded.version == targetVersion || canKeepStale)) {
            currentLoaded.data
        } else {
            null
        }
}

private val EmptyToolDetail = ToolDetailData(text = "")

private data class ToolDetailVersion(
    val cacheKey: ToolDetailCacheKey?,
    val running: Boolean,
    val hasDetail: Boolean,
    val full: Boolean = false,
)

private class LoadedToolDetail(val data: ToolDetailData, val version: ToolDetailVersion)

private fun toolDetailCacheKey(
    langTag: String,
    subagentId: String,
    stepId: String,
    promptId: String,
    resultInDetail: Boolean,
    detailVer: String,
    full: Boolean = false,
): ToolDetailCacheKey? =
    if (stepId.isEmpty() && promptId.isEmpty()) {
        null
    } else {
        ToolDetailCacheKey(
            langTag = langTag,
            subagentId = subagentId,
            stepId = stepId,
            promptId = promptId,
            resultInDetail = resultInDetail,
            detailVer = detailVer,
            full = full,
        )
    }

private suspend fun loadToolDetailLoop(
    bridge: HubBridge,
    loaded: MutableState<LoadedToolDetail?>,
    targetVersion: ToolDetailVersion,
    ctx: ToolDetailContext,
    stepId: String,
    promptId: String,
    name: String,
    input: JsonObject?,
    requireDiff: Boolean,
    full: Boolean = false,
) {
    while (loaded.value?.version != targetVersion) {
        val data =
            bridge.toolDetail(
                conversation = ctx.conversation,
                stepId = stepId,
                subagentId = ctx.subagentId,
                promptId = promptId,
                name = name,
                input = input,
                full = full,
            )
        currentCoroutineContext().ensureActive()
        if (data == null || (requireDiff && data.diff == null && targetVersion.running)) {
            delay(DETAIL_RETRY_MS)
            continue
        }
        val cacheKey = targetVersion.cacheKey
        if (cacheKey != null && !targetVersion.running && !data.degraded) {
            ctx.conversation?.toolDetailCache?.put(cacheKey, data)
        }
        loaded.value = LoadedToolDetail(data, targetVersion)
    }
}

private const val DETAIL_RETRY_MS = 2_000L
