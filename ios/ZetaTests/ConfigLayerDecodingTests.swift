import Foundation
import Testing
@testable import Zeta

/// 配置三层归位契约解码：DeviceDefaults、OrchestratorModel、McpServer.state、PermissionsPage.version 与 BulkChange.summary。
@Suite struct ConfigLayerDecodingTests {
    @Test func deviceDefaultsAndOrchestratorModels() throws {
        let defaultsJSON = #"""
            {"defaults":{"model":"opus","permissionMode":"default","efforts":[],"effort":"high","compactWindow":0},
             "local":{"autoCompact":false,"compactPercent":80,"compactPercents":[50,80],"autoTitle":true,"cwd":"/w"}}
            """#
        let deviceDefaults = try JSONDecoder().decode(DeviceDefaults.self, from: Data(defaultsJSON.utf8))
        #expect(deviceDefaults.defaults.model == "opus")
        #expect(!deviceDefaults.local.autoCompact)
        #expect(deviceDefaults.local.cwd == "/w")

        let choicesJSON = #"""
            {"source":"harness","models":[],
             "orchestratorModels":[{"value":"gemini-4-pro","label":"Pro","id":"models/gemini-4-pro",
              "effortLevels":["low","high"],"defaultEffort":"high"}]}
            """#
        let choices = try JSONDecoder().decode(ModelChoices.self, from: Data(choicesJSON.utf8))
        #expect(choices.orchestratorModels.count == 1)
        #expect(choices.orchestratorModels[0].matches("models/gemini-4-pro"))
        #expect(choices.orchestratorModels[0].matches("gemini-4-pro"))
        #expect(!choices.orchestratorModels[0].matches(""))
        #expect(choices.orchestratorModels[0].effortLevels == ["low", "high"])
        #expect(choices.orchestratorModels[0].defaultEffort == "high")
        #expect(choices.orchestratorModels[0].resolvedEffort(current: "low") == "low")
        #expect(choices.orchestratorModels[0].resolvedEffort(current: "medium") == "high")
        let noHighJSON = #"{"value":"flash","label":"Flash","effortLevels":["low","medium"]}"#
        let noHigh = try JSONDecoder().decode(OrchestratorModel.self, from: Data(noHighJSON.utf8))
        #expect(noHigh.resolvedEffort(current: "high") == "low")

        let emptyChoices = try JSONDecoder().decode(ModelChoices.self, from: Data(#"{"source":"unknown"}"#.utf8))
        #expect(emptyChoices.orchestratorModels.isEmpty)
    }

    @Test func mcpStateAndPermissionsVersionSummary() throws {
        let mcpJSON = #"""
            [{"name":"gh","scope":"user","type":"http","url":"https://mcp.example","command":"",
              "args":[],"envKeys":[],"headerKeys":[],"bearer":false,"authHeader":false,"oauth":false,
              "shadowedBy":"local","state":{"state":"shadowed","issue":"已被覆盖"}},
             {"name":"fs","scope":"user","type":"stdio","url":"","command":"npx",
              "args":[],"envKeys":[],"headerKeys":[],"bearer":false,"authHeader":false,"oauth":false,
              "shadowedBy":""}]
            """#
        let servers = try JSONDecoder().decode([McpServer].self, from: Data(mcpJSON.utf8))
        #expect(servers[0].state == McpState(state: "shadowed", issue: "已被覆盖"))
        #expect(servers[1].state == nil)

        let permJSON = #"""
            {"version":"v-abc","rules":[],"builtin":[],
             "builtinBulk":{"enable":{"add":[],"remove":[],"summary":"全部开启摘要"},
                            "disable":{"add":[],"remove":[]}},
             "servers":[],"serverTools":[],"focus":null}
            """#
        let perm = try JSONDecoder().decode(PermissionsPage.self, from: Data(permJSON.utf8))
        #expect(perm.version == "v-abc")
        #expect(perm.builtinBulk.enable.summary == "全部开启摘要")
        #expect(perm.builtinBulk.disable.summary.isEmpty)
        #expect(perm.autoMode == nil)
        #expect(perm.additionalDirectories.isEmpty)
        #expect(perm.disableBypassPermissionsMode.isEmpty)
    }

    @Test func harnessCapsAndHooksDecoding() throws {
        let harnessJSON = #"""
            {"harnesses":[
              {"name":"claude","names":{"title":"Claude Code"},
               "caps":{"permission_extras":true,"hook_toggle":"global","pages":["agy_plugins","agy_hooks"]},
               "hook_events":["PreToolUse","PostToolUse"]},
              {"name":"codex","names":{"title":"Codex"},
               "caps":{"auto_compact_limit":true,"skill_toggle":true,"subagent_effort":true,
                "effort":"per_model","hook_toggle":"global","pages":["agy_plugins","agy_hooks"]},
               "hook_events":["PreToolUse","Stop"],"effort_menu":["low","medium","ultra"]}
            ]}
            """#
        let harnesses = try JSONDecoder().decode(HarnessesReply.self, from: Data(harnessJSON.utf8)).harnesses
        let claude = try #require(HarnessInfo.find(harnesses, Harness.claude))
        #expect(claude.caps.permissionExtras)
        #expect(claude.caps.hookToggle == HarnessInfo.hookToggleGlobal)
        #expect(claude.hookEvents == ["PreToolUse", "PostToolUse"])
        let codex = try #require(HarnessInfo.find(harnesses, Harness.codex))
        #expect(codex.caps.autoCompactLimit)
        #expect(codex.caps.effortLevels.isEmpty)
        #expect(codex.hookEvents == ["PreToolUse", "Stop"])
        #expect(codex.effortMenu == ["low", "medium", "ultra"])
        #expect(claude.effortMenu.isEmpty)

        let hooksJSON = #"{"userPath":"/u/settings.json","disabled":true,"hooks":[]}"#
        let hooks = try JSONDecoder().decode(AgyHooksView.self, from: Data(hooksJSON.utf8))
        #expect(hooks.disabled)
    }

    @Test func defaultsMemoryAndPermissionExtrasDecoding() throws {
        let defaultsJSON = #"""
            {"model":"gpt-5.4","permissionMode":"on-request","efforts":[],"effort":"high",
             "compactWindow":0,"autoCompactTokenLimit":200000,"autoCompactTokenLimitScope":"body_after_prefix"}
            """#
        let defaults = try JSONDecoder().decode(ConfigDefaults.self, from: Data(defaultsJSON.utf8))
        #expect(defaults.autoCompactTokenLimit == 200_000)
        #expect(defaults.autoCompactTokenLimitScope == "body_after_prefix")

        let memJSON = #"""
            {"autoMemory":true,"autoDream":true,"forcedOff":false,"customDir":"",
             "instructions":{"path":"/u/CLAUDE.md","exists":true,"size":10},
             "projects":[],"selected":"","dir":"","index":null,"files":[]}
            """#
        let memory = try JSONDecoder().decode(MemoryPage.self, from: Data(memJSON.utf8))
        #expect(memory.autoDream)

        let permJSON = #"""
            {"version":"v2","rules":[],"builtin":[],
             "builtinBulk":{"enable":{"add":[],"remove":[]},"disable":{"add":[],"remove":[]}},
             "servers":[],"serverTools":[],"focus":null,
             "autoMode":{"allow":["Read"],"environment":["ci"],"hard_deny":["rm -rf"],"soft_deny":["curl"]},
             "additionalDirectories":["/extra/a","/extra/b"],
             "disableBypassPermissionsMode":"disable"}
            """#
        let perm = try JSONDecoder().decode(PermissionsPage.self, from: Data(permJSON.utf8))
        #expect(perm.autoMode?.allow == ["Read"])
        #expect(perm.autoMode?.environment == ["ci"])
        #expect(perm.autoMode?.hardDeny == ["rm -rf"])
        #expect(perm.autoMode?.softDeny == ["curl"])
        #expect(perm.additionalDirectories == ["/extra/a", "/extra/b"])
        #expect(perm.disableBypassPermissionsMode == "disable")
    }
}
