package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.vector.ImageVector
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ToolDetailCacheKey
import com.dzshzx.zeta.core.ToolDetailData
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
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
import kotlinx.coroutines.delay
import kotlinx.serialization.json.JsonObject

fun ToolLook.iconVector(): ImageVector =
    fileTypeIcon(icon)
        ?: when (icon) {
            "terminal" -> ZetaIcons.Terminal
            "edit" -> MiuixSymbolIcons.Edit
            "search" -> ZetaIcons.SearchText
            "globe" -> ZetaIcons.Globe
            "agent" -> MiuixSymbolIcons.MindMap
            "checklist" -> MiuixSymbolIcons.SelectAll
            "question" -> MiuixSymbolIcons.ReplyAll
            "sparkle" -> ZetaIcons.Sparkle
            "timer" -> ZetaIcons.Clock
            "puzzle" -> ZetaIcons.Puzzle
            "phone" -> ZetaIcons.Phone
            "tap" -> ZetaIcons.Tap
            "swipe" -> ZetaIcons.Swipe
            "link" -> MiuixSymbolIcons.Link
            else -> ZetaIcons.Wrench
        }

/** 一行标题：手机工具用手机工具目录里那一句（[PhoneToolCatalog.title]），参数取 [ToolLook.phoneArgs]、没有时取 [input]；别的照核心给的。 */
fun ToolLook.titleFor(input: JsonObject?): String =
    phoneTool.takeIf { it.isNotEmpty() }?.let { PhoneToolCatalog.title(it, phoneInput(input)) }
        ?: titleSaid()

fun ToolStep.titleSaid(): String =
    if (hidesTyping()) Strings.phoneToolTypeText() else look.titleFor(input)

/** 往手机上输入的字，等结果回来才知道是不是密码（核心那时已经抹掉）：还在输的时候标题里先不写出来。 */
private fun ToolStep.hidesTyping(): Boolean {
    if (status != ToolStatus.Running) return false
    val typing =
        look.phoneTool == "type_text" ||
            (look.phoneTool == "browser" && look.phoneInput(input).str("action") == "type")
    return typing && !look.phoneInput(input).str("text").isNullOrEmpty()
}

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
fun rememberToolDetail(step: ToolStep, load: Boolean = true): String? =
    rememberToolDetailData(step, load)?.text

@Composable
fun rememberToolDetailData(step: ToolStep, load: Boolean = true): ToolDetailData? =
    rememberCachedToolDetailData(
        stepId = step.id,
        promptId = "",
        name = step.name,
        input = step.input,
        hasDetail = step.look.hasDetail,
        resultInDetail = step.look.resultInDetail,
        detailVer = step.look.detailVer,
        running = step.status == ToolStatus.Running,
        load = load,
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
fun rememberPromptDetail(request: PermissionRequest, load: Boolean = true): String? =
    rememberCachedToolDetailData(
            stepId = "",
            promptId = request.requestId,
            name = request.toolName,
            input = request.input,
            hasDetail = request.look.hasDetail,
            running = false,
            load = load,
        )
        ?.text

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
): ToolDetailData? {
    val ctx = LocalToolDetailContext.current
    val langTag = UiLanguage.current
    val cacheKey =
        toolDetailCacheKey(langTag, ctx.subagentId, stepId, promptId, resultInDetail, detailVer)
    val cached =
        if (running) null
        else
            cacheKey
                ?.let { ctx.conversation?.toolDetailCache?.get(it) }
                ?.takeIf { !requireDiff || it.diff != null }
    val noDetail = !hasDetail && input.isNullOrEmpty()
    val detail =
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
        ) {
            mutableStateOf(initialToolDetail(cached, noDetail))
        }
    val targetVersion = Triple(cacheKey, running, hasDetail)
    val fetchedVersion =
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
        ) {
            mutableStateOf<Triple<ToolDetailCacheKey?, Boolean, Boolean>?>(
                if (cached != null || noDetail) targetVersion else null,
            )
        }
    if (cached != null) {
        if (detail.value != cached) detail.value = cached
        if (fetchedVersion.value != targetVersion) fetchedVersion.value = targetVersion
    } else if (noDetail) {
        if (detail.value == null) detail.value = ToolDetailData(text = "")
        if (fetchedVersion.value != targetVersion) fetchedVersion.value = targetVersion
    }
    if (load && !noDetail && (detail.value == null || fetchedVersion.value != targetVersion)) {
        val bridge = LocalHubBridge.current
        LaunchedEffect(
            detail,
            fetchedVersion,
            targetVersion,
            bridge,
            ctx,
            stepId,
            promptId,
            name,
            input,
            running,
            hasDetail,
            langTag,
            requireDiff,
        ) {
            if (bridge != null) {
                loadToolDetailLoop(
                    bridge = bridge,
                    detail = detail,
                    fetchedVersion = fetchedVersion,
                    targetVersion = targetVersion,
                    ctx = ctx,
                    cacheKey = cacheKey,
                    stepId = stepId,
                    promptId = promptId,
                    name = name,
                    input = input,
                    running = running,
                    requireDiff = requireDiff,
                )
            }
        }
    }
    return detail.value
}

private fun toolDetailCacheKey(
    langTag: String,
    subagentId: String,
    stepId: String,
    promptId: String,
    resultInDetail: Boolean,
    detailVer: String,
): ToolDetailCacheKey? =
    if (stepId.isEmpty() && promptId.isEmpty()) {
        null
    } else {
        ToolDetailCacheKey(langTag, subagentId, stepId, promptId, resultInDetail, detailVer)
    }

private fun initialToolDetail(cached: ToolDetailData?, noDetail: Boolean): ToolDetailData? =
    when {
        cached != null -> cached
        noDetail -> ToolDetailData(text = "")
        else -> null
    }

private suspend fun loadToolDetailLoop(
    bridge: HubBridge,
    detail: MutableState<ToolDetailData?>,
    fetchedVersion: MutableState<Triple<ToolDetailCacheKey?, Boolean, Boolean>?>,
    targetVersion: Triple<ToolDetailCacheKey?, Boolean, Boolean>,
    ctx: ToolDetailContext,
    cacheKey: ToolDetailCacheKey?,
    stepId: String,
    promptId: String,
    name: String,
    input: JsonObject?,
    running: Boolean,
    requireDiff: Boolean,
) {
    while (detail.value == null || fetchedVersion.value != targetVersion) {
        val data =
            bridge.toolDetail(
                conversation = ctx.conversation,
                stepId = stepId,
                subagentId = ctx.subagentId,
                promptId = promptId,
                name = name,
                input = input,
            )
        if (data == null || (requireDiff && data.diff == null && running)) {
            delay(DETAIL_RETRY_MS)
            continue
        }
        val shouldCache = cacheKey != null && !running
        if (shouldCache) {
            ctx.conversation?.toolDetailCache?.put(cacheKey, data)
        }
        detail.value = data
        fetchedVersion.value = targetVersion
    }
}

private const val DETAIL_RETRY_MS = 2_000L
