import Foundation
import Testing
@testable import Zeta

/// 核心答的 JSON 解得成 Swift 的类型：新加、可缺省的字段两种情况都解得出来。
struct ModelDecodingTests {
    /// 只带必填字段的一份 chat.composer；extra 拼在对象末尾（比如 allow_all）。
    private func composerJSON(_ extra: String = "") -> Data {
        let usage = """
            {"level":"ok","context":"","context_known":false,"context_estimated":false,"auto_compact_off":false,\
            "compact_at":"","compactions":0,"model":"","applied_effort":"","input":"","cache_read":"",\
            "cache_write":"","output":"","cost":"","cost_estimated":false,"cost_partial":false,"earlier":false,\
            "turn_count":0,"turns":[]}
            """
        let model = """
            {"available":true,"harness":true,"chosen":"","chosen_name":"","in_use":"","latest":[],"older":[]}
            """
        let json = """
            {"text":"","rev":0,"ready":true,"uploading":false,"attachments":[],"problems":[],"too_large":false,\
            "process":false,"model":\(model),"effort":"","applied_effort":"","mode":"plan",\
            "modes":[{"value":"plan","name":"计划模式"}],"queued":[],"steering":false,"usage":\(usage)\(extra)}
            """
        return Data(json.utf8)
    }

    /// Antigravity 对话带本对话全部放行（开、锁定）。
    @Test func composerWithAllowAll() throws {
        let data = composerJSON(#","allow_all":{"on":true,"locked":true}"#)
        let state = try JSONDecoder().decode(ComposerState.self, from: data)
        #expect(state.mode == "plan")
        #expect(state.allowAll?.enabled == true)
        #expect(state.allowAll?.locked == true)
    }

    /// Claude Code 对话没有 allow_all，照样解得出来。
    @Test func composerWithoutAllowAll() throws {
        let state = try JSONDecoder().decode(ComposerState.self, from: composerJSON())
        #expect(state.allowAll == nil)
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
}
