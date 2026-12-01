import Foundation
import Security

/// 钥匙串里 Zeta 登录设备用的密钥（都只在这台设备上、首次解锁后可读，不进备份）：
/// - Zeta 自己的 Ed25519 私钥只存 32 字节种子（"ed25519-seed"），第一次用时生成。
/// - 用户导入的私钥：元数据索引（不含私钥明文）存在 "imported-keys-index"，每把去掉密码的 OpenSSH 私钥 PEM
///   单独存在 "imported-key-\(id)"。
enum KeyStore {
    struct StoredKey: Sendable {
        let meta: ImportedKey
        let pem: String?
    }

    private static let lock = NSLock()
    private static let seedAccount = "ed25519-seed"
    private static let indexAccount = "imported-keys-index"
    private static let importedPrefix = "imported-key-"
    private static let legacyImportedAccount = "imported-private-key"

    private static func query(_ account: String) -> [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: "com.dzshzx.zeta.ssh",
            kSecAttrAccount as String: account
        ]
    }

    private static func read(_ account: String) throws -> Data? {
        var lookup = query(account)
        lookup[kSecReturnData as String] = true
        var found: CFTypeRef?
        let status = SecItemCopyMatching(lookup as CFDictionary, &found)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let data = found as? Data else {
            throw Core.Failure(message: "keychain read failed: \(status)")
        }
        return data
    }

    private static func write(_ account: String, _ data: Data) throws {
        SecItemDelete(query(account) as CFDictionary)
        var item = query(account)
        item[kSecValueData as String] = data
        item[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let added = SecItemAdd(item as CFDictionary, nil)
        guard added == errSecSuccess else {
            throw Core.Failure(message: "keychain write failed: \(added)")
        }
    }

    private static func remove(_ account: String) {
        SecItemDelete(query(account) as CFDictionary)
    }

    private static func importedAccount(_ id: String) -> String {
        importedPrefix + id
    }

    private static func readIndexLocked() throws -> [ImportedKey] {
        guard let data = try read(indexAccount) else { return [] }
        return try JSONDecoder().decode([ImportedKey].self, from: data)
    }

    private static func writeIndexLocked(_ entries: [ImportedKey]) throws {
        if entries.isEmpty {
            remove(indexAccount)
            return
        }
        let data = try JSONEncoder().encode(entries)
        try write(indexAccount, data)
    }

    static func seed() throws -> Data {
        lock.lock()
        defer { lock.unlock() }
        if let data = try read(seedAccount), data.count == 32 { return data }
        var bytes = [UInt8](repeating: 0, count: 32)
        guard SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes) == errSecSuccess else {
            throw Core.Failure(message: "no random bytes for the key")
        }
        let seed = Data(bytes)
        try write(seedAccount, seed)
        return seed
    }

    /// 读取全部已保存的导入密钥元数据与对应 PEM（某把密钥密文丢失或不可读时其 pem 为 nil，不阻断其余密钥）。
    static func loadAll() throws -> [StoredKey] {
        lock.lock()
        defer { lock.unlock() }
        let index = try readIndexLocked()
        return index.map { meta in
            let pem = (try? read(importedAccount(meta.id))).flatMap { data in
                let text = String(bytes: data, encoding: .utf8)
                return text?.isEmpty == false ? text : nil
            }
            return StoredKey(meta: meta, pem: pem)
        }
    }

    /// 保存或更新一把已去掉口令的导入私钥及其元数据。
    /// 先读索引：读不出（钥匙串暂不可读或内容解码失败）时直接抛错，不写私钥也不重写索引，免得覆盖其它密钥的元数据。
    static func save(_ item: ImportedKey, pem: String) throws {
        lock.lock()
        defer { lock.unlock() }
        var index = try readIndexLocked()
        try write(importedAccount(item.id), Data(pem.utf8))
        if let idx = index.firstIndex(where: { $0.id == item.id || $0.fingerprint == item.fingerprint }) {
            let previousID = index[idx].id
            index[idx] = item
            if previousID != item.id {
                remove(importedAccount(previousID))
            }
        } else {
            index.append(item)
        }
        try writeIndexLocked(index)
    }

    /// 删除指定编号的导入私钥及其元数据。索引读不出时抛错，私钥和索引都不动。
    static func delete(id: String) throws {
        lock.lock()
        defer { lock.unlock() }
        var index = try readIndexLocked()
        remove(importedAccount(id))
        let before = index.count
        index.removeAll { $0.id == id }
        if index.count != before {
            try writeIndexLocked(index)
        }
    }

    /// 旧版单钥匙存储项（"imported-private-key"），仅用于启动时迁移。
    static func legacyImported() throws -> String? {
        lock.lock()
        defer { lock.unlock() }
        return try read(legacyImportedAccount).flatMap { data in
            let text = String(bytes: data, encoding: .utf8)
            return text?.isEmpty == false ? text : nil
        }
    }

    static func clearLegacyImported() {
        lock.lock()
        defer { lock.unlock() }
        remove(legacyImportedAccount)
    }
}
