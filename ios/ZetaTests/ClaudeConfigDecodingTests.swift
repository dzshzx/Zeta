import Foundation
import Testing
@testable import Zeta

/// claudecfg 统一思考强度配置投影解码测试。
struct ClaudeConfigDecodingTests {
    /// claudecfg.defaults 携带的 EffortConfig / EffortRow 解码与 effortParams 构造。
    @Test func deviceDefaultsEffortConfigDecoding() throws {
        let json = #"""
            {"defaults":{"model":"opus","permissionMode":"default",
              "efforts":[{"model":"claude-opus-5-5","level":"xhigh"}],"effort":"medium","compactWindow":0},
             "local":{"autoCompact":true,"compactPercent":0,"compactPercents":[50,70],"autoTitle":true,"cwd":"/w"},
             "effort":{"mode":"fixed",
              "rows":[{"model":"claude-opus-5-5","title":"Opus 5.5","value":"xhigh",
                "levels":["low","medium","high","xhigh","max"]},
               {"model":"claude-legacy-off","title":"Legacy","value":"high","levels":[]},
               {"model":"","value":"medium","levels":["low","medium","high","xhigh","max"]}]}}
            """#
        let parsed = try JSONDecoder().decode(DeviceDefaults.self, from: Data(json.utf8))
        let effort = try #require(parsed.effort)
        #expect(effort.mode == "fixed")
        #expect(effort.rows.count == 3)
        #expect(effort.rows[0].title == "Opus 5.5")
        #expect(effort.rows[1].levels.isEmpty)
        #expect(effort.rows[2].model.isEmpty)
        #expect(effort.rows[2].value == "medium")
        #expect(parsed.defaults.effortParams["model"] as? String == "opus")
        #expect(parsed.defaults.effortParams["effort"] as? String == "medium")
        #expect(!effort.inlineClearable)
    }

    /// Codex 独立思考强度投影解码 inlineClearable=true 与允许档位。
    @Test func codexStandaloneEffortDecoding() throws {
        let json = #"""
            {"mode":"per_model","rows":[],"inlineValue":"high",
             "inlineLevels":["low","medium","high","xhigh"],"inlineClearable":true}
            """#
        let effort = try JSONDecoder().decode(EffortConfig.self, from: Data(json.utf8))
        #expect(effort.mode == "per_model")
        #expect(effort.inlineValue == "high")
        #expect(effort.inlineLevels == ["low", "medium", "high", "xhigh"])
        #expect(effort.inlineClearable)
    }
}
