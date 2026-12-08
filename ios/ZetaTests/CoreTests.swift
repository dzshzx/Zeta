import Foundation
import Testing
@testable import Zeta

/// 核心桥的冒烟测试：在模拟器上真起 Go 核心（测试跑在 App 进程里，App 已经起过，再起一次直接可用），
/// 核对静态库链进来了、C 接口和 JSON 的两头对得上。核心的行为由 Go 的测试管（hub/mobile）。
@MainActor
struct CoreTests {
    private func core() throws -> Core {
        try Core.start(
            dir: FileManager.default.temporaryDirectory,
            seed: Data(repeating: 7, count: 32),
            lang: "zh-Hans",
            device: "test"
        ) {}
    }

    @Test func publicKeyAndState() throws {
        let core = try core()
        struct Key: Decodable { let `public`: String }
        let key = try core.call("key", as: Key.self)
        #expect(key.public.hasPrefix("ssh-ed25519 "))
        let delta = try core.call("state.delta", ["since": 0], as: StateDelta.self)
        #expect(delta.full)
        let state = CoreState.empty.applying(delta)
        #expect(state.foregroundChat() == nil)
        #expect(state.conversations.isEmpty)
    }

    @Test func refusalsThrow() throws {
        let core = try core()
        #expect(throws: Core.Failure.self) { try core.call("no-such-method") }
        #expect(throws: Core.Failure.self) { try core.call("interrupt") }
    }

    @Test func markdownBlocks() {
        let text = "# 标题\n看这里：\n```go\nfmt.Println(1)\n```\n- [x] 做完\n\n"
            + "| a | b |\n|---|---|\n| 1 | 2 |\n\n---\n$$x^2$$"
        let blocks = MarkdownBlock.parse(text)
        #expect(blocks == [
            .heading(1, "标题"), .paragraph("看这里："), .code(language: "go", text: "fmt.Println(1)"),
            .list([.init(depth: 0, number: nil, checked: true, text: "做完")]),
            .table(header: ["a", "b"], rows: [["1", "2"]]), .rule, .math("x^2")
        ])
    }

    /// 公式的绘制清单从核心解得出来（JSON 两头对得上），字、线都在。
    @Test func mathLayout() throws {
        let core = try core()
        let list = try core.call("math", ["tex": "\\frac{1}{2}", "display": true], as: MathList.self)
        #expect(list.width > 0 && list.height > 0)
        #expect(list.items?.contains { $0.kind == .glyph && $0.char != nil && $0.font != nil } == true)
        #expect(list.items?.contains { $0.kind == .line && ($0.thickness ?? 0) > 0 } == true)
        struct Font: Decodable { let id: String }
        #expect(try core.call("math.fonts", as: [Font].self).count == 20)
    }

    /// 行内的 \( \) 拆成公式，行内代码里的、没配上的不算。
    @Test func inlineMath() {
        #expect(MathText.segments(#"面积 \(\pi r^2\) 和 `\(x\)`"#) == [
            .text("面积 "), .math(#"\pi r^2"#), .text(#" 和 `\(x\)`"#)
        ])
        #expect(MathText.segments(#"没配上 \(x"#) == [.text(#"没配上 \(x"#)])
    }
}

/// state.delta 增量协议解码与状态合并：全量快照、6 个可省略大字段三态语义、对话移除与流式条目追加。
@Suite struct StateDeltaTests {
    private func decodeDelta(_ json: String) throws -> StateDelta {
        try JSONDecoder().decode(StateDelta.self, from: Data(json.utf8))
    }

    private func chatJSON(
        convID: String,
        title: String = "标题",
        busy: Bool = false,
        items: String = "[]",
        finished: String = "[]",
        extra: String = ""
    ) -> String {
        """
        {"conv_id":"\(convID)","backend":"dev-1","session":"s-\(convID)","title":"\(title)",\
        "device":"box","cwd":"/w","opening":false,"problem":"","link_problem":"","connected":true,\
        "busy":\(busy),"blocked":false,"status":"","model":"","earlier":0,"items":\(items),\
        "process":true,"finished":\(finished)\(extra)}
        """
    }

