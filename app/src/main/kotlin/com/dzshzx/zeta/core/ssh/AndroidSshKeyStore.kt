package com.dzshzx.zeta.core.ssh

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.KeystoreBox
import com.dzshzx.zeta.core.replaceWith
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put

/**
 * Android 端导入 SSH 私钥库：
 * - 元数据存在 `files/ssh_keys/index.json`（不含私钥明文与口令）。
 * - 每把私钥（已解开口令的 OpenSSH PEM）经 [KeystoreBox] 加密后写入 `files/ssh_keys/<id>.enc`。
 * - 任何密文文件缺失或解密失败统一抛出 [InvalidImportedKeyException]。
 */
class AndroidSshKeyStore(private val dir: File) : ImportedKeyStore {
    private val lock = Any()
    private val box = KeystoreBox(AES_ALIAS)
    private val indexFile = File(dir, INDEX_FILE)
    private val json = Json { ignoreUnknownKeys = true }
    private val meta = ArrayList<ImportedKey>()

    override var entries: List<ImportedKey> by mutableStateOf(emptyList())
        private set

    init {
        loadIndex()
    }

    override fun save(
        name: String,
        pem: String,
        publicKey: String,
        fingerprint: String,
        algorithm: String,
    ): ImportedKey =
        synchronized(lock) {
            dir.mkdirs()
            val (idx, item) = ImportedKeyStore.upsert(meta, name, publicKey, fingerprint, algorithm)
            encFile(item.id).replaceWith(box.seal(pem.toByteArray(Charsets.UTF_8)))
            if (idx >= 0) meta[idx] = item else meta += item
            saveIndex()
            entries = meta.toList()
            item
        }

    override fun readPem(id: String): String =
        synchronized(lock) {
            val plain = runCatching {
                box.open(encFile(id).readBytes())
            }
                .getOrElse { throw InvalidImportedKeyException(cause = it) }
            String(plain, Charsets.UTF_8)
        }

    override fun isReadable(id: String): Boolean =
        synchronized(lock) {
            val file = encFile(id)
            file.isFile && file.length() > KeystoreBox.MIN_BYTES
        }

    override fun delete(id: String): Boolean =
        synchronized(lock) {
            val removed = meta.removeAll { it.id == id }
            encFile(id).delete()
            if (removed) {
                saveIndex()
                entries = meta.toList()
            }
            removed
        }

    private fun encFile(id: String): File = File(dir, "$id.enc")

    private fun loadIndex() {
        synchronized(lock) {
            meta.clear()
            if (!indexFile.isFile) {
                entries = emptyList()
                return
            }
            val array =
                runCatching { json.parseToJsonElement(indexFile.readText()) as? JsonArray }
                    .getOrNull() ?: return
            for (el in array) {
                val obj = el as? JsonObject ?: continue
                val id =
                    obj["id"]?.jsonPrimitive?.content?.takeIf { it.startsWith("k-") } ?: continue
                val name = obj["name"]?.jsonPrimitive?.content.orEmpty().ifEmpty { id }
                val pub = obj["publicKey"]?.jsonPrimitive?.content ?: continue
                val fp = obj["fingerprint"]?.jsonPrimitive?.content ?: continue
                val alg = obj["algorithm"]?.jsonPrimitive?.content.orEmpty()
                val created = obj["createdAt"]?.jsonPrimitive?.longOrNull ?: 0L
                if (meta.none { it.id == id }) {
                    meta += ImportedKey(id, name, pub, fp, alg, created)
                }
            }
            entries = meta.toList()
        }
    }

    private fun saveIndex() {
        dir.mkdirs()
        val encoded = buildJsonArray {
            meta.forEach { k ->
                addJsonObject {
                    put("id", k.id)
                    put("name", k.name)
                    put("publicKey", k.publicKey)
                    put("fingerprint", k.fingerprint)
                    put("algorithm", k.algorithm)
                    put("createdAt", k.createdAt)
                }
            }
        }
            .toString()
        indexFile.replaceWith(encoded.toByteArray(Charsets.UTF_8))
    }

    companion object {
        const val DIR_NAME = "ssh_keys"
        private const val INDEX_FILE = "index.json"
        private const val AES_ALIAS = "zeta-ssh-imported-aes"
    }
}
