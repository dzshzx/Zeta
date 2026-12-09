import Foundation
import Testing
@testable import Zeta

/// 核心答的 JSON 解得成 Swift 的类型：新加、可缺省的字段两种情况都解得出来。
struct ModelDecodingTests {
    /// 只带必填字段的一份 chat.composer；extra 拼在对象末尾（比如 allow_all），modelExtra 拼在 model 对象末尾。
    private func composerJSON(_ extra: String = "", modelExtra: String = #","can_open":true"#) -> Data {
        let usage = """
            {"level":"ok","context":"","context_known":false,"context_estimated":false,"auto_compact_off":false,\
            "compact_at":"","compactions":0,"model":"","applied_effort":"","show_totals":false,\
            "show_cache_read":false,"show_cache_write":false,"cache_hit_rate":"","input":"","cache_read":"",\
            "cache_write":"","output":"","cost":"","cost_partial":false,"earlier":false,\
            "turn_count":0,"turns":[]}
            """
        let model = """
            {"available":true,"harness":true,"chosen":"","chosen_name":"","in_use":"","in_use_default":false,\
            "latest":[],"older":[]\(modelExtra)}
            """
        let json = """
            {"text":"","rev":0,"ready":true,"uploading":false,"attachments":[],"problems":[],"too_large":false,\
            "process":false,"model":\(model),"effort":"","applied_effort":"","mode":"plan","mode_label":"计划模式",\
            "modes":[{"value":"plan","name":"计划模式"}],"queued":[],"steering":false,"usage":\(usage)\(extra)}
            """
        return Data(json.utf8)
    }

