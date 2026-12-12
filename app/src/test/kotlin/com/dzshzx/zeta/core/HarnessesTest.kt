package com.dzshzx.zeta.core

import com.dzshzx.zeta.i18n.UiLanguage
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 工具描述：包里那份读得出来，解析时忽略不认识的字段和工具，缺的字段按缺省，按能力规整权限设置。 */
class HarnessesTest {
    private fun parse(text: String): List<HarnessDesc> =
        HarnessDesc.listOf(Json.parseToJsonElement(text))

    /** 包里编进来的描述（helper/harnessdef/harnesses.json）：两种工具都在，叫法、能力、表照核心给的。 */
    @Test
    fun bundledDescriptions() {
        val claude = Harnesses.desc(Harnesses.CLAUDE)
        assertEquals("Claude Code", claude.title)
        assertEquals("Claude", claude.short)
        assertEquals("Claude Code", claude.cli)
        assertEquals("claude", claude.command)
        assertTrue(claude.caps.mcpPanel)
        assertTrue(claude.caps.permissionRules)
        assertTrue(claude.caps.permissionExtras)
        assertFalse(claude.caps.autoCompactLimit)
        assertFalse(claude.caps.dollarSkillTrigger)
        assertTrue(claude.autoCompactLimitScopes.isEmpty())
        assertEquals(HarnessCaps.HOOK_TOGGLE_GLOBAL, claude.caps.hookToggle)
        assertTrue(HarnessCaps.PAGE_AGY_PLUGINS in claude.caps.pages)
        assertTrue(HarnessCaps.PAGE_AGY_HOOKS in claude.caps.pages)
        assertEquals(25, claude.hookEvents.size)
        assertTrue(claude.loginCodeHasState)
        assertTrue("bypassPermissions" in claude.permissionModes)
        assertEquals(claude.permissionModes, claude.permissionModeOptions.map { it.value })
        assertTrue(claude.commonTools.isNotEmpty())
        assertEquals("claude.ai", claude.site)
        assertEquals("", claude.provider)
        assertEquals("~/.claude/CLAUDE.md", claude.globalRulesFile)
        assertEquals("", claude.rulesDir)

        val agy = Harnesses.desc(Harnesses.AGY)
        assertEquals("Antigravity", Harnesses.title(Harnesses.AGY))
        assertEquals("Antigravity CLI", Harnesses.cliName(Harnesses.AGY))
        assertTrue(agy.caps.allowAll)
        assertTrue(agy.caps.permissionRules)
        assertFalse(agy.caps.permissionExtras)
        assertEquals(HarnessCaps.HOOK_TOGGLE_PER_ENTRY, agy.caps.hookToggle)
        assertEquals(6, agy.hookEvents.size)
        assertTrue(agy.caps.sandbox)
        assertTrue(agy.caps.effortPerModel)
        assertFalse(agy.caps.effortStandalone)
        assertTrue(agy.relayUrlOptional)
        assertTrue(agy.loginTakesUrl)
        assertFalse("bypassPermissions" in agy.permissionModes)
        assertFalse(agy.caps.dollarSkillTrigger)
        assertTrue(agy.toolPermissions.isNotEmpty())
        assertEquals(agy.toolPermissions, agy.toolPermissionOptions.map { it.value })
        assertTrue(agy.toolPermissionOptions.all { it.labelCode.isNotEmpty() })
        assertEquals(
            listOf("asks-for-review", "agent-decides", "always-proceed"),
            agy.artifactReviewPolicies.map { it.value },
        )
        assertTrue(agy.artifactReviewPolicies.all { it.labelCode.isNotEmpty() })
        assertEquals("Google", agy.provider)
        assertEquals("", agy.site)
        assertEquals("GEMINI.md", agy.instructionsAltFile)
        assertEquals(".agents/rules", agy.rulesDir)
        assertEquals(listOf(".agents/skills", "~/.agents/skills"), agy.readonlySkillDirs)
        assertEquals("~/.gemini/config/hooks.json", agy.hooksFile)
        assertEquals(".agents/hooks.json", agy.projectHooksFile)
        assertEquals("~/.gemini/config/config.json", agy.sidecarsFile)

        val codex = Harnesses.desc(Harnesses.CODEX)
        assertEquals("Codex", Harnesses.title(Harnesses.CODEX))
        assertEquals("Codex CLI", Harnesses.cliName(Harnesses.CODEX))
        assertEquals("codex", codex.command)
        assertEquals("OpenAI", codex.provider)
        assertTrue(codex.caps.contextWindow)
        assertTrue(codex.caps.autoCompactLimit)
        assertTrue(codex.caps.skillToggle)
        assertTrue(codex.caps.dollarSkillTrigger)
        assertTrue(codex.caps.subagentEffort)
        assertTrue(codex.caps.ruleFiles)
        assertFalse(codex.caps.permissionRules)
        assertFalse(codex.caps.permissionExtras)
        assertEquals(HarnessCaps.HOOK_TOGGLE_GLOBAL, codex.caps.hookToggle)
        assertTrue(HarnessCaps.PAGE_AGY_PLUGINS in codex.caps.pages)
        assertTrue(HarnessCaps.PAGE_AGY_HOOKS in codex.caps.pages)
        assertEquals(14, codex.hookEvents.size)
        assertEquals(HarnessCaps.EFFORT_PER_MODEL, codex.caps.effort)
        assertTrue(codex.caps.effortStandalone)
        assertEquals(
            listOf("full-auto", "danger-full-access"),
            codex.permissionModes,
        )
        assertEquals("danger-full-access", codex.defaultMode)
        assertFalse(codex.caps.sandbox)
        assertEquals(
            listOf("total", "body_after_prefix"),
            codex.autoCompactLimitScopes.map { it.value },
        )
        assertTrue(codex.autoCompactLimitScopes.all { it.labelCode.isNotEmpty() })
        assertEquals(HarnessOption.RISK_AUTO, codex.permissionModeRisk("full-auto"))
        assertEquals(HarnessOption.RISK_DANGER, codex.permissionModeRisk("danger-full-access"))
        assertTrue(codex.relayUrlOptional)
        assertTrue(codex.loginTakesUrl)
        assertEquals("~/.codex/AGENTS.md", codex.globalRulesFile)
        assertEquals(listOf(".agents/skills", "~/.agents/skills"), codex.readonlySkillDirs)

        // 不认识的名字按默认工具
        assertEquals(Harnesses.DEFAULT, Harnesses.desc("other").name)
        assertEquals(Harnesses.DEFAULT, Harnesses.desc(null).name)
    }

