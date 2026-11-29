package com.dzshzx.zeta.core.ssh

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.io.File
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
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
 * - 每把私钥（已解开口令的 OpenSSH PEM）用 AndroidKeyStore 中不可导出的 AES-256-GCM 密钥加密，
 *   不启用用户认证要求（避免后台重连因缺少生物识别上下文而失败），每次加密由 Cipher 生成随机 12 字节 IV， 按 `IV + 密文与 Tag` 写入
 *   `files/ssh_keys/<id>.enc`。
 * - 任何密文文件缺失或解密失败统一抛出 [InvalidImportedKeyException]。
 */
class AndroidSshKeyStore(private val dir: File) : ImportedKeyStore {
    private val lock = Any()
    private val indexFile = File(dir, INDEX_FILE)
    private val json = Json { ignoreUnknownKeys = true }
    private val meta = ArrayList<ImportedKey>()

    override var entries: List<ImportedKey> by mutableStateOf(emptyList())
        private set

    init {
        loadIndex()
    }

    override fun list(): List<ImportedKey> = synchronized(lock) { meta.toList() }

    override fun save(
        name: String,
        pem: String,
        publicKey: String,
        fingerprint: String,
        algorithm: String,
    ): ImportedKey =
        synchronized(lock) {
            dir.mkdirs()
            val cleanName = name.trim().ifEmpty { fingerprint.take(16) }
            val existingIdx = meta.indexOfFirst { it.fingerprint == fingerprint }
            val item =
                if (existingIdx >= 0) {
                    meta[existingIdx].copy(
                        name = cleanName,
                        publicKey = publicKey,
                        algorithm = algorithm,
                    )
                } else {
                    ImportedKey(
                        id = ImportedKeyStore.newId(),
                        name = cleanName,
                        publicKey = publicKey,
                        fingerprint = fingerprint,
                        algorithm = algorithm,
                        createdAt = System.currentTimeMillis(),
                    )
                }
            writeEncrypted(encFile(item.id), pem.toByteArray(Charsets.UTF_8))
            if (existingIdx >= 0) meta[existingIdx] = item else meta += item
            saveIndex()
            entries = meta.toList()
            item
        }

    override fun readPem(id: String): String =
        synchronized(lock) {
            val file = encFile(id)
            if (!file.isFile) throw InvalidImportedKeyException()
            val blob = runCatching {
                file.readBytes()
            }
                .getOrElse {
                    throw InvalidImportedKeyException(cause = it)
                }
            if (blob.size <= IV_BYTES + TAG_BYTES) throw InvalidImportedKeyException()
            val iv = blob.copyOfRange(0, IV_BYTES)
            val cipherText = blob.copyOfRange(IV_BYTES, blob.size)
            val plain = runCatching {
                val cipher = Cipher.getInstance(TRANSFORMATION)
                cipher.init(
                    Cipher.DECRYPT_MODE,
                    secretKey(createIfMissing = false) ?: throw InvalidImportedKeyException(),
                    GCMParameterSpec(TAG_BITS, iv),
                )
                cipher.doFinal(cipherText)
            }
                .getOrElse { throw InvalidImportedKeyException(cause = it) }
            String(plain, Charsets.UTF_8)
        }

    override fun isReadable(id: String): Boolean =
        synchronized(lock) {
            val file = encFile(id)
            file.isFile && file.length() > (IV_BYTES + TAG_BYTES).toLong()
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

    private fun writeEncrypted(target: File, plain: ByteArray) {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, checkNotNull(secretKey(createIfMissing = true)))
        val iv = cipher.iv
        require(iv.size == IV_BYTES) { "GCM IV size mismatch: ${iv.size}" }
        val encrypted = cipher.doFinal(plain)
        val out = ByteArray(iv.size + encrypted.size)
        System.arraycopy(iv, 0, out, 0, iv.size)
        System.arraycopy(encrypted, 0, out, iv.size, encrypted.size)
        val tmp = File(dir, "${target.name}.tmp")
        tmp.writeBytes(out)
        if (!tmp.renameTo(target)) {
            target.writeBytes(out)
            tmp.delete()
        }
    }

    private fun secretKey(createIfMissing: Boolean): SecretKey? {
        val store = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        (store.getKey(AES_ALIAS, null) as? SecretKey)?.let {
            return it
        }
        if (!createIfMissing) return null
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
        generator.init(
            KeyGenParameterSpec.Builder(
                    AES_ALIAS,
                    KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
                )
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(AES_BITS)
                .setUserAuthenticationRequired(false)
                .build(),
        )
        return generator.generateKey()
    }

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
        val tmp = File(dir, "$INDEX_FILE.tmp")
        tmp.writeText(encoded)
        if (!tmp.renameTo(indexFile)) {
            indexFile.writeText(encoded)
            tmp.delete()
        }
    }

    companion object {
        const val DIR_NAME = "ssh_keys"
        private const val INDEX_FILE = "index.json"
        private const val ANDROID_KEYSTORE = "AndroidKeyStore"
        private const val AES_ALIAS = "zeta-ssh-imported-aes"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val AES_BITS = 256
        private const val IV_BYTES = 12
        private const val TAG_BITS = 128
        private const val TAG_BYTES = TAG_BITS / 8
    }
}
