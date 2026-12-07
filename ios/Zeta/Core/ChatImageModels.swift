import Foundation

// 聊天图片与回答内 Markdown 图片分组模型（hub/chat/items 的 AnswerImages、Image 与 image 方法结果 Picture）。

/// 回答正文里用 Markdown 引用的图片拆解结果（items.AnswerImages）：去图后的正文与按空行分组的图片列表。
struct AnswerImages: Decodable, Sendable, Hashable {
    let text: String
    private let rawGroups: [[ChatImage]]?

    var groups: [[ChatImage]] { rawGroups ?? [] }

    enum CodingKeys: String, CodingKey {
        case text
        case rawGroups = "groups"
    }

    init(text: String, groups: [[ChatImage]] = []) {
        self.text = text
        rawGroups = groups
    }
}

/// 聊天里的一张图（items.Image）：怎么取由 kind 定，image 方法照它取。
struct ChatImage: Decodable, Sendable, Hashable {
    let kind: String
    let key: String?
    let data: String?
    let file: String?
    let ref: String?
    let path: String?
    let url: String?
    let version: String?
    let original: String?
    /// 会话记录里的图只要缩略图时最长边最多多少像素（同 items.Image.MaxEdge，核心推来的条目里没有）；nil 是原图。
    var maxEdge: Int?
    /// 会话记录里的图只要缩略图时短边至少多少像素（同 items.Image.MinEdge，核心推来的条目里没有）；nil 不按短边限制。
    var minEdge: Int?

    enum CodingKeys: String, CodingKey {
        case kind, key, data, file, ref, path, url, version, original
        case maxEdge = "max_edge"
        case minEdge = "min_edge"
    }

    /// 同一张图只取一次（同 items.Image.CacheKey）；file 带 version 时纳入缓存键，文件覆写后自动刷新。
    var cacheKey: String {
        switch kind {
        case "inline":
            "inline:" + (key ?? "")
        case "file":
            if let version = version.nonEmpty {
                "file:" + (path ?? "") + "@" + version
            } else {
                "file:" + (path ?? "")
            }
        case "remote":
            "remote:" + (url ?? "")
        case "linked":
            if let version = version.nonEmpty {
                "linked:" + (url ?? "") + "@" + version
            } else {
                "linked:" + (url ?? "")
            }
        default:
            sessionCacheKey
        }
    }

    private var sessionCacheKey: String {
        let base = "session:" + (file ?? "") + "#" + (ref ?? "")
        if let min = minEdge, min > 0 {
            if let max = maxEdge, max > 0 {
                return base + "@min\(min)-max\(max)"
            }
            return base + "@min\(min)"
        }
        return base + (maxEdge.map { "@\($0)" } ?? "")
    }

    /// 网络上的图：取它会把 IP 交给对方，等用户点一下（或设置里开了自动加载）。
    var remote: Bool {
        kind == "remote"
            || (kind == "linked" && (url?.hasPrefix("https://") == true || url?.hasPrefix("http://") == true))
    }

    func params(subagentID: String? = nil) -> [String: any Sendable] {
        var out: [String: any Sendable] = ["kind": kind]
        switch kind {
        case "inline":
            out["key"] = key ?? ""
        case "session":
            out["file"] = file ?? ""
            out["ref"] = ref ?? ""
            out["max_edge"] = maxEdge ?? 0
            out["min_edge"] = minEdge ?? 0
        case "file":
            out["path"] = path ?? ""
        case "remote":
            out["url"] = url ?? ""
        default:
            out["url"] = url ?? ""
            if let path = path.nonEmpty { out["path"] = path }
        }
        if let subagentID = subagentID.nonEmpty {
            out["subagent_id"] = subagentID
        }
        return out
    }

    /// 这张会话记录里的图短边不少于 minEdge、最长边不超过 maxEdge 像素的缩略图（别的种类原样）：和原图分开取、分开缓存。
    func thumbnail(minEdge: Int = 0, maxEdge: Int) -> ChatImage {
        guard kind == "session" else { return self }
        var small = self
        small.minEdge = minEdge > 0 ? minEdge : nil
        small.maxEdge = maxEdge
        return small
    }
}

/// image 的结果。
struct Picture: Decodable, Sendable {
    let data: String
}
