package com.dzshzx.zeta.phone

import android.content.Context
import android.graphics.Rect
import android.os.Bundle
import android.view.accessibility.AccessibilityNodeInfo
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.CommandResult
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
class PhoneToolsTargetAndInputTest {

    private class FakeNode(
        private val winId: Int = 10,
        private val resId: String = "com.example:id/save_btn",
        private val cls: String = "android.widget.Button",
        var bounds: Rect = Rect(400, 2000, 680, 2120),
        var visible: Boolean = true,
        var clickableFlag: Boolean = true,
        var editableFlag: Boolean = false,
        var nodeText: CharSequence? = "保存",
        var nodeHint: CharSequence? = null,
        var clickReturns: Boolean = true,
        var onRefresh: () -> Boolean = { true },
        var onSetText: (CharSequence?) -> Boolean = { true },
    ) : AccessibilityNodeInfo() {
        override fun getWindowId(): Int = winId

        override fun getViewIdResourceName(): String = resId

        override fun getClassName(): CharSequence = cls

        override fun isVisibleToUser(): Boolean = visible

        override fun isClickable(): Boolean = clickableFlag

        override fun isLongClickable(): Boolean = false

        override fun isEditable(): Boolean = editableFlag

        override fun isScrollable(): Boolean = false

        override fun isCheckable(): Boolean = false

        @Suppress("OVERRIDE_DEPRECATION") override fun isChecked(): Boolean = false

        override fun isSelected(): Boolean = false

        override fun isFocused(): Boolean = editableFlag

        override fun isEnabled(): Boolean = true

        override fun isPassword(): Boolean = false

        override fun getText(): CharSequence? = nodeText

        override fun getContentDescription(): CharSequence? = null

        override fun getHintText(): CharSequence? = nodeHint

        override fun getChildCount(): Int = 0

        @Suppress("OVERRIDE_DEPRECATION")
        override fun getBoundsInScreen(outBounds: Rect) {
            outBounds.set(bounds)
        }

        override fun refresh(): Boolean = onRefresh()

        override fun performAction(action: Int): Boolean =
            if (action == ACTION_CLICK) clickReturns else false

        override fun performAction(action: Int, arguments: Bundle?): Boolean {
            if (action == ACTION_SET_TEXT) {
                return onSetText(arguments?.getCharSequence(ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE))
            }
            return performAction(action)
        }
    }

