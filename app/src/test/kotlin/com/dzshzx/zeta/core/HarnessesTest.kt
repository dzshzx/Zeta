package com.dzshzx.zeta.core

import com.dzshzx.zeta.i18n.UiLanguage
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class HarnessesTest {
    private fun parse(text: String): List<HarnessDesc> =
        HarnessDesc.listOf(Json.parseToJsonElement(text))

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
        assertTrue(agy.toolPermissionOptions.isNotEmpty())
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
        assertEquals(listOf("config"), codex.permissionModes)
        assertEquals(
            listOf("approval_policy", "approvals_reviewer", "sandbox_mode"),
            codex.permissionFields.map { it.key },
        )
        assertEquals("config", codex.defaultMode)
        assertEquals("自定义", codex.permissionFields.first().unlistedLabel("custom"))
        assertEquals("mine", codex.permissionFields.last().unlistedLabel("mine"))
        val picked = "approval_policy=never,sandbox_mode=read-only"
        assertEquals("从不询问 · 只读", codex.permissionModeLabel(picked))
        assertEquals(
            picked to false,
            Harnesses.normalizePermission(Harnesses.CODEX, picked, false),
        )
        assertFalse(codex.caps.sandbox)
        assertEquals(
            listOf("total", "body_after_prefix"),
            codex.autoCompactLimitScopes.map { it.value },
        )
        assertTrue(codex.autoCompactLimitScopes.all { it.labelCode.isNotEmpty() })
        assertEquals(HarnessOption.RISK_AUTO, codex.permissionModeRisk("config"))
        assertTrue(codex.relayUrlOptional)
        assertTrue(codex.loginTakesUrl)
        assertEquals("~/.codex/AGENTS.md", codex.globalRulesFile)
        assertEquals(listOf(".agents/skills", "~/.agents/skills"), codex.readonlySkillDirs)

        assertEquals(Harnesses.DEFAULT, Harnesses.desc("other").name)
        assertEquals(Harnesses.DEFAULT, Harnesses.desc(null).name)
    }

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
        val unknown = HarnessTool("x", "原文", common = false, labelCode = "noSuchCode")
        assertEquals("原文", unknown.label)
    }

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
        val autoReview = "approval_policy=on-request,approvals_reviewer=auto_review"
        val fullAccess = "approval_policy=never,sandbox_mode=danger-full-access"
        assertEquals(
            autoReview to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "auto", false),
        )
        assertEquals(
            autoReview to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "plan", false),
        )
        assertEquals(
            autoReview to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "default", false),
        )
        assertEquals(
            "没有对应那一档时取自动审核，不落到照设置（设置里可能是从不询问加完全访问）",
            autoReview to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "dontAsk", false),
        )
        assertEquals(autoReview, Harnesses.desc(Harnesses.CODEX).autoModeOr("default"))
        assertEquals("auto", Harnesses.desc(Harnesses.CLAUDE).autoModeOr("default"))
        assertEquals(
            fullAccess to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "bypassPermissions", true),
        )
        assertEquals(
            "bypassPermissions" to false,
            Harnesses.normalizePermission(Harnesses.CLAUDE, fullAccess, false),
        )
        assertEquals(
            HarnessOption.RISK_DANGER,
            Harnesses.permissionModeRisk(fullAccess, Harnesses.CODEX),
        )
        assertEquals(
            HarnessOption.RISK_AUTO,
            Harnesses.permissionModeRisk(
                "approval_policy=never,sandbox_mode=workspace-write",
                Harnesses.CODEX,
            ),
        )
        assertEquals(
            "bogus" to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "bogus", false),
        )
        for (old in listOf("read-only", "on-request", "full-auto")) {
            assertEquals(
                autoReview to false,
                Harnesses.normalizePermission(Harnesses.CODEX, old, false),
            )
            assertEquals(
                "auto" to false,
                Harnesses.normalizePermission(Harnesses.CLAUDE, old, false),
            )
        }
        assertEquals(
            fullAccess to false,
            Harnesses.normalizePermission(Harnesses.CODEX, "danger-full-access", false),
        )
        assertTrue(Harnesses.allowAll(Harnesses.AGY, true))
        assertFalse(Harnesses.allowAll(Harnesses.AGY, false))
        assertFalse(Harnesses.allowAll(Harnesses.CLAUDE, true))
    }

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

    @Test
    fun displayCoversAll() {
        assertEquals(Harnesses.ALL.toSet(), Harnesses.DISPLAY.toSet())
        assertEquals(Harnesses.ALL.size, Harnesses.DISPLAY.size)
    }
}
