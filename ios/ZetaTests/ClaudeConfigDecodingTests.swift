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

    /// ClaudeLocal 解码服务端下发的 compactWindows / autoCompactLimits / idleChoices，缺省或 null 时为空数组。
    @Test func claudeLocalChoiceListsDecoding() throws {
        let fullJSON = #"""
            {"autoCompact":true,"compactPercent":70,"compactPercents":[50,70],
             "compactWindows":[200000,500000],"autoCompactLimits":[100000,300000],
             "idleChoices":[5,30,0],"autoTitle":true,"cwd":"/work"}
            """#
        let full = try JSONDecoder().decode(ClaudeLocal.self, from: Data(fullJSON.utf8))
        #expect(full.compactWindows == [200_000, 500_000])
        #expect(full.autoCompactLimits == [100_000, 300_000])
        #expect(full.idleChoices == [5, 30, 0])

        let nullJSON = #"""
            {"autoCompact":false,"compactPercent":0,"compactPercents":[],
             "compactWindows":null,"autoCompactLimits":null,"idleChoices":null,
             "autoTitle":false,"cwd":"/w"}
            """#
        let legacy = try JSONDecoder().decode(ClaudeLocal.self, from: Data(nullJSON.utf8))
        #expect(legacy.compactWindows.isEmpty)
        #expect(legacy.autoCompactLimits.isEmpty)
        #expect(legacy.idleChoices.isEmpty)
    }

    /// ModelChoice.idName 解码与 shownName(isRelay:) 规则对齐。
    @Test func modelChoiceIdNameAndShownName() throws {
        let json = #"""
            {"source":"harness","models":[
              {"value":"opus","label":"Opus","id":"claude-opus-5-5","idName":"Opus 5.5","older":false},
              {"value":"custom-1","label":"Custom","id":"custom-1","idName":"custom-1","older":false},
              {"value":"sonnet","label":"Sonnet","id":"claude-sonnet-4-6","older":false}
            ]}
            """#
        let choices = try JSONDecoder().decode(ModelChoices.self, from: Data(json.utf8))
        #expect(choices.models[0].idName == "Opus 5.5")
        #expect(choices.models[0].shownName(isRelay: false) == "Opus 5.5")
        #expect(choices.models[0].shownName(isRelay: true) == "Opus")
        #expect(choices.models[1].shownName(isRelay: false) == "Custom")
        #expect(choices.models[2].idName == nil)
        #expect(choices.models[2].shownName(isRelay: false) == "Sonnet")
    }

    /// ConfigLabels.readableModel 对齐 hub/chat.ReadableModel：标准 ID、-thinking、历史倒序 ID 与内置别名。
    @Test func readableModelFormatting() {
        let cases: [(String, String)] = [
            ("claude-opus-5-5", "Opus 5.5"),
            ("claude-haiku-4-5-20251001", "Haiku 4.5"),
            ("claude-opus-5-5[1m]", "Opus 5.5 (1M)"),
            ("claude-opus-4-6-thinking", "Opus 4.6 (Thinking)"),
            ("claude-3-5-sonnet-20241022", "Sonnet 3.5"),
            ("claude-3-7-sonnet-20250219", "Sonnet 3.7"),
            ("claude-3-opus-20240229", "Opus 3"),
            ("claude-3-5-sonnet-20241022[1m]", "Sonnet 3.5 (1M)"),
            ("opus", "Opus"),
            ("OPUS", "Opus"),
            ("sonnet", "Sonnet"),
            ("haiku", "Haiku"),
            ("fable", "Fable"),
            ("flash_lite", "Flash Lite"),
            ("flash", "Flash"),
            ("pro", "Pro"),
            ("gpt-5.4", "GPT-5.4"),
            ("gpt-5.3-codex", "GPT-5.3 Codex"),
            ("gpt-5.2-codex", "GPT-5.2 Codex"),
            ("inherit", "inherit"),
            ("gpt", "gpt"),
            ("", ""),
            ("   ", "")
        ]
        for (input, want) in cases {
            #expect(ConfigLabels.readableModel(input) == want)
        }
    }

    /// 认得的思考强度含 none（排在 low 前，有自己的说法）；没声明档位时的默认菜单不含它。
    @Test func effortLevelsKnowNoneButFallbackOmitsIt() {
        #expect(ConfigLabels.effortLevels == ["none", "low", "medium", "high", "xhigh", "max", "ultra"])
        #expect(ConfigLabels.fallbackEffortLevels == ["low", "medium", "high", "xhigh", "max", "ultra"])
        #expect(["不思考", "None"].contains(ConfigLabels.effort("none")))
    }
}
