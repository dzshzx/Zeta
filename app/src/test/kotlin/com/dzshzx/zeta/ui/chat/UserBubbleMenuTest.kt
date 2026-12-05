package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalHub
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/** 用户消息长按菜单：只含图片或只含文件时也能呼出菜单（编辑、删除等适用项），且不显示无正文的复制/收藏。 */
class UserBubbleMenuTest : ShotTest() {
    @Test
    fun imageOnlyUserMessageOpensLongPressMenu() {
        val hub = Fixtures.readyHub(app)
        var deleted = false
        val item =
            UserItem(
                id = "u-img",
                text = "",
                images = listOf(InlineImage(key = "img-1", base64 = PNG)),
            )
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                CompositionLocalProvider(LocalHub provides hub) {
                    Scaffold {
                        UserBubble(
                            item = item,
                            onEdit = {},
                            onDelete = { deleted = true },
                            onSave = {},
                        )
                    }
                }
            }
        }
        settle(400)
        compose.onNodeWithContentDescription(Strings.chatImage()).performTouchInput { longClick() }
        settle(1000)

        compose.onAllNodesWithText(Strings.chatCopy()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.chatSaveAsPrompt()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.chatEdit()).assertCountEquals(1)
        compose.onNodeWithText(Strings.chatDelete()).performClick()
        settle(400)
        assertTrue("点击删除应触发回调", deleted)
    }

    @Test
    fun fileOnlyUserMessageOpensLongPressMenu() {
        val hub = Fixtures.readyHub(app)
        var edited = false
        val item = UserItem(id = "u-file", text = "", files = listOf("/workspace/report.pdf"))
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                CompositionLocalProvider(LocalHub provides hub) {
                    Scaffold {
                        UserBubble(
                            item = item,
                            onEdit = { edited = true },
                            onDelete = {},
                            onSave = {},
                        )
                    }
                }
            }
        }
        settle(400)
        compose.onNodeWithText("report.pdf").performTouchInput { longClick() }
        settle(1000)

        compose.onAllNodesWithText(Strings.chatCopy()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.chatSaveAsPrompt()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.chatDelete()).assertCountEquals(1)
        compose.onNodeWithText(Strings.chatEdit()).performClick()
        settle(400)
        assertTrue("点击编辑应触发回调", edited)
    }

    @Test
    fun textUserMessageKeepsCopyAndSaveInMenu() {
        val hub = Fixtures.readyHub(app)
        val item = UserItem(id = "u-text", text = "帮我查一下日志")
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                CompositionLocalProvider(LocalHub provides hub) {
                    Scaffold {
                        UserBubble(item = item, onEdit = {}, onDelete = {}, onSave = {})
                    }
                }
            }
        }
        settle(400)
        compose.onNodeWithText("帮我查一下日志").performTouchInput { longClick() }
        settle(1000)

        compose.onAllNodesWithText(Strings.chatCopy()).assertCountEquals(1)
        compose.onAllNodesWithText(Strings.chatSaveAsPrompt()).assertCountEquals(1)
        compose.onAllNodesWithText(Strings.chatEdit()).assertCountEquals(1)
        compose.onAllNodesWithText(Strings.chatDelete()).assertCountEquals(1)
    }

    private companion object {
        const val PNG =
            "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEklEQVR4nGP4z8CAFWEXHbQSACj/P8Fu7N9hAAAAAElFTkSuQmCC"
    }
}
