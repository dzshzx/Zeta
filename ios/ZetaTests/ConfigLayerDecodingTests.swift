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
    }
}
