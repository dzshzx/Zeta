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
             "effort":{"mode":"fixed","defaultLevels":["low","medium","high","xhigh","max"],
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
    }
}