    private var sampleComposerJSON: String {
        let usage = """
            {"level":"ok","context":"","context_known":false,"context_estimated":false,"auto_compact_off":false,\
            "compact_at":"","compactions":0,"model":"","applied_effort":"","show_totals":false,\
            "show_cache_read":false,"show_cache_write":false,"cache_hit_rate":"","input":"","cache_read":"",\
            "cache_write":"","output":"","cost":"","cost_partial":false,"earlier":false,"turn_count":0,"turns":[]}
            """
        let model = """
            {"available":true,"can_open":true,"harness":true,"chosen":"opus","chosen_name":"Opus",\
            "in_use":"Opus","in_use_default":false,"latest":[],"older":[]}
            """
        return """
            {"text":"草稿","rev":1,"ready":true,"uploading":false,"attachments":[],"problems":[],"too_large":false,\
            "process":true,"model":\(model),"effort":"high","applied_effort":"high","mode":"default",\
            "mode_label":"默认","modes":[],"queued":[],"steering":false,"usage":\(usage)}
            """
    }

    private var populatedLargeFields: String {
        """
        ,"prompts":[{"kind":"permission","request_id":"req-1"}],\
        "tasks":[{"id":"t1","kind":"command","description":"跑测试","started_at":1,"state":"running",\
        "running":true,"readable":true}],\
        "todos":[{"key":"td-1","content":"修协议","active_form":"正在修协议","status":"in_progress"}],\
        "artifacts":[{"name":"plan.md","size":64}],\
        "swarm":{"title":"协同组","members":[]},\
        "agent_tree":{"mode":"boost","boostKind":"coding","title":"深度编码","hasNonSwarm":true,\
        "totalNodes":2,"activeCount":1,"roots":[{"id":"n-1","role":"协调","status":"running"}]},\
        "active_tasks":2,"watched_rev":7,\
        "composer":\(sampleComposerJSON)
        """
    }

    private func fullSnapshotJSON(
        seq: UInt64 = 3,
        foreground: String = "c-1",
        conversations: String
    ) -> String {
        let devices = """
            [{"id":"dev-1","name":"box","target":"u@box","home":"/home/u","off":false,\
            "fingerprint":"fp1","needs_debian":true},\
            {"id":"dev-2","name":"old","target":"u@old","home":"/home/u","off":false,"fingerprint":"fp2"}]
            """
        let side = """
            {"searching":false,"search":"","background":[],\
            "alerts":[{"backend":"dev-1","id":"s-c-2","title":"后台","kind":"finished"}],\
            "failed":"临时失败"}
            """
        return """
            {"seq":\(seq),"base_seq":0,"full":true,"cursor":"cur-3","state":{\
            "seq":\(seq),"devices":\(devices),"local_name":"工作机","listed":"","backend":"dev-1",\
            "sessions":[],"problem":"","foreground_conv_id":"\(foreground)",\
            "conversations":[\(conversations)],"side":\(side)}}
            """
    }

