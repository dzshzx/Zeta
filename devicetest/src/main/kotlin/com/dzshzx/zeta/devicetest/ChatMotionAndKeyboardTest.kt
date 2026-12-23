package com.dzshzx.zeta.devicetest

import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeAgy
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.Keyboard
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.tap
import com.dzshzx.zeta.devicetest.kit.tapSettled
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitSettled
import com.dzshzx.zeta.devicetest.kit.waitUntil
import java.util.regex.Pattern
import kotlin.math.abs
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 聊天页真实交互动效端到端回归：底端上拉呼出聚焦键盘并真实打字、4 行全屏展开按钮与发送键中轴对齐、下拉跟手收键盘， 以及抽屉/设置/子页/文件预览页的真实右缘手势预测性返回不卡死、不丢交互。
 */
class ChatMotionAndKeyboardTest {
    @get:Rule val zeta = ZetaRule()

    private fun backToBottom(): BySelector = By.displayId(0).pkg(Zeta.PKG).desc("回到底部")

    private fun expandEditor(): BySelector = By.displayId(0).pkg(Zeta.PKG).desc("全屏编辑")

    private fun sendButton(): BySelector = By.displayId(0).pkg(Zeta.PKG).desc("发送")

    private fun waitStableTap(what: String, selector: () -> BySelector) {
        tapSettled(what, UI_MS, key = { it.visibleBounds }) { Device.ui.findObject(selector()) }
    }

    private fun activeNavbarOverlay(): String? =
        Device.sh(
                "cmd overlay list | grep '\\[x\\] com\\.android\\.internal\\.systemui\\.navbar\\.' || true",
            )
            .lineSequence()
            .map { it.trim() }
            .firstOrNull { it.startsWith("[x] ") }
            ?.removePrefix("[x] ")
            ?.trim()

    private fun playLongReply(previewFile: String) {
        val body = buildString {
            appendLine("端到端交互动效验证回复，用于覆盖滚动、底端上拉呼出键盘与多行展开对齐：")
            for (i in 1..6) {
                appendLine()
                appendLine("### 第 $i 段验证内容")
                appendLine("保持顶栏平滑渐隐、底栏紧凑分组与消息操作栏紧凑间距，确保在真实输入法与系统手势下无回归。")
            }
            appendLine()
            appendLine("尾部校验行：准备完毕。")
        }
            .trim()
        FakeAgy.play(
            turn(
                "交互动效端到端回归",
                Step.thinking("先读目标文件并核对渲染与手势路径。"),
                Step.tool(
                    name = "read_file",
                    title = "读取 preview-test.kt",
                    kind = "read",
                    rawInput = mapOf("Path" to previewFile, "file_path" to previewFile),
                    locations = listOf(previewFile),
                    outputText = "package preview\n\nfun previewSample() = 42\n",
                ),
                Step.tool(
                    name = "Bash",
                    title = "核对状态",
                    kind = "execute",
                    rawInput = mapOf("command" to "echo ok"),
                    outputText = "ok\n",
                ),
                Step.text(body, chunk = 80, delayMs = 5),
            ),
        )
    }

    @Test
    fun pullUpKeyboardAcceptsTypingAndMultiLineExpandAlignsWithSend() {
        val previewFile = "${RemoteHost.home}/preview-test.kt"
        playLongReply(previewFile)
        val log = FakeLog()

        Zeta.send("e2e-kb")
        log.awaitResult(1, TURN_MS)
        waitUntil("尾部校验行落屏", UI_MS) {
            Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("尾部校验行"))
        }
        assertFalse("已在最底端时不应显示回到底部按钮", Device.ui.hasObject(backToBottom()))

