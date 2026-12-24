package com.dzshzx.zeta.phone

import android.content.ClipData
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
        var passwordFlag: Boolean = false,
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

        override fun isPassword(): Boolean = passwordFlag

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
        val mainInjector =
            FakeDisplayInputInjector(
                onKey = { _, keyCode ->
                    if (keyCode == 4) {
                        node.visible = true
                    }
                },
            )
        val keys = mainInjector.keys
        val observer =
            FakeScreenObserver(
                imeOpen = true,
                coverProvider = { _, _, _, _ -> Cover.Keyboard },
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
        val mainInjector =
            FakeDisplayInputInjector(
                onKey = { _, keyCode ->
                    if (keyCode == 4) {
                        coverState = null
                        node.bounds = Rect(400, 2200, 680, 2320)
                    }
                },
            )
        val taps = mainInjector.taps
        val keys = mainInjector.keys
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
        val mainInjector = FakeDisplayInputInjector()
        val keys = mainInjector.keys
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

    @Test
    fun targetDoesNotPressBackWhenNotCoveredByKeyboardOrWhenBackFails() {
        val node = FakeNode(visible = false)
        val whole = Box(0, 0, 1080, 2400)
        val raw =
            RawControl(
                kind = "Button",
                bounds = Box(400, 300, 680, 420),
                text = "提交",
                viewId = "com.example:id/submit_btn",
                clickable = true,
                node = node,
            )
        val identity = ControlIdentity.of(raw, windowId = 10, screen = whole)
        val mainInjector = FakeDisplayInputInjector()
        val observer =
            FakeScreenObserver(
                imeOpen = true,
                coverProvider = { _, _, _, _ -> null },
                snapshotProvider = { _, _, _ ->
                    ScreenSnapshot(
                        found =
                            listOf(
                                PhoneTools.Seen(
                                    node = node,
                                    centerX = 540,
                                    centerY = 360,
                                    label = "提交",
                                    password = false,
                                    identity = identity,
                                ),
                            ),
                        lines = listOf("[0] Button \"提交\" id=submit_btn 可点"),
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
        assertTrue(
            "cover==null（如滚出视口）时绝不得盲按 back：${mainInjector.keys}",
            mainInjector.keys.isEmpty(),
        )
    }

    @Test
    fun typeTextBlocksClipboardPasteForPasswordAndEmitsSecretMarkOnBlindPasswordInput() {
        val pwdNode =
            FakeNode(
                resId = "com.example:id/pwd",
                cls = "android.widget.EditText",
                clickableFlag = true,
                editableFlag = true,
                passwordFlag = true,
                onSetText = { false },
            )
        val observer =
            FakeScreenObserver(
                imeOpen = true,
                passwordTyping = true,
                clipboardWriteResult = true,
                rootsProvider = { _, _, _ -> listOf(pwdNode) },
                snapshotProvider = { _, _, _ ->
                    ScreenSnapshot(
                        found = listOf(PhoneTools.Seen(pwdNode, 540, 500, "密码", password = true)),
                        lines = listOf("[0] EditText 密码框 可输入"),
                        imeShown = true,
                    )
                },
            )
        val mainInjector = FakeDisplayInputInjector()
        val phone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                observer = observer,
                mainInput = mainInjector,
            )
        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        phone.onReply("m1")

        // 1. 密码框 ACTION_SET_TEXT 失败且含非 ASCII：走敏感剪贴板粘贴回退、附带 SECRET_TYPED_MARK 且粘贴后清空剪贴板
        val nonAsciiPwd =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("node", 0)
                        put("text", "密口令123")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(nonAsciiPwd), toolIsError(nonAsciiPwd))
        assertTrue(
            "密码框粘贴回退后仍应输出 SECRET_TYPED_MARK：${toolTextOf(nonAsciiPwd)}",
            SECRET_TYPED_MARK in toolTextOf(nonAsciiPwd),
        )
        assertEquals(
            "密码粘贴必须先以 sensitive=true 写入、再在粘贴后清空剪贴板",
            listOf("密口令123" to true, "" to false),
            observer.clipboardWriteRecords.toList(),
        )
        assertTrue("应派发 KEYCODE_PASTE (279)", 279 in mainInjector.keys)

        // 2. 无节点盲输退路且 typingPassword=true：ASCII 输入应附带 SECRET_TYPED_MARK
        val blindObserver =
            FakeScreenObserver(
                imeOpen = true,
                passwordTyping = true,
                clipboardWriteResult = true,
                rootsProvider = { _, _, _ -> emptyList() },
                snapshotProvider = { _, _, _ ->
                    ScreenSnapshot(emptyList(), emptyList(), imeShown = true)
                },
            )
        val blindShell = RecordingShell()
        val blindPhone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                shell = blindShell,
                observer = blindObserver,
                mainInput = FakeDisplayInputInjector(),
            )
        val asciiBlind =
            blindPhone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "Sec123")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(asciiBlind), toolIsError(asciiBlind))
        assertTrue(
            "无节点密码框盲输也必须输出 SECRET_TYPED_MARK：${toolTextOf(asciiBlind)}",
            toolTextOf(asciiBlind).contains(SECRET_TYPED_MARK),
        )

        // 3. 普通非密码输入框剪贴板写入失败时应直接报告剪贴板失败而非误报仅支持英文
        val failClipObserver =
            FakeScreenObserver(
                imeOpen = true,
                passwordTyping = false,
                clipboardWriteResult = false,
                rootsProvider = { _, _, _ -> emptyList() },
            )
        val failClipPhone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                observer = failClipObserver,
                mainInput = FakeDisplayInputInjector(),
            )
        val clipFail =
            failClipPhone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "中文搜索")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(clipFail))
        assertTrue(
            "剪贴板写入失败应直报真实原因：${toolTextOf(clipFail)}",
            toolTextOf(clipFail).contains("写入剪贴板失败"),
        )

        // 4. 锁屏主屏上粘贴回退应提前报错，不写剪贴板也不派发 KEYCODE_PASTE
        val lockedObserver =
            FakeScreenObserver(
                mainLocked = true,
                imeOpen = true,
                passwordTyping = false,
                clipboardWriteResult = true,
                rootsProvider = { _, _, _ -> emptyList() },
            )
        val lockedInjector = FakeDisplayInputInjector()
        val lockedPhone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                observer = lockedObserver,
                mainInput = lockedInjector,
            )
        val lockedPaste =
            lockedPhone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "中文锁屏粘贴")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(lockedPaste))
        assertTrue(
            "锁屏主屏粘贴应明确说明系统禁止读剪贴板：${toolTextOf(lockedPaste)}",
            toolTextOf(lockedPaste).contains("锁着屏"),
        )
        assertTrue(lockedObserver.clipboardWrites.isEmpty())
        assertTrue(lockedInjector.keys.isEmpty())

        // 5. PrivilegedActions.writeClipboardViaService 仅在 sensitive=true 时打 EXTRA_IS_SENSITIVE
        var lastClip: ClipData? = null
        val fakeClipboard =
            object {
                @Suppress("unused")
                fun setPrimaryClip(clip: ClipData?, callingPkg: String?, userId: Int) {
                    lastClip = clip
                }

                @Suppress("unused")
                fun clearPrimaryClip(callingPkg: String?, userId: Int) {
                    lastClip = null
                }
            }
        PrivilegedActions.writeClipboardViaService(
            fakeClipboard,
            PrivilegedActions.SHELL_UID,
            "normal",
            sensitive = false,
        )
        val normalExtras = lastClip!!.description.extras!!
        assertTrue(
            normalExtras.getBoolean("com.android.systemui.SUPPRESS_CLIPBOARD_OVERLAY", false),
        )
        assertFalse(normalExtras.getBoolean(PrivilegedActions.EXTRA_IS_SENSITIVE, false))

        PrivilegedActions.writeClipboardViaService(
            fakeClipboard,
            PrivilegedActions.SHELL_UID,
            "secret-pwd",
            sensitive = true,
        )
        val secretExtras = lastClip!!.description.extras!!
        assertTrue(
            secretExtras.getBoolean("com.android.systemui.SUPPRESS_CLIPBOARD_OVERLAY", false),
        )
        assertTrue(secretExtras.getBoolean(PrivilegedActions.EXTRA_IS_SENSITIVE, false))
    }

    @Test
    fun passwordPasteInterruptClearsClipboardWithCleanInterruptFlagAndDeviceLockedBlocksBackgroundAndFailuresKeepSecretMark() {
        // 1. 生产 sleep（Thread.sleep）遇 Thread.interrupt() 抛 InterruptedException 时仍清空剪贴板，且清空期间中断位已暂清
        val interruptedDuringSleepClearStates = mutableListOf<Boolean>()
        val sleepIntObserver =
            FakeScreenObserver(
                imeOpen = true,
                passwordTyping = true,
                clipboardWriteResult = true,
                rootsProvider = { _, _, _ -> emptyList() },
                onWriteClipboard = { text, _ ->
                    if (text.isEmpty()) {
                        interruptedDuringSleepClearStates += Thread.currentThread().isInterrupted
                    }
                },
            )
        val interruptingKeyInjector =
            object : DisplayInputInjector by NoopInputInjector {
                override fun injectKey(displayId: Int, keyCode: Int): InjectOutcome {
                    // 模拟刚派发完 KEYCODE_PASTE 后请求被取消（触发即将执行的 Thread.sleep 抛 InterruptedException）
                    Thread.currentThread().interrupt()
                    return InjectOutcome.INJECTED
                }
            }
        val sleepIntPhone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                observer = sleepIntObserver,
                mainInput = interruptingKeyInjector,
                sleep = { ms -> Thread.sleep(ms) },
            )
        val sleepIntReply =
            try {
                sleepIntPhone.handle(
                    mcpToolCall(
                        "type_text",
                        buildJsonObject {
                            put("text", "中断密码123")
                            put("observe_mode", "none")
                        },
                    ),
                )
            } finally {
                Thread.interrupted()
            }
        assertTrue("Thread.sleep 中断后应报取消/异常错误", toolIsError(sleepIntReply))
        assertEquals(
            "Thread.sleep 抛 InterruptedException 时仍必须清空密码剪贴板",
            listOf("中断密码123" to true, "" to false),
            sleepIntObserver.clipboardWriteRecords.toList(),
        )
        assertEquals(
            "清空剪贴板期间当前线程中断位应已暂清，避免 PrivilegedDaemonClient/RootExec 自杀式失败",
            listOf(false),
            interruptedDuringSleepClearStates,
        )

        // 2. sendKeyEvent 期间中断（pasted=false 且线程中断位保持 true）时仍须暂清中断位完成清空并恢复中断位
        val interruptedDuringUncertainClearStates = mutableListOf<Boolean>()
        val uncertainIntObserver =
            FakeScreenObserver(
                imeOpen = true,
                passwordTyping = true,
                clipboardWriteResult = true,
                rootsProvider = { _, _, _ -> emptyList() },
                onWriteClipboard = { text, _ ->
                    if (text.isEmpty()) {
                        interruptedDuringUncertainClearStates +=
                            Thread.currentThread().isInterrupted
                    }
                },
            )
        val uncertainKeyInjector =
            object : DisplayInputInjector by NoopInputInjector {
                override fun injectKey(displayId: Int, keyCode: Int): InjectOutcome {
                    Thread.currentThread().interrupt()
                    return InjectOutcome.UNCERTAIN
                }
            }
        val uncertainPhone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                observer = uncertainIntObserver,
                mainInput = uncertainKeyInjector,
            )
        var interruptedRestored = false
        val uncertainErr =
            try {
                uncertainPhone.typeText(
                    PhoneTools.Screen(1080, 2400),
                    buildJsonObject { put("text", "不确定密码456") },
                    mutableListOf(),
                )
            } finally {
                interruptedRestored = Thread.interrupted()
            }
        assertTrue("密码框粘贴失败应返回错误", uncertainErr != null)
        assertTrue(
            "密码框粘贴失败返回也必须携带 SECRET_TYPED_MARK：$uncertainErr",
            SECRET_TYPED_MARK in uncertainErr.orEmpty(),
        )
        assertEquals(
            listOf("不确定密码456" to true, "" to false),
            uncertainIntObserver.clipboardWriteRecords.toList(),
        )
        assertEquals(listOf(false), interruptedDuringUncertainClearStates)
        assertTrue("清空剪贴板后必须恢复线程中断位", interruptedRestored)

        // 3. 凭证锁屏（deviceLocked=true）期间后台虚拟屏粘贴回退也应提前报错，不写剪贴板也不派发粘贴键
        val bgDisplay = FakeAgentDisplay(displayId = 9).apply { injectResult = true }
        val bgLockedObserver =
            FakeScreenObserver(
                mainLocked = false,
                deviceLockedState = true,
                imeOpen = true,
                passwordTyping = false,
                clipboardWriteResult = true,
                rootsProvider = { _, _, _ -> emptyList() },
            )
        val bgPhone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                observer = bgLockedObserver,
                createDisplay = { bgDisplay },
            )
        bgPhone.handle(mcpToolCall("screen", buildJsonObject { put("display", "background") }))
        val bgLockedPaste =
            bgPhone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "后台锁屏中文")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(bgLockedPaste))
        assertTrue(
            "凭证锁屏时后台虚拟屏粘贴也应报错：${toolTextOf(bgLockedPaste)}",
            toolTextOf(bgLockedPaste).contains("锁着屏"),
        )
        assertTrue(bgLockedObserver.clipboardWrites.isEmpty())
        assertTrue(bgDisplay.injectedEvents.isEmpty())

        // 4. 密码框填完但 submit=true 按回车失败时，错误返回仍须保留 SECRET_TYPED_MARK
        val submitFailNode =
            FakeNode(
                resId = "com.example:id/secret_input",
                cls = "android.widget.EditText",
                clickableFlag = true,
                editableFlag = true,
                passwordFlag = true,
                onSetText = { true },
            )
        val submitFailObserver =
            FakeScreenObserver(
                imeOpen = true,
                passwordTyping = true,
                rootsProvider = { _, _, _ -> listOf(submitFailNode) },
                snapshotProvider = { _, _, _ ->
                    ScreenSnapshot(
                        found =
                            listOf(
                                PhoneTools.Seen(
                                    submitFailNode,
                                    540,
                                    500,
                                    "口令",
                                    password = true,
                                ),
                            ),
                        lines = listOf("[0] EditText 密码框 可输入"),
                        imeShown = true,
                    )
                },
            )
        val submitFailInjector =
            object : DisplayInputInjector by NoopInputInjector {
                override fun injectKey(displayId: Int, keyCode: Int): InjectOutcome =
                    InjectOutcome.UNCERTAIN
            }
        val submitFailPhone =
            testPhoneTools(
                context = ApplicationProvider.getApplicationContext<Context>(),
                observer = submitFailObserver,
                mainInput = submitFailInjector,
            )
        submitFailPhone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        val submitFailReply =
            submitFailPhone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("node", 0)
                        put("text", "Pass789")
                        put("submit", true)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(submitFailReply))
        assertTrue(
            "密码框 submit 回车失败也必须附带 SECRET_TYPED_MARK：${toolTextOf(submitFailReply)}",
            SECRET_TYPED_MARK in toolTextOf(submitFailReply),
        )
    }
}
