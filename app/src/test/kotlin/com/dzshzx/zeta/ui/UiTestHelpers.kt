package com.dzshzx.zeta.ui

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.TouchMark
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold
import com.dzshzx.zeta.ui.overlay.CapsuleControls
import com.dzshzx.zeta.ui.pane.SessionPane
import java.io.ByteArrayOutputStream
import java.util.Base64
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow

/** 状态胶囊测试用的假焦点：摆出某个阶段、哪一步、在想什么，按钮都不做事。 */
internal class FakeOverlayFocus(
    override val phase: OverlayPhase,
    override val step: String,
    override val thought: String,
    override val screen: VirtualScreen? = null,
    override val title: String = "整理相册里的截图",
    override val inZeta: Boolean = true,
) : OverlayFocus {
    override val appName = "相册"
    override val actingOnMain = false
    override val userControlling = phase == OverlayPhase.CONTROLLING
    override val touches: SharedFlow<TouchMark> = MutableSharedFlow()

    override fun takeOver() = Unit

    override fun resumeAuto() = Unit

    override fun pause() = Unit

    override fun resume() = Unit

    override fun stop() = Unit

    override fun supplement(text: String) = Unit

    override fun userTap(x: Float, y: Float, longPress: Boolean) = Unit

    override fun userSwipe(
        startX: Float,
        startY: Float,
        endX: Float,
        endY: Float,
        durationMs: Int,
    ) = Unit

    override fun handoffToMain() = Unit

    override fun openInZeta() = Unit
}

/** 胶囊的控制回调都不做事。 */
internal object NoCapsuleControls : CapsuleControls {
    override fun toggle() = Unit

    override fun collapse() = Unit

    override fun onCollapsedSettled() = Unit

    override fun onExitSettled() = Unit

    override fun setInputMode(enabled: Boolean) = Unit

    override fun reportContentHeight(px: Int) = Unit

    override fun onScreenChanged() = Unit

    override fun takeOver() = Unit

    override fun fullscreen(stage: Rect, frame: VirtualScreen.Frame?) = Unit

    override fun openInZeta() = Unit
}

/** 生成一张纯色带文字标签的 PNG data URL，供图片画廊与缩放测试使用。 */
internal fun testPicture(width: Int, height: Int, color: Int, label: String): String {
    val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
    try {
        Canvas(bitmap).apply {
            drawColor(color)
            if (label.isNotEmpty()) {
                val paint =
                    Paint().apply {
                        this.color = android.graphics.Color.WHITE
                        textSize = minOf(width, height) / 3f
                        textAlign = Paint.Align.CENTER
                        isAntiAlias = true
                    }
                drawText(label, width / 2f, height / 2f + paint.textSize / 3, paint)
            }
        }
        val out = ByteArrayOutputStream()
        bitmap.compress(Bitmap.CompressFormat.PNG, 100, out)
        return "data:image/png;base64," + Base64.getEncoder().encodeToString(out.toByteArray())
    } finally {
        bitmap.recycle()
    }
}

/** 等回答里的图取出来（在后台线程上解码）：每轮时钟走一帧，5 秒内等不到就失败。 */
internal fun AndroidComposeTestRule<*, *>.awaitImages() =
    awaitMain(5_000) {
        mainClock.advanceTimeByFrame()
        waitForIdle()
        onAllNodesWithContentDescription(Strings.chatImage()).fetchSemanticsNodes().isNotEmpty()
    }

/** 从顶栏的「更多」菜单打开查找栏。时钟不自己走时，菜单弹出、收起的动画要推一把。 */
internal fun AndroidComposeTestRule<*, *>.openChatFind() {
    onNodeWithContentDescription(Strings.componentsMore()).performClick()
    mainClock.advanceTimeBy(600)
    waitForIdle()
    onNodeWithText(Strings.chatFindInChat()).performClick()
    mainClock.advanceTimeBy(600)
    waitForIdle()
}

/** 每轮一条提问、一段几行的回答。 */
internal fun chatTurns(prefix: String, range: IntRange): List<ChatItem> = range.flatMap { t ->
    listOf(
        UserItem("$prefix-u$t", "第 $t 轮的提问", uuid = "u$t"),
        AnswerItem("$prefix-a$t", "第 $t 轮的回答。\n\n- 第一点\n- 第二点\n- 第三点", streaming = false),
    )
}

/** 测试里展开的侧栏：会话列表 [sessions]，正看着 [currentSessionId]，各会话的状态取 [statusOf]；回调都空着。 */
@Composable
internal fun PaneShot(
    sessions: List<SessionSummary>,
    currentSessionId: String? = null,
    statusOf: (String) -> SessionStatus? = { null },
    content: @Composable () -> Unit = { Box(Modifier.fillMaxSize()) },
) {
    ConversationSidePaneScaffold(
        visible = true,
        backHandlerEnabled = true,
        onOpen = {},
        onDismiss = {},
        pane = { width, revealed, modifier ->
            SessionPane(
                width = width,
                sessions = sessions,
                currentSessionId = currentSessionId,
                revealed = revealed,
                statusOf = statusOf,
                onNewChat = {},
                onOpen = {},
                onDelete = {},
                onRename = { _, _ -> },
                onOpenSettings = {},
                modifier = modifier,
            )
        },
        content = content,
    )
}
