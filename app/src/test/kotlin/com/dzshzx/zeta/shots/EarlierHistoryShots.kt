package com.dzshzx.zeta.shots

import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures.force
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Test

/**
 * 长对话往上翻：列表顶上“更早的记录”那一行的几种样子，查找时把剩下的载完。接页时正看着的那条不动、打开查找就去载见
 * [com.dzshzx.zeta.ui.chat.EarlierHistoryTest]。
 */
class EarlierHistoryShots : ShotTest() {
    /** 内容不满一屏、翻不动时：顶上是一句可以点的“读取更早的 N 条记录”。 */
    @Test
    fun row() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("长对话", chatTurns("h", 0 until 2))
        runtime.conversations.current.core { it.copy(earlier = 120) }
        shoot("chat-earlier") {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    @Test
    fun loading() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("长对话", chatTurns("h", 0 until 2))
        runtime.conversations.current.core { it.copy(earlier = 120) }
        runtime.conversations.current.force("earlierState", EarlierState.Loading)
        shoot("chat-earlier-loading") {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /** 查找栏打开时把剩下的一次载完：下面那行说还剩几条在载。 */
    @Test
    fun findLoadingTheRest() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("长对话", chatTurns("h", 0 until 2))
        runtime.conversations.current.core { it.copy(earlier = 120) }
        // 标成正在载入：不真去读（单元测试里没有 Linux 环境）
        runtime.conversations.current.force("earlierState", EarlierState.Loading)
        shoot("chat-find-earlier", prepare = { openChatFind() }) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }
}

/** 从顶栏的“更多”菜单打开查找栏。时钟不自己走时，菜单弹出、收起的动画要推一把。 */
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
