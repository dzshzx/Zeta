package com.dzshzx.zeta.core

import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.PhoneBridge
import com.dzshzx.zeta.phone.PhoneTools
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class GuiOwnershipStateMachineTest {
    private val convA = GuiOwner.ConversationOwner("conv-a")
    private val convB = GuiOwner.ConversationOwner("conv-b")
    private val bridgeC = GuiOwner.ExternalBridgeOwner("bridge-c")

    @Test
    fun nonGuiToolsNeverAcquireOrOverwriteActiveGuiOwnership() {
        val fsm = GuiOwnershipStateMachine()
        assertEquals(GuiOwnershipState.Idle, fsm.state)

        // 纯文本/信息查询工具绝不能获取 GUI 浮窗所有权
        assertEquals(
            GuiOwnershipState.Idle,
            fsm.dispatch(GuiOwnershipEvent.NonGuiToolCalled(convA, "shell", nowMs = 100L)),
        )
        assertEquals(
            GuiOwnershipState.Idle,
            fsm.dispatch(GuiOwnershipEvent.GuiToolStarted(convA, "device_info", nowMs = 120L)),
        )
        assertEquals(
            GuiOwnershipState.Idle,
            fsm.dispatch(GuiOwnershipEvent.GuiToolStarted(convA, "find_apps", nowMs = 140L)),
        )

        // convA 启动真正的 GUI 工具后获取所有权
        val ownedA =
            fsm.dispatch(
                GuiOwnershipEvent.GuiToolStarted(
                    owner = convA,
                    toolName = "tap",
                    nowMs = 200L,
                    hasAwakeVirtualDisplay = true,
                    hasAnyVirtualDisplay = true,
                ),
            ) as GuiOwnershipState.Owned
        assertEquals(convA, ownedA.owner)
        assertEquals(GuiControlMode.RUNNING, ownedA.mode)

        // convB 与外部桥接持续执行非 GUI 工具，绝不能劫持或刷新 convA 的控制权
        fsm.dispatch(GuiOwnershipEvent.NonGuiToolCalled(convB, "shell", nowMs = 300L))
        fsm.dispatch(GuiOwnershipEvent.GuiToolStarted(convB, "device_info", nowMs = 310L))
        fsm.dispatch(GuiOwnershipEvent.NonGuiToolCalled(bridgeC, "find_apps", nowMs = 320L))

        val afterNonGui = fsm.state as GuiOwnershipState.Owned
        assertEquals(convA, afterNonGui.owner)
        assertEquals(200L, afterNonGui.lastGuiActivityAtMs)
    }

    @Test
    fun strictPriorityOrderingUserControllingOverPausedOverRunning() {
        val fsm = GuiOwnershipStateMachine()
        fsm.dispatch(GuiOwnershipEvent.GuiToolStarted(convA, "tap", nowMs = 100L))
        fsm.dispatch(GuiOwnershipEvent.ModeChanged(convA, GuiControlMode.PAUSED, nowMs = 150L))

        // convB 即使在更晚的时刻活跃运行 GUI 工具，也不能抢占已暂停的 convA
        fsm.dispatch(GuiOwnershipEvent.GuiToolStarted(convB, "swipe", nowMs = 500L))
        var owned = fsm.state as GuiOwnershipState.Owned
        assertEquals(convA, owned.owner)
        assertEquals(GuiControlMode.PAUSED, owned.mode)

        // 外部桥接进入 USER_CONTROLLING，优先级高于 PAUSED，合法接管焦点
        fsm.dispatch(GuiOwnershipEvent.GuiToolStarted(bridgeC, "tap", nowMs = 600L))
        fsm.dispatch(
            GuiOwnershipEvent.ModeChanged(bridgeC, GuiControlMode.USER_CONTROLLING, nowMs = 620L),
        )
        owned = fsm.state as GuiOwnershipState.Owned
        assertEquals(bridgeC, owned.owner)
        assertEquals(GuiControlMode.USER_CONTROLLING, owned.mode)

        // bridgeC 释放 GUI 后，顺位回落到 PAUSED 的 convA，而不是 RUNNING 的 convB
        fsm.dispatch(GuiOwnershipEvent.GuiReleased(bridgeC, nowMs = 700L))
        owned = fsm.state as GuiOwnershipState.Owned
        assertEquals(convA, owned.owner)
        assertEquals(GuiControlMode.PAUSED, owned.mode)

        // convA 通过 release_gui 释放后，顺位回落到 RUNNING 的 convB
        fsm.dispatch(GuiOwnershipEvent.GuiToolStarted(convA, "release_gui", nowMs = 750L))
        owned = fsm.state as GuiOwnershipState.Owned
        assertEquals(convB, owned.owner)
        assertEquals(GuiControlMode.RUNNING, owned.mode)

        // convB 也释放后回到 Idle
        fsm.dispatch(GuiOwnershipEvent.GuiReleased(convB, nowMs = 800L))
        assertEquals(GuiOwnershipState.Idle, fsm.state)
    }

    @Test
    fun finishingLingerDoesNotShadowHeldOwner() {
        val fsm = GuiOwnershipStateMachine()
        fsm.dispatch(GuiOwnershipEvent.GuiToolStarted(convA, "tap", nowMs = 100L))
        fsm.dispatch(GuiOwnershipEvent.ModeChanged(convA, GuiControlMode.PAUSED, nowMs = 120L))

        // convB 正常结束进入收尾停留，但 convA 处于 PAUSED，convA 必须继续掌握浮窗
        fsm.dispatch(GuiOwnershipEvent.GuiToolStarted(convB, "tap", nowMs = 200L))
        fsm.dispatch(GuiOwnershipEvent.TurnEnding(convB, "已完成", nowMs = 250L))
        val stillA = fsm.state as GuiOwnershipState.Owned
        assertEquals(convA, stillA.owner)

        // convA 自身结束才进入 FinishingLinger，并在过期后归于 Idle
        fsm.dispatch(GuiOwnershipEvent.TurnEnding(convA, "整理完成", nowMs = 300L))
        val linger = fsm.state as GuiOwnershipState.FinishingLinger
        assertEquals(convA, linger.owner)
        assertFalse(linger.settled)

        fsm.dispatch(GuiOwnershipEvent.TurnSettled(convA))
        assertTrue((fsm.state as GuiOwnershipState.FinishingLinger).settled)

        fsm.dispatch(GuiOwnershipEvent.LingerExpired(convA))
        assertEquals(GuiOwnershipState.Idle, fsm.state)
    }

    @Test
    fun phoneCallKindClassifiesGuiReleaseAndNonGuiAccurately() {
        assertEquals(PhoneCallKind.GUI_ENGAGING, PhoneCallKind.classify("tap"))
        assertEquals(PhoneCallKind.GUI_ENGAGING, PhoneCallKind.classify("screen"))
        assertEquals(PhoneCallKind.GUI_ENGAGING, PhoneCallKind.classify("open_app"))
        assertEquals(PhoneCallKind.RELEASE_GUI, PhoneCallKind.classify("release_gui"))
        assertEquals(PhoneCallKind.NON_GUI, PhoneCallKind.classify("shell"))
        assertEquals(PhoneCallKind.NON_GUI, PhoneCallKind.classify("device_info"))
        assertEquals(PhoneCallKind.NON_GUI, PhoneCallKind.classify("find_apps"))
        assertEquals(PhoneCallKind.NON_GUI, PhoneCallKind.classify(null))
        assertTrue(PhoneTools.isGuiEngagingTool("tap"))
        assertFalse(PhoneTools.isGuiEngagingTool("shell"))
        assertFalse(PhoneTools.isGuiEngagingTool("release_gui"))
    }

    @Test
    fun phoneBridgeServeWithKindTagsGuiReleaseAndNonGuiCalls() {
        fun runCall(payload: String): Pair<String, List<Pair<Boolean, PhoneCallKind>>> {
            val seen = mutableListOf<Pair<Boolean, PhoneCallKind>>()
            val out = ByteArrayOutputStream()
            PhoneBridge.serveWithKind(
                input = ByteArrayInputStream("$payload\n".toByteArray()),
                output = out,
                inFlight = AtomicInteger(),
                onCall = { started, kind -> synchronized(seen) { seen += started to kind } },
            ) {
                buildJsonObject {
                    put("jsonrpc", "2.0")
                    put("id", 1)
                    put("result", buildJsonObject {})
                }
            }
            return out.toString() to seen
        }

        val (guiOut, guiSeen) =
            runCall("""{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tap"}}""")
        assertTrue(guiOut.contains("\"result\""))
        assertEquals(
            listOf(true to PhoneCallKind.GUI_ENGAGING, false to PhoneCallKind.GUI_ENGAGING),
            guiSeen,
        )

        val (_, nonGuiSeen) =
            runCall("""{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"shell"}}""")
        assertEquals(
            listOf(true to PhoneCallKind.NON_GUI, false to PhoneCallKind.NON_GUI),
            nonGuiSeen,
        )

        val (_, releaseSeen) =
            runCall(
                """{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"release_gui"}}""",
            )
        assertEquals(
            listOf(true to PhoneCallKind.RELEASE_GUI, false to PhoneCallKind.RELEASE_GUI),
            releaseSeen,
        )
    }

    @Test
    fun capsulePresentationPolicyResolvesForegroundRetreatMatrix() {
        // 1. 前台查看同一会话，无虚拟屏 -> 自动隐藏，零压标题栏
        assertEquals(
            CapsuleVisibility.HIDDEN,
            CapsulePresentationPolicy.resolve(
                zetaForeground = true,
                watchingOwner = true,
                hasAnyVirtualDisplay = false,
                hasAwakeVirtualDisplay = false,
            ),
        )
        // 2. 前台查看同一会话，虚拟屏已休眠/无唤醒画布 -> 自动隐藏
        assertEquals(
            CapsuleVisibility.HIDDEN,
            CapsulePresentationPolicy.resolve(
                zetaForeground = true,
                watchingOwner = true,
                hasAnyVirtualDisplay = true,
                hasAwakeVirtualDisplay = false,
            ),
        )
        // 3. 前台查看同一会话，且已在应用内预览该虚拟屏 -> 自动隐藏
        assertEquals(
            CapsuleVisibility.HIDDEN,
            CapsulePresentationPolicy.resolve(
                zetaForeground = true,
                watchingOwner = true,
                hasAnyVirtualDisplay = true,
                hasAwakeVirtualDisplay = true,
                viewingVirtualDisplayInApp = true,
            ),
        )
        // 4. 前台查看同一会话，但存在活跃唤醒态后台虚拟屏 -> 侧边退避 SideMini
        assertEquals(
            CapsuleVisibility.RETREAT_SIDE_MINI,
            CapsulePresentationPolicy.resolve(
                zetaForeground = true,
                watchingOwner = true,
                hasAnyVirtualDisplay = true,
                hasAwakeVirtualDisplay = true,
            ),
        )
        // 5. 前台查看其他会话：有后台虚拟屏时侧边退避 SideMini；无后台虚拟屏（主屏操作）一律隐藏
        assertEquals(
            CapsuleVisibility.RETREAT_SIDE_MINI,
            CapsulePresentationPolicy.resolve(
                zetaForeground = true,
                watchingOwner = false,
                hasAnyVirtualDisplay = true,
                hasAwakeVirtualDisplay = true,
            ),
        )
        assertEquals(
            CapsuleVisibility.HIDDEN,
            CapsulePresentationPolicy.resolve(
                zetaForeground = true,
                watchingOwner = false,
                hasAnyVirtualDisplay = false,
                hasAwakeVirtualDisplay = false,
            ),
        )
        // 6. 位于后台：仅操作后台虚拟屏时正常显示；无虚拟屏或当前在主屏操作一律隐藏
        assertEquals(
            CapsuleVisibility.NORMAL,
            CapsulePresentationPolicy.resolve(
                zetaForeground = false,
                watchingOwner = true,
                hasAnyVirtualDisplay = true,
                hasAwakeVirtualDisplay = true,
            ),
        )
        assertEquals(
            CapsuleVisibility.HIDDEN,
            CapsulePresentationPolicy.resolve(
                zetaForeground = false,
                watchingOwner = true,
                hasAnyVirtualDisplay = false,
                hasAwakeVirtualDisplay = false,
            ),
        )
        assertEquals(
            CapsuleVisibility.HIDDEN,
            CapsulePresentationPolicy.resolve(
                zetaForeground = false,
                watchingOwner = true,
                hasAnyVirtualDisplay = true,
                hasAwakeVirtualDisplay = true,
                actingOnMain = true,
            ),
        )
    }

    @Test
    fun selectWinnerBreaksTiesByLatestActivityAndReturnsNullOnEmpty() {
        assertNull(GuiOwnershipStateMachine.selectWinner(emptyList<GuiCandidate<String>>()))
        val winner =
            GuiOwnershipStateMachine.selectWinner(
                listOf(
                    GuiCandidate(
                        "running-new",
                        convB,
                        GuiControlMode.from(OverlayPhase.RUNNING),
                        999L,
                    ),
                    GuiCandidate(
                        "paused-old",
                        convA,
                        GuiControlMode.from(OverlayPhase.PAUSED),
                        100L,
                    ),
                    GuiCandidate(
                        "ctrl-oldest",
                        bridgeC,
                        GuiControlMode.from(OverlayPhase.CONTROLLING),
                        50L,
                    ),
                ),
            )
        assertEquals("ctrl-oldest", winner)
    }
}
