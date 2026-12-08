import Foundation
import Testing
@testable import Zeta

/// config.agents.list 的一项解得出思考强度（照 helper/coreapi/config.go 的 JSON），编辑页的草稿照原值带上、交回时原样写回。
struct SubagentTests {
    private func decode(_ json: String) throws -> Subagent {
        try JSONDecoder().decode(Subagent.self, from: Data(json.utf8))
    }

    @Test func decodesEffort() throws {
        let agent = try decode(#"""
            {"file":"fast.md","name":"fast","description":"快速检查","model":"haiku","effort":"low",
             "tools":null,"prompt":"p","extraKeys":["color"],"sha":"s1"}
            """#)
        #expect(agent.effort == "low")
        #expect(agent.extraKeys == ["color"])
        let draft = AgentDraft(agent, builtinTools: ["Read"])
        #expect(draft.effort == "low")
        #expect(draft.params["effort"] as? String == "low")
        #expect(agent.params["effort"] as? String == "low")
    }

    /// 不认得的档位照原值显示；旧版核心不给 effort 时当没写。
    @Test func unknownAndMissingEffort() throws {
        let unknown = try decode(#"""
            {"file":"a.md","name":"a","description":"d","model":"","effort":"turbo",
             "tools":["Read"],"prompt":"","extraKeys":null,"sha":"s"}
            """#)
        #expect(AgentDraft(unknown, builtinTools: ["Read"]).effort == "turbo")
        #expect(AgentDraft.effortLabel("turbo") == "turbo")
        let old = try decode(#"""
            {"file":"a.md","name":"a","description":"d","model":"","tools":null,"prompt":"","extraKeys":null,"sha":"s"}
            """#)
        #expect(old.effort == nil)
        #expect(AgentDraft(old, builtinTools: ["Read"]).effort.isEmpty)
        #expect(old.params["effort"] as? String == "")
    }

    @Test func subagentPageDecodesOptionalError() throws {
        let missing = try JSONDecoder().decode(
            SubagentPage.self,
            from: Data(#"""
                {"meta":null,"state":"failed","prompt":"修单测","tool_uses":1,"running":false,
                 "failure":"","items":[],"rev":1,"watched":true}
                """#.utf8))
        #expect(missing.error.isEmpty)

        let withError = try JSONDecoder().decode(
            SubagentPage.self,
            from: Data(#"""
                {"meta":null,"state":"failed","prompt":"修单测","tool_uses":1,"running":false,
                 "failure":"","error":"子代理执行失败","items":[],"rev":2,"watched":true}
                """#.utf8))
        #expect(withError.error == "子代理执行失败")
    }
}
