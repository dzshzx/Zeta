package com.dzshzx.zeta.devicetest

import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeAgy
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.Keyboard
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.tap
import com.dzshzx.zeta.devicetest.kit.tapSettled
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitSettled
import com.dzshzx.zeta.devicetest.kit.waitUntil
import com.dzshzx.zeta.devicetest.kit.within
import java.util.regex.Pattern
import kotlin.math.abs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** 下一句建议端到端交互回归：空态内联展示且正文剥离标记、点填入键上屏光标置尾并弹键盘改字、同位二次点击快速发送，以及直接点击输入框打字覆盖建议。 */
class NextSuggestionTest {
    @get:Rule val zeta = ZetaRule()

    private fun inputBox(): BySelector =
        By.displayId(0).pkg(Zeta.PKG).clazz("android.widget.EditText")

    private fun suggestionDesc(text: String): BySelector =
        By.displayId(0).pkg(Zeta.PKG).descContains(text)

    private fun fillButton(): BySelector = By.displayId(0).pkg(Zeta.PKG).desc("填入建议")

    private fun sendButton(): BySelector = By.displayId(0).pkg(Zeta.PKG).desc("发送")

    private fun captureIfArtifacts(name: String) {
        val dir = Device.arg("artifacts") ?: return
        Device.sh("mkdir -p ${Device.q(dir)}")
        runCatching { Device.screenshot("$dir/$name.png") }
    }

    @Test
    fun fillEditSendDoubleTapAndDirectTypingOverride() {
        FakeAgy.play(
            turn(
                "下一句建议 · 填入改字",
                Step.text(
                    "已完成核心模块重构，所有接口保持兼容。\n\n<!--zeta-next: $SUGGESTION_1-->",
                    chunk = 20,
                    delayMs = 10,
                ),
            ),
            turn(
                "下一句建议 · 同位连点",
                Step.text(
                    "已补齐全部单测并全部通过。\n\n<!--zeta-next: $SUGGESTION_2-->",
                    chunk = 20,
                    delayMs = 10,
                ),
            ),
            turn(
                "下一句建议 · 直接打字覆盖",
                Step.text(
                    "覆盖率已达标，改动清单已整理完毕。\n\n<!--zeta-next: $SUGGESTION_3-->",
                    chunk = 20,
                    delayMs = 10,
                ),
            ),
        )
        val log = FakeLog()

        try {
            // 1. 第 1 轮结束后空框内联展示建议，隐藏标记已彻底剥离
            Zeta.send("ns-turn-1")
            log.awaitResult(1, TURN_MS)
            waitUntil("第 1 轮正文落屏", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("已完成核心模块重构"))
            }
            assertFalse(
                "隐藏标记绝不应泄漏到聊天正文",
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("zeta-next")),
            )
            waitUntil("空框显示第 1 轮下一句建议语义与填入键", UI_MS) {
                Device.ui.findObject(inputBox())?.text.isNullOrEmpty() &&
                    Device.ui.hasObject(suggestionDesc(SUGGESTION_1)) &&
                    Device.ui.hasObject(fillButton()) &&
                    !Device.ui.hasObject(sendButton())
            }
            captureIfArtifacts("next-suggestion-inline")

            // 2. 第 1 次点击填入键：仅填入输入框并将光标置尾聚焦弹键盘，不自动发送
            waitFor("填入建议按钮", UI_MS) { Device.ui.findObject(fillButton()) }.tap("填入建议")
            waitUntil("点击填入后文本进入输入框并切换为发送键", UI_MS) {
                Device.ui.hasObject(inputBox().text(SUGGESTION_1)) &&
                    Device.ui.hasObject(sendButton()) &&
                    !Device.ui.hasObject(fillButton())
            }
            waitUntil("填入建议后软键盘真实弹出", 10_000) { Keyboard.visible() }
            captureIfArtifacts("next-suggestion-filled")
            assertEquals("第 1 次点击填入绝不应误发消息", 1, log.lines("turn_result").size)