    /// Antigravity 对话带本对话全部放行（开、锁定）。
    @Test func composerWithAllowAll() throws {
        let data = composerJSON(#","allow_all":{"on":true,"locked":true}"#)
        let state = try JSONDecoder().decode(ComposerState.self, from: data)
        #expect(state.mode == "plan")
        #expect(state.modeLabel == "计划模式")
        #expect(state.allowAll?.enabled == true)
        #expect(state.allowAll?.locked == true)
    }

    /// Claude Code 对话没有 allow_all，照样解得出来。
    @Test func composerWithoutAllowAll() throws {
        let state = try JSONDecoder().decode(ComposerState.self, from: composerJSON())
        #expect(state.modeLabel == "计划模式")
        #expect(state.allowAll == nil)
    }

    /// 模型菜单能不能点开照中枢给的 can_open。
    @Test func modelMenuCanOpen() throws {
        let state = try JSONDecoder().decode(ComposerState.self, from: composerJSON(modelExtra: #","can_open":false"#))
        #expect(state.model.canOpen == false)
    }

    /// 改文件的一步只读核心算好的 diff；留给旧版的 patch（Claude Code 给的原样）不读。
    @Test func stepReadsOnlyTheDiff() throws {
        let removed = #"{"kind":"removed","text":"x","old":3,"new":0}"#
        let added = #"{"kind":"added","text":"y","old":0,"new":3}"#
        let lines = #""hunks":[{"lines":["# + removed + "," + added + "]}]"
        func step(_ extra: String) throws -> Step {
            let json = """
                {"kind":"tool","id":"t","text":"","running":false,"seconds":null,"name":"Edit","input":null,\
                "status":"success","result":"","images":[]\(extra)}
                """
            return try JSONDecoder().decode(Step.self, from: Data(json.utf8))
        }
        let patch = #","patch":{"# + lines + "}"
        let both = try step(patch + #","diff":{"path":"/w/a.kt","numbered":true,"# + lines + "}")
        #expect(both.diff?.path == "/w/a.kt")
        #expect(both.diff?.numbered == true)
        #expect(both.diff?.added == 1)
        #expect(try step(patch).diff == nil)
    }

    /// Antigravity 的默认值带 toolPermission，Claude Code 的没有。
    @Test func defaultsToolPermission() throws {
        let agy = #"""
            {"model":"","permissionMode":"auto","efforts":null,"effort":"","compactWindow":0,\#
            "toolPermission":"always-proceed"}
            """#
        #expect(try JSONDecoder().decode(ConfigDefaults.self, from: Data(agy.utf8)).toolPermission == "always-proceed")
        let claude = #"{"model":"","permissionMode":"","efforts":[],"effort":"","compactWindow":0}"#
        #expect(try JSONDecoder().decode(ConfigDefaults.self, from: Data(claude.utf8)).toolPermission == nil)
    }

    /// Antigravity 整页草稿初始化、Equatable / 脏检查与 AgySettingsSaveParams JSON 编码：
    /// 顶层 harness/base/draft、密码省略与 clearPassword、空数组 trustedWorkspaces。
    @Test func agySettingsDraftAndSaveParamsEncoding() throws {
        let json = #"""
            {"enableTerminalSandbox":true,"allowNonWorkspaceAccess":false,"artifactReviewPolicy":"agent-decides",\#
            "useG1Credits":true,"orchestrator":{"planner":"custom-raw","executor":"gemini-4-neon-low",\#
            "executorModel":"gemini-4-neon","executorEffort":"low"},\#
            "sandboxProxy":{"http":"http://127.0.0.1:7890","https":"","noProxy":"localhost",\#
            "username":"alice","hasPassword":true},\#
            "trustedWorkspaces":["/w/a"],"customModelsConfig":"/m.json",\#
            "gcp":{"project":"p1","location":"us-central1"}}
            """#
        let base = try JSONDecoder().decode(AgySettings.self, from: Data(json.utf8))
        let initial = AgySettingsDraft(base)
        #expect(initial == AgySettingsDraft(base))
        #expect(!initial.isDirty(against: base))
        #expect(initial.orchestrator.plannerModel == "custom-raw")
        #expect(initial.orchestrator.plannerEffort.isEmpty)
        #expect(initial.orchestrator.executorModel == "gemini-4-neon")
        #expect(initial.orchestrator.executorEffort == "low")
        #expect(initial.sandboxProxy.password.isEmpty && !initial.sandboxProxy.clearPassword)

        var dirtyDraft = initial
        dirtyDraft.trustedWorkspaces = []
        dirtyDraft.sandboxProxy.password = "pw123"
        #expect(dirtyDraft != initial)
        #expect(dirtyDraft.isDirty(against: base))

        let encoder = JSONEncoder()
        let saveData = try encoder.encode(AgySettingsSaveParams(harness: "agy", base: base, draft: dirtyDraft))
        let body = try #require(JSONSerialization.jsonObject(with: saveData) as? [String: Any])
        #expect(body["harness"] as? String == "agy")
        #expect(body["base"] is [String: Any])
        let sentDraft = try #require(body["draft"] as? [String: Any])
        let workspaces = try #require(sentDraft["trustedWorkspaces"] as? [String])
        #expect(workspaces.isEmpty)
        let proxy = try #require(sentDraft["sandboxProxy"] as? [String: Any])
        #expect(proxy["password"] as? String == "pw123")
        #expect(proxy["clearPassword"] == nil)

        var clearDraft = initial
        clearDraft.sandboxProxy.password = "ignored"
        clearDraft.sandboxProxy.clearPassword = true
        #expect(clearDraft.isDirty(against: base))
        let clearData = try encoder.encode(AgySettingsSaveParams(harness: "agy", base: base, draft: clearDraft))
        let clearBody = try #require(JSONSerialization.jsonObject(with: clearData) as? [String: Any])
        let clearProxy = try #require((clearBody["draft"] as? [String: Any])?["sandboxProxy"] as? [String: Any])
        #expect(clearProxy["clearPassword"] as? Bool == true)
        #expect(clearProxy["password"] == nil)
    }

    /// CLI 安装/更新回包中的 before、version 为 null 时解成空串，note 存在时解码、缺省为空串。
    @Test func claudeUpdateDecodesNullVersions() throws {
        let installedJSON = #"{"ok":true,"before":null,"version":"1.5.20","output":"installed","note":"已安装 1.5.20"}"#
        let installed = try JSONDecoder().decode(ClaudeUpdate.self, from: Data(installedJSON.utf8))
        #expect(installed.succeeded && installed.before.isEmpty && installed.version == "1.5.20")
        #expect(installed.output == "installed" && installed.note == "已安装 1.5.20")

        let failedJSON = #"{"ok":false,"before":null,"version":null,"output":"network error"}"#
        let failed = try JSONDecoder().decode(ClaudeUpdate.self, from: Data(failedJSON.utf8))
        #expect(!failed.succeeded && failed.before.isEmpty && failed.version.isEmpty)
        #expect(failed.output == "network error" && failed.note.isEmpty)
    }

    /// 工具描述（方法 harnesses）：比自己新的核心多给的字段不解，没给的字段按零值；不认识的工具不列，按名字找时大小写、空白不算，
    /// 空名字是默认工具。
    @Test func harnessesIgnoreUnknown() throws {
        let json = #"""
            {"harnesses":[
             {"name":"claude","names":{"title":"Claude Code","short":"Claude","cli":"Claude Code","command":"claude",
              "site":"claude.ai","emoji":"x"},"files":{"global_rules":"~/.claude/CLAUDE.md"},
              "effort_command":"/effort",
              "caps":{"mcp_panel":true,"effort":"fixed","effort_levels":["low","high"],"teleport":true},
              "tools":[{"name":"Read","label":"读取文件","label_code":"toolRead","common":true},
                       {"name":"Task","label":"子任务"}],
              "subagent_models":[{"value":"","label":"默认"},{"value":"opus","label":"Opus"}],"future":{"a":1}},
             {"name":"other","names":{"title":"Other"}},
             {"name":"agy","names":{"title":"Antigravity","provider":"Google"},"login":"code_or_url",
              "files":{"instructions":"AGENTS.md","instructions_alt":"GEMINI.md","rules_dir":".agents/rules",
               "readonly_skills":[".agents/skills","~/.agents/skills"],"hooks":"~/.gemini/config/hooks.json",
               "project_hooks":".agents/hooks.json","sidecars":"~/.gemini/config/config.json"},
              "relay":{"url_optional":true},"caps":{"sandbox":true,"pages":["agy_settings","agy_later"]},"tools":null}
            ]}
            """#
        let list = try JSONDecoder().decode(HarnessesReply.self, from: Data(json.utf8)).harnesses
        #expect(list.count == 3)

        let claude = try #require(HarnessInfo.find(list, " Claude "))
        #expect(claude.caps.mcpPanel && !claude.caps.sandbox && claude.caps.effortLevels == ["low", "high"])
        #expect(claude.commonTools == ["Read"])
        #expect(claude.toolLabel("Task") == "子任务" && claude.toolLabel("Other") == "Other")
        #expect(claude.modelLabel("OPUS") == "Opus" && claude.modelLabel("") == "默认")
        #expect(claude.names.site == "claude.ai" && claude.names.provider.isEmpty)
        #expect(claude.effortCommand == "/effort")
        #expect(claude.files.globalRules == "~/.claude/CLAUDE.md" && claude.files.instructions.isEmpty)
        #expect(claude.files.readonlySkills.isEmpty && HarnessInfo.find(list, "")?.name == "claude")

        let agy = try #require(HarnessInfo.find(list, "agy"))
        #expect(agy.login == HarnessInfo.loginCodeOrURL && agy.effortCommand.isEmpty)
        #expect(agy.names.provider == "Google" && agy.names.site.isEmpty)
        #expect(agy.files.instructionsAlt == "GEMINI.md" && agy.files.rulesDir == ".agents/rules")
        #expect(agy.files.readonlySkills == [".agents/skills", "~/.agents/skills"])
        #expect(agy.files.hooks == "~/.gemini/config/hooks.json" && agy.files.projectHooks == ".agents/hooks.json")
        #expect(agy.files.sidecars == "~/.gemini/config/config.json" && agy.relay.urlOptional && agy.tools.isEmpty)
        #expect(agy.caps.pages.compactMap(HarnessPage.init(rawValue:)) == [.agySettings])
        #expect(HarnessInfo.find(list, "nope") == nil)
    }

    /// 远程目录选择器的会话快照 JSON 解码与尾段显示。
    @Test func dirPickerModelsAndPaths() throws {
        let snapJSON = #"""
            {"picker_id":"dp-1","state_seq":2,"path":"/home/u/work","parent":"/home/u",
             "input":"/home/u/work","status":"ready","loading":false,"checking":false,
             "entries":[{"name":".git"},{"name":"Zeta"},{"name":"notes","target":"/mnt/data/notes"}],
             "total":3,"truncated":true,"can_confirm":true,
             "shortcuts":[{"kind":"default","path":"/home/u/work"},{"kind":"home","path":"/home/u"},
              {"kind":"root","path":"/"},{"kind":"recent","path":"/home/u/work/Zeta","label":"Zeta"}]}
            """#
        let snap = try JSONDecoder().decode(DirPickerSnapshot.self, from: Data(snapJSON.utf8))
        #expect(snap.pickerID == "dp-1" && snap.stateSeq == 2 && snap.path == "/home/u/work")
        #expect(snap.parent == "/home/u" && snap.truncated && snap.canConfirm)
        #expect(!snap.isStale && !snap.isClosed && snap.entries.count == 3)
        #expect(snap.entries[0].isHidden && snap.entries[2].linkTarget == "/mnt/data/notes")
        #expect(snap.shortcuts.count == 4 && snap.shortcuts[3].isRecent && snap.shortcuts[3].title == "Zeta")

        let closedJSON = #"""
            {"picker_id":"dp-1","state_seq":0,"closed":true,"path":"","parent":"","input":"",
             "status":"","loading":false,"checking":false,"entries":[],"total":0,"truncated":false,
             "shortcuts":[],"can_confirm":false}
            """#
        let closed = try JSONDecoder().decode(DirPickerSnapshot.self, from: Data(closedJSON.utf8))
        #expect(closed.isClosed && closed.entries.isEmpty)
        #expect(DirPath.lastSegment("/home/u/Zeta") == "Zeta" && DirPath.lastSegment("/") == "/")
    }

    /// 诊断文件列表中的 harness 可选字段：新核心带工具名，旧核心缺省时为 nil。
    @Test func diagFileHarnessDecoding() throws {
        let json = #"""
            {"files":[
             {"kind":"debug","harness":"agy","path":"/tmp/agy.log","size":128,"modified":1700000000000},
             {"kind":"debug","path":"/tmp/old.log","size":64,"modified":1700000000000}
            ]}
            """#
        let parsed = try JSONDecoder().decode(DiagFiles.self, from: Data(json.utf8))
        #expect(parsed.files.count == 2 && parsed.files[0].harness == "agy" && parsed.files[1].harness == nil)
    }
}

@Suite struct AgySettingsDecodingTests {
    /// Antigravity 设置里的 trustedWorkspaces 为 null 时解成空数组；没有已保存密码时 clearPassword 不标脏。
    @Test func agySettingsDecodesNullWorkspaces() throws {
        let json = #"""
            {"enableTerminalSandbox":true,"allowNonWorkspaceAccess":false,"artifactReviewPolicy":"",\#
            "useG1Credits":false,"orchestrator":{"planner":"","executor":""},\#
            "sandboxProxy":{"http":"","https":"","noProxy":"","username":"","hasPassword":false},\#
            "trustedWorkspaces":null,"customModelsConfig":"","gcp":{"project":"","location":""}}
            """#
        let parsed = try JSONDecoder().decode(AgySettings.self, from: Data(json.utf8))
        #expect(parsed.enableTerminalSandbox && parsed.trustedWorkspaces.isEmpty)
        var draft = AgySettingsDraft(parsed)
        draft.sandboxProxy.clearPassword = true
        #expect(!draft.isDirty(against: parsed))
    }

    /// 保存文本框带上读到的设置作为 base；草稿里没动的编排模型照原值（按 ID 写的不换成别的写法），留空的密码省略不编码。
    @Test func agySettingsSaveSendsBaseAndDraft() throws {
        let json = #"""
            {"enableTerminalSandbox":true,"allowNonWorkspaceAccess":false,"artifactReviewPolicy":"",\#
            "useG1Credits":false,"orchestrator":{"planner":"","executor":"gemini-4-neon-low",\#
            "executorModel":"gemini-4-neon","executorEffort":"low"},\#
            "sandboxProxy":{"http":"","https":"","noProxy":"","username":"","hasPassword":true},\#
            "trustedWorkspaces":["/w/a"],"customModelsConfig":"","gcp":{"project":"","location":""}}
            """#
        let base = try JSONDecoder().decode(AgySettings.self, from: Data(json.utf8))
        var draft = AgySettingsDraft(base)
        draft.trustedWorkspaces = ["/w/a", "/w/b"]
        let data = try JSONEncoder().encode(AgySettingsSaveParams(harness: "agy", base: base, draft: draft))
        let body = try #require(JSONSerialization.jsonObject(with: data) as? [String: Any])
        let sentBase = try #require(body["base"] as? [String: Any])
        #expect(sentBase["trustedWorkspaces"] as? [String] == ["/w/a"])
        #expect((sentBase["sandboxProxy"] as? [String: Any])?["hasPassword"] as? Bool == true)
        let sentDraft = try #require(body["draft"] as? [String: Any])
        #expect(sentDraft["trustedWorkspaces"] as? [String] == ["/w/a", "/w/b"])
        let orch = try #require(sentDraft["orchestrator"] as? [String: Any])
        #expect(orch["executorModel"] as? String == "gemini-4-neon" && orch["plannerModel"] as? String == "")
        let proxy = try #require(sentDraft["sandboxProxy"] as? [String: Any])
        #expect(proxy["password"] == nil && proxy["clearPassword"] == nil)
    }
}

@Suite struct CodexModelDecodingTests {
    /// Codex 工具描述解码与按 Harness.codex 查找。
    @Test func codexHarnessDecoding() throws {
        let json = #"""
            {"harnesses":[
             {"name":"codex","names":{"title":"Codex","short":"Codex","cli":"Codex CLI","command":"codex",
              "provider":"OpenAI"},"login":"code_or_url","files":{"instructions":"AGENTS.md",
              "global_rules":"~/.codex/AGENTS.md","config_dir":"~/.codex","agents":"~/.codex/agents",
              "skills":"~/.codex/skills","readonly_skills":[".agents/skills","~/.agents/skills"]},
              "relay":{"key_hint":"sk-…","url_optional":true},
              "caps":{"sandbox":true,"effort":"fixed","effort_levels":["low","medium","high","xhigh","max"]}}
            ]}
            """#
        let list = try JSONDecoder().decode(HarnessesReply.self, from: Data(json.utf8)).harnesses
        let codex = try #require(HarnessInfo.find(list, Harness.codex))
        #expect(codex.names.title == "Codex")
        #expect(codex.names.cli == "Codex CLI")
        #expect(codex.names.provider == "OpenAI")
        #expect(codex.login == HarnessInfo.loginCodeOrURL)
        #expect(codex.files.globalRules == "~/.codex/AGENTS.md")
        #expect(codex.relay.urlOptional)
        #expect(codex.caps.sandbox)
        #expect(codex.caps.effortLevels == ["low", "medium", "high", "xhigh", "max"])
    }

    /// 设备列表（DeviceInfo）解码 codex_relay / codex_used，并按工具名返回对应提示。
    @Test func deviceInfoCodexFields() throws {
        let json = #"""
            {"id":"d1","name":"dev","custom_name":"","original":"dev","target":"u@h","home":"/home/u",
             "default_cwd":"/home/u","via":"ssh","hostname":"h","fingerprint":"fp","off":false,
             "relay":"oai","used":"","claude_relay":"","claude_used":"42.5%",
             "agy_relay":"","agy_used":"","codex_relay":"oai","codex_used":"35%",
             "default_harness":"codex"}
            """#
        let dev = try JSONDecoder().decode(DeviceInfo.self, from: Data(json.utf8))
        #expect(dev.defaultHarness == Harness.codex)
        #expect(dev.codexRelay == "oai")
        #expect(dev.codexUsed == "35%")
        #expect(dev.hint(for: Harness.claude).contains("42.5%"))
        #expect(dev.hint(for: Harness.codex).contains("oai"))
        #expect(!dev.hint(for: Harness.claude).isEmpty)
        #expect(dev.hint(for: Harness.agy).isEmpty)
    }
}

@Suite struct HarnessPermissionDecodingTests {
    /// Codex 正交默认值与结构化权限模式选项解码。
    @Test func codexOrthogonalAndModeOptions() throws {
        let defaultsJSON = #"""
            {"model":"gpt-5.4","permissionMode":"full-auto","efforts":[],"effort":"high",\#
            "compactWindow":0,"approvalPolicy":"never","sandboxMode":"workspace-write"}
            """#
        let defaults = try JSONDecoder().decode(ConfigDefaults.self, from: Data(defaultsJSON.utf8))
        #expect(defaults.approvalPolicy == "never")
        #expect(defaults.sandboxMode == "workspace-write")

        let harnessJSON = #"""
            {"harnesses":[
              {"name":"codex","names":{"title":"Codex"},
               "permission_modes":["read-only","on-request","full-auto","danger-full-access"],
               "permission_mode_options":[
                 {"value":"read-only","label":"只读规划","risk":"plan"},
                 {"value":"danger-full-access","label":"完全放行","risk":"danger"}
               ],
               "approval_policies":[{"value":"on-request","label":"按需询问"}],
               "sandbox_modes":[{"value":"workspace-write","label":"工作区可写"}],
               "auto_compact_limit_scopes":[{"value":"total","label":"全量上下文"}],
               "caps":{"sandbox":true,"permission_rules":false,"dollar_skill_trigger":true}},
              {"name":"agy","names":{"title":"Antigravity"},
               "tool_permissions":["request-review","strict"],
               "tool_permission_options":[{"value":"request-review","label":"逐项审核"},{"value":"strict","label":"严格"}],
               "artifact_review_policies":[
                 {"value":"asks-for-review","label":"每次请你审查"},
                 {"value":"agent-decides","label":"由模型自行判断"}
               ],
               "caps":{"tool_permission":true}}
            ]}
            """#
        let list = try JSONDecoder().decode(HarnessesReply.self, from: Data(harnessJSON.utf8)).harnesses
        let codex = try #require(HarnessInfo.find(list, Harness.codex))
        #expect(!codex.caps.permissionRules && codex.caps.dollarSkillTrigger && codex.hasOrthogonalPermissions)
        #expect(codex.permissionModeLabel("read-only") == "只读规划")
        #expect(codex.permissionModeRisk("danger-full-access") == HarnessInfo.Option.riskDanger)
        #expect(codex.autoCompactLimitScopes.map(\.value) == ["total"])
        #expect(codex.autoCompactLimitScopes.first?.label == "全量上下文")
        #expect(codex.artifactReviewPolicies.isEmpty)
        let agy = try #require(HarnessInfo.find(list, Harness.agy))
        #expect(!agy.caps.dollarSkillTrigger && agy.resolvedToolPermissionOptions.map(\.label) == ["逐项审核", "严格"])
        #expect(agy.artifactReviewPolicies.map(\.value) == ["asks-for-review", "agent-decides"])
        #expect(agy.artifactReviewPolicies.map(\.label) == ["每次请你审查", "由模型自行判断"])
    }
}

@Suite struct UsageModelDecodingTests {
    /// 用量统计与各轮明细解码：包含累计区与缓存开关、缓存率及中枢拼好的单轮明细。
    @Test func usageWithTurnsAndCacheRate() throws {
        let json = #"""
            {"level":"normal","context":"42K / 100K · 42.0%","context_known":true,"context_estimated":false,\#
            "auto_compact_off":false,"compact_at":"","compactions":0,"model":"Opus","applied_effort":"high",\#
            "show_totals":true,"show_cache_read":true,"show_cache_write":false,"cache_hit_rate":"97.3%",\#
            "input":"3K","cache_read":"108K","cache_write":"0","output":"1.2K","cost":"$0.12",\#
            "cost_partial":false,"earlier":false,"turn_count":2,\#
            "turns":[{"n":2,"duration":"3 秒","cost":"$0.08",\#
            "detail":"输入 1K · 缓存读 60K (98.4%) · 输出 800"},\#
            {"n":1,"duration":"","cost":"—","detail":""}]}
            """#
        let usage = try JSONDecoder().decode(UsageInfo.self, from: Data(json.utf8))
        #expect(usage.showTotals)
        #expect(usage.showCacheRead)
        #expect(!usage.showCacheWrite)
        #expect(usage.cacheHitRate == "97.3%")
        #expect(usage.turnCount == 2)
        #expect(usage.turns.count == 2)
        #expect(usage.turns[0].number == 2)
        #expect(usage.turns[0].detail == "输入 1K · 缓存读 60K (98.4%) · 输出 800")
        #expect(usage.turns[1].detail.isEmpty)
    }
}
