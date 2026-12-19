package com.dzshzx.zeta.core

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

class AlertNoticeTest {
    private fun question(vararg options: String, multi: Boolean = false) =
        Question("先改哪个？", "顺序", options.map { QuestionOption(it, "") }, multiSelect = multi)

    private fun ask(vararg questions: Question) =
        PermissionRequest(
            "q",
            "AskUserQuestion",
            JsonObject(emptyMap()),
            questions.toList(),
            asksInput = true,
        )

    @Test
    fun toolsGetAllowAndDeny() {
        val request =
            PermissionRequest(
                "r",
                "Bash",
                buildJsonObject {
                    put("command", "rm -rf build")
                    put("description", "清掉构建目录")
                },
                emptyList(),
                look = ToolLook(icon = "terminal", title = "清掉构建目录"),
            )
        val notice = AlertNotice.waiting(request, toolDetail = "rm -rf build")
        assertEquals("需要你确认：清掉构建目录", notice.text)
        assertEquals("超级岛右边只放等的是什么", "清掉构建目录", notice.subject)
        assertEquals("清掉构建目录\nrm -rf build", notice.detail)
        assertEquals(listOf(AlertReply.Allow, AlertReply.Deny), notice.replies)
    }

    @Test
    fun planIsOpenedNotApprovedFromTheAlert() {
        val plan =
            PermissionRequest(
                "p",
                "ExitPlanMode",
                buildJsonObject { put("plan", "很长的计划") },
                emptyList(),
                isPlan = true,
                look = ToolLook(icon = "checklist", title = "提交计划"),
            )
        assertEquals(null, AlertNotice.detailed(plan))
        assertEquals(emptyList<AlertReply>(), AlertNotice.replies(plan))
        assertEquals(
            "很长的计划不进提醒",
            false,
            AlertNotice.waiting(plan, "很长的计划").detail.contains("很长的计划"),
        )
    }

    @Test
    fun onlyASingleSmallChoiceGetsButtons() {
        assertEquals(
            listOf(AlertReply.Answer("界面"), AlertReply.Answer("文档")),
            AlertNotice.replies(ask(question("界面", "文档"))),
        )
        assertEquals(
            "多选",
            emptyList<AlertReply>(),
            AlertNotice.replies(ask(question("a", "b", multi = true))),
        )
        assertEquals(
            "选项超过三个",
            emptyList<AlertReply>(),
            AlertNotice.replies(ask(question("a", "b", "c", "d"))),
        )
        assertEquals(
            "几道题",
            emptyList<AlertReply>(),
            AlertNotice.replies(ask(question("a"), question("b"))),
        )
        assertEquals("需要你回答", AlertNotice.waiting(ask(question("a"), question("b"))).text)
    }

    @Test
    fun answerMapsTheQuestionToTheOption() {
        val request = ask(question("界面", "文档"))
        assertEquals(
            PermissionReply.Answer(mapOf("先改哪个？" to "文档"), emptyMap()),
            AlertNotice.permissionReply(request, AlertReply.Answer("文档")),
        )
        assertEquals(PermissionReply.Allow, AlertNotice.permissionReply(request, AlertReply.Allow))
        assertEquals(
            PermissionReply.Deny(null),
            AlertNotice.permissionReply(request, AlertReply.Deny),
        )
    }

    @Test
    fun elicitationOnlyOpensTheConversation() {
        val form =
            ElicitationRequest(
                "e1",
                "deploy",
                "发布前确认几项",
                notice = "MCP 服务器 deploy 需要你填写信息",
            )
        val notice = AlertNotice.waiting(form)
        assertEquals("MCP 服务器 deploy 需要你填写信息", notice.text)
        assertEquals("发布前确认几项", notice.detail)
        assertEquals(emptyList<AlertReply>(), notice.replies)
        assertEquals(StepKind.ASKING, AlertNotice.waitingStep(form).kind)
    }

    @Test
    fun delegatedPromptSuppressesQuickAlertButtons() {
        val delegated =
            PermissionRequest(
                requestId = "del:del-1:r1:req-1",
                toolName = "Bash",
                input = buildJsonObject { put("command", "ls") },
                look = ToolLook(icon = "terminal", title = "列目录"),
                delegatedTaskId = "del-1",
            )
        assertEquals(emptyList<AlertReply>(), AlertNotice.replies(delegated))
        assertEquals(emptyList<AlertReply>(), AlertNotice.waiting(delegated, "ls").replies)
    }
}
