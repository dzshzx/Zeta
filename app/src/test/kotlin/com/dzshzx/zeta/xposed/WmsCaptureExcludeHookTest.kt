package com.dzshzx.zeta.xposed

import android.content.SharedPreferences
import android.view.WindowManager
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.WmsExcludeConfig
import java.util.concurrent.atomic.AtomicInteger
import java.util.function.Consumer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class WmsCaptureExcludeHookTest {
    // ── Fake SurfaceControl & clone tracker (verifies Blocker-1 live release == 0 & symmetric
    // clone release == 1) ──

    private class FakeSurfaceControl(
        val label: String,
        var valid: Boolean = true,
        val clonedFrom: FakeSurfaceControl? = null,
        val callsite: String? = null,
    ) {
        var releaseCount: Int = 0
            private set

        fun release() {
            releaseCount++
        }
    }

    private class FakeSurfaceControlOps(
        private val failOnCloneLabel: String? = null,
    ) : SurfaceControlOps {
        val createdClones = ArrayList<FakeSurfaceControl>()

        override fun isValid(sc: Any): Boolean = (sc as FakeSurfaceControl).valid

        override fun clone(source: Any, callsite: String): Any {
            val src = source as FakeSurfaceControl
            if (failOnCloneLabel != null && src.label == failOnCloneLabel) {
                throw IllegalStateException("simulated clone failure for ${src.label}")
            }
            val cloned =
                FakeSurfaceControl(
                    label = "${src.label}#clone",
                    valid = src.valid,
                    clonedFrom = src,
                    callsite = callsite,
                )
            createdClones += cloned
            return cloned
        }

        override fun release(sc: Any) {
            (sc as FakeSurfaceControl).release()
        }
    }

    // ── Fake WMS / DisplayContent / WindowState hierarchy ──

    @Suppress("unused")
    private class FakeAttrs(
        @JvmField var type: Int,
        @JvmField var packageName: String?,
    )

    @Suppress("unused")
    private open class FakeWindowContainer(
        @JvmField protected var mSurfaceControl: FakeSurfaceControl?,
    )

    @Suppress("unused")
    private class FakeWindowState(
        @JvmField val mAttrs: FakeAttrs,
        private val visible: Boolean,
        surfaceControl: FakeSurfaceControl?,
        private val owningPackageOverride: String? = null,
    ) : FakeWindowContainer(surfaceControl) {
        fun isVisible(): Boolean = visible

        fun getOwningPackage(): String? = owningPackageOverride ?: mAttrs.packageName
    }

    @Suppress("unused")
    private class FakeDisplayContent(
        private val windows: List<FakeWindowState>,
        private val throwOnTraverse: Boolean = false,
    ) {
        fun forAllWindows(callback: Consumer<FakeWindowState>, traverseTopToBottom: Boolean) {
            if (throwOnTraverse) throw RuntimeException("simulated forAllWindows failure")
            val ordered = if (traverseTopToBottom) windows else windows.asReversed()
            for (w in ordered) {
                callback.accept(w)
            }
        }
    }

    @Suppress("unused")
    private class FakeRootWindowContainer(
        private val displays: Map<Int, FakeDisplayContent>,
    ) {
        fun getDisplayContent(displayId: Int): FakeDisplayContent? = displays[displayId]
    }

    @Suppress("unused")
    private class FakeWms(
        @JvmField val mRoot: FakeRootWindowContainer,
        @JvmField val mGlobalLock: Any = Any(),
    )

    // ── Fake Android 15 (android.window.ScreenCapture$CaptureArgs) ──

    private data class FakeRect(
        var left: Int = 0,
        var top: Int = 0,
        var right: Int = 0,
        var bottom: Int = 0,
    )

    @Suppress("unused")
    private class FakeAndroid15CaptureArgs private constructor(builder: Builder) {
        @JvmField val mPixelFormat: Int = builder.mPixelFormat
        @JvmField val mSourceCrop: FakeRect = builder.mSourceCrop.copy()
        @JvmField val mFrameScaleX: Float = builder.mFrameScaleX
        @JvmField val mFrameScaleY: Float = builder.mFrameScaleY
        @JvmField val mCaptureSecureLayers: Boolean = builder.mCaptureSecureLayers
        @JvmField val mAllowProtected: Boolean = builder.mAllowProtected
        @JvmField val mUid: Long = builder.mUid
        @JvmField val mGrayscale: Boolean = builder.mGrayscale
        @JvmField val mExcludeLayers: Array<FakeSurfaceControl>? = builder.mExcludeLayers
        @JvmField val mHintForSeamlessTransition: Boolean = builder.mHintForSeamlessTransition

        fun release() {
            mExcludeLayers?.forEach { it.release() }
        }

        class Builder {
            var mPixelFormat: Int = 1
            var mSourceCrop: FakeRect = FakeRect()
            var mFrameScaleX: Float = 1f
            var mFrameScaleY: Float = 1f
            var mCaptureSecureLayers: Boolean = false
            var mAllowProtected: Boolean = false
            var mUid: Long = -1L
            var mGrayscale: Boolean = false
            var mExcludeLayers: Array<FakeSurfaceControl>? = null
            var mHintForSeamlessTransition: Boolean = false

            fun setPixelFormat(v: Int): Builder = apply { mPixelFormat = v }

            fun setSourceCrop(r: FakeRect?): Builder = apply {
                mSourceCrop = r?.copy() ?: FakeRect()
            }

            fun setFrameScale(x: Float, y: Float): Builder = apply {
                mFrameScaleX = x
                mFrameScaleY = y
            }

            fun setCaptureSecureLayers(v: Boolean): Builder = apply { mCaptureSecureLayers = v }

            fun setAllowProtected(v: Boolean): Builder = apply { mAllowProtected = v }

            fun setUid(v: Long): Builder = apply { mUid = v }

            fun setGrayscale(v: Boolean): Builder = apply { mGrayscale = v }

            fun setExcludeLayers(layers: Array<FakeSurfaceControl>?): Builder = apply {
                mExcludeLayers = layers
            }

            fun setHintForSeamlessTransition(v: Boolean): Builder = apply {
                mHintForSeamlessTransition = v
            }

            fun build(): FakeAndroid15CaptureArgs = FakeAndroid15CaptureArgs(this)
        }
    }

    // ── Fake Android 16-17 (android.window.ScreenCaptureInternal$CaptureArgs + OEM extra field) ──

    @Suppress("unused")
    private class FakeAndroid17CaptureArgs private constructor(builder: Builder) {
        @JvmField val mPixelFormat: Int = builder.mPixelFormat
        @JvmField val mSourceCrop: FakeRect = builder.mSourceCrop.copy()
        @JvmField val mFrameScaleX: Float = builder.mFrameScaleX
        @JvmField val mFrameScaleY: Float = builder.mFrameScaleY
        @JvmField val mSecureContentPolicy: Int = builder.mSecureContentPolicy
        @JvmField val mProtectedContentPolicy: Int = builder.mProtectedContentPolicy
        @JvmField val mCaptureMode: Int = builder.mCaptureMode
        @JvmField val mUid: Long = builder.mUid
        @JvmField val mGrayscale: Boolean = builder.mGrayscale
        @JvmField val mExcludeLayers: Array<FakeSurfaceControl>? = builder.mExcludeLayers
        @JvmField val mPreserveDisplayColors: Boolean = builder.mPreserveDisplayColors
        @JvmField
        val mUseDisplayInstallationOrientation: Boolean = builder.mUseDisplayInstallationOrientation
        @JvmField val mIncludeSystemOverlays: Boolean = builder.mIncludeSystemOverlays
        @JvmField val mExclusionMask: Int = builder.mExclusionMask
        @JvmField val mRedactMask: Int = builder.mRedactMask
        @JvmField val mHyperOsExtra: Int = builder.mHyperOsExtra

        fun release() {
            mExcludeLayers?.forEach { it.release() }
        }

        class Builder {
            var mPixelFormat: Int = 1
            var mSourceCrop: FakeRect = FakeRect()
            var mFrameScaleX: Float = 1f
            var mFrameScaleY: Float = 1f
            var mSecureContentPolicy: Int = 0
            var mProtectedContentPolicy: Int = 0
            var mCaptureMode: Int = 0
            var mUid: Long = -1L
            var mGrayscale: Boolean = false
            var mExcludeLayers: Array<FakeSurfaceControl>? = null
            var mPreserveDisplayColors: Boolean = false
            var mUseDisplayInstallationOrientation: Boolean = false
            var mIncludeSystemOverlays: Boolean = false
            var mExclusionMask: Int = 0
            var mRedactMask: Int = 0
            // Intentionally has NO setter to verify direct-field fallback preserves OEM fields
            @JvmField var mHyperOsExtra: Int = 0

            fun setPixelFormat(v: Int): Builder = apply { mPixelFormat = v }

            fun setSourceCrop(r: FakeRect?): Builder = apply {
                mSourceCrop = r?.copy() ?: FakeRect()
            }

            fun setFrameScale(x: Float, y: Float): Builder = apply {
                mFrameScaleX = x
                mFrameScaleY = y
            }

            fun setSecureContentPolicy(v: Int): Builder = apply { mSecureContentPolicy = v }

            fun setProtectedContentPolicy(v: Int): Builder = apply { mProtectedContentPolicy = v }

            fun setCaptureMode(v: Int): Builder = apply { mCaptureMode = v }

            fun setUid(v: Long): Builder = apply { mUid = v }

            fun setGrayscale(v: Boolean): Builder = apply { mGrayscale = v }

            fun setExcludeLayers(layers: Array<FakeSurfaceControl>?): Builder = apply {
                mExcludeLayers = layers
            }

            fun setPreserveDisplayColors(v: Boolean): Builder = apply { mPreserveDisplayColors = v }

            fun setUseDisplayInstallationOrientation(v: Boolean): Builder = apply {
                mUseDisplayInstallationOrientation = v
            }

            fun setIncludeSystemOverlays(v: Boolean): Builder = apply { mIncludeSystemOverlays = v }

            fun setExclusionMask(v: Int): Builder = apply { mExclusionMask = v }

            fun setRedactMask(v: Int): Builder = apply { mRedactMask = v }

            fun build(): FakeAndroid17CaptureArgs = FakeAndroid17CaptureArgs(this)
        }
    }

    @Suppress("unused")
    private class BrokenBuildCaptureArgs private constructor() {
        @JvmField val mExcludeLayers: Array<FakeSurfaceControl>? = null

        class Builder {
            fun setExcludeLayers(layers: Array<FakeSurfaceControl>?): Builder = this

            fun build(): BrokenBuildCaptureArgs {
                throw IllegalStateException("simulated CaptureArgs.Builder.build failure")
            }
        }
    }

    @Suppress("unused")
    private class FakeWmsSignatures {
        fun captureDisplay(
            displayId: Int,
            captureArgs: FakeAndroid15CaptureArgs?,
            listener: Any?,
        ) = Unit

        fun captureDisplay(
            displayId: Int,
            captureArgs: FakeAndroid17CaptureArgs?,
            listener: Any?,
            hyperOsExtra: Boolean,
        ) = Unit

        fun captureDisplay(displayId: Int, unrelatedArg: String, listener: Any?) = Unit
    }

    private class FakeSharedPreferences(private val data: Map<String, Any?>) : SharedPreferences {
        override fun getAll(): MutableMap<String, *> = HashMap(data)

        override fun getString(key: String?, defValue: String?): String? =
            data[key] as? String ?: defValue

        override fun getStringSet(
            key: String?,
            defValues: MutableSet<String>?,
        ): MutableSet<String>? = defValues

        override fun getInt(key: String?, defValue: Int): Int =
            when (val v = data[key]) {
                is Int -> v
                else -> defValue
            }

        override fun getLong(key: String?, defValue: Long): Long =
            when (val v = data[key]) {
                is Long -> v
                else -> defValue
            }

        override fun getFloat(key: String?, defValue: Float): Float = defValue

        override fun getBoolean(key: String?, defValue: Boolean): Boolean =
            data[key] as? Boolean ?: defValue

        override fun contains(key: String?): Boolean = data.containsKey(key)

        override fun edit(): SharedPreferences.Editor = throw UnsupportedOperationException()

        override fun registerOnSharedPreferenceChangeListener(
            listener: SharedPreferences.OnSharedPreferenceChangeListener?,
        ) = Unit

        override fun unregisterOnSharedPreferenceChangeListener(
            listener: SharedPreferences.OnSharedPreferenceChangeListener?,
        ) = Unit
    }

    private val modulePkg = "com.dzshzx.zeta"
    private val otherVariantPkg = "com.dzshzx.zeta.dev"
    private val thirdPartyPkg = "com.google.android.marvin.talkback"

    private fun statusForUid(uid: Int): String =
        """
        Name:	app_process64
        Umask:	0022
        State:	S (sleeping)
        Pid:	4242
        Uid:	$uid	$uid	$uid	$uid
        Gid:	$uid	$uid	$uid	$uid
        """
            .trimIndent()

    @Test
    fun configParsesProcStatusUidsValidatesCallerAndIsolatesVariants() {
        assertEquals("daemon_capture_pid", WmsExcludeConfig.KEY_DAEMON_CAPTURE_PID)
        assertEquals("vd_no_anim_enabled", WmsExcludeConfig.KEY_VD_NO_ANIM_ENABLED)
        assertEquals(1000, WmsExcludeConfig.SYSTEM_UID)
        assertEquals(2000, WmsExcludeConfig.SHELL_UID)

        val release = AppVariant("com.dzshzx.zeta")
        val dev = AppVariant("com.dzshzx.zeta.dev")
        assertEquals("zeta_daemon_capture_pid_zeta", WmsExcludeConfig.daemonPidSecureKey(release))
        assertEquals("zeta_daemon_capture_pid_zeta-dev", WmsExcludeConfig.daemonPidSecureKey(dev))
        assertEquals(
            "zeta_wms_exclude_ack_pid_zeta",
            WmsExcludeConfig.daemonPidAckSecureKey(release),
        )
        assertEquals(
            "zeta_wms_exclude_ack_pid_zeta-dev",
            WmsExcludeConfig.daemonPidAckSecureKey(dev),
        )
        assertEquals("ZetaCaptureExclude", WmsExcludeConfig.captureExcludeTag(release))
        assertEquals("ZetaDevCaptureExclude", WmsExcludeConfig.captureExcludeTag(dev))

        // PID parsing
        assertEquals(4242, WmsExcludeConfig.parsePidString(" 4242 \n"))
        assertNull(WmsExcludeConfig.parsePidString(null))
        assertNull(WmsExcludeConfig.parsePidString(""))
        assertNull(WmsExcludeConfig.parsePidString("null"))
        assertNull(WmsExcludeConfig.parsePidString("0"))
        assertNull(WmsExcludeConfig.parsePidString("-7"))
        assertNull(WmsExcludeConfig.parsePidString("abc"))

        // /proc/<pid>/status Uid parsing
        assertEquals(1000, WmsExcludeConfig.parseProcStatusUid(statusForUid(1000)))
        assertEquals(2000, WmsExcludeConfig.parseProcStatusUid(statusForUid(2000)))
        assertEquals(10234, WmsExcludeConfig.parseProcStatusUid(statusForUid(10234)))
        assertEquals(
            1000,
            WmsExcludeConfig.parseProcStatusUid("Uid:   1000   1000   1000   1000\r\n"),
        )
        assertTrue(WmsExcludeConfig.hasTrustedProcStatusUid(statusForUid(1000)))
        assertTrue(WmsExcludeConfig.hasTrustedProcStatusUid(statusForUid(2000)))
        assertFalse(WmsExcludeConfig.hasTrustedProcStatusUid(statusForUid(10234)))
        assertFalse(WmsExcludeConfig.hasTrustedProcStatusUid(statusForUid(0)))
        assertNull(
            "mismatched real vs effective UID must be rejected",
            WmsExcludeConfig.parseProcStatusUid("Uid:\t10234\t1000\t1000\t1000\n"),
        )
        assertNull(
            "spoofed Name line must not fool Uid parser",
            WmsExcludeConfig.parseProcStatusUid("Name:\tUid: 1000\nPid:\t99\n"),
        )
        assertNull(WmsExcludeConfig.parseProcStatusUid(""))
        assertNull(WmsExcludeConfig.parseProcStatusUid(null))

        // Full caller authorization
        assertTrue(
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 4242,
                callingUid = 1000,
                registeredPid = 4242,
                procStatusText = statusForUid(1000),
            ),
        )
        assertTrue(
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 4242,
                callingUid = 2000,
                registeredPid = 4242,
                procStatusText = statusForUid(2000),
            ),
        )
        assertFalse(
            "mismatched callingUid vs /proc Uid must fail closed",
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 4242,
                callingUid = 1000,
                registeredPid = 4242,
                procStatusText = statusForUid(2000),
            ),
        )
        assertFalse(
            "app UID 10234 must always be rejected even if PID matches",
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 4242,
                callingUid = 10234,
                registeredPid = 4242,
                procStatusText = statusForUid(10234),
            ),
        )
        assertFalse(
            "wrong PID (e.g. adb screencap) must be rejected",
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 9999,
                callingUid = 2000,
                registeredPid = 4242,
                procStatusText = statusForUid(2000),
            ),
        )
        assertFalse(
            "unreadable /proc status must fail closed",
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 4242,
                callingUid = 2000,
                registeredPid = 4242,
                procStatusText = null,
            ),
        )

        // RemotePreferences -> Settings.Secure fallback resolution
        assertEquals(
            5555,
            WmsCaptureExcludeHook.resolveRegisteredPid(
                FakeSharedPreferences(mapOf(WmsExcludeConfig.KEY_DAEMON_CAPTURE_PID to 5555)),
            ) {
                "6666"
            },
        )
        assertEquals(
            7777,
            WmsCaptureExcludeHook.resolveRegisteredPid(
                FakeSharedPreferences(mapOf(WmsExcludeConfig.KEY_DAEMON_CAPTURE_PID to "7777")),
            ) {
                "6666"
            },
        )
        assertEquals(
            6666,
            WmsCaptureExcludeHook.resolveRegisteredPid(FakeSharedPreferences(emptyMap())) {
                "6666"
            },
        )
        assertNull(
            "explicitly cleared RemotePreferences PID (0) must not revive stale Settings.Secure",
            WmsCaptureExcludeHook.resolveRegisteredPid(
                FakeSharedPreferences(mapOf(WmsExcludeConfig.KEY_DAEMON_CAPTURE_PID to 0)),
            ) {
                "6666"
            },
        )
        assertEquals(6666, WmsCaptureExcludeHook.resolveRegisteredPid(null) { "6666" })
        assertNull(WmsCaptureExcludeHook.resolveRegisteredPid(null) { "0" })
    }

    @Test
    fun signatureMatchesAndroid15AndAndroid17CaptureDisplayAndRejectsUnrelatedOverload() {
        val methods =
            StructuralMatcher.findMethods(
                FakeWmsSignatures::class.java,
                WmsCaptureExcludeSignature.captureDisplayQuery(),
            )
        assertEquals(2, methods.size)
        assertEquals(FakeAndroid15CaptureArgs::class.java, methods[0].parameterTypes[1])
        assertEquals(FakeAndroid17CaptureArgs::class.java, methods[1].parameterTypes[1])
    }

    @Test
    fun unauthorizedCallersPassThroughWithZeroModificationAndZeroClones() {
        val overlayLive = FakeSurfaceControl("zeta-capsule")
        val wms =
            FakeWms(
                FakeRootWindowContainer(
                    mapOf(
                        0 to
                            FakeDisplayContent(
                                listOf(
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            modulePkg,
                                        ),
                                        visible = true,
                                        surfaceControl = overlayLive,
                                    ),
                                ),
                            ),
                    ),
                ),
            )
        val collector =
            WmsWindowCollector.create(FakeWms::class.java, FakeWindowState::class.java)!!
        val rewriter = CaptureArgsRewriter.create(FakeAndroid17CaptureArgs::class.java)!!
        val scOps = FakeSurfaceControlOps()
        val breaker = HookCircuitBreaker("WmsCaptureExclude")
        val origArgs = FakeAndroid17CaptureArgs.Builder().setFrameScale(0.5f, 0.5f).build()

        // Case 1: adb screencap / UiAutomator (uid=2000, PID != registeredPid)
        var currentPid = 9001
        var currentUid = 2000
        var currentProcStatus: String? = statusForUid(2000)
        val interceptor =
            WmsCaptureExcludeInterceptor(
                modulePackageName = modulePkg,
                rewriter = rewriter,
                windowCollector = collector,
                surfaceOps = scOps,
                breaker = breaker,
                callingPidProvider = { currentPid },
                callingUidProvider = { currentUid },
                registeredPidProvider = { 4242 },
                procStatusReader = { currentProcStatus },
            )

        var originalProceedCount = 0
        var modifiedProceedCount = 0

        fun invokeCapture() {
            interceptor.intercept(
                wms = wms,
                rawArgs = arrayOf(0, origArgs, Any()),
                proceedOriginal = {
                    originalProceedCount++
                    "orig"
                },
                proceedModified = {
                    modifiedProceedCount++
                    "mod"
                },
            )
        }

        // Wrong PID (adb screencap / UiAutomator)
        invokeCapture()
        // Illegal app UID 10234 even with matching PID
        currentPid = 4242
        currentUid = 10234
        currentProcStatus = statusForUid(10234)
        invokeCapture()
        // PID recycled to app UID 10234 in /proc/<pid>/status
        currentPid = 4242
        currentUid = 2000
        currentProcStatus = statusForUid(10234)
        invokeCapture()
        // Unreadable /proc/<pid>/status
        currentProcStatus = null
        invokeCapture()

        assertEquals(4, originalProceedCount)
        assertEquals(0, modifiedProceedCount)
        assertTrue("unauthorized callers must create zero clones", scOps.createdClones.isEmpty())
        assertEquals(0, overlayLive.releaseCount)
        assertEquals(0, breaker.consecutiveErrors)
    }

    @Test
    fun systemUid1000ExcludesMatchingOverlaysReleasesClonesInFinallyAndNeverReleasesLiveSurface() {
        val zetaOverlay1 = FakeSurfaceControl("zeta-capsule")
        val zetaOverlay2 = FakeSurfaceControl("zeta-result-card")
        val zetaInvisibleOverlay = FakeSurfaceControl("zeta-hidden-overlay")
        val zetaInvalidSurfaceOverlay = FakeSurfaceControl("zeta-invalid", valid = false)
        val zetaActivity = FakeSurfaceControl("zeta-main-activity")
        val devOverlay = FakeSurfaceControl("zeta-dev-capsule")
        val thirdPartyOverlay = FakeSurfaceControl("talkback-overlay")
        val otherDisplayOverlay = FakeSurfaceControl("zeta-vd-overlay")
        val callerPreExistingExclude = FakeSurfaceControl("caller-existing")

        val wms =
            FakeWms(
                FakeRootWindowContainer(
                    mapOf(
                        0 to
                            FakeDisplayContent(
                                listOf(
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            modulePkg,
                                        ),
                                        visible = true,
                                        surfaceControl = zetaOverlay1,
                                    ),
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            modulePkg,
                                        ),
                                        visible = true,
                                        surfaceControl = zetaOverlay2,
                                    ),
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            modulePkg,
                                        ),
                                        visible = false,
                                        surfaceControl = zetaInvisibleOverlay,
                                    ),
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            modulePkg,
                                        ),
                                        visible = true,
                                        surfaceControl = zetaInvalidSurfaceOverlay,
                                    ),
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_BASE_APPLICATION,
                                            modulePkg,
                                        ),
                                        visible = true,
                                        surfaceControl = zetaActivity,
                                    ),
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            otherVariantPkg,
                                        ),
                                        visible = true,
                                        surfaceControl = devOverlay,
                                    ),
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            thirdPartyPkg,
                                        ),
                                        visible = true,
                                        surfaceControl = thirdPartyOverlay,
                                    ),
                                ),
                            ),
                        7 to
                            FakeDisplayContent(
                                listOf(
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            modulePkg,
                                        ),
                                        visible = true,
                                        surfaceControl = otherDisplayOverlay,
                                    ),
                                ),
                            ),
                    ),
                ),
            )

        val collector =
            WmsWindowCollector.create(FakeWms::class.java, FakeWindowState::class.java)!!
        val rewriter = CaptureArgsRewriter.create(FakeAndroid17CaptureArgs::class.java)!!
        val scOps = FakeSurfaceControlOps()
        val breaker = HookCircuitBreaker("WmsCaptureExclude")
        val interceptor =
            WmsCaptureExcludeInterceptor(
                modulePackageName = modulePkg,
                rewriter = rewriter,
                windowCollector = collector,
                surfaceOps = scOps,
                breaker = breaker,
                callingPidProvider = { 4242 },
                callingUidProvider = { WmsExcludeConfig.SYSTEM_UID },
                registeredPidProvider = { 4242 },
                procStatusReader = { statusForUid(WmsExcludeConfig.SYSTEM_UID) },
            )

        val originalArgs =
            FakeAndroid17CaptureArgs.Builder()
                .setPixelFormat(4)
                .setSourceCrop(FakeRect(10, 20, 1080, 2400))
                .setFrameScale(0.5f, 0.75f)
                .setSecureContentPolicy(0)
                .setProtectedContentPolicy(0)
                .setCaptureMode(2)
                .setUid(1000L)
                .setGrayscale(true)
                .setPreserveDisplayColors(true)
                .setUseDisplayInstallationOrientation(true)
                .setIncludeSystemOverlays(false)
                .setExclusionMask(0x11)
                .setRedactMask(0x22)
                .setExcludeLayers(arrayOf(callerPreExistingExclude))
                .apply { mHyperOsExtra = 99 }
                .build()

        var seenByWms: FakeAndroid17CaptureArgs? = null
        var clonesReleasedDuringProceed = -1
        interceptor.intercept(
            wms = wms,
            rawArgs = arrayOf(0, originalArgs, Any()),
            proceedOriginal = {
                fail("authorized daemon with visible overlays should use modified args")
            },
            proceedModified = { nextArgs ->
                val args = nextArgs[1] as FakeAndroid17CaptureArgs
                seenByWms = args
                // During WMS captureLayers, clones must still be alive (releaseCount == 0)!
                clonesReleasedDuringProceed = scOps.createdClones.sumOf { it.releaseCount }
                // Simulated WMS for SYSTEM_UID (1000): does NOT call args.release()!
                Unit
            },
        )

        assertNotNull(seenByWms)
        assertNotSame(originalArgs, seenByWms)
        assertEquals("clones must stay alive during captureLayers", 0, clonesReleasedDuringProceed)

        // All original Android 17 + OEM fields must be faithfully preserved
        val rewritten = seenByWms!!
        assertEquals(4, rewritten.mPixelFormat)
        assertEquals(FakeRect(10, 20, 1080, 2400), rewritten.mSourceCrop)
        assertEquals(0.5f, rewritten.mFrameScaleX, 0.0001f)
        assertEquals(0.75f, rewritten.mFrameScaleY, 0.0001f)
        assertEquals(0, rewritten.mSecureContentPolicy)
        assertEquals(0, rewritten.mProtectedContentPolicy)
        assertEquals(2, rewritten.mCaptureMode)
        assertEquals(1000L, rewritten.mUid)
        assertTrue(rewritten.mGrayscale)
        assertTrue(rewritten.mPreserveDisplayColors)
        assertTrue(rewritten.mUseDisplayInstallationOrientation)
        assertFalse(rewritten.mIncludeSystemOverlays)
        assertEquals(0x11, rewritten.mExclusionMask)
        assertEquals(0x22, rewritten.mRedactMask)
        assertEquals(99, rewritten.mHyperOsExtra)

        // Merged mExcludeLayers = [callerPreExistingExclude, clone(zetaOverlay1),
        // clone(zetaOverlay2)]
        val layers = rewritten.mExcludeLayers!!
        assertEquals(3, layers.size)
        assertSame(callerPreExistingExclude, layers[0])
        assertEquals(2, scOps.createdClones.size)
        assertSame(scOps.createdClones[0], layers[1])
        assertSame(scOps.createdClones[1], layers[2])
        assertSame(zetaOverlay1, scOps.createdClones[0].clonedFrom)
        assertSame(zetaOverlay2, scOps.createdClones[1].clonedFrom)
        assertEquals(WmsExcludeConfig.CLONE_CALLSITE, scOps.createdClones[0].callsite)
        assertEquals(WmsExcludeConfig.CLONE_CALLSITE, scOps.createdClones[1].callsite)

        // Blocker-1 symmetry for SYSTEM_UID (1000):
        // Hook's finally released each clone exactly once; live surfaces and caller's layer
        // untouched!
        assertEquals(1, scOps.createdClones[0].releaseCount)
        assertEquals(1, scOps.createdClones[1].releaseCount)
        assertEquals(0, callerPreExistingExclude.releaseCount)
        assertEquals(0, zetaOverlay1.releaseCount)
        assertEquals(0, zetaOverlay2.releaseCount)
        assertEquals(0, zetaInvisibleOverlay.releaseCount)
        assertEquals(0, zetaInvalidSurfaceOverlay.releaseCount)
        assertEquals(0, zetaActivity.releaseCount)
        assertEquals(0, devOverlay.releaseCount)
        assertEquals(0, thirdPartyOverlay.releaseCount)
        assertEquals(0, otherDisplayOverlay.releaseCount)
    }

    @Test
    fun shellUid2000HandsClonesToWmsWithoutDoubleReleaseAndSupportsAndroid15CaptureArgs() {
        val zetaOverlay = FakeSurfaceControl("zeta-capsule")
        val callerExisting = FakeSurfaceControl("caller-existing")
        val wms =
            FakeWms(
                FakeRootWindowContainer(
                    mapOf(
                        0 to
                            FakeDisplayContent(
                                listOf(
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            modulePkg,
                                        ),
                                        visible = true,
                                        surfaceControl = zetaOverlay,
                                    ),
                                ),
                            ),
                    ),
                ),
            )
        val collector =
            WmsWindowCollector.create(FakeWms::class.java, FakeWindowState::class.java)!!
        val rewriter = CaptureArgsRewriter.create(FakeAndroid15CaptureArgs::class.java)!!
        val scOps = FakeSurfaceControlOps()
        val breaker = HookCircuitBreaker("WmsCaptureExclude")
        val interceptor =
            WmsCaptureExcludeInterceptor(
                modulePackageName = modulePkg,
                rewriter = rewriter,
                windowCollector = collector,
                surfaceOps = scOps,
                breaker = breaker,
                callingPidProvider = { 5151 },
                callingUidProvider = { WmsExcludeConfig.SHELL_UID },
                registeredPidProvider = { 5151 },
                procStatusReader = { statusForUid(WmsExcludeConfig.SHELL_UID) },
            )

        val origA15 =
            FakeAndroid15CaptureArgs.Builder()
                .setPixelFormat(3)
                .setSourceCrop(FakeRect(0, 0, 720, 1600))
                .setFrameScale(0.5f, 0.5f)
                .setCaptureSecureLayers(false)
                .setAllowProtected(false)
                .setUid(2000L)
                .setGrayscale(false)
                .setHintForSeamlessTransition(true)
                .setExcludeLayers(arrayOf(callerExisting))
                .build()

        var seenByWms: FakeAndroid15CaptureArgs? = null
        interceptor.intercept(
            wms = wms,
            rawArgs = arrayOf(0, origA15, Any()),
            proceedOriginal = { fail("expected modified Android 15 CaptureArgs") },
            proceedModified = { nextArgs ->
                val args = nextArgs[1] as FakeAndroid15CaptureArgs
                seenByWms = args
                // Simulated WMS tail for callingUid != SYSTEM_UID (2000): calls
                // layerCaptureArgs.release()
                args.release()
            },
        )

        val rewritten = seenByWms!!
        assertEquals(3, rewritten.mPixelFormat)
        assertEquals(FakeRect(0, 0, 720, 1600), rewritten.mSourceCrop)
        assertEquals(0.5f, rewritten.mFrameScaleX, 0.0001f)
        assertEquals(0.5f, rewritten.mFrameScaleY, 0.0001f)
        assertFalse(rewritten.mCaptureSecureLayers)
        assertFalse(rewritten.mAllowProtected)
        assertEquals(2000L, rewritten.mUid)
        assertFalse(rewritten.mGrayscale)
        assertTrue(rewritten.mHintForSeamlessTransition)
        val excludeLayers = rewritten.mExcludeLayers!!
        assertEquals(2, excludeLayers.size)
        assertSame(callerExisting, excludeLayers[0])
        assertSame(scOps.createdClones[0], excludeLayers[1])

        // Blocker-1 symmetry for SHELL_UID (2000):
        // WMS released each excluded handle once; hook MUST NOT double-release!
        assertEquals(1, scOps.createdClones.size)
        assertEquals(1, scOps.createdClones[0].releaseCount)
        assertEquals(1, callerExisting.releaseCount)
        assertEquals(
            "live window SurfaceControl must NEVER be released",
            0,
            zetaOverlay.releaseCount,
        )

        // Also verify null originalArgs works cleanly for Android 15 CaptureArgs
        var seenWhenNullOrig: FakeAndroid15CaptureArgs? = null
        interceptor.intercept(
            wms = wms,
            rawArgs = arrayOf(0, null, Any()),
            proceedOriginal = {
                fail("expected rewritten args even when original CaptureArgs is null")
            },
            proceedModified = { nextArgs ->
                val args = nextArgs[1] as FakeAndroid15CaptureArgs
                seenWhenNullOrig = args
                args.release()
            },
        )
        assertNotNull(seenWhenNullOrig)
        assertEquals(1, seenWhenNullOrig!!.mExcludeLayers!!.size)
        assertEquals(2, scOps.createdClones.size)
        assertEquals(1, scOps.createdClones[1].releaseCount)
        assertEquals(0, zetaOverlay.releaseCount)
    }

    @Test
    fun exceptionPathsLeakZeroClonesAndNeverReleaseLiveSurface() {
        val overlay1 = FakeSurfaceControl("zeta-1")
        val overlay2 = FakeSurfaceControl("zeta-2")
        val wms =
            FakeWms(
                FakeRootWindowContainer(
                    mapOf(
                        0 to
                            FakeDisplayContent(
                                listOf(
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            modulePkg,
                                        ),
                                        visible = true,
                                        surfaceControl = overlay1,
                                    ),
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            modulePkg,
                                        ),
                                        visible = true,
                                        surfaceControl = overlay2,
                                    ),
                                ),
                            ),
                    ),
                ),
            )
        val collector =
            WmsWindowCollector.create(FakeWms::class.java, FakeWindowState::class.java)!!

        // 1. Mid-loop clone failure on overlay2: overlay1's clone must be released immediately and
        // fallback to original
        run {
            val scOps = FakeSurfaceControlOps(failOnCloneLabel = "zeta-2")
            val rewriter = CaptureArgsRewriter.create(FakeAndroid17CaptureArgs::class.java)!!
            val breaker = HookCircuitBreaker("WmsCaptureExclude")
            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = rewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 4242 },
                    callingUidProvider = { 2000 },
                    registeredPidProvider = { 4242 },
                    procStatusReader = { statusForUid(2000) },
                )
            var fallbackCalled = false
            interceptor.intercept(
                wms = wms,
                rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                proceedOriginal = { fallbackCalled = true },
                proceedModified = { fail("should fallback on clone failure") },
            )
            assertTrue(fallbackCalled)
            assertEquals(1, scOps.createdClones.size)
            assertEquals(
                "partial clone must be released on mid-loop failure",
                1,
                scOps.createdClones[0].releaseCount,
            )
            assertEquals(0, overlay1.releaseCount)
            assertEquals(0, overlay2.releaseCount)
            assertEquals(1, breaker.consecutiveErrors)
        }

        // 2. CaptureArgs.Builder.build() throws after both clones created: BOTH clones must be
        // released
        run {
            val scOps = FakeSurfaceControlOps()
            val brokenRewriter = CaptureArgsRewriter.create(BrokenBuildCaptureArgs::class.java)!!
            val breaker = HookCircuitBreaker("WmsCaptureExclude")
            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = brokenRewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 4242 },
                    callingUidProvider = { 2000 },
                    registeredPidProvider = { 4242 },
                    procStatusReader = { statusForUid(2000) },
                )
            var fallbackCalled = false
            interceptor.intercept(
                wms = wms,
                rawArgs = arrayOf(0, null, Any()),
                proceedOriginal = { fallbackCalled = true },
                proceedModified = { fail("should fallback when CaptureArgs.build throws") },
            )
            assertTrue(fallbackCalled)
            assertEquals(2, scOps.createdClones.size)
            assertEquals(1, scOps.createdClones[0].releaseCount)
            assertEquals(1, scOps.createdClones[1].releaseCount)
            assertEquals(0, overlay1.releaseCount)
            assertEquals(0, overlay2.releaseCount)
            assertEquals(1, breaker.consecutiveErrors)
        }

        // 3. chain.proceed throws SecurityException before WMS tail release under BOTH uid=1000 and
        // uid=2000
        for (uid in listOf(WmsExcludeConfig.SYSTEM_UID, WmsExcludeConfig.SHELL_UID)) {
            val scOps = FakeSurfaceControlOps()
            val rewriter = CaptureArgsRewriter.create(FakeAndroid17CaptureArgs::class.java)!!
            val breaker = HookCircuitBreaker("WmsCaptureExclude")
            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = rewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 4242 },
                    callingUidProvider = { uid },
                    registeredPidProvider = { 4242 },
                    procStatusReader = { statusForUid(uid) },
                )
            val thrown = runCatching {
                interceptor.intercept(
                    wms = wms,
                    rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                    proceedOriginal = { fail("expected modified proceed") },
                    proceedModified = {
                        throw SecurityException("Requires READ_FRAME_BUFFER permission")
                    },
                )
            }
                .exceptionOrNull()
            assertTrue(
                "WMS SecurityException must propagate (uid=$uid)",
                thrown is SecurityException,
            )
            assertEquals(2, scOps.createdClones.size)
            assertEquals(
                "clone 0 must be released on proceed exception (uid=$uid)",
                1,
                scOps.createdClones[0].releaseCount,
            )
            assertEquals(
                "clone 1 must be released on proceed exception (uid=$uid)",
                1,
                scOps.createdClones[1].releaseCount,
            )
            assertEquals(0, overlay1.releaseCount)
            assertEquals(0, overlay2.releaseCount)
            assertEquals(
                "WMS own exception must not trip circuit breaker (uid=$uid)",
                0,
                breaker.consecutiveErrors,
            )
        }
    }

    @Test
    fun reentrancyGuardPreventsDuplicateCloningOnOverloadDelegation() {
        val overlay = FakeSurfaceControl("zeta-capsule")
        val wms =
            FakeWms(
                FakeRootWindowContainer(
                    mapOf(
                        0 to
                            FakeDisplayContent(
                                listOf(
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            modulePkg,
                                        ),
                                        visible = true,
                                        surfaceControl = overlay,
                                    ),
                                ),
                            ),
                    ),
                ),
            )
        val collector =
            WmsWindowCollector.create(FakeWms::class.java, FakeWindowState::class.java)!!
        val rewriter = CaptureArgsRewriter.create(FakeAndroid17CaptureArgs::class.java)!!
        val scOps = FakeSurfaceControlOps()
        val breaker = HookCircuitBreaker("WmsCaptureExclude")
        val sharedReentrancy = ReentrancyGuard()

        lateinit var interceptor: WmsCaptureExcludeInterceptor
        interceptor =
            WmsCaptureExcludeInterceptor(
                modulePackageName = modulePkg,
                rewriter = rewriter,
                windowCollector = collector,
                surfaceOps = scOps,
                breaker = breaker,
                reentrancy = sharedReentrancy,
                callingPidProvider = { 4242 },
                callingUidProvider = { WmsExcludeConfig.SYSTEM_UID },
                registeredPidProvider = { 4242 },
                procStatusReader = { statusForUid(WmsExcludeConfig.SYSTEM_UID) },
            )

        var innerUsedOriginal = false
        interceptor.intercept(
            wms = wms,
            rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
            proceedOriginal = { fail("outer should modify") },
            proceedModified = { outerNext ->
                // Simulate outer 3-arg captureDisplay delegating to an inner 4-arg captureDisplay
                // hook
                interceptor.intercept(
                    wms = wms,
                    rawArgs = arrayOf(0, outerNext[1], outerNext[2], false),
                    proceedOriginal = { innerUsedOriginal = true },
                    proceedModified = { fail("inner reentrant call must pass through untouched") },
                )
            },
        )

        assertTrue(innerUsedOriginal)
        assertEquals("must clone only once across delegated overloads", 1, scOps.createdClones.size)
        assertEquals(1, scOps.createdClones[0].releaseCount)
        assertEquals(0, overlay.releaseCount)
    }

    @Test
    fun threeConsecutiveErrorsTripCircuitBreakerUnhookAllAndStopIntercepting() {
        val brokenWms =
            FakeWms(
                FakeRootWindowContainer(
                    mapOf(0 to FakeDisplayContent(emptyList(), throwOnTraverse = true)),
                ),
            )
        val collector =
            WmsWindowCollector.create(FakeWms::class.java, FakeWindowState::class.java)!!
        val rewriter = CaptureArgsRewriter.create(FakeAndroid17CaptureArgs::class.java)!!
        val scOps = FakeSurfaceControlOps()

        val unhookedCount = AtomicInteger(0)
        var trippedSubsystem: String? = null
        val breaker =
            HookCircuitBreaker("WmsCaptureExclude", maxConsecutiveErrors = 3) { sub, _ ->
                trippedSubsystem = sub
            }
        breaker.register { unhookedCount.incrementAndGet() }
        breaker.register { unhookedCount.incrementAndGet() }

        var callingPid = 4242
        var callingUid = 2000
        var registeredPidCalls = 0
        val interceptor =
            WmsCaptureExcludeInterceptor(
                modulePackageName = modulePkg,
                rewriter = rewriter,
                windowCollector = collector,
                surfaceOps = scOps,
                breaker = breaker,
                callingPidProvider = { callingPid },
                callingUidProvider = { callingUid },
                registeredPidProvider = {
                    registeredPidCalls++
                    4242
                },
                procStatusReader = { statusForUid(callingUid) },
            )

        var fallbackCount = 0
        fun callCapture() {
            interceptor.intercept(
                wms = brokenWms,
                rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                proceedOriginal = { fallbackCount++ },
                proceedModified = { fail("broken traversal must fallback") },
            )
        }

        // Failure #1 & #2
        callCapture()
        callCapture()
        assertEquals(2, breaker.consecutiveErrors)
        assertFalse(breaker.isTripped)
        assertEquals(0, unhookedCount.get())

        // Unrelated adb screencap pass-through must NOT reset the consecutive error streak
        callingPid = 9999
        callCapture()
        assertEquals(2, breaker.consecutiveErrors)
        assertFalse(breaker.isTripped)

        // Failure #3 -> trips breaker & auto-unhooks all handles
        callingPid = 4242
        callCapture()
        assertTrue(breaker.isTripped)
        assertEquals("WmsCaptureExclude", trippedSubsystem)
        assertEquals(2, unhookedCount.get())
        assertEquals(0, breaker.handleCount)

        // Post-trip calls immediately bypass hook logic completely
        val lookupsBefore = registeredPidCalls
        callCapture()
        assertEquals(lookupsBefore, registeredPidCalls)
        assertEquals(5, fallbackCount)
    }

    @Test
    fun disabledToggleAndEmptyOverlayDisplayPassThroughCleanly() {
        val overlay = FakeSurfaceControl("zeta-capsule")
        val wms =
            FakeWms(
                FakeRootWindowContainer(
                    mapOf(
                        0 to
                            FakeDisplayContent(
                                listOf(
                                    FakeWindowState(
                                        FakeAttrs(
                                            WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                                            modulePkg,
                                        ),
                                        visible = true,
                                        surfaceControl = overlay,
                                    ),
                                ),
                            ),
                        5 to FakeDisplayContent(emptyList()),
                    ),
                ),
            )
        val collector =
            WmsWindowCollector.create(FakeWms::class.java, FakeWindowState::class.java)!!
        val rewriter = CaptureArgsRewriter.create(FakeAndroid17CaptureArgs::class.java)!!
        val scOps = FakeSurfaceControlOps()
        val breaker = HookCircuitBreaker("WmsCaptureExclude")
        var enabled = false

        val interceptor =
            WmsCaptureExcludeInterceptor(
                modulePackageName = modulePkg,
                rewriter = rewriter,
                windowCollector = collector,
                surfaceOps = scOps,
                breaker = breaker,
                enabledProvider = { enabled },
                callingPidProvider = { 4242 },
                callingUidProvider = { 1000 },
                registeredPidProvider = { 4242 },
                procStatusReader = { statusForUid(1000) },
            )

        var origCount = 0
        // Toggle off -> straight pass-through
        interceptor.intercept(
            wms = wms,
            rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
            proceedOriginal = { origCount++ },
            proceedModified = { fail("disabled hook must pass through") },
        )

        // Toggle on, but display 5 has 0 overlays -> straight pass-through and resets breaker
        // streak
        breaker.recordFailure(RuntimeException("prior transient error"))
        assertEquals(1, breaker.consecutiveErrors)
        enabled = true
        interceptor.intercept(
            wms = wms,
            rawArgs = arrayOf(5, FakeAndroid17CaptureArgs.Builder().build(), Any()),
            proceedOriginal = { origCount++ },
            proceedModified = { fail("display with zero overlays should pass through untouched") },
        )

        assertEquals(2, origCount)
        assertEquals(0, breaker.consecutiveErrors)
        assertTrue(scOps.createdClones.isEmpty())
        assertEquals(0, overlay.releaseCount)
    }

    @Test
    fun ackCoordinatorSyncsLiveAckResetsOnDisableOrTripAndHandlesClientResetToZero() {
        var enabled = true
        var tripped = false
        var registeredPid: Int? = 4242
        var liveAck: String? = "0"
        val writes = ArrayList<String>()

        val coordinator =
            WmsExcludeAckCoordinator(
                enabledProvider = { enabled },
                isTrippedProvider = { tripped },
                registeredPidProvider = { registeredPid },
                readAck = { liveAck },
                writeAck = { value ->
                    writes += value
                    liveAck = value
                },
            )

        // Initial boot sync: 0 -> 4242
        assertEquals("4242", coordinator.syncAckPid())
        assertEquals(listOf("4242"), writes)

        // Idempotent when live ACK already matches
        assertEquals("4242", coordinator.syncAckPid())
        assertEquals(listOf("4242"), writes)

        // Client resets ACK to "0" before re-publishing the same PID -> must write again
        liveAck = "0"
        assertEquals("4242", coordinator.syncAckPid())
        assertEquals(listOf("4242", "4242"), writes)

        // Toggle off -> clears ACK to "0"
        enabled = false
        assertEquals("0", coordinator.syncAckPid())
        assertEquals("0", liveAck)

        // Re-enable, then circuit breaker trips -> clears ACK to "0"
        enabled = true
        assertEquals("4242", coordinator.syncAckPid())
        tripped = true
        assertEquals("0", coordinator.syncAckPid())
        assertEquals("0", liveAck)

        // Untripped with no registered PID -> stays "0"
        tripped = false
        registeredPid = null
        assertEquals("0", coordinator.syncAckPid())
        assertEquals(listOf("4242", "4242", "0", "4242", "0"), writes)
    }

    // ── HyperOS 4.0 getCaptureArgs OEM overwrite + mIsCastMode + unreadable /proc fallback ──

    @Suppress("unused")
    private class FakeHyperOsLayerCaptureArgs(
        @JvmField val mExcludeLayers: Array<FakeSurfaceControl>?,
    ) {
        fun release() {
            mExcludeLayers?.forEach { it.release() }
        }
    }

    @Suppress("unused")
    private class FakeHyperOsWms(
        @JvmField val mRoot: FakeRootWindowContainer,
        @JvmField val mGlobalLock: Any = Any(),
        @JvmField var mIsCastMode: Boolean = false,
    ) {
        fun getCaptureArgs(
            displayId: Int,
            captureArgs: FakeAndroid17CaptureArgs?,
        ): FakeHyperOsLayerCaptureArgs = getCaptureArgs(displayId, captureArgs, 0)

        fun getCaptureArgs(
            displayId: Int,
            captureArgs: FakeAndroid17CaptureArgs?,
            miErrorCode: Int,
        ): FakeHyperOsLayerCaptureArgs = FakeHyperOsLayerCaptureArgs(emptyArray())
    }

    @Test
    fun unreadableProcStatusFallsBackOnlyWhenKernelPidAndTrustedUidAreVerifiedAndNotSelf() {
        assertTrue(
            "kernel Binder uid=1000 + matching external PID must pass when /proc is unreadable",
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 4831,
                callingUid = 1000,
                registeredPid = 4831,
                procStatusText = null,
                myPid = 3995,
                allowUnreadableProc = true,
            ),
        )
        assertTrue(
            "kernel Binder uid=2000 + matching external PID must pass when /proc is unreadable",
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 4832,
                callingUid = 2000,
                registeredPid = 4832,
                procStatusText = null,
                myPid = 3995,
                allowUnreadableProc = true,
            ),
        )
        assertFalse(
            "in-process system_server call (callingPid == myPid) must always be rejected",
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 3995,
                callingUid = 1000,
                registeredPid = 3995,
                procStatusText = null,
                myPid = 3995,
                allowUnreadableProc = true,
            ),
        )
        assertFalse(
            "readable but empty /proc status must still fail closed",
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 4831,
                callingUid = 1000,
                registeredPid = 4831,
                procStatusText = "",
                myPid = 3995,
                allowUnreadableProc = true,
            ),
        )
        assertFalse(
            "readable /proc status with mismatched UID must still fail closed",
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 4831,
                callingUid = 1000,
                registeredPid = 4831,
                procStatusText = statusForUid(2000),
                myPid = 3995,
                allowUnreadableProc = true,
            ),
        )
        assertFalse(
            "untrusted app UID must be rejected even when allowUnreadableProc=true",
            WmsExcludeConfig.isAuthorizedCaptureCaller(
                callingPid = 4831,
                callingUid = 10342,
                registeredPid = 4831,
                procStatusText = null,
                myPid = 3995,
                allowUnreadableProc = true,
            ),
        )
    }

    @Test
    fun hyperOsGetCaptureArgsOverwriteRestoresClonedOverlaysPreservesCastLayersAndReleasesSymmetrically() {
        val getMethods =
            StructuralMatcher.findMethods(
                FakeHyperOsWms::class.java,
                WmsCaptureExcludeSignature.getCaptureArgsQuery(),
            )
        assertEquals(2, getMethods.size)
        val merger = LayerCaptureArgsMerger.create(FakeHyperOsLayerCaptureArgs::class.java)
        assertNotNull(merger)
        val castField =
            StructuralMatcher.findField(
                FakeHyperOsWms::class.java,
                WmsCaptureExcludeSignature.isCastModeFieldQuery(),
            )
        assertNotNull(castField)

        val liveCapsule = FakeSurfaceControl("zeta-capsule")
        val castLayer = FakeSurfaceControl("miui-cast-layer")
        val wms =
            FakeHyperOsWms(
                mRoot =
                    FakeRootWindowContainer(
                        mapOf(
                            0 to
                                FakeDisplayContent(
                                    listOf(
                                        FakeWindowState(
                                            FakeAttrs(
                                                WindowManager.LayoutParams
                                                    .TYPE_ACCESSIBILITY_OVERLAY,
                                                modulePkg,
                                            ),
                                            visible = true,
                                            surfaceControl = liveCapsule,
                                        ),
                                    ),
                                ),
                        ),
                    ),
            )
        val collector =
            WmsWindowCollector.create(FakeHyperOsWms::class.java, FakeWindowState::class.java)!!
        val rewriter = CaptureArgsRewriter.create(FakeAndroid17CaptureArgs::class.java)!!
        val scope = ActiveCaptureExclusionScope()

        // Case 1: HyperOS uid=1000 (WMS skips layerCaptureArgs.release(); OEM overwrites
        // mExcludeLayers)
        run {
            val scOps = FakeSurfaceControlOps()
            val breaker = HookCircuitBreaker("WmsCaptureExclude")
            var reappliedDetail = false
            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = rewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 4831 },
                    callingUidProvider = { WmsExcludeConfig.SYSTEM_UID },
                    registeredPidProvider = { 4831 },
                    procStatusReader = { null },
                    myPidProvider = { 3995 },
                    allowUnreadableProc = true,
                    exclusionScope = scope,
                    getCaptureArgsHooked = true,
                    isCastModeProvider = { castField!!.getBoolean(it) },
                    onAppliedDetail = { _, _, _, _, reapplied -> reappliedDetail = reapplied },
                )

            var finalLayerArgs: FakeHyperOsLayerCaptureArgs? = null
            interceptor.intercept(
                wms = wms,
                rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                proceedOriginal = { fail("expected authorized interception") },
                proceedModified = {
                    // Simulate HyperOS WMS.getCaptureArgs wiping captureArgs.mExcludeLayers with
                    // castLayer
                    val oemLayerArgs = FakeHyperOsLayerCaptureArgs(arrayOf(castLayer))
                    assertTrue(scope.onGetCaptureArgsReturned(oemLayerArgs, merger!!))
                    // Idempotent on second call (e.g. 2-param -> 3-param delegation)
                    assertFalse(scope.onGetCaptureArgsReturned(oemLayerArgs, merger))
                    finalLayerArgs = oemLayerArgs
                    // uid=1000 skips layerArgs.release() in WMS
                },
            )

            assertTrue("HyperOS OEM overwrite must be detected & reapplied", reappliedDetail)
            assertNull("ThreadLocal scope must be cleared after captureDisplay", scope.current())
            val merged = finalLayerArgs!!.mExcludeLayers!!
            assertEquals(2, merged.size)
            assertSame(castLayer, merged[0])
            assertSame(scOps.createdClones.single(), merged[1])
            assertEquals(1, scOps.createdClones.single().releaseCount)
            assertEquals(0, liveCapsule.releaseCount)
            assertEquals(0, castLayer.releaseCount)
        }

        // Case 2: HyperOS uid=2000 & mIsCastMode=false (WMS calls layerArgs.release() -> clones
        // released once by WMS)
        run {
            wms.mIsCastMode = false
            val scOps = FakeSurfaceControlOps()
            val breaker = HookCircuitBreaker("WmsCaptureExclude")
            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = rewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 4832 },
                    callingUidProvider = { WmsExcludeConfig.SHELL_UID },
                    registeredPidProvider = { 4832 },
                    procStatusReader = { statusForUid(2000) },
                    myPidProvider = { 3995 },
                    allowUnreadableProc = true,
                    exclusionScope = scope,
                    getCaptureArgsHooked = true,
                    isCastModeProvider = { castField!!.getBoolean(it) },
                )

            interceptor.intercept(
                wms = wms,
                rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                proceedOriginal = { fail("expected authorized interception") },
                proceedModified = {
                    val oemLayerArgs = FakeHyperOsLayerCaptureArgs(emptyArray())
                    assertTrue(scope.onGetCaptureArgsReturned(oemLayerArgs, merger!!))
                    // WMS calls layerArgs.release() when uid != 1000 && !mIsCastMode
                    oemLayerArgs.release()
                },
            )
            assertEquals(1, scOps.createdClones.single().releaseCount)
            assertEquals(0, liveCapsule.releaseCount)
        }

        // Case 3: HyperOS uid=2000 & mIsCastMode=true (HyperOS skips layerArgs.release() -> finally
        // releases clones once)
        run {
            wms.mIsCastMode = true
            val scOps = FakeSurfaceControlOps()
            val breaker = HookCircuitBreaker("WmsCaptureExclude")
            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = rewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 4832 },
                    callingUidProvider = { WmsExcludeConfig.SHELL_UID },
                    registeredPidProvider = { 4832 },
                    procStatusReader = { statusForUid(2000) },
                    myPidProvider = { 3995 },
                    allowUnreadableProc = true,
                    exclusionScope = scope,
                    getCaptureArgsHooked = true,
                    isCastModeProvider = { castField!!.getBoolean(it) },
                )

            interceptor.intercept(
                wms = wms,
                rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                proceedOriginal = { fail("expected authorized interception") },
                proceedModified = {
                    val oemLayerArgs = FakeHyperOsLayerCaptureArgs(emptyArray())
                    assertTrue(scope.onGetCaptureArgsReturned(oemLayerArgs, merger!!))
                    // mIsCastMode == true: HyperOS WMS skips layerArgs.release()
                },
            )
            assertEquals(1, scOps.createdClones.single().releaseCount)
            assertEquals(0, liveCapsule.releaseCount)
        }

        // Case 4: Stock AOSP (LayerCaptureArgs already preserves clones) -> reapplied=false, no
        // duplicate
        run {
            wms.mIsCastMode = false
            val scOps = FakeSurfaceControlOps()
            val breaker = HookCircuitBreaker("WmsCaptureExclude")
            var reappliedDetail = true
            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = rewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 4831 },
                    callingUidProvider = { WmsExcludeConfig.SYSTEM_UID },
                    registeredPidProvider = { 4831 },
                    procStatusReader = { statusForUid(1000) },
                    myPidProvider = { 3995 },
                    allowUnreadableProc = true,
                    exclusionScope = scope,
                    getCaptureArgsHooked = true,
                    onAppliedDetail = { _, _, _, _, reapplied -> reappliedDetail = reapplied },
                )

            interceptor.intercept(
                wms = wms,
                rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                proceedOriginal = { fail("expected authorized interception") },
                proceedModified = { nextArgs ->
                    val modified = nextArgs[1] as FakeAndroid17CaptureArgs
                    val aospLayerArgs = FakeHyperOsLayerCaptureArgs(modified.mExcludeLayers)
                    assertFalse(scope.onGetCaptureArgsReturned(aospLayerArgs, merger!!))
                    assertEquals(1, aospLayerArgs.mExcludeLayers!!.size)
                },
            )
            assertFalse(reappliedDetail)
            assertEquals(1, scOps.createdClones.single().releaseCount)
            assertEquals(0, liveCapsule.releaseCount)
        }

        // Case 5: Unrelated caller hitting getCaptureArgs -> scope is inactive -> 0 mutations
        val unrelatedLayerArgs = FakeHyperOsLayerCaptureArgs(emptyArray())
        assertFalse(scope.onGetCaptureArgsReturned(unrelatedLayerArgs, merger!!))
        assertEquals(0, unrelatedLayerArgs.mExcludeLayers!!.size)
    }

    @Test
    fun getCaptureArgsMergeFailuresTripCircuitBreakerAndCastModeFlipsAndSelfCallsAreHandled() {
        val liveCapsule = FakeSurfaceControl("zeta-capsule")
        val wms =
            FakeHyperOsWms(
                mRoot =
                    FakeRootWindowContainer(
                        mapOf(
                            0 to
                                FakeDisplayContent(
                                    listOf(
                                        FakeWindowState(
                                            FakeAttrs(
                                                WindowManager.LayoutParams
                                                    .TYPE_ACCESSIBILITY_OVERLAY,
                                                modulePkg,
                                            ),
                                            visible = true,
                                            surfaceControl = liveCapsule,
                                        ),
                                    ),
                                ),
                        ),
                    ),
            )
        val collector =
            WmsWindowCollector.create(FakeHyperOsWms::class.java, FakeWindowState::class.java)!!
        val rewriter = CaptureArgsRewriter.create(FakeAndroid17CaptureArgs::class.java)!!
        val merger = LayerCaptureArgsMerger.create(FakeHyperOsLayerCaptureArgs::class.java)!!
        val castField =
            StructuralMatcher.findField(
                FakeHyperOsWms::class.java,
                WmsCaptureExcludeSignature.isCastModeFieldQuery(),
            )!!

        // 1. Consecutive getCaptureArgs merge failures must accumulate & trip breaker (not reset by
        //    captureDisplay's pre-proceed preparation)
        run {
            val scOps = FakeSurfaceControlOps()
            val scope = ActiveCaptureExclusionScope()
            val unhookedCount = AtomicInteger(0)
            var trippedSub: String? = null
            val breaker =
                HookCircuitBreaker("WmsCaptureExclude", maxConsecutiveErrors = 3) { sub, _ ->
                    trippedSub = sub
                }
            breaker.register { unhookedCount.incrementAndGet() }

            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = rewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 4831 },
                    callingUidProvider = { WmsExcludeConfig.SYSTEM_UID },
                    registeredPidProvider = { 4831 },
                    procStatusReader = { null },
                    myPidProvider = { 3995 },
                    allowUnreadableProc = true,
                    exclusionScope = scope,
                    getCaptureArgsHooked = true,
                    isCastModeProvider = { castField.getBoolean(it) },
                )

            repeat(3) { idx ->
                interceptor.intercept(
                    wms = wms,
                    rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                    proceedOriginal = { fail("unexpected pass-through before trip #$idx") },
                    proceedModified = {
                        // Pass an incompatible object so merger.ensureExcluded throws
                        // IllegalArgumentException
                        assertFalse(scope.handleGetCaptureArgsResult(Any(), merger, breaker))
                    },
                )
            }
            assertTrue("3 consecutive getCaptureArgs failures must trip breaker", breaker.isTripped)
            assertEquals("WmsCaptureExclude", trippedSub)
            assertEquals(1, unhookedCount.get())
            assertEquals(3, scOps.createdClones.size)
            assertTrue(scOps.createdClones.all { it.releaseCount == 1 })
        }

        // 1b. SHELL_UID (2000) + mIsCastMode=false: when getCaptureArgs merge throws OR breaker
        //     already tripped concurrently, layerArgsObserved must stay false so intercept
        //     releases clones once (zero native SurfaceControl leak)
        run {
            wms.mIsCastMode = false
            val scOps = FakeSurfaceControlOps()
            val scope = ActiveCaptureExclusionScope()
            val breaker = HookCircuitBreaker("WmsCaptureExclude", maxConsecutiveErrors = 3)
            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = rewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 4832 },
                    callingUidProvider = { WmsExcludeConfig.SHELL_UID },
                    registeredPidProvider = { 4832 },
                    procStatusReader = { statusForUid(2000) },
                    myPidProvider = { 3995 },
                    allowUnreadableProc = true,
                    exclusionScope = scope,
                    getCaptureArgsHooked = true,
                    isCastModeProvider = { castField.getBoolean(it) },
                )

            repeat(3) { idx ->
                interceptor.intercept(
                    wms = wms,
                    rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                    proceedOriginal = { fail("unexpected pass-through before trip #$idx") },
                    proceedModified = {
                        // Simulate HyperOS wiping mExcludeLayers and merger throwing -> WMS does
                        // NOT release clones, so intercept must release them once
                        assertFalse(scope.handleGetCaptureArgsResult(Any(), merger, breaker))
                    },
                )
            }
            assertTrue(
                "SHELL_UID 3 consecutive merge failures must trip breaker",
                breaker.isTripped,
            )
            assertEquals(3, scOps.createdClones.size)
            assertTrue(
                "SHELL_UID merge failure must release every clone exactly once (zero leak)",
                scOps.createdClones.all { it.releaseCount == 1 },
            )
        }

        // 2. mIsCastMode flipping false -> true DURING uid=2000 capture must still release clones
        run {
            wms.mIsCastMode = false
            val scOps = FakeSurfaceControlOps()
            val scope = ActiveCaptureExclusionScope()
            val breaker = HookCircuitBreaker("WmsCaptureExclude")
            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = rewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 4832 },
                    callingUidProvider = { WmsExcludeConfig.SHELL_UID },
                    registeredPidProvider = { 4832 },
                    procStatusReader = { statusForUid(2000) },
                    myPidProvider = { 3995 },
                    allowUnreadableProc = true,
                    exclusionScope = scope,
                    getCaptureArgsHooked = true,
                    isCastModeProvider = { castField.getBoolean(it) },
                )

            interceptor.intercept(
                wms = wms,
                rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                proceedOriginal = { fail("expected authorized interception") },
                proceedModified = {
                    val oemLayerArgs = FakeHyperOsLayerCaptureArgs(emptyArray())
                    assertTrue(scope.handleGetCaptureArgsResult(oemLayerArgs, merger, breaker))
                    // Simulate HyperOS entering cast mode mid-capture so WMS skips tail release()
                    wms.mIsCastMode = true
                },
            )
            assertEquals(1, scOps.createdClones.single().releaseCount)
            assertEquals(0, breaker.consecutiveErrors)
        }

        // 3. mIsCastMode flipping true -> false DURING uid=2000 capture (WMS calls release()) must
        //    NOT double-release
        run {
            wms.mIsCastMode = true
            val scOps = FakeSurfaceControlOps()
            val scope = ActiveCaptureExclusionScope()
            val breaker = HookCircuitBreaker("WmsCaptureExclude")
            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = rewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 4832 },
                    callingUidProvider = { WmsExcludeConfig.SHELL_UID },
                    registeredPidProvider = { 4832 },
                    procStatusReader = { statusForUid(2000) },
                    myPidProvider = { 3995 },
                    allowUnreadableProc = true,
                    exclusionScope = scope,
                    getCaptureArgsHooked = true,
                    isCastModeProvider = { castField.getBoolean(it) },
                )

            interceptor.intercept(
                wms = wms,
                rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                proceedOriginal = { fail("expected authorized interception") },
                proceedModified = {
                    val oemLayerArgs = FakeHyperOsLayerCaptureArgs(emptyArray())
                    assertTrue(scope.handleGetCaptureArgsResult(oemLayerArgs, merger, breaker))
                    // Simulate HyperOS exiting cast mode mid-capture so WMS runs tail release()
                    wms.mIsCastMode = false
                    oemLayerArgs.release()
                },
            )
            assertEquals(1, scOps.createdClones.single().releaseCount)
        }

        // 4. system_server self-call (callingPid == myPid) must short-circuit BEFORE
        //    registeredPidProvider and never emit onSkipped
        run {
            val scOps = FakeSurfaceControlOps()
            val breaker = HookCircuitBreaker("WmsCaptureExclude")
            var pidLookups = 0
            var skippedCalls = 0
            val interceptor =
                WmsCaptureExcludeInterceptor(
                    modulePackageName = modulePkg,
                    rewriter = rewriter,
                    windowCollector = collector,
                    surfaceOps = scOps,
                    breaker = breaker,
                    callingPidProvider = { 3995 },
                    callingUidProvider = { WmsExcludeConfig.SYSTEM_UID },
                    registeredPidProvider = {
                        pidLookups++
                        4831
                    },
                    myPidProvider = { 3995 },
                    onSkipped = { _, _, _, _, _, _ -> skippedCalls++ },
                )

            var origCalls = 0
            interceptor.intercept(
                wms = wms,
                rawArgs = arrayOf(0, FakeAndroid17CaptureArgs.Builder().build(), Any()),
                proceedOriginal = { origCalls++ },
                proceedModified = { fail("system_server self-call must pass through untouched") },
            )
            assertEquals(1, origCalls)
            assertEquals(0, pidLookups)
            assertEquals(0, skippedCalls)
        }
    }
}
