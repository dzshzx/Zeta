package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.ui.chat.endConfirmSummary
import com.dzshzx.zeta.ui.chat.externalNoticeText
import com.dzshzx.zeta.ui.chat.occupantPlace
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 交接：核心 conv.state 的 occupant、conv.handoff 的 result 怎么读，「别处运行」卡片怎么跟着核心走（blocked、occupant 都以核心推来的为准，
 * 那边自己退出由核心解开，客户端不轮询也不代发 conv.handoff），在各种情况下说什么、能不能点。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class SessionHandoffTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun json(text: String) = Json.parseToJsonElement(text)

    private fun occupant(text: String) = Occupant.of(json(text).jsonObject)

    @Test
    fun occupantField() {
        assertNull(occupant("""{"status":null,"waiting_for":null,"hands_over":true}"""))
        assertEquals(
            Occupant("waiting", "approve Bash"),
            occupant("""{"status":"waiting","waiting_for":"approve Bash","hands_over":true}"""),
        )
        assertEquals(
            Occupant("busy", handsOver = false),
            occupant("""{"status":"busy","waiting_for":null,"hands_over":false}"""),
        )
        // 没有 status 的当作还占着、看不出忙闲
        assertEquals(Occupant(Occupant.UNKNOWN), occupant("""{"hands_over":true}"""))
        // 是什么应用、在哪台设备上：可省，空串当没给
        assertEquals(
            Occupant("idle", app = "zeta-dev", device = "Xiaomi 17"),
            occupant(
                """{"status":"idle","waiting_for":null,"hands_over":true,"app":"zeta-dev","device":"Xiaomi 17"}""",
            ),
        )
        assertEquals(
            Occupant("idle", app = "terminal", local = true),
            occupant(
                """{"status":"idle","hands_over":true,"app":"terminal","device":"","local":true}""",
            ),
        )
        // 占着的是哪种工具
        assertEquals(
            Occupant("busy", handsOver = false, app = "agy", harness = "agy"),
            occupant("""{"status":"busy","hands_over":false,"app":"agy","harness":"agy"}"""),
        )
    }

    /** 用例同桌面版 handoff_test.go 的 TestOccupantPlace。 */
    @Test
    fun occupantPlaceCases() {
        data class Case(
            val app: String?,
            val device: String?,
            val local: Boolean,
            val want: String?,
            val harness: String? = null,
        )
        listOf(
                Case("terminal", null, true, "本机终端里"),
                Case("terminal", "work-pc", false, "work-pc 的终端里"),
                Case("terminal", "100.64.0.9", false, "100.64.0.9 的终端里"),
                Case("terminal", null, false, "终端里"),
                Case("zeta", null, true, "本机的 Zeta 里"),
                Case("zeta", "DESKTOP-7", false, "DESKTOP-7 的 Zeta 里"),
                Case("zeta-dev", "work-pc", false, "work-pc 的 Zeta 测试版里"),
                Case("zeta-dev", null, true, "本机的 Zeta 测试版里"),
                Case("zeta-dev", null, false, "Zeta 测试版里"),
                Case("claude-vscode", null, false, "VS Code 里"),
                Case("claude-vscode", "小米 17", false, "小米 17 的 VS Code 里"),
                Case("claude-desktop", null, true, "本机的 Claude 桌面版里"),
                Case("sdk-ts", "work-pc", false, null),
                Case(null, null, true, null),
                // 工具自己的应用照工具描述的命令行名说，认不出是哪种工具时说不出
                Case("agy", "work-pc", false, "work-pc 的 Antigravity CLI 里", harness = "agy"),
                Case("agy", "work-pc", false, "work-pc 的 Codex CLI 里", harness = "codex"),
                Case("agy", null, true, null, harness = "other"),
                Case("agy", null, true, null),
            )
            .forEach {
                assertEquals(
                    it.toString(),
                    it.want,
                    occupantPlace(it.app, it.device, it.local, it.harness),
                )
            }
    }

    @Test
    fun endConfirmSaysWhere() {
        assertTrue(
            endConfirmSummary(
                    true,
                    Occupant("idle", app = "terminal", device = "work-pc"),
                    busy = false,
                )
                .startsWith("该对话正在 work-pc 的终端里运行，结束会停止对应进程"),
        )
        assertTrue(
            endConfirmSummary(true, Occupant("idle", app = "zeta", local = true), busy = false)
                .startsWith("该对话正在本机的 Zeta 里运行，"),
        )
        assertTrue(endConfirmSummary(true, null, busy = false).startsWith("该对话正在别处运行，"))
        assertTrue(
            endConfirmSummary(true, Occupant("idle", app = "sdk-py"), busy = false)
                .startsWith("该对话正在别处运行，"),
        )
        assertTrue(endConfirmSummary(false, null, busy = true).startsWith("该对话仍在进行"))
        assertTrue(endConfirmSummary(false, null, busy = false).startsWith("结束会停止对应的"))
    }

    @Test
    fun handoffResult() {
        assertEquals(
            HandoffResult.Handed,
            HandoffResult.of(json("""{"handed":true,"status":null}""")),
        )
        assertEquals(
            HandoffResult.Stuck,
            HandoffResult.of(json("""{"handed":false,"status":"stuck"}""")),
        )
        assertEquals(
            HandoffResult.Busy,
            HandoffResult.of(json("""{"handed":false,"status":"shell"}""")),
        )
        assertTrue(HandoffResult.of(null) is HandoffResult.Failed)
    }

    @Test
    fun cardFollowsTheCore() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val handoff = AtomicReference("""{"handed":false,"status":"stuck"}""")
        core.respond = { call ->
            when (call.method) {
                "conv.open" -> {
                    // 打开时会话正被别处占着：核心在整份状态里就给 blocked，查到那边的样子后推 occupant
                    core.defaultReply(call)
                    core.state(call.conv) { it.copy(blocked = true) }
                    core.state(call.conv) { it.copy(occupant = Occupant(Occupant.IDLE)) }
                    null
                }
                "conv.handoff" -> handoff.get()
                else -> core.defaultReply(call)
            }
        }
        hub.open(SessionSummary("s-held", "", "/workspace/claude", "", "", 0))
        val chat = hub.current
        awaitCore { chat.blockedByExternal && chat.occupant != null }
        assertEquals(Occupant(Occupant.IDLE), chat.occupant)
        val name = core.next("conv.open").conv

        // 接管没成（那边没退）：说明原因，输入栏照旧不放开
        chat.handoff.handOver()
        core.next("conv.handoff")
        awaitMain { !chat.handoff.handing }
        assertTrue(chat.handoff.problem.orEmpty().contains("没有退出"))
        assertTrue(chat.blockedByExternal)

        // 核心查到那边换了样子：卡片照新的说，上次没接成的原因不再作数
        core.state(name) { it.copy(occupant = Occupant("busy", handsOver = false)) }
        awaitCore { chat.occupant?.status == "busy" }
        assertNull(chat.handoff.problem)
        assertFalse(
            externalNoticeText(chat.occupant, chat.handoff.handing, chat.handoff.problem).enabled,
        )

        // 那边自己退出了：核心解开 blocked、清掉 occupant，卡片随之收起，客户端不发 conv.handoff
        core.state(name) { it.copy(blocked = false, occupant = null) }
        awaitCore { !chat.blockedByExternal }
        assertNull(chat.occupant)
        assertFalse(core.calls.any { it.method == "conv.handoff" || it.method == "conv.occupant" })
    }

    @Test
    fun noticeText() {
        // 还没查到：不能点，标题只说在别处
        externalNoticeText(null, handing = false, problem = null).let {
            assertFalse(it.enabled)
            assertEquals("对话正在别处运行", it.title)
            assertEquals("正在读取对方的状态…", it.summary)
        }
        externalNoticeText(Occupant(Occupant.IDLE), handing = false, problem = null).let {
            assertTrue(it.enabled)
            assertEquals("接管对话", it.button)
            assertEquals("对话正在别处运行", it.title)
            assertEquals("当前空闲。接管后对方进程退出，对话在 Zeta 继续。", it.summary)
        }
        // 标题说在哪，正文只说状态；Zeta 托管的那边是结束它的对话
        externalNoticeText(
                Occupant(Occupant.IDLE, app = "zeta-dev", device = "Xiaomi 17"),
                handing = false,
                problem = null,
            )
            .let {
                assertEquals("对话正在 Xiaomi 17 的 Zeta 测试版里运行", it.title)
                assertEquals("当前空闲。接管后对方那边停下，对话在这里继续。", it.summary)
            }
        externalNoticeText(
                Occupant("busy", handsOver = false, app = "terminal", device = "work-pc"),
                handing = false,
                problem = null,
            )
            .let {
                assertEquals("对话正在 work-pc 的终端里运行", it.title)
                assertEquals("正在回答，本轮结束后可以接管。", it.summary)
            }
        assertEquals(
            "对话正在本机终端里运行",
            externalNoticeText(Occupant(Occupant.IDLE, app = "terminal", local = true), false, null)
                .title,
        )
        assertEquals(
            "对话正在本机的 Zeta 测试版里运行",
            externalNoticeText(Occupant(Occupant.IDLE, app = "zeta-dev", local = true), false, null)
                .title,
        )
        assertEquals(
            "对话正在终端里运行",
            externalNoticeText(Occupant(Occupant.IDLE, app = "terminal"), false, null).title,
        )
        externalNoticeText(
                Occupant(Occupant.WAITING, "approve Bash"),
                handing = false,
                problem = null,
            )
            .let {
                assertTrue(it.enabled)
                assertEquals(
                    "正在等待确认：approve Bash。接管后该确认将失效，需要让 Zeta 重新执行这一步。",
                    it.summary,
                )
            }
        externalNoticeText(Occupant("busy", handsOver = false), handing = false, problem = null)
            .let {
                assertFalse(it.enabled)
                assertEquals("等待对方空闲", it.button)
            }
        assertFalse(
            externalNoticeText(Occupant(Occupant.IDLE), handing = true, problem = null).enabled,
        )
        // 没接过来的原因压过状态说明，按钮照状态还能再点
        externalNoticeText(Occupant(Occupant.IDLE), handing = false, problem = "那边没有退出").let {
            assertEquals("那边没有退出", it.summary)
            assertTrue(it.enabled)
        }
    }
}
