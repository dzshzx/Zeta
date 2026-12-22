package com.dzshzx.zeta.xposed

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AccessibilityGuardHookTest {
    private val zetaPkg = "com.dzshzx.zeta"
    private val zetaService = "com.dzshzx.zeta/com.dzshzx.zeta.phone.ZetaAccessibilityService"
    private val zetaShort = "com.dzshzx.zeta/.phone.ZetaAccessibilityService"
    private val talkBack =
        "com.google.android.marvin.talkback/com.google.android.marvin.talkback.TalkBackService"
    private val passwordMgr = "com.bitwarden.desktop/.AutofillAccessibilityService"

    @Test
    fun guardIsOffByDefaultAndRequiresAllThreeGates() {
        assertFalse("无障碍守护 Hook 必须默认关闭", AccessibilityGuardConfig.DEFAULT_ENABLED)
        assertFalse("armed 必须默认关闭", AccessibilityGuardConfig.DEFAULT_ARMED)

        assertFalse(
            AccessibilityGuardConfig.isGuardActive(
                hookEnabled = false,
                armed = true,
                integrityVerified = true,
            ),
        )
        assertFalse(
            AccessibilityGuardConfig.isGuardActive(
                hookEnabled = true,
                armed = false,
                integrityVerified = true,
            ),
        )
        assertFalse(
            AccessibilityGuardConfig.isGuardActive(
                hookEnabled = true,
                armed = true,
                integrityVerified = false,
            ),
        )
        assertTrue(
            AccessibilityGuardConfig.isGuardActive(
                hookEnabled = true,
                armed = true,
                integrityVerified = true,
            ),
        )
    }

    @Test
    fun componentSetGuardPreservesAllOtherEnabledServices100Percent() {
        val others = listOf(talkBack, passwordMgr)
        val restored = ComponentSetGuard.ensurePresent(others, zetaService)

        assertEquals(listOf(talkBack, passwordMgr, zetaService), restored)
        assertTrue(
            "绝不能丢失任何其他已启用无障碍服务",
            ComponentSetGuard.lostOtherServices(others, restored, zetaService).isEmpty(),
        )

        // 缩写形式已存在时不重复追加
        val withShort = listOf(talkBack, zetaShort, passwordMgr)
        val unchanged = ComponentSetGuard.ensurePresent(withShort, zetaService)
        assertEquals(withShort, unchanged)
        assertTrue(ComponentSetGuard.contains(withShort, zetaService))
    }

    @Test
    fun forceStopFilterStripsOnlyZetaAndPreservesAllOtherForceStoppedPackages() {
        // 未激活时完全透传
        assertEquals(
            ForceStopDecision.PassThrough,
            ForceStopFilter.decide(arrayOf(zetaPkg), zetaPkg, guardActive = false),
        )
        // 不含本包时完全透传
        assertEquals(
            ForceStopDecision.PassThrough,
            ForceStopFilter.decide(arrayOf("com.example.other"), zetaPkg, guardActive = true),
        )
        // 仅强停本包时跳过清除
        assertEquals(
            ForceStopDecision.SkipAll,
            ForceStopFilter.decide(arrayOf(zetaPkg), zetaPkg, guardActive = true),
        )
        // 批量强停包含他包与本包：仅剔除本包，其余包原样交由系统处理
        val batch =
            ForceStopFilter.decide(
                arrayOf("com.example.a", zetaPkg, "com.example.b"),
                zetaPkg,
                guardActive = true,
            )
        assertEquals(
            ForceStopDecision.FilterOut(listOf("com.example.a", "com.example.b")),
            batch,
        )
    }

    @Test
    fun rebindBackoffFollowsLadderSingleFlightWindowCapCooldownAndReset() {
        val policy = RebindBackoffPolicy(jitterProvider = { 0.0 })
        var now = 10_000L

        // 第 1 次：1500ms + 单飞防并发重复排期
        val d1 = policy.requestRebind(now)
        assertEquals(RebindDecision.Schedule(1_500L, 1), d1)
        assertEquals(RebindDecision.AlreadyPending, policy.requestRebind(now + 100L))
        policy.onAttemptExecuted()

        // 第 2 次：5000ms
        now += 2_000L
        assertEquals(RebindDecision.Schedule(5_000L, 2), policy.requestRebind(now))
        policy.onAttemptExecuted()

        // 第 3 次：15000ms
        now += 6_000L
        assertEquals(RebindDecision.Schedule(15_000L, 3), policy.requestRebind(now))
        policy.onAttemptExecuted()

        // 第 4 次：60000ms
        now += 20_000L
        assertEquals(RebindDecision.Schedule(60_000L, 4), policy.requestRebind(now))
        policy.onAttemptExecuted()

        // 第 5 次（10 分钟窗口内超限）：进入 10 分钟冷却
        now += 65_000L
        val cd = policy.requestRebind(now)
        assertTrue(cd is RebindDecision.Cooldown)
        assertEquals(
            RebindBackoffPolicy.DEFAULT_COOLDOWN_MS,
            (cd as RebindDecision.Cooldown).remainingMs,
        )

        // 冷却期内持续拒绝
        val cdMid = policy.requestRebind(now + 60_000L)
        assertTrue(cdMid is RebindDecision.Cooldown)
        assertEquals(
            RebindBackoffPolicy.DEFAULT_COOLDOWN_MS - 60_000L,
            (cdMid as RebindDecision.Cooldown).remainingMs,
        )

        // 服务重新连上后立刻清空退避与冷却，下次从 #1（1500ms）重新起步
        policy.onConnected()
        assertEquals(RebindDecision.Schedule(1_500L, 1), policy.requestRebind(now + 61_000L))
    }

    @Test
    fun rebindJitterStaysWithinPlusMinus15Percent() {
        assertEquals(850L, RebindBackoffPolicy.applyJitter(1_000L, -1.0))
        assertEquals(1_000L, RebindBackoffPolicy.applyJitter(1_000L, 0.0))
        assertEquals(1_150L, RebindBackoffPolicy.applyJitter(1_000L, 1.0))
        assertEquals(1_150L, RebindBackoffPolicy.applyJitter(1_000L, 5.0))
        assertEquals(100L, RebindBackoffPolicy.applyJitter(50L, -1.0))
    }

    @Test
    fun packageIntegrityVerifierValidatesUidAppIdAndCertSha256() {
        val certBytes = "zeta-signing-certificate-v1".toByteArray()
        val digest = PackageIntegrityVerifier.sha256Hex(certBytes)
        assertEquals(64, digest.length)

        val tamperedDigest = PackageIntegrityVerifier.sha256Hex("tampered-cert".toByteArray())

        // 同用户与多用户同 appId（user 0 uid 10234 与 user 10 uid 1010234）均校验通过
        assertTrue(
            PackageIntegrityVerifier.verify(
                packageName = zetaPkg,
                expectedPackage = zetaPkg,
                installedUid = 10_234,
                expectedUid = 10_234,
                installedCertDigests = setOf(digest),
                expectedCertDigests = setOf(digest),
            ),
        )
        assertTrue(
            PackageIntegrityVerifier.verify(
                packageName = zetaPkg,
                expectedPackage = zetaPkg,
                installedUid = 1_010_234,
                expectedUid = 10_234,
                installedCertDigests = setOf(digest),
                expectedCertDigests = setOf(digest),
            ),
        )

        // 证书指纹不匹配必须拒绝
        assertFalse(
            PackageIntegrityVerifier.verify(
                packageName = zetaPkg,
                expectedPackage = zetaPkg,
                installedUid = 10_234,
                expectedUid = 10_234,
                installedCertDigests = setOf(tamperedDigest),
                expectedCertDigests = setOf(digest),
            ),
        )

        // appId 不匹配必须拒绝
        assertFalse(
            PackageIntegrityVerifier.verify(
                packageName = zetaPkg,
                expectedPackage = zetaPkg,
                installedUid = 10_999,
                expectedUid = 10_234,
                installedCertDigests = setOf(digest),
                expectedCertDigests = setOf(digest),
            ),
        )

        // 包名不匹配或期望证书集为空必须拒绝
        assertFalse(
            PackageIntegrityVerifier.verify(
                packageName = "com.dzshzx.zeta.dev",
                expectedPackage = zetaPkg,
                installedUid = 10_234,
                expectedUid = 10_234,
                installedCertDigests = setOf(digest),
                expectedCertDigests = setOf(digest),
            ),
        )
        assertFalse(
            PackageIntegrityVerifier.verify(
                packageName = zetaPkg,
                expectedPackage = zetaPkg,
                installedUid = 10_234,
                expectedUid = 10_234,
                installedCertDigests = setOf(digest),
                expectedCertDigests = emptySet(),
            ),
        )
    }

    @Test
    fun integrityCacheDistinguishesTtlTransientUnavailableAndStickyMismatch() {
        val cache = IntegrityVerificationCache(ttlMs = 30_000L, maxStaleMs = 120_000L)
        assertEquals(
            IntegrityVerificationCache.CacheDecision.DENY_NEEDS_REFRESH,
            cache.evaluateForHotPath(nowMs = 1_000L),
        )

        // 瞬态 UNAVAILABLE 绝不触发永久自毁
        assertTrue(cache.tryStartRefresh())
        cache.finishRefresh(IntegrityCheckResult.UNAVAILABLE, nowMs = 1_000L)
        assertFalse(cache.isPermanentlyFailed)
        assertEquals(
            IntegrityVerificationCache.CacheDecision.DENY_NEEDS_REFRESH,
            cache.evaluateForHotPath(nowMs = 2_000L),
        )

        // 核验通过：TTL 内直接放行，超 TTL 未超宽限走异步刷新，超宽限 fail-closed
        assertTrue(cache.tryStartRefresh())
        assertFalse("单飞防并发刷新", cache.tryStartRefresh())
        cache.finishRefresh(IntegrityCheckResult.VERIFIED, nowMs = 10_000L)
        assertEquals(
            IntegrityVerificationCache.CacheDecision.ALLOW_FRESH,
            cache.evaluateForHotPath(nowMs = 39_999L),
        )
        assertEquals(
            IntegrityVerificationCache.CacheDecision.ALLOW_REFRESH_ASYNC,
            cache.evaluateForHotPath(nowMs = 40_000L),
        )
        assertEquals(
            IntegrityVerificationCache.CacheDecision.DENY_NEEDS_REFRESH,
            cache.evaluateForHotPath(nowMs = 130_001L),
        )

        // 真实 MISMATCH 具有永久粘性
        assertTrue(cache.tryStartRefresh())
        cache.finishRefresh(IntegrityCheckResult.MISMATCH, nowMs = 131_000L)
        assertTrue(cache.isPermanentlyFailed)
        assertFalse(cache.tryStartRefresh())
        assertEquals(
            IntegrityVerificationCache.CacheDecision.DENY_PERMANENT,
            cache.evaluateForHotPath(nowMs = 131_001L),
        )
    }

    @Test
    fun rebindGuardSkipsWhenDisabledBoundOrAlreadyBinding() {
        assertTrue(
            AccessibilityRebindGuard.shouldInvokeRebind(
                targetInEnabled = true,
                alreadyBound = false,
                alreadyBinding = false,
            ),
        )
        assertFalse(
            "正在绑定中（mBindingServices 命中）不得重复重绑",
            AccessibilityRebindGuard.shouldInvokeRebind(
                targetInEnabled = true,
                alreadyBound = false,
                alreadyBinding = true,
            ),
        )
        assertFalse(
            AccessibilityRebindGuard.shouldInvokeRebind(
                targetInEnabled = true,
                alreadyBound = true,
                alreadyBinding = false,
            ),
        )
        assertFalse(
            AccessibilityRebindGuard.shouldInvokeRebind(
                targetInEnabled = false,
                alreadyBound = false,
                alreadyBinding = false,
            ),
        )
    }

    @Test
    fun bootstrapIdentityAnchorsRealUidWhenLsposedPassesZeroUidAndRejectsTampering() {
        val devPkg = "com.dzshzx.zeta.dev"
        val apkPath = "/data/app/~~abc==/com.dzshzx.zeta.dev-xyz==/base.apk"
        val otherPath = "/data/app/~~def==/com.dzshzx.zeta.dev-new==/base.apk"
        val cert = PackageIntegrityVerifier.sha256Hex("zeta-dev-cert".toByteArray())
        val tamperedCert = PackageIntegrityVerifier.sha256Hex("attacker-cert".toByteArray())

        // 真实 LSPosed v2.2.3 onSystemServerStarting 传 moduleApplicationInfo.uid == 0：
        // 核验 sourceDir 一致 + 离线 APK 证书集合完全相等后，锚定真实应用 UID（10240）与证书
        val anchored =
            PackageIntegrityVerifier.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 0,
                installedSourceDir = apkPath,
                expectedSourceDir = apkPath,
                installedCertDigests = setOf(cert),
                archiveCertDigests = setOf(cert),
            )
        assertEquals(BootstrapIdentityResult.Anchored(10_240, setOf(cert)), anchored)

        // 锚定之后后续校验严格绑定真实 UID + sourceDir + 证书，换签/换路径/换 UID 均立即拒绝
        val locked = anchored as BootstrapIdentityResult.Anchored
        assertTrue(
            PackageIntegrityVerifier.verify(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = locked.uid,
                installedCertDigests = setOf(cert),
                expectedCertDigests = locked.certDigests,
                installedSourceDir = apkPath,
                expectedSourceDir = apkPath,
            ),
        )
        assertFalse(
            "锚定后覆盖安装换路径必须拒绝",
            PackageIntegrityVerifier.verify(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = locked.uid,
                installedCertDigests = setOf(cert),
                expectedCertDigests = locked.certDigests,
                installedSourceDir = otherPath,
                expectedSourceDir = apkPath,
            ),
        )
        assertFalse(
            "锚定后换 UID 必须拒绝",
            PackageIntegrityVerifier.verify(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_999,
                expectedUid = locked.uid,
                installedCertDigests = setOf(cert),
                expectedCertDigests = locked.certDigests,
                installedSourceDir = apkPath,
                expectedSourceDir = apkPath,
            ),
        )
        assertFalse(
            "锚定后重签证书必须拒绝",
            PackageIntegrityVerifier.verify(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = locked.uid,
                installedCertDigests = setOf(tamperedCert),
                expectedCertDigests = locked.certDigests,
                installedSourceDir = apkPath,
                expectedSourceDir = apkPath,
            ),
        )
        assertFalse(
            "verify 绝不接受未锚定的 expectedUid=0",
            PackageIntegrityVerifier.verify(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 0,
                installedCertDigests = setOf(cert),
                expectedCertDigests = setOf(cert),
            ),
        )

        // moduleUid == 0 但缺少 sourceDir、路径不一致、离线证书为空或与已安装包证书不相等时必须严格拒绝
        assertTrue(
            PackageIntegrityVerifier.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 0,
                installedSourceDir = apkPath,
                expectedSourceDir = null,
                installedCertDigests = setOf(cert),
                archiveCertDigests = setOf(cert),
            ) is BootstrapIdentityResult.Mismatch,
        )
        assertTrue(
            PackageIntegrityVerifier.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 0,
                installedSourceDir = otherPath,
                expectedSourceDir = apkPath,
                installedCertDigests = setOf(cert),
                archiveCertDigests = setOf(cert),
            ) is BootstrapIdentityResult.Mismatch,
        )
        assertTrue(
            PackageIntegrityVerifier.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 0,
                installedSourceDir = apkPath,
                expectedSourceDir = apkPath,
                installedCertDigests = setOf(cert),
                archiveCertDigests = setOf(tamperedCert),
            ) is BootstrapIdentityResult.Mismatch,
        )
        assertTrue(
            PackageIntegrityVerifier.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 10_240,
                expectedUid = 0,
                installedSourceDir = apkPath,
                expectedSourceDir = apkPath,
                installedCertDigests = setOf(cert),
                archiveCertDigests = emptySet(),
            ) is BootstrapIdentityResult.Mismatch,
        )
        assertTrue(
            "installedUid 非应用 UID（<10000）必须拒绝",
            PackageIntegrityVerifier.bootstrapIdentity(
                packageName = devPkg,
                expectedPackage = devPkg,
                installedUid = 1_000,
                expectedUid = 0,
                installedSourceDir = apkPath,
                expectedSourceDir = apkPath,
                installedCertDigests = setOf(cert),
                archiveCertDigests = setOf(cert),
            ) is BootstrapIdentityResult.Mismatch,
        )
    }
}