            // 3. 在弹出键盘后直接追加数字，验证光标位于末尾而非开头，随后点同位发送键发出
            Device.sh("input text '123'")
            val edited = "${SUGGESTION_1}123"
            waitUntil("追加输入落在建议末尾", UI_MS) {
                Device.ui.hasObject(inputBox().text(edited))
            }
            waitFor("发送按钮", UI_MS) { Device.ui.findObject(sendButton()) }.tap("发送")
            log.awaitResult(2, TURN_MS)
            waitUntil("第 2 轮正文落屏且包含改字后的用户消息", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("已补齐全部单测")) &&
                    Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains(edited))
            }

            // 4. 第 2 轮结束后在同槽位连点两下（第 1 下填入、第 2 下发送）
            waitUntil("空框显示第 2 轮下一句建议与填入键", UI_MS) {
                Device.ui.findObject(inputBox())?.text.isNullOrEmpty() &&
                    Device.ui.hasObject(suggestionDesc(SUGGESTION_2)) &&
                    Device.ui.hasObject(fillButton())
            }
            val fillBounds =
                waitSettled("第 2 轮填入键停稳", UI_MS, key = { it.visibleBounds }) {
                        Device.ui.findObject(fillButton())
                    }
                    .visibleBounds
            waitFor("第 2 轮填入键", UI_MS) { Device.ui.findObject(fillButton()) }.tap("填入建议")
            waitUntil("首次点击填入第 2 轮建议并切为发送键", UI_MS) {
                Device.ui.hasObject(inputBox().text(SUGGESTION_2)) &&
                    Device.ui.hasObject(sendButton())
            }
            val sendBounds =
                waitSettled("切回发送键后停稳", UI_MS, key = { it.visibleBounds }) {
                        Device.ui.findObject(sendButton())
                    }
                    .visibleBounds
            assertTrue(
                "发送键与填入键应复用同一水平槽位（fill cx=${fillBounds.centerX()}, send cx=${sendBounds.centerX()}）",
                abs(sendBounds.centerX() - fillBounds.centerX()) <= 8,
            )
            tapSettled("第 2 轮同槽位二次点击发送", UI_MS, key = { it.visibleBounds }) {
                Device.ui.findObject(sendButton())
            }
            log.awaitResult(3, TURN_MS)
            waitUntil("第 3 轮正文落屏", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("覆盖率已达标"))
            }

            // 5. 第 3 轮结束后不点填入键，直接点输入框打字应立即覆盖建议
            if (Keyboard.visible()) {
                Device.back()
                within("收起键盘准备验证直接打字覆盖", 5_000) { !Keyboard.visible() }
            }
            waitUntil("空框显示第 3 轮下一句建议与填入键", UI_MS) {
                Device.ui.findObject(inputBox())?.text.isNullOrEmpty() &&
                    Device.ui.hasObject(suggestionDesc(SUGGESTION_3)) &&
                    Device.ui.hasObject(fillButton())
            }
            Zeta.composer().tap("直接点击输入框")
            waitUntil("直接点输入框弹出键盘", 10_000) { Keyboard.visible() }
            Device.sh("input text '999'")
            waitUntil("直接打字立即覆盖建议并切为发送键", UI_MS) {
                Device.ui.hasObject(inputBox().text("999")) &&
                    !Device.ui.hasObject(fillButton()) &&
                    Device.ui.hasObject(sendButton())
            }
            assertTrue("直接打字后输入内容仅为手打文本", Zeta.composer().text == "999")
        } finally {
            runCatching {
                Zeta.composer(3_000).text = ""
                if (Keyboard.visible()) {
                    Device.back()
                    within("收尾收起键盘", 5_000) { !Keyboard.visible() }
                }
            }
        }
    }

    @Test
    fun hostSettingsDisplaysNextSuggestionSwitch() {
        val w = Device.ui.displayWidth
        try {
            waitFor("顶栏侧栏按钮", UI_MS) {
                    Device.ui.findObject(
                        By.displayId(0).pkg(Zeta.PKG).desc(Pattern.compile("对话列表|打开侧栏|历史对话")),
                    )
                }
                .tap("侧栏按钮")
            tapSettled(
                "设置按钮",
                UI_MS,
                key = { it.visibleBounds.centerX() },
                accept = { it > w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).desc("设置"))
            }
            tapSettled(
                "测试主机设置项",
                UI_MS,
                key = { it.visibleBounds.left },
                accept = { it < w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).text("测试主机"))
            }
            waitUntil("进入主机设置页并显示下一句建议开关与单行生效说明", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("下一句建议")) &&
                    Device.ui.hasObject(
                        By.displayId(0).pkg(Zeta.PKG).text("关闭即生效，开启对新开/重连生效"),
                    )
            }
            // 等入场动画停稳再截图
            waitSettled("下一句建议开关行停稳", UI_MS, key = { it.visibleBounds }) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).text("下一句建议"))
            }
            captureIfArtifacts("next-suggestion-host-settings")
        } finally {
            runCatching {
                waitUntil("退回聊天页", 15_000, pollMs = 0) {
                    Device.back()
                    within("回到聊天页", 2_000) {
                        Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).desc("添加附件")) &&
                            !Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("下一句建议"))
                    }
                }
            }
        }
    }

    private companion object {
        const val TURN_MS = 20_000L
        const val UI_MS = 10_000L
        const val SUGGESTION_1 = "补齐边界单测"
        const val SUGGESTION_2 = "核对覆盖率"
        const val SUGGESTION_3 = "准备合入代码"
    }
}
