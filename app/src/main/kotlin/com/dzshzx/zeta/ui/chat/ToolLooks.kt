package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.vector.ImageVector
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ToolDetailCacheKey
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.toolDetail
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

fun ToolStep.titleSaid(): String = look.titleFor(input)

fun PermissionRequest.titleSaid(): String = look.titleFor(input)

data class ToolDetailContext(
    val conversation: Conversation? = null,
    val subagentId: String = "",
)

val LocalToolDetailContext = staticCompositionLocalOf { ToolDetailContext() }

@Composable
fun rememberToolDetail(step: ToolStep, load: Boolean = true): String? =
    rememberCachedToolDetail(
        stepId = step.id,
        promptId = "",
        name = step.name,
        input = step.input,
        hasDetail = step.look.hasDetail,
        resultInDetail = step.look.resultInDetail,
        running = step.status == ToolStatus.Running,
        load = load,
    )

@Composable
fun rememberPromptDetail(request: PermissionRequest, load: Boolean = true): String? =
    rememberCachedToolDetail(
        stepId = "",
        promptId = request.requestId,
        name = request.toolName,
        input = request.input,
        hasDetail = request.look.hasDetail,
        running = false,
        load = load,
    )

/**
 * 工具调用展开后的详情：[load] 为真时经中枢取（[toolDetail]），按界面语言算。还没取到时是 null；取不到（中枢正在重连、出错）时隔 [DETAIL_RETRY_MS]
 * 再取，不把失败当成没有详情留着。取到的留着，收起再展开不再取。[name]、[input] 是步骤或工具确认里的，原样交回。
 */
@Composable
private fun rememberCachedToolDetail(
    stepId: String,
    promptId: String,
    name: String,
    input: JsonObject?,
    hasDetail: Boolean,
    running: Boolean,
    load: Boolean,
    resultInDetail: Boolean = false,
): String? {
    val ctx = LocalToolDetailContext.current
    val langTag = UiLanguage.current
    val cacheKey = toolDetailCacheKey(langTag, ctx.subagentId, stepId, promptId, resultInDetail)
    val cached = cacheKey?.let { ctx.conversation?.toolDetailCache?.get(it) }
    val noDetail = !hasDetail && input.isNullOrEmpty()
    val detail =
        remember(ctx.conversation, cacheKey, name, input, running, hasDetail, langTag) {
            mutableStateOf(initialToolDetail(cached, noDetail))
        }
    if (cached != null && detail.value == null) detail.value = cached
    if (load && !noDetail && detail.value == null) {
        val bridge = LocalHubBridge.current
        LaunchedEffect(
            detail,
            bridge,
            ctx,
            stepId,
            promptId,
            name,
            input,
            running,
            hasDetail,
            langTag,
        ) {
            if (bridge != null) {
                loadToolDetailLoop(
                    bridge = bridge,
                    detail = detail,
                    ctx = ctx,
                    cacheKey = cacheKey,
                    stepId = stepId,
                    promptId = promptId,
                    name = name,
                    input = input,
                    running = running,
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
): ToolDetailCacheKey? =
    if (stepId.isEmpty() && promptId.isEmpty()) {
        null
    } else {
        ToolDetailCacheKey(langTag, subagentId, stepId, promptId, resultInDetail)
    }

private fun initialToolDetail(cached: String?, noDetail: Boolean): String? =
    when {
        cached != null -> cached
        noDetail -> ""
        else -> null
    }

private suspend fun loadToolDetailLoop(
    bridge: HubBridge,
    detail: MutableState<String?>,
    ctx: ToolDetailContext,
    cacheKey: ToolDetailCacheKey?,
    stepId: String,
    promptId: String,
    name: String,
    input: JsonObject?,
    running: Boolean,
) {
    while (detail.value == null) {
        val text =
            bridge.toolDetail(
                conversation = ctx.conversation,
                stepId = stepId,
                subagentId = ctx.subagentId,
                promptId = promptId,
                name = name,
                input = input,
            )
        if (text == null) {
            delay(DETAIL_RETRY_MS)
            continue
        }
        val shouldCache = cacheKey != null && (!running || text.isNotEmpty())
        if (shouldCache) {
            ctx.conversation?.toolDetailCache?.put(cacheKey, text)
        }
        detail.value = text
    }
}

private const val DETAIL_RETRY_MS = 2_000L