    /** 叫法带种类码的按界面语言出字（核心文字表），不认识的码用附带的文字。 */
    @Test
    fun labelsSaidByCode() {
        val read = Harnesses.desc(Harnesses.CLAUDE).tools.first { it.name == "Read" }
        assertTrue(read.labelCode.isNotEmpty())
        UiLanguage.within(UiLanguage.SOURCE) { assertEquals("读取文件", read.label) }
        val agyTool = Harnesses.desc(Harnesses.AGY).toolPermissionOptions.first()
        val agyReview = Harnesses.desc(Harnesses.AGY).artifactReviewPolicies.first()
        val codexScope = Harnesses.desc(Harnesses.CODEX).autoCompactLimitScopes.first()
        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals("逐项审核", agyTool.label)
            assertEquals("每次请你审查", agyReview.label)
            assertEquals("全量上下文", codexScope.label)
        }
        UiLanguage.within("en") {
            assertEquals("Review each", agyTool.label)
            assertEquals("Always ask for review", agyReview.label)
            assertEquals("Total context", codexScope.label)
        }
        val legacyAgy =
            HarnessDesc(name = Harnesses.AGY, toolPermissions = listOf("request-review"))
        assertEquals(
            listOf("request-review" to "request-review"),
            legacyAgy.resolvedToolPermissionOptions.map { it.value to it.label },
        )
        val unknown = HarnessTool("x", "原文", common = false, labelCode = "noSuchCode")
        assertEquals("原文", unknown.label)
    }

    /** 比这一版新的核心：多出来的字段、能力、工具都忽略；比它旧的：少给的项按缺省（能力为假、表为空、叫法用工具名）。 */
    @Test
    fun ignoresUnknownFieldsAndTools() {
        val list =
            parse(
                """
                {"harnesses": [
                  {"name": "agy", "future": {"x": 1}, "names": {"title": "Antigravity", "nick": "A"},
                   "caps": {"sandbox": true, "teleport": true, "effort": "per_model"},
                   "subagent_models": [{"value": "pro", "label": "Pro", "extra": 1}, {"label": "没有值"}]},
                  {"name": "other", "names": {"title": "Other"}},
                  {"names": {"title": "没有名字"}},
                  "不是对象"
                ], "more": true}
                """,
            )
        assertEquals(listOf("agy", "other"), list.map { it.name })
        val known = Harnesses.known(list)
        assertEquals(setOf("agy"), known.keys)
        val agy = known.getValue("agy")
        assertEquals("Antigravity", agy.title)
        assertEquals("Antigravity", agy.short)
        assertEquals("agy", agy.command)
        assertTrue(agy.caps.sandbox)
        assertTrue(agy.caps.effortPerModel)
        assertFalse(agy.caps.effortStandalone)
        assertFalse(agy.caps.allowAll)
        assertEquals(listOf("pro"), agy.subagentModels.map { it.value })
        assertTrue(agy.tools.isEmpty())
        assertTrue(agy.permissionModes.isEmpty())

        val bare =
            HarnessDesc.of(JsonObject(mapOf("name" to Json.parseToJsonElement("\"claude\""))))
        assertEquals("claude", bare?.title)
        assertEquals(HarnessCaps(), bare?.caps)
        assertNull(HarnessDesc.of(JsonObject(emptyMap())))
    }

    /** 全部放行和旧数据的 bypassPermissions 按能力规整：没有全部放行的工具一律关掉，有的把 bypassPermissions 拆成 auto 加全部放行。 */
    @Test
    fun permissionByCaps() {
        assertEquals(
            "bypassPermissions" to false,
            Harnesses.normalizePermission(Harnesses.CLAUDE, "bypassPermissions", true),
        )
        assertEquals(
            "auto" to true,
            Harnesses.normalizePermission(Harnesses.AGY, "bypassPermissions", false),
        )
        assertEquals("plan" to true, Harnesses.normalizePermission(Harnesses.AGY, "plan", true))
        assertEquals(
            "full-auto" to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "auto", false),
        )
        assertEquals(
            "full-auto" to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "plan", false),
        )
        assertEquals(
            "full-auto" to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "default", false),
        )
        assertEquals(
            "danger-full-access" to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "bypassPermissions", true),
        )
        assertEquals(
            "bogus" to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "bogus", false),
        )
        // 旧版本存下的 Codex 模式名：留在 Codex 上换成现用的，换到别的工具按它现在的风险走
        for (old in listOf("read-only", "on-request", "full-auto")) {
            assertEquals(
                "full-auto" to false,
                Harnesses.normalizePermission(Harnesses.CODEX, old, false),
            )
            assertEquals(
                "auto" to false,
                Harnesses.normalizePermission(Harnesses.CLAUDE, old, false),
            )
        }
        assertEquals(
            "danger-full-access" to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "danger-full-access", false),
        )
        assertTrue(Harnesses.allowAll(Harnesses.AGY, true))
        assertFalse(Harnesses.allowAll(Harnesses.AGY, false))
        assertFalse(Harnesses.allowAll(Harnesses.CLAUDE, true))
    }

    /** 装了哪些工具定新对话默认用哪种：只有默认工具没装、装了别的时才换成装了的那种。 */
    @Test
    fun defaultForInstalled() {
        assertEquals(Harnesses.AGY, Harnesses.defaultFor(listOf(Harnesses.AGY)))
        assertEquals(Harnesses.CODEX, Harnesses.defaultFor(listOf(Harnesses.CODEX)))
        assertNull(Harnesses.defaultFor(listOf(Harnesses.CLAUDE)))
        assertNull(Harnesses.defaultFor(listOf(Harnesses.AGY, Harnesses.CLAUDE)))
        assertNull(Harnesses.defaultFor(emptyList()))
        assertNull(Harnesses.defaultFor(listOf("other")))
        assertEquals(Harnesses.AGY, Harnesses.defaultFor(listOf(Harnesses.CODEX, Harnesses.AGY)))
    }

    /** 界面列工具照打包描述的先后，这一版认得的工具一个不少（描述里少了哪个，设备页就列不出它）。 */
    @Test
    fun displayCoversAll() {
        assertEquals(Harnesses.ALL.toSet(), Harnesses.DISPLAY.toSet())
        assertEquals(Harnesses.ALL.size, Harnesses.DISPLAY.size)
    }
}
