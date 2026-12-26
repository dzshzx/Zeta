package com.dzshzx.zeta.xposed

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PackageIdentityTest {
    private val releasePkg = "com.dzshzx.zeta"
    private val devPkg = "com.dzshzx.zeta.dev"
    private val cert = PackageIdentity.sha256Hex("zeta-signing-cert-v1".toByteArray())
    private val tamperedCert = PackageIdentity.sha256Hex("attacker-signing-cert".toByteArray())

    @Test
    fun verifyValidatesPackageNameAppIdAndCertDigestWithoutSourceDir() {
        assertEquals(64, cert.length)

        // 同用户与多用户同 appId（user 0 uid 10234 与 user 10 uid 1010234）均通过
        assertTrue(
            PackageIdentity.verify(
                packageName = releasePkg,
                expectedPackage = releasePkg,
                installedUid = 10_234,
                expectedUid = 10_234,
                installedCertDigests = setOf(cert),
                expectedCertDigests = setOf(cert),
            ),
        )
        assertTrue(
            PackageIdentity.verify(
                packageName = releasePkg,
                expectedPackage = releasePkg,
                installedUid = 1_010_234,
                expectedUid = 10_234,
                installedCertDigests = setOf(cert),
                expectedCertDigests = setOf(cert),
            ),
        )

        // 换签拒绝
        assertFalse(
            PackageIdentity.verify(
                packageName = releasePkg,
                expectedPackage = releasePkg,
                installedUid = 10_234,
                expectedUid = 10_234,
                installedCertDigests = setOf(tamperedCert),
                expectedCertDigests = setOf(cert),
            ),
        )

        // appId 不匹配拒绝
        assertFalse(
            PackageIdentity.verify(
                packageName = releasePkg,
                expectedPackage = releasePkg,
                installedUid = 10_999,
                expectedUid = 10_234,
                installedCertDigests = setOf(cert),
                expectedCertDigests = setOf(cert),
            ),
        )

        // 包名不匹配拒绝
        assertFalse(
            PackageIdentity.verify(
                packageName = devPkg,
                expectedPackage = releasePkg,
                installedUid = 10_234,
                expectedUid = 10_234,
                installedCertDigests = setOf(cert),
                expectedCertDigests = setOf(cert),
            ),
        )

        // 期望证书集为空拒绝
        assertFalse(
            PackageIdentity.verify(
                packageName = releasePkg,
                expectedPackage = releasePkg,
                installedUid = 10_234,
                expectedUid = 10_234,
                installedCertDigests = setOf(cert),
                expectedCertDigests = emptySet(),
            ),
        )

        // 非法 UID（< 10_000）拒绝
        assertFalse(
            PackageIdentity.verify(
                packageName = releasePkg,
                expectedPackage = releasePkg,
                installedUid = 10_234,
                expectedUid = 0,
                installedCertDigests = setOf(cert),
                expectedCertDigests = setOf(cert),
            ),
        )
    }

    @Test
    fun bootstrapIdentityAnchorsWhenLsposedPassesZeroUidWithCompiledCertSha256() {
        // LSPosed onSystemServerStarting 传 moduleUid == 0，仅凭编译期 MODULE_CERT_SHA256 锚定成功
        val anchored =
            PackageIdentity.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 0,
                installedCertDigests = setOf(cert.uppercase()),
                expectedCertSha256 = cert,
            )
        assertEquals(BootstrapIdentityResult.Anchored(10_240, setOf(cert)), anchored)

        // 覆盖升级换路径后仍只看包名 + UID + 证书，不再因 sourceDir 变化拒绝
        val upgraded =
            PackageIdentity.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 10_240,
                installedCertDigests = setOf(cert),
                expectedCertSha256 = cert,
            )
        assertEquals(BootstrapIdentityResult.Anchored(10_240, setOf(cert)), upgraded)
    }

    @Test
    fun bootstrapIdentitySupportsEmptyCertOnlyWhenExpectedUidIsValidAndFailsClosedOtherwise() {
        // expectedCertSha256 为空但 expectedUid 有效：按 appId 校验并锚定
        val byUid =
            PackageIdentity.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 1_010_240,
                expectedUid = 10_240,
                installedCertDigests = setOf(cert),
                expectedCertSha256 = "",
            )
        assertEquals(BootstrapIdentityResult.Anchored(1_010_240, setOf(cert)), byUid)

        // expectedCertSha256 为空且 expectedUid 有效但 appId 不匹配：拒绝
        assertTrue(
            PackageIdentity.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_999,
                expectedUid = 10_240,
                installedCertDigests = setOf(cert),
                expectedCertSha256 = "",
            ) is BootstrapIdentityResult.Mismatch,
        )

        // expectedCertSha256 为空且 expectedUid <= 0：fail-closed 拒绝
        assertTrue(
            PackageIdentity.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 0,
                installedCertDigests = setOf(cert),
                expectedCertSha256 = "",
            ) is BootstrapIdentityResult.Mismatch,
        )
        assertTrue(
            PackageIdentity.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = -1,
                installedCertDigests = setOf(cert),
                expectedCertSha256 = null,
            ) is BootstrapIdentityResult.Mismatch,
        )
    }

    @Test
    fun bootstrapIdentityRejectsTamperedCertInvalidUidAndWrongPackage() {
        // 换签拒绝
        assertTrue(
            PackageIdentity.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 0,
                installedCertDigests = setOf(tamperedCert),
                expectedCertSha256 = cert,
            ) is BootstrapIdentityResult.Mismatch,
        )

        // 已安装包证书列表为空但要求核验预期证书：拒绝
        assertTrue(
            PackageIdentity.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 10_240,
                installedCertDigests = emptySet(),
                expectedCertSha256 = cert,
            ) is BootstrapIdentityResult.Mismatch,
        )

        // installedUid 非合法应用 UID（< 10_000）拒绝
        assertTrue(
            PackageIdentity.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 1_000,
                expectedUid = 0,
                installedCertDigests = setOf(cert),
                expectedCertSha256 = cert,
            ) is BootstrapIdentityResult.Mismatch,
        )

        // 包名不匹配拒绝
        assertTrue(
            PackageIdentity.bootstrapIdentity(
                packageName = releasePkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 0,
                installedCertDigests = setOf(cert),
                expectedCertSha256 = cert,
            ) is BootstrapIdentityResult.Mismatch,
        )
    }
}
