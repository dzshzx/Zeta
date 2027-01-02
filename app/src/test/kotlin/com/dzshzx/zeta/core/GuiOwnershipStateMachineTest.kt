package com.dzshzx.zeta.core

import com.dzshzx.zeta.phone.PhoneBridge
import com.dzshzx.zeta.phone.PhoneTools
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class GuiOwnershipStateMachineTest {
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
}
