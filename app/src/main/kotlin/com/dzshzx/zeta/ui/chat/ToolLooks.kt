package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.graphics.vector.ImageVector
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.toolDetail
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.LocalHub
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import kotlinx.coroutines.delay
import kotlinx.serialization.json.JsonObject

/*
 * 工具调用画成什么样照核心给的（core/ToolLook.kt）：图标类别换成这边的图标，标题照下发的；手机工具的标题从手机工具目录取（和顶部胶囊同一处），
 * 说得出点的是哪个控件。展开后的详情要看时经中枢取（[rememberToolDetail]）。
 */

/** 图标类别换成图标；认不出的是扳手。 */
fun ToolLook.iconVector(): ImageVector =
    when (icon) {
        "terminal" -> ZetaIcons.Terminal
        "file" -> MiuixSymbolIcons.File
        "image" -> MiuixSymbolIcons.Image
        "video" -> MiuixSymbolIcons.Video
        "audio" -> MiuixSymbolIcons.Music1
        "code" -> ZetaIcons.Code
        "sheet" -> ZetaIcons.Sheet
        "slide" -> MiuixSymbolIcons.Ppt
        "pdf" -> MiuixSymbolIcons.GeneratePdf
        "archive" -> MiuixSymbolIcons.Compress
        "edit" -> MiuixSymbolIcons.Edit
        "search" -> ZetaIcons.SearchText
        "globe" -> ZetaIcons.Globe
        "agent" -> MiuixSymbolIcons.MindMap
        "checklist" -> MiuixSymbolIcons.SelectAll
        "question" -> MiuixSymbolIcons.ReplyAll
        "sparkle" -> ZetaIcons.Sparkle
        // Miuix 的沙漏是实心的，和旁边的线条图标放在一起太重；用线条的钟
        "timer" -> ZetaIcons.Clock
        "puzzle" -> ZetaIcons.Puzzle
        "phone" -> ZetaIcons.Phone
        "tap" -> ZetaIcons.Tap
        "swipe" -> ZetaIcons.Swipe
        "link" -> MiuixSymbolIcons.Link
        else -> ZetaIcons.Wrench
    }

/**
 * 一行标题：手机工具用手机工具目录里那一句（[ChatPlatform.phoneToolTitle]），参数取 [ToolLook.phoneArgs]、没有时取
 * [input]；别的照核心给的。
 */
fun ToolLook.titleFor(input: JsonObject?): String =
    phoneTool
        .takeIf { it.isNotEmpty() }
        ?.let { ChatPlatform.current.phoneToolTitle(it, phoneInput(input)) } ?: titleSaid()

/** 这一步工具调用的一行标题（聊天列表、顶部胶囊、数字助理浮窗都用）。 */
fun ToolStep.titleSaid(): String = look.titleFor(input)

/** 这次要确认的工具调用的一行标题（确认卡、提醒）。 */
fun PermissionRequest.titleSaid(): String = look.titleFor(input)

/**
 * 工具调用展开后的详情：[load] 为真时经中枢取（[toolDetail]），按界面语言算。还没取到时是 null；取不到（中枢正在重连、出错）时隔 [DETAIL_RETRY_MS]
 * 再取，不把失败当成没有详情留着。取到的留着，收起再展开不再取。[name]、[input] 是步骤或工具确认里的，原样交回。
 */
@Composable
fun rememberToolDetail(name: String, input: JsonObject?, load: Boolean = true): String? {
    val detail = remember(name, input, UiLanguage.current) { mutableStateOf<String?>(null) }
    if (load) {
        val hub = LocalHub.current
        LaunchedEffect(detail) {
            while (detail.value == null) {
                val text = hub.toolDetail(name, input)
                if (text != null) detail.value = text else delay(DETAIL_RETRY_MS)
            }
        }
    }
    return detail.value
}

private const val DETAIL_RETRY_MS = 2_000L
