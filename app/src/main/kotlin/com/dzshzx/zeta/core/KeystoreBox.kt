package com.dzshzx.zeta.core

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.io.File
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** 加密后落盘的小块数据：导入的 SSH 私钥、语音识别的密钥。单元测试换成不加密的实现。 */
interface SecretBox {
    fun seal(plain: ByteArray): ByteArray

    /** 解不开（密文坏了、密钥没了）时抛异常。 */
    fun open(sealed: ByteArray): ByteArray
}

/**
 * 用 AndroidKeyStore 里不可导出的 AES-256-GCM 密钥 [alias] 加解密，每种用途各用一把。不要求用户认证（后台要能解开）。 密文的格式是随机的 12 字节
 * IV、密文、Tag。
 */
class KeystoreBox(private val alias: String) : SecretBox {
    override fun seal(plain: ByteArray): ByteArray {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, find() ?: create())
        require(cipher.iv.size == IV_BYTES) { "GCM IV size mismatch: ${cipher.iv.size}" }
        return cipher.iv + cipher.doFinal(plain)
    }

    override fun open(sealed: ByteArray): ByteArray {
        require(sealed.size > MIN_BYTES) { "sealed data is too short" }
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(
            Cipher.DECRYPT_MODE,
            checkNotNull(find()) { "key is missing" },
            GCMParameterSpec(TAG_BITS, sealed, 0, IV_BYTES),
        )
        return cipher.doFinal(sealed, IV_BYTES, sealed.size - IV_BYTES)
    }

    private fun find(): SecretKey? {
        val store = KeyStore.getInstance(KEYSTORE).apply { load(null) }
        return store.getKey(alias, null) as? SecretKey
    }

    private fun create(): SecretKey {
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, KEYSTORE)
        generator.init(
            KeyGenParameterSpec.Builder(
                    alias,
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

    companion object {
        private const val KEYSTORE = "AndroidKeyStore"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val AES_BITS = 256
        private const val IV_BYTES = 12
        private const val TAG_BITS = 128

        /** 不含内容的密文有多长，不比它长的一定是坏的。 */
        const val MIN_BYTES = IV_BYTES + TAG_BITS / 8
    }
}

/** 先写临时文件再改名，中途被杀也不会留下写了一半的文件。 */
internal fun File.replaceWith(bytes: ByteArray) {
    parentFile?.mkdirs()
    val tmp = File(parentFile, "$name.tmp")
    tmp.writeBytes(bytes)
    if (!tmp.renameTo(this)) {
        writeBytes(bytes)
        tmp.delete()
    }
}