        // 向上滚离底部后应出现「回到底部」，点按后平滑回到最底端并隐藏按钮
        val w = Device.ui.displayWidth
        val h = Device.ui.displayHeight
        Device.sh("input swipe ${w / 2} ${(h * 0.35).toInt()} ${w / 2} ${(h * 0.78).toInt()} 300")
        val downBtn = waitFor("滚离底部后出现回到底部按钮", UI_MS) { Device.ui.findObject(backToBottom()) }
        downBtn.tap("回到底部")
        waitUntil("回到最底端后隐藏回到底部按钮", UI_MS) { !Device.ui.hasObject(backToBottom()) }
        waitSettled("回到底部动画完全停稳", UI_MS, key = { it.visibleBounds.bottom }) {
            Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).textContains("尾部校验行"))
        }

        // 不点输入框，直接在最底端向上拉列表呼出键盘，验证不会在松手惯性时被 imeNestedScroll 拽回关闭
        waitUntil("上拉前键盘处于收起状态", 5_000) { !Keyboard.visible() }
        Device.sh("input swipe ${w / 2} ${(h * 0.65).toInt()} ${w / 2} ${(h * 0.25).toInt()} 380")
        waitUntil("底端上拉后系统键盘真实弹出", 10_000) { Keyboard.visible() }
        assertTrue("松手后系统键盘应保持开启（不被惯性收回）", Keyboard.shown())

        // 不点输入框直接输入纯数字（中英文 Gboard 均直接上屏，不进拼音候选栏），确认 BasicTextField 已真实获焦并收到文字
        Device.sh("input text '987654'")
        waitUntil("输入框未点击即真实收到上拉后键入的文字", 8_000) {
            Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("987654"))
        }
        assertFalse("在最底端上拉弹起键盘后不应误弹回到底部按钮", Device.ui.hasObject(backToBottom()))

        // 输入 5 行撑出全屏展开按钮 ⤢，断言其水平中轴与底栏发送键 ↑ 对齐
        Device.sh(
            "input keyevent 66 && input text '222' && input keyevent 66 && input text '333' && input keyevent 66 && input text '444' && input keyevent 66 && input text '555'",
        )
        val expandBounds =
            waitFor("多行输入后出现全屏编辑展开按钮", 8_000) { Device.ui.findObject(expandEditor()) }.visibleBounds
        val sendBounds =
            waitFor("找到底栏发送按钮", 5_000) { Device.ui.findObject(sendButton()) }.visibleBounds
        val dx = abs(expandBounds.centerX() - sendBounds.centerX())
        assertTrue(
            "全屏编辑按钮 ⤢ (cx=${expandBounds.centerX()}) 应与发送键 ↑ (cx=${sendBounds.centerX()}) 中轴对齐，实际偏差 ${dx}px",
            dx <= 8,
        )

        // 在列表区下拉跟手收起键盘，并清空草稿收尾；随后再次在底端上拉确认连续收放不回弹不卡死
        Device.sh("input swipe ${w / 2} ${(h * 0.22).toInt()} ${w / 2} ${(h * 0.56).toInt()} 400")
        waitUntil("列表区下拉后系统键盘收起", 10_000) { !Keyboard.visible() }
        Device.sh("input swipe ${w / 2} ${(h * 0.65).toInt()} ${w / 2} ${(h * 0.25).toInt()} 380")
        waitUntil("收起后再次底端上拉键盘应重新弹出并稳定保持", 10_000) { Keyboard.visible() }
        assertTrue("二次上拉松手后键盘仍应保持开启", Keyboard.shown())
        Device.sh("input swipe ${w / 2} ${(h * 0.22).toInt()} ${w / 2} ${(h * 0.56).toInt()} 400")
        waitUntil("二次下拉收起键盘", 10_000) { !Keyboard.visible() }
        Zeta.composer().text = ""
    }

    @Test
    fun predictiveBackAcrossDrawerSettingsSubpageAndFilePreview() {
        val previewFile = "${RemoteHost.home}/preview-test.kt"
        RemoteHost.writeFile(
            previewFile,
            (1..40).joinToString("\n") { "val previewLine$it = $it" }.toByteArray(),
        )
        var prevNavbar: String? = null
        var changedNavbar = false
        try {
            playLongReply(previewFile)
            val log = FakeLog()

            Zeta.send("e2e-back")
            log.awaitResult(1, TURN_MS)
            waitUntil("尾部校验行落屏", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("尾部校验行"))
            }

            // 切到手势导航以触发真实系统预测性返回手势，测试结束互斥恢复原导航模式
            prevNavbar = activeNavbarOverlay()
            if (prevNavbar != GESTURAL_NAVBAR) {
                Device.sh("cmd overlay enable-exclusive --category $GESTURAL_NAVBAR")
                changedNavbar = true
            }
            val w = Device.ui.displayWidth
            val h = Device.ui.displayHeight

            // 1. 打开抽屉：等抽屉滑稳，核对已移除「活跃」快捷筛选胶囊
            waitFor("顶栏侧栏按钮", UI_MS) {
                    Device.ui.findObject(
                        By.displayId(0).pkg(Zeta.PKG).desc(Pattern.compile("对话列表|打开侧栏|历史对话")),
                    )
                }
                .tap("侧栏按钮")
            waitSettled(
                "抽屉完全滑出且设置按钮坐标停稳",
                UI_MS,
                key = { it.visibleBounds.centerX() },
                accept = { it > w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).desc("设置"))
            }
            assertFalse(
                "抽屉不应再显示冗余的活跃快捷筛选胶囊",
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text(Pattern.compile("^活跃.*"))),
            )

            // 2. 进设置 -> 进语音输入子页 -> 右缘手势预测性返回到设置 -> 再右缘预测性返回到抽屉
            tapSettled(
                "设置",
                UI_MS,
                key = { it.visibleBounds.centerX() },
                accept = { it > w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).desc("设置"))
            }
            tapSettled(
                "语音输入",
                UI_MS,
                key = { it.visibleBounds.left },
                accept = { it < w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).text("语音输入"))
            }
            waitUntil("进入语音输入子页", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("识别服务"))
            }

            Device.sh("input swipe ${w - 5} ${h / 2} ${(w * 0.58).toInt()} ${h / 2} 550")
            waitUntil("右缘预测性返回从语音输入回到设置页", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("语音输入")) &&
                    !Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("识别服务"))
            }
            waitSettled(
                "设置页恢复停稳（退场页 BackHandler 卸载）",
                UI_MS,
                key = { it.visibleBounds.left },
                accept = { it < w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).text("语音输入"))
            }

            Device.sh("input swipe ${w - 5} ${h / 2} ${(w * 0.58).toInt()} ${h / 2} 550")
            waitUntil("右缘预测性返回从设置回到抽屉且抽屉仍可交互", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).desc("设置")) &&
                    !Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("语音输入"))
            }
            waitSettled(
                "抽屉恢复停稳（设置页完全退场）",
                UI_MS,
                key = { it.visibleBounds.centerX() },
                accept = { it > w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).desc("设置"))
            }

            // 关闭抽屉回到聊天页
            Device.sh("input tap ${(w * 0.94).toInt()} ${h / 2}")
            waitUntil("关闭抽屉回到聊天页", UI_MS) {
                !Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).desc("设置")) &&
                    Device.ui.hasObject(
                        By.displayId(0).pkg(Zeta.PKG).clazz("android.widget.EditText"),
                    )
            }

            // 3. 滚到顶部等惯性停稳 -> 展开折叠组与 Read 文件活动卡 -> 打开文件预览并验证右缘预测性返回干净回到聊天页
            repeat(2) {
                Device.sh(
                    "input swipe ${w / 2} ${(h * 0.30).toInt()} ${w / 2} ${(h * 0.85).toInt()} 280",
                )
            }
            waitStableTap("展开步骤组") {
                By.displayId(0).pkg(Zeta.PKG).text(Pattern.compile("思考.*调用.*"))
            }
            waitStableTap("展开 Read 卡片") {
                By.displayId(0)
                    .pkg(Zeta.PKG)
                    .text(Pattern.compile(".*preview-test\\.kt.*|^read_file$|^Read$"))
            }
            waitStableTap("打开文件预览") { By.displayId(0).pkg(Zeta.PKG).desc("打开原文件") }
            waitUntil("进入文件预览页并显示文件内容", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("previewLine1"))
            }

            Device.sh("input swipe ${w - 5} ${h / 2} ${(w * 0.58).toInt()} ${h / 2} 550")
            waitUntil("文件预览右缘预测性返回后聊天页立即恢复可见与可交互", UI_MS) {
                !Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("previewLine1")) &&
                    Device.ui.hasObject(
                        By.displayId(0).pkg(Zeta.PKG).clazz("android.widget.EditText"),
                    )
            }
        } finally {
            if (changedNavbar) {
                val prev = prevNavbar
                if (prev != null) {
                    Device.run("cmd overlay enable-exclusive --category ${Device.q(prev)}")
                } else {
                    Device.run("cmd overlay disable $GESTURAL_NAVBAR")
                }
            }
            RemoteHost.run("rm -f ${Device.q(previewFile)}")
        }
    }

    private companion object {
        const val GESTURAL_NAVBAR = "com.android.internal.systemui.navbar.gestural"
        const val TURN_MS = 20_000L
        const val UI_MS = 10_000L
    }
}