    /// 全量快照解码 devices.needs_debian、foreground_conv_id 与 conversations，经 foregroundChat() 查找前台对话。
    @Test func fullSnapshotAndDeviceNeedsDebian() throws {
        let conv1 = chatJSON(convID: "c-1", title: "前台", extra: populatedLargeFields)
        let conv2 = chatJSON(convID: "c-2", title: "后台", finished: #"["已完成"]"#)
        let delta = try decodeDelta(fullSnapshotJSON(conversations: "\(conv1),\(conv2)"))
        #expect(delta.full)
        #expect(delta.cursor == "cur-3")

        let state = CoreState.empty.applying(delta)
        #expect(state.seq == 3)
        #expect(state.localName == "工作机")
        #expect(state.devices.count == 2)
        #expect(state.devices[0].needsDebian)
        #expect(!state.devices[1].needsDebian)
        #expect(state.foregroundConvID == "c-1")
        let fgChat = try #require(state.foregroundChat())
        #expect(fgChat.title == "前台")
        #expect(fgChat.prompts.count == 1)
        #expect(fgChat.tasks.count == 1)
        #expect(fgChat.todos.count == 1)
        #expect(fgChat.artifacts?.count == 1)
        #expect(fgChat.swarm?.title == "协同组")
        #expect(fgChat.agentTree?.title == "深度编码")
        #expect(fgChat.activeTasks == 2 && fgChat.watchedRev == 7)
        #expect(fgChat.hasRunningWork && fgChat.endNeedsConfirm)
        #expect(fgChat.composer?.text == "草稿")
    }

    /// 增量补丁省略 6 个大字段时保留旧值，显式写出 [] 或 null 时清空，且未携带的瞬态事件自动清零。
    @Test func patchOmittedPreservesAndExplicitClears() throws {
        let conv1 = chatJSON(convID: "c-1", title: "前台", busy: true, extra: populatedLargeFields)
        let conv2 = chatJSON(convID: "c-2", title: "后台", finished: #"["已完成"]"#)
        let initial = CoreState.empty.applying(try decodeDelta(fullSnapshotJSON(conversations: "\(conv1),\(conv2)")))

        // 增量 1：只改 c-1 标量字段，6 个大字段全部省略，不带 side。
        let patchOmitted = chatJSON(convID: "c-1", title: "前台-更新", busy: false)
        let delta1 = try decodeDelta("""
            {"seq":4,"base_seq":3,"full":false,"cursor":"cur-4","conversations":[\(patchOmitted)]}
            """)
        let afterOmitted = initial.applying(delta1)
        let kept = try #require(afterOmitted.foregroundChat())
        #expect(kept.title == "前台-更新")
        #expect(!kept.busy)
        #expect(kept.prompts.count == 1)
        #expect(kept.tasks.count == 1)
        #expect(kept.todos.count == 1)
        #expect(kept.artifacts?.count == 1)
        #expect(kept.swarm?.title == "协同组")
        #expect(kept.agentTree?.title == "深度编码")
        #expect(kept.composer?.text == "草稿")
        #expect(afterOmitted.side.alerts.isEmpty)
        #expect(afterOmitted.side.failed.isEmpty)
        #expect(afterOmitted.conversation(id: "c-2")?.finished.isEmpty == true)

        // 增量 2：7 个大字段全部显式清空（[] / null）。
        let clearedFields = #"""
            ,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"agent_tree":null,"composer":null
            """#
        let patchCleared = chatJSON(convID: "c-1", title: "前台-清空", extra: clearedFields)
        let delta2 = try decodeDelta("""
            {"seq":5,"base_seq":4,"full":false,"cursor":"cur-5","conversations":[\(patchCleared)]}
            """)
        let afterClear = afterOmitted.applying(delta2)
        let cleared = try #require(afterClear.foregroundChat())
        #expect(cleared.prompts.isEmpty)
        #expect(cleared.tasks.isEmpty)
        #expect(cleared.todos.isEmpty)
        #expect(cleared.artifacts?.isEmpty == true)
        #expect(cleared.swarm == nil)
        #expect(cleared.agentTree == nil)
        #expect(cleared.composer == nil)
    }

    /// removed_conv_ids 移除已关闭对话，foreground_conv_id 切空后 foregroundChat() 返回 nil。
    @Test func removedConversationsAndForegroundSwitch() throws {
        let conv1 = chatJSON(convID: "c-1", title: "一")
        let conv2 = chatJSON(convID: "c-2", title: "二")
        let initial = CoreState.empty.applying(try decodeDelta(fullSnapshotJSON(conversations: "\(conv1),\(conv2)")))

        let switchDelta = try decodeDelta("""
            {"seq":4,"base_seq":3,"full":false,"foreground_conv_id":"c-2","removed_conv_ids":["c-1"]}
            """)
        let switched = initial.applying(switchDelta)
        #expect(switched.conversations.map(\.convID) == ["c-2"])
        #expect(switched.foregroundChat()?.title == "二")

        let closeDelta = try decodeDelta("""
            {"seq":5,"base_seq":4,"full":false,"foreground_conv_id":"","removed_conv_ids":["c-2"]}
            """)
        let closed = switched.applying(closeDelta)
        #expect(closed.conversations.isEmpty)
        #expect(closed.foregroundChat() == nil)
    }

    /// ItemsChange 增量支持回答正文 append、工作组思考步骤 append、splice，以及越界时报告需重同步。
    @Test func itemsChangeAppendSpliceAndMismatch() throws {
        let fullItems = """
            [{"full":true,"at":0,"remove":0,"items":[\
            {"kind":"answer","id":"a1","text":"你好"},\
            {"kind":"work","id":"w1","text":"","steps":[\
            {"kind":"thinking","id":"st1","text":"思","running":true,"name":"","status":"","result":""}]}]}]
            """
        let conv = chatJSON(convID: "c-1", items: fullItems)
        let initial = CoreState.empty.applying(try decodeDelta(fullSnapshotJSON(conversations: conv)))
        #expect(initial.foregroundChat()?.resolvedItems.count == 2)

        let appendItems = """
            [{"full":false,"at":0,"remove":0,"append":{"id":"a1","text":"世界"}},\
            {"full":false,"at":1,"remove":0,"append":{"id":"w1","step_id":"st1","text":"考"}},\
            {"full":false,"at":2,"remove":0,"items":[{"kind":"notice","id":"n1","text":"完成"}]}]
            """
        let patch = chatJSON(convID: "c-1", items: appendItems)
        let delta = try decodeDelta("""
            {"seq":4,"base_seq":3,"full":false,"conversations":[\(patch)]}
            """)
        let applied = initial.applyDelta(delta)
        #expect(applied.itemsOK)
        let items = applied.state.foregroundChat()?.resolvedItems ?? []
        #expect(items.count == 3)
        #expect(items[0].text == "你好世界")
        #expect(items[1].steps?.first?.text == "思考")
        #expect(items[2].text == "完成")

        let badItems = #"[{"full":false,"at":9,"remove":0,"append":{"id":"a1","text":"!"}}]"#
        let badPatch = chatJSON(convID: "c-1", items: badItems)
        let badDelta = try decodeDelta("""
            {"seq":5,"base_seq":4,"full":false,"conversations":[\(badPatch)]}
            """)
        #expect(!applied.state.applyDelta(badDelta).itemsOK)
    }

    /// ItemsChange 的 step_patch 支持更新工作组已有单步与尾部追加新步骤，并正确解码 Step.hasDetail。
    @Test func itemsChangeStepPatchAndHasDetail() throws {
        let fullItems = """
            [{"full":true,"at":0,"remove":0,"items":[\
            {"kind":"work","id":"w1","text":"","steps":[\
            {"kind":"tool","id":"t1","text":"","running":false,\
            "name":"Read","status":"running","result":"","has_detail":true}]}]}]
            """
        let fullChat = chatJSON(convID: "c-1", items: fullItems)
        let initial = CoreState.empty.applying(try decodeDelta(fullSnapshotJSON(conversations: fullChat)))
        let firstStep = initial.foregroundChat()?.resolvedItems.first?.steps?.first
        #expect(firstStep?.hasDetail == true)
        #expect(firstStep?.hasExpandableContent == true)

        let patchItems = """
            [{"full":false,"at":0,"remove":0,"step_patch":{\
            "id":"w1",\
            "updates":[{"index":0,"step":{\
            "kind":"tool","id":"t1","text":"","running":false,\
            "name":"Read","status":"success","result":"ok","has_detail":true}}],\
            "append":[{\
            "kind":"tool","id":"t2","text":"","running":false,"name":"Bash","status":"running","result":""}]}}]
            """
        let patchDelta = try decodeDelta("""
            {"seq":4,"base_seq":3,"full":false,"conversations":[\(chatJSON(convID: "c-1", items: patchItems))]}
            """)
        let patched = initial.applyDelta(patchDelta)
        #expect(patched.itemsOK)
        let steps = patched.state.foregroundChat()?.resolvedItems.first?.steps ?? []
        #expect(steps.count == 2)
        #expect(steps[0].status == "success")
        #expect(steps[0].result == "ok")
        #expect(steps[1].id == "t2")
        #expect(steps[1].hasExpandableContent == false)

        let badStepPatch = """
            [{"full":false,"at":0,"remove":0,"step_patch":{"id":"w1",\
            "updates":[{"index":9,"step":{\
            "kind":"tool","id":"t1","text":"","running":false,"name":"Read","status":"success","result":""}}]}}]
            """
        let badDelta = try decodeDelta("""
            {"seq":5,"base_seq":4,"full":false,"conversations":[\(chatJSON(convID: "c-1", items: badStepPatch))]}
            """)
        #expect(!patched.state.applyDelta(badDelta).itemsOK)
    }
}
