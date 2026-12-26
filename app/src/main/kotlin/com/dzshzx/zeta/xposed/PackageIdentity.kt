package com.dzshzx.zeta.xposed

import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import java.security.MessageDigest
import java.util.Locale

/** 首次锚定模块身份的纯裁决结果（兼容 LSPosed API 102 `onSystemServerStarting` 时 `uid == 0`）。 */
internal sealed interface BootstrapIdentityResult {
    data class Anchored(val uid: Int, val certDigests: Set<String>) : BootstrapIdentityResult

    data class Mismatch(val reason: String) : BootstrapIdentityResult
}

/** `PackageManager` 首次锚定本包真实 UID 与签名指纹的结果（区分真实不匹配与瞬态不可达）。 */
internal sealed interface SelfIdentityResult {
    data class Anchored(val uid: Int, val certDigests: Set<String>) : SelfIdentityResult

    data class Mismatch(val reason: String) : SelfIdentityResult

    data object Unavailable : SelfIdentityResult
}

/**
 * 包身份核验器（纯 JVM 可测）： 仅锚定包名、应用 UID（`uid % 100_000 >= 10_000`）与签名证书 SHA-256 指纹， 不再校验 `sourceDir`
 * 路径，也不在运行时读取磁盘 APK 或调用 `getPackageArchiveInfo`， 避免覆盖升级换路径导致误拒或触发磁盘读取开销。
 */
internal object PackageIdentity {
    const val PER_USER_RANGE = 100_000
    const val FIRST_APPLICATION_UID = 10_000

    fun appIdOf(uid: Int): Int = if (uid >= 0) uid % PER_USER_RANGE else -1

    fun isValidAppUid(uid: Int): Boolean = appIdOf(uid) >= FIRST_APPLICATION_UID

    fun sha256Hex(certBytes: ByteArray): String {
        val digest = MessageDigest.getInstance("SHA-256").digest(certBytes)
        return digest.joinToString("") { b -> String.format(Locale.ROOT, "%02x", b) }
    }

    fun verify(
        packageName: String,
        expectedPackage: String,
        installedUid: Int,
        expectedUid: Int,
        installedCertDigests: Set<String>,
        expectedCertDigests: Set<String>,
    ): Boolean {
        if (packageName != expectedPackage) return false
        if (!isValidAppUid(expectedUid) || !isValidAppUid(installedUid)) return false
        if (appIdOf(installedUid) != appIdOf(expectedUid)) return false
        val normalizedInstalled =
            installedCertDigests.mapTo(HashSet()) { it.trim().lowercase(Locale.ROOT) }
        val normalizedExpected =
            expectedCertDigests.mapTo(HashSet()) { it.trim().lowercase(Locale.ROOT) }
        if (normalizedExpected.isEmpty() || normalizedInstalled.isEmpty()) return false
        return normalizedInstalled.any { it in normalizedExpected }
    }

    /**
     * 首次锚定本包真实应用 UID 与签名指纹：
     * - 必查 `packageName == expectedPackage` 且 `isValidAppUid(installedUid)`；
     * - 若 `expectedUid` 有效，额外核对 `appId`；
     * - 若提供了非空 `expectedCertSha256`，要求其命中已安装包签名集合（大小写不敏感）；
     * - 若 `expectedCertSha256` 为空：仅在 `expectedUid` 有效时按 `appId` 放行，否则 fail-closed 返回
     *   [BootstrapIdentityResult.Mismatch]。
     */
    fun bootstrapIdentity(
        packageName: String?,
        expectedPackage: String,
        installedUid: Int,
        expectedUid: Int,
        installedCertDigests: Set<String>,
        expectedCertSha256: String?,
    ): BootstrapIdentityResult {
        if (packageName != expectedPackage) {
            return BootstrapIdentityResult.Mismatch(
                "packageMismatch:$packageName!=$expectedPackage",
            )
        }
        if (!isValidAppUid(installedUid)) {
            return BootstrapIdentityResult.Mismatch("invalidInstalledUid:$installedUid")
        }
        if (isValidAppUid(expectedUid) && appIdOf(installedUid) != appIdOf(expectedUid)) {
            return BootstrapIdentityResult.Mismatch(
                "uidMismatch:${appIdOf(installedUid)}!=${appIdOf(expectedUid)}",
            )
        }
        val normalizedInstalled =
            installedCertDigests
                .map { it.trim().lowercase(Locale.ROOT) }
                .filterTo(HashSet()) { it.isNotEmpty() }
        val normalizedExpected = expectedCertSha256?.trim()?.lowercase(Locale.ROOT).orEmpty()
        if (normalizedExpected.isNotEmpty()) {
            if (normalizedInstalled.isEmpty()) {
                return BootstrapIdentityResult.Mismatch("emptyInstalledCerts")
            }
            if (normalizedExpected !in normalizedInstalled) {
                return BootstrapIdentityResult.Mismatch("certMismatch")
            }
            return BootstrapIdentityResult.Anchored(installedUid, normalizedInstalled)
        }
        if (isValidAppUid(expectedUid)) {
            return BootstrapIdentityResult.Anchored(installedUid, normalizedInstalled)
        }
        return BootstrapIdentityResult.Mismatch("missingExpectedCertAndUid")
    }

    fun extractCertDigests(info: PackageInfo?): Set<String> {
        val signingInfo = info?.signingInfo ?: return emptySet()
        val signers =
            if (signingInfo.hasMultipleSigners()) signingInfo.apkContentsSigners
            else signingInfo.signingCertificateHistory
        return signers.orEmpty().mapTo(HashSet()) { sha256Hex(it.toByteArray()) }
    }

    /**
     * 在 `Binder.clearCallingIdentity()` 保护下完成首次身份锚定： 支持 LSPosed API 102 `moduleUid == 0` 时凭编译期
     * [expectedCertSha256] 锚定真实 UID。
     */
    fun bootstrapInstalled(
        pm: PackageManager?,
        packageName: String,
        moduleUid: Int,
        expectedCertSha256: String,
    ): SelfIdentityResult {
        if (pm == null) return SelfIdentityResult.Unavailable
        return withSystemIdentity {
            val info =
                try {
                    pm.getPackageInfo(
                        packageName,
                        PackageManager.PackageInfoFlags.of(
                            PackageManager.GET_SIGNING_CERTIFICATES.toLong(),
                        ),
                    )
                } catch (_: PackageManager.NameNotFoundException) {
                    return@withSystemIdentity SelfIdentityResult.Mismatch(
                        "packageNotFound:$packageName",
                    )
                } catch (_: Throwable) {
                    return@withSystemIdentity SelfIdentityResult.Unavailable
                }
            val installedUid = info.applicationInfo?.uid ?: -1
            val installedDigests = extractCertDigests(info)
            when (
                val res =
                    bootstrapIdentity(
                        packageName = info.packageName,
                        expectedPackage = packageName,
                        installedUid = installedUid,
                        expectedUid = moduleUid,
                        installedCertDigests = installedDigests,
                        expectedCertSha256 = expectedCertSha256,
                    )
            ) {
                is BootstrapIdentityResult.Anchored ->
                    SelfIdentityResult.Anchored(
                        uid = res.uid,
                        certDigests = res.certDigests,
                    )
                is BootstrapIdentityResult.Mismatch -> SelfIdentityResult.Mismatch(res.reason)
            }
        }
    }
}
