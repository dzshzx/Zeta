import Foundation
import ZetaCore

/// 核心（Go，hub/mobile）的 Swift 一侧：起核心、按方法名调用。协议见 docs/ios.md「核心桥」。
/// 核心在进程里只有一份，状态都在 Go 那边，这里没有存东西，所以能在任意线程上用。
struct Core: Sendable {
    struct Failure: LocalizedError {
        let message: String
        var errorDescription: String? { message }
    }

    /// 起核心：dir 是设置目录，seed 是登录用密钥的种子，lang 是界面语言，device 是报给主机的这台设备的名字；状态有变化时在 Go 的线程上调 changed。
    /// 再调一次不会再起一份，直接可用。
    static func start(
        dir: URL, seed: Data, lang: String, device: String, changed: @escaping @convention(c) () -> Void
    ) throws -> Core {
        let timeZone = TimeZone.current.identifier
        let failed: UnsafeMutablePointer<CChar>? = dir.path.withCString { path in
            lang.withCString { language in
                device.withCString { name in
                    timeZone.withCString { zone in
                        seed.withUnsafeBytes { bytes in
                            ZetaStart(
                                UnsafeMutablePointer(mutating: path),
                                UnsafeMutableRawPointer(mutating: bytes.baseAddress),
                                Int32(bytes.count),
                                UnsafeMutablePointer(mutating: language),
                                UnsafeMutablePointer(mutating: name),
                                UnsafeMutablePointer(mutating: zone),
                                changed)
                        }
                    }
                }
            }
        }
        if let failed {
            defer { ZetaFree(failed) }
            throw Failure(message: String(cString: failed))
        }
        return Core()
    }

    /// 调方法 method，参数是 JSON 对象；答的是出错（{"error": …}）时抛 Failure。
    func call(_ method: String, _ params: [String: any Sendable] = [:]) throws -> Data {
        let body = try JSONSerialization.data(withJSONObject: params)
        return try callRaw(method, body: body)
    }

    /// 调方法 method，参数经 JSONEncoder 编码为 JSON 对象；答的是出错（{"error": …}）时抛 Failure。
    func call<P: Encodable>(_ method: String, params: P) throws -> Data {
        let body = try Self.encoder.encode(params)
        return try callRaw(method, body: body)
    }

    private func callRaw(_ method: String, body: Data) throws -> Data {
        let answer: UnsafeMutablePointer<CChar>? = method.withCString { name in
            body.withUnsafeBytes { bytes in
                ZetaCall(
                    UnsafeMutablePointer(mutating: name),
                    UnsafeMutableRawPointer(mutating: bytes.baseAddress),
                    Int32(bytes.count))
            }
        }
        guard let answer else { throw Failure(message: "core returned nothing for \(method)") }
        defer { ZetaFree(answer) }
        let data = Data(bytes: answer, count: strlen(answer))
        // 出错的回答只有 {"error": …} 一项，按开头认，不把每个回答都多解一遍
        if data.starts(with: Self.refusalPrefix), let failed = try? Self.decoder.decode(Refusal.self, from: data) {
            throw Failure(message: failed.error)
        }
        return data
    }

    func call<T: Decodable>(_ method: String, _ params: [String: any Sendable] = [:], as type: T.Type) throws -> T {
        try Self.decoder.decode(type, from: call(method, params))
    }

    func call<P: Encodable, T: Decodable>(_ method: String, params: P, as type: T.Type) throws -> T {
        try Self.decoder.decode(type, from: call(method, params: params))
    }

    private static let decoder = JSONDecoder()
    private static let encoder = JSONEncoder()
    private static let refusalPrefix = Data(#"{"error":"#.utf8)

    private struct Refusal: Decodable {
        let error: String
    }
}

private struct CoreCallParams<P: Encodable & Sendable>: Encodable, Sendable {
    let backend: String
    let method: String
    let params: P
}

extension AppModel {
    /// 把设备 backend 的核心方法 method（参数经 Encodable 编码）转过去，结果解成 T。
    func device<P: Encodable & Sendable, T: Decodable & Sendable>(
        _ backend: String, _ method: String, params: P, as type: T.Type
    ) async throws -> T {
        try await request("core", params: CoreCallParams(backend: backend, method: method, params: params), as: type)
    }
}