    @Test
    fun targetDismissesKeyboardWhenNodeRefreshesInvisibleBehindOpenIme() {
        val node = FakeNode(visible = false)
        val whole = Box(0, 0, 1080, 2400)
        val raw =
            RawControl(
                kind = "Button",
                bounds = Box(400, 2000, 680, 2120),
                text = "保存",
                viewId = "com.example:id/save_btn",
                clickable = true,
                node = node,
            )
        val identity = ControlIdentity.of(raw, windowId = 10, screen = whole)
        val keys = ArrayList<Int>()
        val mainInjector =
            object : DisplayInputInjector {
                override fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long) = true

                override fun injectSwipe(
                    displayId: Int,
                    x1: Int,
                    y1: Int,
                    x2: Int,
                    y2: Int,
                    durationMs: Long,
                    pressMs: Long,
                    holdMs: Long,
                ) = true

                override fun injectKey(displayId: Int, keyCode: Int): Boolean {
                    keys += keyCode
                    if (keyCode == 4) {
                        node.visible = true
                    }
                    return true
                }
            }
        val observer =
            FakeScreenObserver(
                imeOpen = true,
                snapshotProvider = { _, _, _ ->
                    ScreenSnapshot(
                        found =
                            listOf(
                                PhoneTools.Seen(
                                    node = node,
                                    centerX = 540,
                                    centerY = 2060,
                                    label = "保存",
                                    password = false,
                                    identity = identity,
                                ),
                            ),
                        lines = listOf("[0] Button \"保存\" id=save_btn 可点"),
                        imeShown = true,
                    )
                },
            )
        val phone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                observer = observer,
                mainInput = mainInjector,
            )
        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        phone.onReply("m1")

        val tapReply =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("node", 0)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(
            "被软键盘遮挡致 isVisibleToUser=false 时应自动收起键盘再点击：${toolTextOf(tapReply)}",
            toolIsError(tapReply),
        )
        assertTrue("应先按 back 收起软键盘：$keys", 4 in keys)
        assertTrue(toolTextOf(tapReply).contains("收起了键盘"))
    }

    @Test
    fun tapClickNodeFallbackChecksKeyboardCoverAndPreservesWindowCoverGuard() {
        val node = FakeNode(visible = true, clickReturns = false)
        val whole = Box(0, 0, 1080, 2400)
        val raw =
            RawControl(
                kind = "Button",
                bounds = Box(400, 2000, 680, 2120),
                text = "保存",
                viewId = "com.example:id/save_btn",
                clickable = true,
                node = node,
            )
        val identity = ControlIdentity.of(raw, windowId = 10, screen = whole)
        var coverState: Cover? = Cover.Keyboard
        val taps = ArrayList<Pair<Int, Int>>()
        val keys = ArrayList<Int>()
        val mainInjector =
            object : DisplayInputInjector {
                override fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long): Boolean {
                    taps += x to y
                    return true
                }

                override fun injectSwipe(
                    displayId: Int,
                    x1: Int,
                    y1: Int,
                    x2: Int,
                    y2: Int,
                    durationMs: Long,
                    pressMs: Long,
                    holdMs: Long,
                ) = true

                override fun injectKey(displayId: Int, keyCode: Int): Boolean {
                    keys += keyCode
                    if (keyCode == 4) {
                        coverState = null
                        node.bounds = Rect(400, 2200, 680, 2320)
                    }
                    return true
                }
            }
        val observer =
            FakeScreenObserver(
                imeOpen = true,
                coverProvider = { _, _, _, _ -> coverState },
                snapshotProvider = { _, _, _ ->
                    ScreenSnapshot(
                        found =
                            listOf(
                                PhoneTools.Seen(
                                    node = node,
                                    centerX = 540,
                                    centerY = 2060,
                                    label = "保存",
                                    password = false,
                                    identity = identity,
                                ),
                            ),
                        lines = listOf("[0] Button \"保存\" id=save_btn 可点"),
                    )
                },
            )
        val phone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                observer = observer,
                mainInput = mainInjector,
            )
        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        phone.onReply("m1")

        // 1. ACTION_CLICK fails under Cover.Keyboard -> MUST dismiss keyboard & tap refreshed
        // bounds (540, 2260)!
        val reply =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("node", 0)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertTrue("ACTION_CLICK 失败降级物理点按前应先按 back 收起键盘：$keys", 4 in keys)
        assertEquals("收起键盘后应点按刷新后的坐标", listOf(540 to 2260), taps)

        // 2. Cover.Window MUST still throw Missing (never touch through modal popup!)
        coverState = Cover.Window
        taps.clear()
        val blockedReply =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("node", 0)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue("Cover.Window 必须拒绝穿透点击", toolIsError(blockedReply))
        assertTrue(taps.isEmpty())
    }

    @Test
    fun setTextRetriesRefreshOnceAfter50msForComposeAsyncRecomposition() {
        var refreshCalls = 0
        val sleeps = ArrayList<Long>()
        lateinit var editNode: FakeNode
        editNode =
            FakeNode(
                resId = "com.example:id/phone_input",
                cls = "android.widget.EditText",
                clickableFlag = true,
                editableFlag = true,
                nodeText = "",
                onSetText = { true },
                onRefresh = {
                    refreshCalls++
                    // 第 1 次 refresh 仍读到旧值（模拟 Compose 异步一帧重组），50ms 后第 2 次 refresh 读到已格式化新值
                    if (refreshCalls >= 2) {
                        editNode.nodeText = "138 0013 8000"
                    }
                    true
                },
            )
        val observer =
            FakeScreenObserver(
                rootsProvider = { _, _, _ -> listOf(editNode) },
                snapshotProvider = { _, _, _ ->
                    ScreenSnapshot(
                        found = listOf(PhoneTools.Seen(editNode, 540, 500, "电话")),
                        lines = listOf("[0] EditText \"电话\" 可输入"),
                    )
                },
            )
        val shell = RecordingShell { CommandResult(0, "", "") }
        val phone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                shell = shell,
                observer = observer,
                sleep = { ms -> sleeps += ms },
            )
        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        phone.onReply("m1")

        val typeReply =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("node", 0)
                        put("text", "13800138000")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(typeReply), toolIsError(typeReply))
        assertTrue("首读滞后时应等待 50ms 并重读一次：sleeps=$sleeps refresh=$refreshCalls", 50L in sleeps)
        assertFalse(
            "格式化回读一致后不应误报填完读回来不一样：${toolTextOf(typeReply)}",
            toolTextOf(typeReply).contains("和要填的不一样"),
        )
    }

    @Test
    fun targetDoesNotPressBackWhenInvisibleNodeIsCoveredByModalWindowEvenIfImeOpen() {
        val node = FakeNode(visible = false)
        val whole = Box(0, 0, 1080, 2400)
        val raw =
            RawControl(
                kind = "Button",
                bounds = Box(400, 2000, 680, 2120),
                text = "保存",
                viewId = "com.example:id/save_btn",
                clickable = true,
                node = node,
            )
        val identity = ControlIdentity.of(raw, windowId = 10, screen = whole)
        val keys = ArrayList<Int>()
        val mainInjector =
            object : DisplayInputInjector {
                override fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long) = true

                override fun injectSwipe(
                    displayId: Int,
                    x1: Int,
                    y1: Int,
                    x2: Int,
                    y2: Int,
                    durationMs: Long,
                    pressMs: Long,
                    holdMs: Long,
                ) = true

                override fun injectKey(displayId: Int, keyCode: Int): Boolean {
                    keys += keyCode
                    return true
                }
            }
        val observer =
            FakeScreenObserver(
                imeOpen = true,
                coverProvider = { _, _, _, _ -> Cover.Window },
                snapshotProvider = { _, _, _ ->
                    ScreenSnapshot(
                        found =
                            listOf(
                                PhoneTools.Seen(
                                    node = node,
                                    centerX = 540,
                                    centerY = 2060,
                                    label = "保存",
                                    password = false,
                                    identity = identity,
                                ),
                            ),
                        lines = listOf("[0] Button \"保存\" id=save_btn 可点"),
                    )
                },
            )
        val phone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                observer = observer,
                mainInput = mainInjector,
            )
        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        phone.onReply("m1")

        val reply =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("node", 0)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(reply))
        assertTrue("被 Cover.Window 弹窗遮挡时绝不能盲按 back 误关弹窗：$keys", keys.isEmpty())
        assertTrue("应精准提示被弹窗遮挡：${toolTextOf(reply)}", toolTextOf(reply).contains("弹出来的窗口盖住了"))
    }

    @Test
    fun setTextDoesNotEmitFalseWarningWhenSecondRefreshDetachesAfterComposeRecomposition() {
        var refreshCalls = 0
        lateinit var editNode: FakeNode
        editNode =
            FakeNode(
                resId = "com.example:id/name_input",
                cls = "android.widget.EditText",
                clickableFlag = true,
                editableFlag = true,
                nodeText = "",
                onSetText = { true },
                onRefresh = {
                    refreshCalls++
                    // 第 1 次 refresh 仍读旧空值，50ms 后 Compose 重组替换节点导致第 2 次 refresh 返回 false
                    refreshCalls == 1
                },
            )
        val observer =
            FakeScreenObserver(
                rootsProvider = { _, _, _ -> listOf(editNode) },
                snapshotProvider = { _, _, _ ->
                    ScreenSnapshot(
                        found = listOf(PhoneTools.Seen(editNode, 540, 500, "姓名")),
                        lines = listOf("[0] EditText \"姓名\" 可输入"),
                    )
                },
            )
        val phone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                observer = observer,
            )
        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        phone.onReply("m1")

        val typeReply =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("node", 0)
                        put("text", "Zeta Bench")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(typeReply), toolIsError(typeReply))
        assertFalse(
            "第 2 次 refresh 脱树后不得拿 50ms 前旧值误报：${toolTextOf(typeReply)}",
            toolTextOf(typeReply).contains("和要填的不一样"),
        )
    }
}
