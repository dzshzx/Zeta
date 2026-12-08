package com.dzshzx.zeta.core.ssh

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.LinuxShell
import com.dzshzx.zeta.i18n.Strings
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
    message: String = Strings.sshImportedKeyInvalid(),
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

/** 内存版导入密钥库，供单元测试与截图测试使用。 */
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

/** 扫描并读取手机 Debian `~/.ssh` 下可导入的私钥文件。 */
object DebianSshKeys {
    private const val LIST_SCRIPT =
        """
        dir="${'$'}HOME/.ssh"
        [ -d "${'$'}dir" ] || exit 0
        for f in "${'$'}dir"/*; do
          [ -f "${'$'}f" ] && [ -r "${'$'}f" ] || continue
          base=${'$'}(basename -- "${'$'}f")
          case "${'$'}base" in
            *.pub|config|config.*|known_hosts|known_hosts.*|authorized_keys|authorized_keys.*|zeta-*) continue ;;
          esac
          if head -n 1 -- "${'$'}f" 2>/dev/null | grep -q "PRIVATE KEY"; then
            printf '%s\n' "${'$'}base"
          fi
        done
        exit 0
        """

    /** 列出手机 Debian `~/.ssh` 下含 PRIVATE KEY 头的私钥文件名。 */
    fun list(local: LinuxShell): List<String> {
        val result = local.run(LIST_SCRIPT.trimIndent(), plain = true)
        check(result.exitCode == 0) { result.debianProblem() }
        return parseList(result.stdout)
    }

    /**
     * 读手机 Debian 里的文件 [fileWord]（一个已按 shell 规则引好的词）：不是可读文件时以 2 退出，超过
     * [ImportedKeyStore.MAX_KEY_BYTES] 字节时以 3 退出。
     */
    internal fun readCapped(
        local: LinuxShell,
        fileWord: String,
        timeoutMs: Long = 30_000,
    ): CommandResult {
        val script =
            """
            f=$fileWord
            [ -f "${'$'}f" ] && [ -r "${'$'}f" ] || exit 2
            sz=${'$'}(wc -c < "${'$'}f" 2>/dev/null || echo 0)
            [ "${'$'}sz" -le ${ImportedKeyStore.MAX_KEY_BYTES} ] || exit 3
            cat -- "${'$'}f"
            """
                .trimIndent()
        return local.run(script, timeoutMs = timeoutMs, plain = true)
    }

    /** 读取手机 Debian `~/.ssh/<name>` 的文本内容（最多 [ImportedKeyStore.MAX_KEY_BYTES] 字节）。 */
    fun read(local: LinuxShell, fileName: String): String {
        require(fileName.isNotEmpty() && '/' !in fileName && fileName != "." && fileName != "..") {
            "invalid key file name"
        }
        val result = readCapped(local, "\"\$HOME/.ssh/\"${LinuxEnv.quote(fileName)}")
        if (result.exitCode == 3) error(Strings.sshKeyImportTooLarge())
        check(result.exitCode == 0) { result.debianProblem() }
        return result.stdout
    }

    fun parseList(stdout: String): List<String> =
        stdout
            .lineSequence()
            .map { it.trim() }
            .filter { it.isNotEmpty() && '/' !in it }
            .distinct()
            .sorted()
            .toList()

    /** 把用户给定的文件/路径名提炼成干净的密钥显示名。 */
    fun defaultName(raw: String): String =
        raw.substringAfterLast('/').substringAfterLast('\\').trim().ifEmpty { "id_key" }
}
