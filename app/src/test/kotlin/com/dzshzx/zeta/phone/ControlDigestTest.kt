package com.dzshzx.zeta.phone

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ControlDigestTest {
    private val screen = Box(0, 0, 1000, 2000)

    private fun box(top: Int, height: Int = 100, left: Int = 0, width: Int = 1000) =
        Box(left, top, left + width, top + height)

    private fun text(value: String, top: Int = 110, checked: Boolean? = null) =
        RawControl("TextView", box(top, 30), text = value, viewId = "x:id/title", checked = checked)

    private fun row(vararg children: RawControl, top: Int = 100, height: Int = 100) =
        RawControl("LinearLayout", box(top, height), clickable = true, children = children.toList())

    private fun group(vararg children: RawControl) =
        RawControl("FrameLayout", screen, children = children.toList())

    private fun digest(root: RawControl, max: Int = 50) =
        ControlDigest.of(listOf(root), screen, max)

    private fun labels(root: RawControl) = digest(root).entries.map { it.label }

    @Test
    fun listRowBecomesOneLineWithItsTextsAndSwitch() {
        val switch = RawControl("Switch", box(110, 40, left = 800, width = 100), checked = true)
        val result = digest(group(row(text("WLAN"), text("已连接"), switch)))
        val entry = result.entries.single()
        assertEquals("WLAN · 已连接", entry.label)
        assertEquals("LinearLayout", entry.control.kind)
        assertEquals(true, entry.checked)
    }

    @Test
    fun controlsInsideARowKeepTheirOwnLine() {
        val button = RawControl("Button", box(110, 40), text = "安装", clickable = true)
        assertEquals(listOf("微信 · 通讯", "安装"), labels(group(row(text("微信"), text("通讯"), button))))
    }

    @Test
    fun crowdedOrPageSizedContainersAreNotFolded() {
        val crowded = row(*Array(8) { text("第 $it 段") })
        assertEquals("太多字的不收", 9, digest(group(crowded)).entries.size)
        val page = row(text("正文"), top = 0, height = 1900)
        assertEquals("整页能点的不收", listOf("", "正文"), labels(group(page)))
    }

    @Test
    fun repeatedTextShellsAndOffscreenPartsAreDropped() {
        val heading = RawControl("TextView", box(0), text = "设置", children = listOf(text("设置")))
        assertEquals("和上层一样的字只列一次", listOf("设置"), labels(group(heading)))
        val inner = RawControl("Button", box(300), text = "确定", clickable = true)
        val shell = RawControl("FrameLayout", box(300), clickable = true, children = listOf(inner))
        assertEquals("同样大小的外壳不列", listOf("确定"), labels(group(shell)))
        val below = RawControl("Button", box(2500), text = "屏幕外", clickable = true)
        assertEquals(emptyList<String>(), labels(group(below)))
    }

    @Test
    fun iconButtonsWithoutTextStay() {
        val icon = RawControl("ImageButton", box(0, 80, width = 80), clickable = true)
        assertEquals(1, digest(group(icon)).entries.size)
    }

    @Test
    fun passwordTextNeverShows() {
        val field =
            RawControl(
                "EditText",
                box(200),
                text = "hunter2",
                editable = true,
                password = true,
            )
        assertEquals(listOf(""), labels(group(field)))
        assertTrue("已经填了字", group(field).typingPassword())
        fun empty(focused: Boolean) =
            group(
                RawControl(
                    "EditText",
                    box(200),
                    editable = true,
                    password = true,
                    focused = focused,
                ),
            )
        assertTrue("光标在里面", empty(focused = true).typingPassword())
        assertFalse("登录页上空着的密码框不算", empty(focused = false).typingPassword())
    }

    @Test
    fun listStopsAtTheLimit() {
        val many = group(*Array(5) { text("行 $it", top = it * 100) })
        val result = digest(many, max = 3)
        assertEquals(3, result.entries.size)
        assertTrue(result.truncated)
    }

    @Test
    fun identityFollowsTheContentOfARecycledRow() {
        fun identity(control: RawControl, window: Int = 1) =
            ControlIdentity.of(control, window, screen)
        val contact = row(text("张三"), text("3 条新消息"))
        assertEquals(
            "数字变了、挪了位置还是它",
            identity(contact),
            identity(row(text("张三", top = 510), text("4 条新消息"), top = 500)),
        )
        assertNotEquals("同一个对象换成了别人", identity(contact), identity(row(text("李四"), text("3 条新消息"))))
        assertNotEquals("别的窗口里的不是它", identity(contact), identity(contact, window = 2))
        fun field(value: String) =
            RawControl("EditText", box(0), text = value, hint = "搜索", editable = true)
        assertEquals("输入框里的字不算", identity(field("")), identity(field("abc")))
        assertFalse(identity(RawControl("View", box(0), clickable = true)).findable)
    }

    @Test
    fun captureIsRefusedWhereTheUserMustAct() {
        fun check(
            background: Boolean,
            locked: Boolean = false,
            secure: Boolean = false,
            password: Boolean = false,
        ) = CaptureGuard.check(background, locked, secure, password)
        assertNull(check(background = false))
        assertEquals(CaptureBlock.Locked, check(background = false, locked = true))
        assertNull("手机锁着，后台屏幕照常能截", check(background = true, locked = true))
        assertEquals(CaptureBlock.Secure, check(background = true, secure = true))
        assertEquals(CaptureBlock.Password, check(background = false, password = true))
        assertTrue(
            "show_to_user" in CaptureGuard.explain(CaptureBlock.Secure, onAgentDisplay = true),
        )
        assertFalse(
            "show_to_user" in CaptureGuard.explain(CaptureBlock.Secure, onAgentDisplay = false),
        )
    }
}
