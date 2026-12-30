package com.dzshzx.zeta.core.ssh

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.fileBaseName
import com.dzshzx.zeta.i18n.CoreStrings
import java.io.IOException
import java.util.UUID

/** 导入到 Zeta 密钥库的私钥元数据（不含私钥明文与口令）。 */
data class ImportedKey(
    val id: String,
    val name: String,
    val publicKey: String,
    val fingerprint: String,
    val algorithm: String,
    val createdAt: Long,
)

/** 导入的密钥密文无法解密或密文文件缺失时抛出，消息统一为「导入的密钥已失效，请重新导入」。 */
class InvalidImportedKeyException(
    message: String = CoreStrings.sshImportedKeyInvalid(),
    cause: Throwable? = null,
) : IOException(message, cause)

/**
 * 已导入 SSH 私钥库接口：手机上由 Keystore AES-GCM 加密保存（`AndroidSshKeyStore`），单元测试用内存实现（[MemorySshKeyStore]）。
 * 私钥明文只在 Go 子进程首次使用时按需取出一次，口令不保存。
 */
interface ImportedKeyStore {
    /** 当前已导入的密钥列表（可观察，供 Compose 界面直接订阅）。 */
    val entries: List<ImportedKey>

    /** 按顺序返回全部已导入密钥。 */
    fun list(): List<ImportedKey> = entries

    /** 按编号查找元数据，不存在时返回 null。 */
    fun find(id: String): ImportedKey? = list().firstOrNull { it.id == id }

    /** 加密保存一把已解开口令的私钥并返回其元数据。同指纹已存在时覆盖更新密文并返回原条目。 */
    fun save(
        name: String,
        pem: String,
        publicKey: String,
        fingerprint: String,
        algorithm: String,
    ): ImportedKey

    /** 解密返回该密钥的明文 PEM；文件缺失或解密失败时抛出 [InvalidImportedKeyException]。 */
    fun readPem(id: String): String

    /** 密文文件是否存在且可读（用于界面提前提示密钥失效）。 */
    fun isReadable(id: String): Boolean

    /** 删除指定编号的密钥（元数据与密文一并移除）。 */
    fun delete(id: String): Boolean

    companion object {
        /** 设备 `key` 字段的保留值：明确只用 Zeta 自己的 Keystore Ed25519 密钥。 */
        const val KEY_ZETA = "zeta"

        /** 私钥文件最大读取体积（256 KiB，防止误选大文件）。 */
        const val MAX_KEY_BYTES = 256 * 1024

        /** 生成新的导入密钥编号：`k-` 加 8 位十六进制。 */
        fun newId(): String = "k-" + UUID.randomUUID().toString().replace("-", "").take(8)

        /** 把用户给定的文件/路径名提炼成干净的密钥显示名。 */
        fun defaultName(raw: String): String = fileBaseName(raw).trim().ifEmpty { "id_key" }

        /**
         * 算出 [save] 要写入的条目：[meta] 里已有同指纹的就沿用其编号与创建时间、更新名称等字段，否则新建。 返回该条目与它在 [meta] 中的下标（新建时为
         * -1），不改动 [meta]。
         */
        fun upsert(
            meta: List<ImportedKey>,
            name: String,
            publicKey: String,
            fingerprint: String,
            algorithm: String,
        ): Pair<Int, ImportedKey> {
            val cleanName = name.trim().ifEmpty { fingerprint.take(16) }
            val idx = meta.indexOfFirst { it.fingerprint == fingerprint }
            val item =
                if (idx >= 0) {
                    meta[idx].copy(name = cleanName, publicKey = publicKey, algorithm = algorithm)
                } else {
                    ImportedKey(
                        id = newId(),
                        name = cleanName,
                        publicKey = publicKey,
                        fingerprint = fingerprint,
                        algorithm = algorithm,
                        createdAt = System.currentTimeMillis(),
                    )
                }
            return idx to item
        }
    }
}

/** 内存版导入密钥库，供单元测试使用。 */
class MemorySshKeyStore : ImportedKeyStore {
    private val lock = Any()
    private val meta = ArrayList<ImportedKey>()
    private val pems = HashMap<String, String>()
    private val corrupted = HashSet<String>()

    override var entries: List<ImportedKey> by mutableStateOf(emptyList())
        private set

    override fun save(
        name: String,
        pem: String,
        publicKey: String,
        fingerprint: String,
        algorithm: String,
    ): ImportedKey =
        synchronized(lock) {
            val (idx, item) = ImportedKeyStore.upsert(meta, name, publicKey, fingerprint, algorithm)
            if (idx >= 0) meta[idx] = item else meta += item
            pems[item.id] = pem
            corrupted.remove(item.id)
            entries = meta.toList()
            item
        }

    override fun readPem(id: String): String =
        synchronized(lock) {
            if (id in corrupted) throw InvalidImportedKeyException()
            pems[id] ?: throw InvalidImportedKeyException()
        }

    override fun isReadable(id: String): Boolean =
        synchronized(lock) { id !in corrupted && id in pems }

    override fun delete(id: String): Boolean =
        synchronized(lock) {
            val removed = meta.removeAll { it.id == id }
            pems.remove(id)
            corrupted.remove(id)
            if (removed) entries = meta.toList()
            removed
        }

    /** 测试辅助：模拟指定密钥的密文损坏或丢失。 */
    fun corrupt(id: String) {
        synchronized(lock) {
            corrupted.add(id)
            entries = meta.toList()
        }
    }
}
