package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.fileIconFor
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

class ToolLooksTest {
    private fun step(name: String, look: ToolLook, input: JsonObject?) =
        ToolStep("t", name, input, ToolStatus.Running, null, look = look)

    @Test
    fun titlesFollowThePushedLook() {
        val bash =
            step(
                "Bash",
                ToolLook(icon = "terminal", title = "跑单元测试"),
                buildJsonObject { put("command", "go test ./...") },
            )
        assertEquals("跑单元测试", bash.titleSaid())
        assertEquals(ZetaIcons.Terminal, bash.look.iconVector())

        val read =
            ToolLook(
                icon = "file",
                title = "Read Main.kt",
                titleCode = "chatToolRead",
                titleArgs = buildJsonObject { put("name", "Main.kt") },
            )
        assertEquals(CoreStrings.chatToolRead("Main.kt"), read.titleFor(null))

        assertEquals(MiuixSymbolIcons.Repair1, ToolLook(icon = "later").iconVector())
        assertEquals(CoreStrings.chatToolGeneric(), ToolLook().titleSaid())
    }

    @Test
    fun fileTypeIconsMapCorrectly() {
        assertEquals(MiuixSymbolIcons.Video, ToolLook(icon = "video").iconVector())
        assertEquals(MiuixSymbolIcons.Music1, ToolLook(icon = "audio").iconVector())
        assertEquals(ZetaIcons.Code, ToolLook(icon = "code").iconVector())
        assertEquals(ZetaIcons.Sheet, ToolLook(icon = "sheet").iconVector())
        assertEquals(MiuixSymbolIcons.Ppt, ToolLook(icon = "slide").iconVector())
        assertEquals(MiuixSymbolIcons.GeneratePdf, ToolLook(icon = "pdf").iconVector())
        assertEquals(MiuixSymbolIcons.Compress, ToolLook(icon = "archive").iconVector())
        assertEquals(MiuixSymbolIcons.Folder, ToolLook(icon = "folder").iconVector())
        assertEquals(MiuixSymbolIcons.Settings, ToolLook(icon = "settings").iconVector())
        assertEquals(MiuixSymbolIcons.Info, ToolLook(icon = "info").iconVector())
        assertEquals(MiuixSymbolIcons.Copy, ToolLook(icon = "clipboard").iconVector())
        assertEquals(MiuixSymbolIcons.Delete, ToolLook(icon = "delete").iconVector())

        assertEquals(MiuixSymbolIcons.Video, fileIconFor("/tmp/Screenrecorder.mp4"))
        assertEquals(MiuixSymbolIcons.Video, fileIconFor("/tmp/clip.ogv"))
        assertEquals(MiuixSymbolIcons.Video, fileIconFor("/tmp/phone.3gp"))
        assertEquals(MiuixSymbolIcons.Music1, fileIconFor("meeting.m4a"))
        assertEquals(MiuixSymbolIcons.GeneratePdf, fileIconFor("manual.pdf"))
        assertEquals(MiuixSymbolIcons.Compress, fileIconFor("release.zip"))
        assertEquals(MiuixSymbolIcons.Ppt, fileIconFor("review.pptx"))
        assertEquals(ZetaIcons.Sheet, fileIconFor("sales.xlsx"))
        assertEquals(ZetaIcons.Code, fileIconFor("/workspace/present.go"))
        assertEquals(ZetaIcons.Code, fileIconFor("/workspace/Makefile"))
        assertEquals(ZetaIcons.Code, fileIconFor("C:\\workspace\\Makefile"))
        assertEquals(MiuixSymbolIcons.File, fileIconFor("C:\\workspace\\dir\\"))
        assertEquals(ZetaIcons.Code, fileIconFor("/workspace/.env"))
        assertEquals(MiuixSymbolIcons.File, fileIconFor("README.md"))
    }

    @Test
    fun phoneToolsTakeTheCatalogTitle() {
        val direct =
            step(
                "mcp__phone__tap",
                ToolLook(icon = "tap", title = "手机 · tap", phoneTool = "tap"),
                buildJsonObject { put("match", "确定") },
            )
        assertEquals("点按「确定」", direct.titleSaid())

        val nested =
            step(
                "call_mcp_tool",
                ToolLook(
                    icon = "tap",
                    title = "手机 · tap",
                    phoneTool = "tap",
                    phoneArgs = buildJsonObject { put("match", "确定") },
                ),
                buildJsonObject {
                    put("ServerName", "phone")
                    put("ToolName", "tap")
                },
            )
        assertEquals("点按「确定」", nested.titleSaid())
    }
}
