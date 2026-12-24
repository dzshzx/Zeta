package com.dzshzx.zeta.devicetest

import android.graphics.Rect
import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import androidx.test.uiautomator.StaleObjectException
import androidx.test.uiautomator.UiObject2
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
import com.dzshzx.zeta.devicetest.kit.within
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

    private fun attachButton(): BySelector = By.displayId(0).pkg(Zeta.PKG).desc("添加附件")

    private fun expandEditor(): BySelector = By.displayId(0).pkg(Zeta.PKG).desc("全屏编辑")

    private fun sendButton(): BySelector = By.displayId(0).pkg(Zeta.PKG).desc("发送")

    private fun swarmDockCollapsed(): BySelector =
        By.displayId(0).pkg(Zeta.PKG).descContains(SWARM_TITLE)

    private fun swarmDockExpandedTitle(): BySelector =
        By.displayId(0).pkg(Zeta.PKG).text(SWARM_TITLE)

    private fun swarmOpenBoard(): BySelector = By.displayId(0).pkg(Zeta.PKG).text("打开消息板与分工")

    private fun swarmMemberAlpha(): BySelector = By.displayId(0).pkg(Zeta.PKG).textContains("alpha")

    private fun swarmMemberBeta(): BySelector = By.displayId(0).pkg(Zeta.PKG).textContains("beta")

    private fun writeSwarmFixture(sessionId: String, brainDir: String) {
        require(sessionId.matches(Regex("[A-Za-z0-9._-]+"))) { "非法 sessionId: $sessionId" }
        val swarmDir = "$brainDir/.system_generated/swarm"
        RemoteHost.writeFile(
            "$swarmDir/swarm.json",
            """{"version":1,"backend":"local","swarm_id":"sw-e2e-layout"}""".toByteArray(),
        )
        val membersJson =
            """
            {
              "title": "$SWARM_TITLE",
              "members": {
                "coordinator": {"conversation_id": "$sessionId", "role": "coordinator", "wake_mode": "mentions"},
                "alpha": {"conversation_id": "b7bf66b7-9073-48c4-9f85-40ebeb98eb3f", "role": "worker", "wake_mode": "working"},
                "beta": {"conversation_id": "053cc6a0-0011-482d-8186-067e768c00e8", "role": "worker", "wake_mode": "working"},
                "gamma": {"conversation_id": "2c8d3e41-5521-4a90-8b2c-91a3f4e81234", "role": "worker", "wake_mode": "mentions"}
              }
            }
            """
                .trimIndent()
        RemoteHost.writeFile("$swarmDir/members.json", membersJson.toByteArray())
    }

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

            // 2. 进设置 -> 进外观与主题子页 -> 右缘手势预测性返回到设置 -> 再右缘预测性返回到抽屉
            tapSettled(
                "设置",
                UI_MS,
                key = { it.visibleBounds.centerX() },
                accept = { it > w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).desc("设置"))
            }
            tapSettled(
                "外观与主题",
                UI_MS,
                key = { it.visibleBounds.left },
                accept = { it < w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).text("外观与主题"))
            }
            waitUntil("进入外观与主题子页", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("主题模式"))
            }

            Device.sh("input swipe ${w - 5} ${h / 2} ${(w * 0.58).toInt()} ${h / 2} 550")
            waitUntil("右缘预测性返回从外观与主题回到设置页", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("外观与主题")) &&
                    !Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("主题模式"))
            }
            waitSettled(
                "设置页恢复停稳（退场页 BackHandler 卸载）",
                UI_MS,
                key = { it.visibleBounds.left },
                accept = { it < w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).text("外观与主题"))
            }

            Device.sh("input swipe ${w - 5} ${h / 2} ${(w * 0.58).toInt()} ${h / 2} 550")
            waitUntil("右缘预测性返回从设置回到抽屉且抽屉仍可交互", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).desc("设置")) &&
                    !Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("外观与主题"))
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

    @Test
    fun tapOpenLockstepShortFlickUnreadBadgeAndDrawerSwitch() {
        val longBody = buildString {
            appendLine("长对话甲首行：切会话时绝不允许先闪现这行顶部内容。")
            for (i in 1..10) {
                appendLine()
                appendLine("### 长对话甲第 $i 节")
                appendLine("用于验证直接点输入框同帧跟底、底端轻划无鬼影、以及从抽屉切回长对话时首帧锚底与顶栏零透字。")
            }
            appendLine()
            appendLine("长对话甲尾行：基线落位完成。")
        }
            .trim()
        FakeAgy.play(
            turn("长对话甲", Step.text(longBody, chunk = 160, delayMs = 4)),
            turn(
                "长对话甲",
                Step.wait("scrolled-up"),
                Step.text("未读流式回复：校验回底按钮未读角标位置与贴合度。", chunk = 20, delayMs = 15),
                Step.wait("finish-conv1"),
                Step.text("\n长对话甲全部结束。", chunk = 80, delayMs = 5),
            ),
            turn(
                "后台对话乙",
                Step.text("后台对话乙运行中，用于在抽屉顶部展示后台运行入口条。", chunk = 80, delayMs = 5),
                Step.wait("finish-conv2"),
                Step.text("\n后台对话乙收尾完成。", chunk = 80, delayMs = 5),
            ),
        )
        val log1 = FakeLog()
        val w = Device.ui.displayWidth
        val h = Device.ui.displayHeight
        try {
            // 1. 生成长对话甲并落底
            Zeta.send("conv-one")
            log1.awaitResult(1, TURN_MS)
            waitUntil("长对话甲尾行落屏", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("长对话甲尾行"))
            }

            // 2. 底端短距离轻划（小于 PullUpActivateDistance）：不应弹出键盘或出现空白 IME 插槽
            Device.sh(
                "input swipe ${w / 2} ${(h * 0.65).toInt()} ${w / 2} ${(h * 0.62).toInt()} 120",
            )
            assertFalse("底端短距轻划不应误弹键盘", within("短距轻划不弹键盘", 500) { Keyboard.visible() })

            // 3. 贴底态直接点输入框：键盘平滑升起且列表同帧跟底不盖字不瞬移
            Zeta.composer().tap("直接点输入框")
            waitUntil("直接点输入框后键盘弹出", 10_000) { Keyboard.visible() }
            waitSettled(
                "直接点输入框后列表与底栏停稳",
                UI_MS,
                key = { it.visibleBounds.bottom },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).textContains("长对话甲尾行"))
            }
            assertTrue("直接点输入框后键盘保持开启", Keyboard.shown())

            // 4. 按系统返回键收起键盘，再在底端上拉呼出键盘并下拉跟手收起
            Device.back()
            waitUntil("按返回键收起键盘", 10_000) { !Keyboard.visible() }
            waitSettled(
                "返回键收起键盘后列表停稳",
                UI_MS,
                key = { it.visibleBounds.bottom },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).textContains("长对话甲尾行"))
            }
            Device.sh(
                "input swipe ${w / 2} ${(h * 0.65).toInt()} ${w / 2} ${(h * 0.25).toInt()} 380",
            )
            waitUntil("返回键收键盘后再次底端上拉应重新弹出", 10_000) { Keyboard.visible() }
            waitSettled(
                "上拉呼出键盘后列表停稳",
                UI_MS,
                key = { it.visibleBounds.bottom },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).textContains("长对话甲尾行"))
            }
            assertTrue("二次上拉松手后键盘应稳定开启", Keyboard.shown())
            Device.sh(
                "input swipe ${w / 2} ${(h * 0.22).toInt()} ${w / 2} ${(h * 0.56).toInt()} 400",
            )
            waitUntil("下拉跟手收起键盘", 10_000) { !Keyboard.visible() }

            // 5. 发起流式回复并在出字前滚离底部，验证 ↓ 回到底部按钮与未读角标位置（保持活跃以便驻留抽屉供切回验收）
            Zeta.send("stream-badge")
            Device.sh(
                "input swipe ${w / 2} ${(h * 0.35).toInt()} ${w / 2} ${(h * 0.78).toInt()} 280",
            )
            waitFor("滚离底部出现回到底部按钮", UI_MS) { Device.ui.findObject(backToBottom()) }
            FakeAgy.mark("scrolled-up")
            waitUntil("流式回复在离底态挂出未读角标 1", TURN_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("1"))
            }
            waitFor("点带未读角标的回到底部按钮", UI_MS) { Device.ui.findObject(backToBottom()) }.tap("回到底部")
            waitUntil("回到最底端显示未读流式回复且隐藏回底钮", UI_MS) {
                !Device.ui.hasObject(backToBottom()) &&
                    Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("未读流式回复"))
            }

            // 6. 新开后台对话乙使其在抽屉顶部显示「后台运行」，再从抽屉切回长对话甲验证首帧锚底、顶栏零透字与抽屉收起无跳位
            waitFor("顶栏侧栏按钮", UI_MS) {
                    Device.ui.findObject(
                        By.displayId(0).pkg(Zeta.PKG).desc(Pattern.compile("对话列表|打开侧栏|历史对话")),
                    )
                }
                .tap("侧栏按钮")
            waitSettled(
                "抽屉滑稳准备新开对话",
                UI_MS,
                key = { it.visibleBounds.centerX() },
                accept = { it > w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).desc("新对话"))
            }
            waitFor("抽屉新对话按钮", UI_MS) {
                    Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).desc("新对话"))
                }
                .tap("新对话")
            waitUntil("切到空白新对话", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text("开始新对话"))
            }
            // 空白新对话页（EmptyState）同样支持底端上拉呼出与下拉跟手收起软键盘
            waitUntil("空白页上拉前键盘收起", 5_000) { !Keyboard.visible() }
            Device.sh(
                "input swipe ${w / 2} ${(h * 0.65).toInt()} ${w / 2} ${(h * 0.25).toInt()} 380",
            )
            waitUntil("空白新对话页底端上拉呼出软键盘", 10_000) { Keyboard.visible() }
            assertTrue("空白页上拉松手后键盘应保持开启", Keyboard.shown())
            Device.sh(
                "input swipe ${w / 2} ${(h * 0.22).toInt()} ${w / 2} ${(h * 0.56).toInt()} 400",
            )
            waitUntil("空白新对话页下拉跟手收起软键盘", 10_000) { !Keyboard.visible() }
            Zeta.send("conv-two")
            waitUntil("后台对话乙开始输出", TURN_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("后台对话乙运行中"))
            }
            waitFor("再次打开侧栏抽屉", UI_MS) {
                    Device.ui.findObject(
                        By.displayId(0).pkg(Zeta.PKG).desc(Pattern.compile("对话列表|打开侧栏|历史对话")),
                    )
                }
                .tap("侧栏按钮")
            waitSettled(
                "抽屉滑稳且顶部显示后台运行入口",
                UI_MS,
                key = { it.visibleBounds.left },
                accept = { it >= 0 && it < w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).textContains("后台运行"))
            }
            waitFor("打开后台运行面板", UI_MS) {
                    Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).textContains("后台运行"))
                }
                .tap("后台运行")
            waitSettled(
                "后台运行页展示长对话甲",
                UI_MS,
                key = { it.visibleBounds.left },
                accept = { it >= 0 && it < w / 2 },
            ) {
                Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).text("长对话甲"))
            }
            waitFor("点击切回长对话甲", UI_MS) {
                    Device.ui.findObject(By.displayId(0).pkg(Zeta.PKG).text("长对话甲"))
                }
                .tap("长对话甲")
            waitUntil("切回长对话甲直接落底显示尾行", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("未读流式回复"))
            }
            FakeAgy.mark("finish-conv1")
            FakeAgy.mark("finish-conv2")
            log1.awaitResult(2, TURN_MS)
            waitUntil("长对话甲收尾完成", TURN_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("长对话甲全部结束"))
            }
        } finally {
            FakeAgy.mark("scrolled-up")
            FakeAgy.mark("finish-conv1")
            FakeAgy.mark("finish-conv2")
        }
    }

    @Test
    fun swarmDockKeyboardAutoCollapseAlignAndManualExpand() {
        val longBody = buildString {
            appendLine("蜂群与底栏布局端到端回归：验证停靠栏展开、键盘自动收起、多行输入对齐与反向收键盘展开。")
            for (i in 1..10) {
                appendLine()
                appendLine("### 回归核对段 $i")
                appendLine("保持真实软键盘、停靠栏、回到底部按钮与多行输入框在紧凑有界视口下互不叠压且操作完整。")
            }
            appendLine()
            appendLine("蜂群回归尾行：就绪。")
        }
            .trim()
        FakeAgy.play(
            turn(
                "蜂群底栏布局回归",
                Step.text("蜂群初始化中。\n", chunk = 40, delayMs = 4),
                Step.wait("swarm-ready"),
                Step.tool(
                    name = "swarm",
                    title = "swarm",
                    kind = "other",
                    rawInput = mapOf("action" to "status"),
                    outputText = """{"status":"ok"}""",
                ),
                Step.text(longBody, chunk = 120, delayMs = 4),
            ),
        )
        val log = FakeLog()
        val w = Device.ui.displayWidth
        val h = Device.ui.displayHeight
        val density = Device.instrumentation.targetContext.resources.displayMetrics.density
        var brainDir: String? = null
        try {
            Zeta.send("e2e-swarm-dock")
            val initFrame = log.awaitLine("session_init", TURN_MS)
            val sessionId =
                initFrame.optString("session_id").ifEmpty {
                    initFrame.optJSONObject("payload")?.optString("session_id").orEmpty()
                }
            assertTrue(
                "假 AGY 的 session_init 应包含有效 session_id（实际：$initFrame）",
                sessionId.isNotBlank(),
            )
            brainDir = "${RemoteHost.home}/.gemini/antigravity-cli/brain/$sessionId"
            writeSwarmFixture(sessionId, brainDir)
            FakeAgy.mark("swarm-ready")
            log.awaitResult(1, TURN_MS)
            waitUntil("蜂群回归尾行落屏", UI_MS) {
                Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).textContains("蜂群回归尾行"))
            }

            // 1. 展开活跃蜂群停靠栏，核对成员行与底部入口可见
            waitFor("活跃蜂群停靠栏折叠态出现", UI_MS) {
                    Device.ui.findObject(swarmDockCollapsed())
                }
                .tap("展开蜂群停靠栏")
            waitSwarmDockExpanded("蜂群停靠栏展开后成员行与底部入口可见")
            waitSettled("展开态停靠栏底部入口停稳", UI_MS, key = { it.visibleBounds.top }) {
                Device.ui.findObject(swarmOpenBoard())
            }

            // 2. 在展开态停靠栏下滚离底部，核对回底按钮 ↓ 底边不叠压停靠栏顶边
            Device.sh(
                "input swipe ${w / 2} ${(h * 0.18).toInt()} ${w / 2} ${(h * 0.48).toInt()} 300",
            )
            val (expandedBackVisualBottom, expandedBackTouchBottom) =
                readBackToBottomPair("展开态滚离底部后回底按钮停稳")
            val expandedDockPanelTop =
                readRetrying("展开态停靠栏标题行") {
                        val title =
                            Device.ui.findObject(swarmDockExpandedTitle())
                                ?: return@readRetrying null
                        val header =
                            generateSequence(title) { it.parent }.firstOrNull { it.isClickable }
                        header?.parent?.visibleBounds
                            ?: title.parent?.parent?.visibleBounds
                            ?: title.visibleBounds
                    }
                    .top
            assertTrue(
                "回底按钮底边 (visual=$expandedBackVisualBottom, touch=$expandedBackTouchBottom) 不应叠压展开态停靠栏顶边 ($expandedDockPanelTop)",
                expandedBackVisualBottom <= expandedDockPanelTop &&
                    expandedBackTouchBottom <= expandedDockPanelTop,
            )

            // 3. 聚焦输入框呼出真实软键盘：停靠栏自动收起为单行（成员行与底部入口消失）
            Zeta.composer().tap("聚焦输入框呼出软键盘")
            waitUntil("聚焦输入框后系统软键盘弹出", 10_000) { Keyboard.visible() }
            assertTrue("软键盘应保持开启", Keyboard.shown())
            waitUntil("键盘开启后蜂群停靠栏自动收起为单行", UI_MS) {
                !Device.ui.hasObject(swarmOpenBoard()) &&
                    !Device.ui.hasObject(swarmMemberAlpha()) &&
                    Device.ui.hasObject(swarmDockCollapsed())
            }

            // 4. 连续输入 6 行文本触发全屏展开钮 ⤢，硬断言底栏发送键、水平中轴对齐与零重叠
            Device.sh(
                "input text '111111' && input keyevent 66 && input text '222222' && input keyevent 66 && input text '333333' && input keyevent 66 && input text '444444' && input keyevent 66 && input text '555555' && input keyevent 66 && input text '666666'",
            )
            val expandBounds =
                waitSettled("多行输入后全屏编辑钮 ⤢ 停稳", UI_MS, key = { it.visibleBounds }) {
                        Device.ui.findObject(expandEditor())
                    }
                    .visibleBounds
            val sendBounds = sendButtonBounds("底栏发送键 ↑")
            val attachBounds = attachButtonBounds("底栏添加附件键 +")
            val (collapsedDockVisualBounds, collapsedDockTouchBounds) =
                readRetrying("单行蜂群停靠栏") {
                    val obj = Device.ui.findObject(swarmDockCollapsed()) ?: return@readRetrying null
                    val visual = obj.visibleBounds
                    visual to (obj.parent?.visibleBounds ?: visual)
                }

            val minSendHeightPx = (30f * density).toInt()
            assertTrue(
                "发送键 ↑ 高度 (${sendBounds.height()}px) 应 >= 30dp (${minSendHeightPx}px) 且位于屏幕内 ($sendBounds)",
                sendBounds.height() >= minSendHeightPx &&
                    sendBounds.top >= 0 &&
                    sendBounds.bottom <= h,
            )
            val heightDiff = abs(sendBounds.height() - attachBounds.height())
            assertTrue(
                "发送键 ↑ 高度 (${sendBounds.height()}px) 应与添加附件键 + (${attachBounds.height()}px) 等高（实际差 ${heightDiff}px）",
                heightDiff <= 2,
            )
            val dx = abs(expandBounds.centerX() - sendBounds.centerX())
            val maxAlignDxPx = (3f * density).toInt().coerceAtLeast(6)
            assertTrue(
                "全屏编辑钮 ⤢ (cx=${expandBounds.centerX()}) 应与发送键 ↑ (cx=${sendBounds.centerX()}) 水平中轴对齐（实际差 ${dx}px，上限 ${maxAlignDxPx}px）",
                dx <= maxAlignDxPx,
            )
            readOptionalBackToBottomPair()?.let { (kbBackVisualBottom, kbBackTouchBottom) ->
                assertTrue(
                    "键盘多行态下回底按钮 (visual=$kbBackVisualBottom, touch=$kbBackTouchBottom) 不应叠压停靠栏 (visualTop=${collapsedDockVisualBounds.top}, touchTop=${collapsedDockTouchBounds.top})",
                    kbBackVisualBottom <= collapsedDockTouchBounds.top &&
                        kbBackTouchBottom <= collapsedDockVisualBounds.top,
                )
            }
            assertTrue(
                "单行停靠栏底边 (${collapsedDockTouchBounds.bottom}) 不应叠压输入框全屏编辑钮顶边 (${expandBounds.top})",
                collapsedDockTouchBounds.bottom <= expandBounds.top,
            )

            // 5. 键盘开启期间主动点击停靠栏展开：真实软键盘自动收起，停靠栏完整展开显示
            assertTrue("点击停靠栏展开前软键盘仍应可见", Keyboard.visible())
            waitFor("键盘开启期点击单行蜂群停靠栏", UI_MS) {
                    Device.ui.findObject(swarmDockCollapsed())
                }
                .tap("键盘开启期展开蜂群停靠栏")
            waitUntil("点击展开停靠栏后软键盘自动收起", 10_000) { !Keyboard.visible() }
            assertFalse("点击展开停靠栏后软键盘应真实收起", Keyboard.shown())
            waitSwarmDockExpanded("停靠栏完整展开显示成员行与底部入口")
            val finalSendBounds = sendButtonBounds("停靠栏展开后底栏发送键 ↑ 仍完整")
            assertTrue(
                "停靠栏展开后发送键高度 (${finalSendBounds.height()}px) 不应缩水",
                finalSendBounds.height() >= minSendHeightPx && finalSendBounds.bottom <= h,
            )

            // 清空草稿收尾
            Zeta.composer().text = ""
        } finally {
            ignoreError { FakeAgy.mark("swarm-ready") }
            ignoreError {
                if (Keyboard.visible()) {
                    Device.back()
                    within("收尾关闭软键盘", 5_000) { !Keyboard.visible() }
                }
            }
            brainDir?.let { dir -> ignoreError { RemoteHost.run("rm -rf ${Device.q(dir)}") } }
        }
    }

    private inline fun ignoreError(block: () -> Unit) {
        try {
            block()
        } catch (_: Throwable) {}
    }

    private fun waitSwarmDockExpanded(what: String) {
        waitUntil(what, UI_MS) {
            Device.ui.hasObject(swarmDockExpandedTitle()) &&
                Device.ui.hasObject(swarmMemberAlpha()) &&
                Device.ui.hasObject(swarmMemberBeta()) &&
                Device.ui.hasObject(swarmOpenBoard())
        }
    }

    private fun clickableAncestor(obj: UiObject2): UiObject2? {
        var cur: UiObject2? = obj
        while (cur != null && !cur.isClickable) {
            cur = cur.parent
        }
        return cur
    }

    private fun <T> readRetrying(what: String, query: () -> T?): T =
        waitFor(what, UI_MS) {
            try {
                query()
            } catch (_: StaleObjectException) {
                null
            }
        }

    private fun readBackToBottomPair(what: String): Pair<Int, Int> {
        val settled =
            waitSettled(what, UI_MS, key = { it.visibleBounds.bottom }) {
                Device.ui.findObject(backToBottom())
            }
        val settledTouch = settled.visibleBounds.bottom
        return try {
            val visual = settled.parent?.visibleBounds?.bottom ?: settledTouch
            visual to settledTouch
        } catch (_: StaleObjectException) {
            readRetrying(what) {
                val fresh = Device.ui.findObject(backToBottom()) ?: return@readRetrying null
                val touch = fresh.visibleBounds.bottom
                (fresh.parent?.visibleBounds?.bottom ?: touch) to touch
            }
        }
    }

    private fun readOptionalBackToBottomPair(): Pair<Int, Int>? {
        repeat(3) {
            try {
                val btn = Device.ui.findObject(backToBottom()) ?: return null
                val touch = btn.visibleBounds.bottom
                val visual = btn.parent?.visibleBounds?.bottom ?: touch
                return visual to touch
            } catch (_: StaleObjectException) {}
        }
        return null
    }

    private fun attachButtonBounds(what: String): Rect =
        readRetrying(what) {
            val obj = Device.ui.findObject(attachButton()) ?: return@readRetrying null
            val objBounds = obj.visibleBounds
            val visualBounds = obj.parent?.visibleBounds
            if (visualBounds != null && objBounds.contains(visualBounds)) {
                visualBounds
            } else {
                objBounds
            }
        }

    private fun sendButtonBounds(what: String): Rect =
        readRetrying(what) {
            val sendObj = Device.ui.findObject(sendButton()) ?: return@readRetrying null
            val host = clickableAncestor(sendObj) ?: return@readRetrying null
            val iconBounds = sendObj.visibleBounds
            val visualButton =
                host.children.firstOrNull {
                    it.className == "android.widget.Button" && it.visibleBounds.contains(iconBounds)
                }
            (visualButton ?: host).visibleBounds
        }

    private companion object {
        const val GESTURAL_NAVBAR = "com.android.internal.systemui.navbar.gestural"
        const val SWARM_TITLE = "底栏布局协同验证"
        const val TURN_MS = 20_000L
        const val UI_MS = 10_000L
    }
}
