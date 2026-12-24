package com.dzshzx.zeta.phone

import android.os.Binder
import android.os.IBinder
import android.os.IInterface
import java.io.PipedInputStream
import java.io.PipedOutputStream
import java.util.Base64
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.function.BiConsumer
import java.util.function.ObjIntConsumer
import kotlin.concurrent.thread
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class ScreenCaptureCompatTest {
    private class FakeHardwareBuffer : AutoCloseable {
        val closeCount = AtomicInteger(0)

        override fun close() {
            closeCount.incrementAndGet()
        }
    }

    @Suppress("unused")
    private class FakeScreenshotHardwareBuffer(
        private val hwBuffer: FakeHardwareBuffer,
        private val secureLayers: Boolean,
        private val colorSpaceToken: Any? = "srgb",
    ) {
        fun getHardwareBuffer(): FakeHardwareBuffer = hwBuffer

        fun containsSecureLayers(): Boolean = secureLayers

        fun getColorSpace(): Any? = colorSpaceToken
    }

    @Suppress("unused")
    private class FakeScreenshotNoSecureMethod(
        private val hwBuffer: FakeHardwareBuffer,
        private val mGainmap: FakeHardwareBuffer? = null,
    ) {
        fun getHardwareBuffer(): FakeHardwareBuffer = hwBuffer
    }

    /** 模拟 Android 16 / HyperOS 4 HDR 场景：携带 `mGainmap` 但未实现 `AutoCloseable`。 */
    @Suppress("unused")
    private class FakeScreenshotWithGainmap(
        private val hwBuffer: FakeHardwareBuffer,
        private val mGainmap: FakeHardwareBuffer,
        private val secureLayers: Boolean,
    ) {
        fun getHardwareBuffer(): FakeHardwareBuffer = hwBuffer

        fun containsSecureLayers(): Boolean = secureLayers
    }

    /** 模拟提取 `getHardwareBuffer()` 返回 null 的异常缓冲，验证 `mGainmap` 仍在 `finally` 中释放。 */
    @Suppress("unused")
    private class FakeScreenshotNullHwWithGainmap(private val mGainmap: FakeHardwareBuffer) {
        fun getHardwareBuffer(): FakeHardwareBuffer? = null

        fun containsSecureLayers(): Boolean = false
    }

    /** 模拟 Android 17 实现 `AutoCloseable` 的 `ScreenshotHardwareBuffer`（单次 `close()` 统一释双缓冲）。 */
    @Suppress("unused")
    private class FakeApi37AutoCloseableScreenshot(
        private val hwBuffer: FakeHardwareBuffer,
        private val mGainmap: FakeHardwareBuffer,
        private val secureLayers: Boolean,
    ) : AutoCloseable {
        val closeCount = AtomicInteger(0)

        fun getHardwareBuffer(): FakeHardwareBuffer = hwBuffer

        fun containsSecureLayers(): Boolean = secureLayers

        override fun close() {
            closeCount.incrementAndGet()
        }
    }

    /** 模拟 Android 15（API 35）`android.window.ScreenCapture$CaptureArgs` 与布尔安全策略方法。 */
    private class FakeApi35ScreenCapture {
        class CaptureArgs(
            val frameScale: Float?,
            val captureSecureLayers: Boolean?,
            val allowProtected: Boolean?,
        ) {
            class Builder {
                private var frameScale: Float? = null
                private var captureSecureLayers: Boolean? = null
                private var allowProtected: Boolean? = null

                @Suppress("unused")
                fun setFrameScale(scale: Float): Builder {
                    frameScale = scale
                    return this
                }

                @Suppress("unused")
                fun setCaptureSecureLayers(capture: Boolean): Builder {
                    captureSecureLayers = capture
                    return this
                }

                @Suppress("unused")
                fun setAllowProtected(allow: Boolean): Builder {
                    allowProtected = allow
                    return this
                }

                @Suppress("unused")
                fun build(): CaptureArgs =
                    CaptureArgs(frameScale, captureSecureLayers, allowProtected)
            }
        }

        class ScreenCaptureListener(val consumer: ObjIntConsumer<Any?>) {
            fun deliver(buffer: Any?, status: Int) {
                consumer.accept(buffer, status)
            }
        }

        class FakeWindowManager(
            private val status: Int = 0,
            private val bufferProvider: () -> Any?,
            private val delayMs: Long = 0L,
        ) {
            var lastDisplayId: Int = -1
            var lastArgs: CaptureArgs? = null
            var lastListener: ScreenCaptureListener? = null

            @Suppress("unused")
            fun captureDisplay(
                displayId: Int,
                args: CaptureArgs,
                listener: ScreenCaptureListener,
            ) {
                lastDisplayId = displayId
                lastArgs = args
                lastListener = listener
                if (delayMs > 0L) {
                    thread(isDaemon = true) {
                        try {
                            Thread.sleep(delayMs)
                        } catch (_: InterruptedException) {
                            return@thread
                        }
                        listener.deliver(bufferProvider(), status)
                    }
                } else {
                    listener.deliver(bufferProvider(), status)
                }
            }
        }
    }

    /** 模拟 Android 17（API 37）`android.window.ScreenCaptureInternal$CaptureArgs` 与整型 REDACT 策略。 */
    private class FakeApi37ScreenCaptureInternal {
        class CaptureArgs(
            val frameScale: Float?,
            val secureContentPolicy: Int?,
            val protectedContentPolicy: Int?,
        ) {
            class Builder {
                private var frameScale: Float? = null
                private var secureContentPolicy: Int? = null
                private var protectedContentPolicy: Int? = null

                @Suppress("unused")
                fun setFrameScale(scale: Float): Builder {
                    frameScale = scale
                    return this
                }

                @Suppress("unused")
                fun setSecureContentPolicy(policy: Int): Builder {
                    secureContentPolicy = policy
                    return this
                }

                @Suppress("unused")
                fun setProtectedContentPolicy(policy: Int): Builder {
                    protectedContentPolicy = policy
                    return this
                }

                @Suppress("unused")
                fun build(): CaptureArgs =
                    CaptureArgs(frameScale, secureContentPolicy, protectedContentPolicy)
            }
        }

        class ScreenCaptureListener(val consumer: ObjIntConsumer<Any?>) {
            fun deliver(buffer: Any?, status: Int) {
                consumer.accept(buffer, status)
            }
        }

        class FakeWindowManager(
            private val status: Int = 0,
            private val bufferProvider: () -> Any?,
        ) {
            var lastDisplayId: Int = -1
            var lastArgs: CaptureArgs? = null

            @Suppress("unused")
            fun captureDisplay(
                displayId: Int,
                args: CaptureArgs,
                listener: ScreenCaptureListener,
            ) {
                lastDisplayId = displayId
                lastArgs = args
                listener.deliver(bufferProvider(), status)
            }
        }

        class FakeWindowManagerByDisplay(private val bufferProvider: (Int) -> Any?) {
            @Suppress("unused")
            fun captureDisplay(
                displayId: Int,
                args: CaptureArgs,
                listener: ScreenCaptureListener,
            ) {
                listener.deliver(bufferProvider(displayId), 0)
            }
        }
    }

    /** 仅提供错误 `BiConsumer` 构造器的假监听类，用于锁死绝不使用 `BiConsumer` 的红线。 */
    private class FakeBiConsumerOnlyCapture {
        class CaptureArgs {
            class Builder {
                @Suppress("unused") fun build(): CaptureArgs = CaptureArgs()
            }
        }

        @Suppress("unused") class ScreenCaptureListener(val consumer: BiConsumer<Any?, Int>)

        class FakeWindowManager {
            @Suppress("unused")
            fun captureDisplay(displayId: Int, args: CaptureArgs, listener: ScreenCaptureListener) {
                fail("must never invoke captureDisplay with BiConsumer listener")
            }
        }
    }

    @Test
    fun api35CaptureArgsBindsObjIntConsumerAppliesFrameScaleAndFalseSecureFlags() {
        val hw = FakeHardwareBuffer()
        val wms =
            FakeApi35ScreenCapture.FakeWindowManager(
                bufferProvider = { FakeScreenshotHardwareBuffer(hw, secureLayers = false) },
            )
        val rendererCalls = AtomicInteger(0)
        val sampleGrid = ByteArray(VisionLuma.GRID_BYTES) { it.toByte() }
        var capturedMaxEdge = -1
        var capturedQuality = -1
        var capturedComputeGrid = false
        var capturedCs: Any? = null

        val result =
            PrivilegedActions.captureDisplayViaWms(
                wms = wms,
                displayId = 0,
                maxEdge = 1056,
                quality = 120, // 应被夹紧至 95
                rejectSecure = true,
                computeGrid = true,
                displaySize = 1080 to 2400,
                hardwareRenderer = { rawHw, cs, maxEdge, quality, computeGrid ->
                    rendererCalls.incrementAndGet()
                    assertTrue(rawHw === hw)
                    capturedCs = cs
                    capturedMaxEdge = maxEdge
                    capturedQuality = quality
                    capturedComputeGrid = computeGrid
                    CaptureDisplayResult(475, 1056, sampleGrid, "QUJD")
                },
            )

        assertEquals(0, wms.lastDisplayId)
        val args = wms.lastArgs!!
        assertNotNull(args.frameScale)
        assertEquals(1056f / 2400f, args.frameScale!!, 1e-5f)
        assertEquals(false, args.captureSecureLayers)
        assertEquals(false, args.allowProtected)
        assertEquals("srgb", capturedCs)
        assertEquals(1056, capturedMaxEdge)
        assertEquals(95, capturedQuality)
        assertTrue(capturedComputeGrid)
        assertEquals(1, rendererCalls.get())
        assertEquals(1, hw.closeCount.get())
        assertEquals(CaptureDisplayResult(475, 1056, sampleGrid, "QUJD"), result)
    }

    @Test
    fun api37CaptureInternalBindsObjIntConsumerAppliesZeroRedactPolicyAndClampsLowQuality() {
        val hw = FakeHardwareBuffer()
        val wms =
            FakeApi37ScreenCaptureInternal.FakeWindowManager(
                bufferProvider = { FakeScreenshotHardwareBuffer(hw, secureLayers = false) },
            )
        var capturedQuality = -1

        val result =
            PrivilegedActions.captureDisplayViaWms(
                wms = wms,
                displayId = 2,
                maxEdge = 2400,
                quality = 10, // 应被夹紧至 30
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, quality, computeGrid ->
                    capturedQuality = quality
                    assertEquals(false, computeGrid)
                    CaptureDisplayResult(1080, 2400, null, "WFlZ")
                },
            )

        assertEquals(2, wms.lastDisplayId)
        val args = wms.lastArgs!!
        // scale == 1f 时不得调用 setFrameScale
        assertNull(args.frameScale)
        assertEquals(0, args.secureContentPolicy)
        assertEquals(0, args.protectedContentPolicy)
        assertEquals(30, capturedQuality)
        assertEquals(1, hw.closeCount.get())
        assertEquals(CaptureDisplayResult(1080, 2400, null, "WFlZ"), result)
    }

    @Test
    fun rejectSecureClosesBufferImmediatelyThrowsErrSecureWithZeroEncoderCalls() {
        val hw35 = FakeHardwareBuffer()
        val encoder35 = AtomicInteger(0)
        val wms35 =
            FakeApi35ScreenCapture.FakeWindowManager(
                bufferProvider = { FakeScreenshotHardwareBuffer(hw35, secureLayers = true) },
            )
        val err35 = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms = wms35,
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = true,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ ->
                    encoder35.incrementAndGet()
                    CaptureDisplayResult(1, 1, null, "AA==")
                },
            )
        }
        assertEquals(PrivilegedActions.ERR_SECURE, err35.code)
        assertEquals(1, hw35.closeCount.get())
        assertEquals(0, encoder35.get())

        val hw37 = FakeHardwareBuffer()
        val encoder37 = AtomicInteger(0)
        val wms37 =
            FakeApi37ScreenCaptureInternal.FakeWindowManager(
                bufferProvider = { FakeScreenshotHardwareBuffer(hw37, secureLayers = true) },
            )
        val err37 = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms = wms37,
                displayId = 0,
                maxEdge = 1568,
                quality = 85,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ ->
                    encoder37.incrementAndGet()
                    CaptureDisplayResult(1, 1, null, "AA==")
                },
            )
        }
        assertEquals(PrivilegedActions.ERR_SECURE, err37.code)
        assertEquals(1, hw37.closeCount.get())
        assertEquals(0, encoder37.get())
    }

    @Test
    fun allowSecureSetsCapturePoliciesOnApi35AndApi37AndStillClosesHardwareBufferOnce() {
        // API 35–36: rejectSecure=false sets setCaptureSecureLayers(true) while keeping
        // setAllowProtected(false) so Widevine L1 DRM buffers stay redacted and CPU-readable
        val hw35 = FakeHardwareBuffer()
        val wms35 =
            FakeApi35ScreenCapture.FakeWindowManager(
                bufferProvider = { FakeScreenshotHardwareBuffer(hw35, secureLayers = true) },
            )
        val res35 =
            PrivilegedActions.captureDisplayViaWms(
                wms = wms35,
                displayId = 0,
                maxEdge = 1056,
                quality = 80,
                rejectSecure = false,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ ->
                    CaptureDisplayResult(475, 1056, null, "MzU=")
                },
            )
        assertEquals(true, wms35.lastArgs!!.captureSecureLayers)
        assertEquals(false, wms35.lastArgs!!.allowProtected)
        assertEquals(1, hw35.closeCount.get())
        assertEquals("MzU=", res35.jpegBase64)

        // API 37: rejectSecure=false sets setSecureContentPolicy(1) while keeping
        // setProtectedContentPolicy(0) (REDACT)
        val hw = FakeHardwareBuffer()
        val encoderCalls = AtomicInteger(0)
        val wms =
            FakeApi37ScreenCaptureInternal.FakeWindowManager(
                bufferProvider = { FakeScreenshotHardwareBuffer(hw, secureLayers = true) },
            )
        val result =
            PrivilegedActions.captureDisplayViaWms(
                wms = wms,
                displayId = 0,
                maxEdge = 1568,
                quality = 85,
                rejectSecure = false,
                computeGrid = false,
                displaySize = 1200 to 2670,
                hardwareRenderer = { rawHw, _, _, quality, computeGrid ->
                    encoderCalls.incrementAndGet()
                    assertTrue(rawHw === hw)
                    assertEquals(85, quality)
                    assertEquals(false, computeGrid)
                    CaptureDisplayResult(705, 1568, null, "VElMRQ==")
                },
            )
        assertEquals(1, wms.lastArgs!!.secureContentPolicy)
        assertEquals(0, wms.lastArgs!!.protectedContentPolicy)
        assertEquals(1, encoderCalls.get())
        assertEquals(1, hw.closeCount.get())
        assertEquals(CaptureDisplayResult(705, 1568, null, "VElMRQ=="), result)
    }

    @Test
    fun rejectsBiConsumerOnlyListenerMissingSecureMethodNonZeroStatusAndLateBufferClose() {
        // 1. 严禁匹配 BiConsumer 构造器
        val biErr = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms = FakeBiConsumerOnlyCapture.FakeWindowManager(),
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ -> CaptureDisplayResult(1, 1, null, "AA==") },
            )
        }
        assertEquals(PrivilegedActions.ERR_NO_SERVICE, biErr.code)

        // 2. rejectSecure=true 且缺失 containsSecureLayers() 时 fail-closed 关缓冲区
        val hwMissing = FakeHardwareBuffer()
        val encMissing = AtomicInteger(0)
        val missingErr = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms =
                    FakeApi35ScreenCapture.FakeWindowManager(
                        bufferProvider = { FakeScreenshotNoSecureMethod(hwMissing) },
                    ),
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ ->
                    encMissing.incrementAndGet()
                    CaptureDisplayResult(1, 1, null, "AA==")
                },
            )
        }
        assertEquals(PrivilegedActions.ERR_NO_SERVICE, missingErr.code)
        assertEquals(1, hwMissing.closeCount.get())
        assertEquals(0, encMissing.get())

        // 3. status != 0 仍关闭非空 HardwareBuffer 且零编码
        val hwStatus = FakeHardwareBuffer()
        val encStatus = AtomicInteger(0)
        val statusErr = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms =
                    FakeApi37ScreenCaptureInternal.FakeWindowManager(
                        status = -1,
                        bufferProvider = { FakeScreenshotHardwareBuffer(hwStatus, false) },
                    ),
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ ->
                    encStatus.incrementAndGet()
                    CaptureDisplayResult(1, 1, null, "AA==")
                },
            )
        }
        assertEquals(PrivilegedActions.ERR_RUNTIME, statusErr.code)
        assertEquals(1, hwStatus.closeCount.get())
        assertEquals(0, encStatus.get())

        // 4. 回调超时后迟到抵达的 HardwareBuffer 必须被回调兜底关闭
        val hwLate = FakeHardwareBuffer()
        val delivered = CountDownLatch(1)
        val lateErr = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms =
                    FakeApi35ScreenCapture.FakeWindowManager(
                        delayMs = 150L,
                        bufferProvider = {
                            delivered.countDown()
                            FakeScreenshotHardwareBuffer(hwLate, false)
                        },
                    ),
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ -> CaptureDisplayResult(1, 1, null, "AA==") },
                timeoutMs = 30L,
            )
        }
        assertEquals(PrivilegedActions.ERR_RUNTIME, lateErr.code)
        assertTrue(delivered.await(2, TimeUnit.SECONDS))
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(1)
        while (hwLate.closeCount.get() == 0 && System.nanoTime() < deadline) {
            Thread.sleep(10L)
        }
        assertEquals(1, hwLate.closeCount.get())

        // 5. 渲染器抛异常时 finally 仍关闭 HardwareBuffer 一次
        val hwThrow = FakeHardwareBuffer()
        try {
            PrivilegedActions.captureDisplayViaWms(
                wms =
                    FakeApi35ScreenCapture.FakeWindowManager(
                        bufferProvider = { FakeScreenshotHardwareBuffer(hwThrow, false) },
                    ),
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ ->
                    throw IllegalStateException("encode boom")
                },
            )
            fail("expected IllegalStateException")
        } catch (e: IllegalStateException) {
            assertEquals("encode boom", e.message)
        }
        assertEquals(1, hwThrow.closeCount.get())
    }

    @Test
    fun gainmapAndAutoCloseableScreenshotBuffersCloseWithoutLeakOrDoubleClose() {
        // 1. Android 16 / HyperOS 4（非 AutoCloseable + mGainmap）：正常路径两块均关闭 1 次
        val hwOk = FakeHardwareBuffer()
        val gmOk = FakeHardwareBuffer()
        PrivilegedActions.captureDisplayViaWms(
            wms =
                FakeApi37ScreenCaptureInternal.FakeWindowManager(
                    bufferProvider = {
                        FakeScreenshotWithGainmap(hwOk, gmOk, secureLayers = false)
                    },
                ),
            displayId = 0,
            maxEdge = 1056,
            quality = 68,
            rejectSecure = true,
            computeGrid = false,
            displaySize = 1080 to 2400,
            hardwareRenderer = { _, _, _, _, _ -> CaptureDisplayResult(10, 20, null, "QUJD") },
        )
        assertEquals(1, hwOk.closeCount.get())
        assertEquals(1, gmOk.closeCount.get())

        // 2. rejectSecure 拒截路径：零编码且两块均关闭 1 次
        val hwSec = FakeHardwareBuffer()
        val gmSec = FakeHardwareBuffer()
        val encSec = AtomicInteger(0)
        val secErr = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms =
                    FakeApi37ScreenCaptureInternal.FakeWindowManager(
                        bufferProvider = {
                            FakeScreenshotWithGainmap(hwSec, gmSec, secureLayers = true)
                        },
                    ),
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ ->
                    encSec.incrementAndGet()
                    CaptureDisplayResult(1, 1, null, "AA==")
                },
            )
        }
        assertEquals(PrivilegedActions.ERR_SECURE, secErr.code)
        assertEquals(0, encSec.get())
        assertEquals(1, hwSec.closeCount.get())
        assertEquals(1, gmSec.closeCount.get())

        // 3. extractHardwareBuffer 返回 null 异常路径：外层 finally 仍须关闭 mGainmap
        val gmNullHw = FakeHardwareBuffer()
        val nullHwErr = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms =
                    FakeApi37ScreenCaptureInternal.FakeWindowManager(
                        bufferProvider = { FakeScreenshotNullHwWithGainmap(gmNullHw) },
                    ),
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ -> CaptureDisplayResult(1, 1, null, "AA==") },
            )
        }
        assertEquals(PrivilegedActions.ERR_RUNTIME, nullHwErr.code)
        assertEquals(1, gmNullHw.closeCount.get())

        // 4. 超时迟到回调路径：主缓冲与 mGainmap 均关闭 1 次
        val hwLateGm = FakeHardwareBuffer()
        val gmLate = FakeHardwareBuffer()
        val lateDelivered = CountDownLatch(1)
        val lateErr = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms =
                    FakeApi35ScreenCapture.FakeWindowManager(
                        delayMs = 150L,
                        bufferProvider = {
                            lateDelivered.countDown()
                            FakeScreenshotWithGainmap(hwLateGm, gmLate, secureLayers = false)
                        },
                    ),
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ -> CaptureDisplayResult(1, 1, null, "AA==") },
                timeoutMs = 30L,
            )
        }
        assertEquals(PrivilegedActions.ERR_RUNTIME, lateErr.code)
        assertTrue(lateDelivered.await(2, TimeUnit.SECONDS))
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(1)
        while (
            (hwLateGm.closeCount.get() == 0 || gmLate.closeCount.get() == 0) &&
                System.nanoTime() < deadline
        ) {
            Thread.sleep(10L)
        }
        assertEquals(1, hwLateGm.closeCount.get())
        assertEquals(1, gmLate.closeCount.get())

        // 5. Android 17 AutoCloseable：正常与拒截路径均只调 screenshot.close() 1 次，不绕过双关底层缓冲
        val autoOkHw = FakeHardwareBuffer()
        val autoOkGm = FakeHardwareBuffer()
        val autoOkShot = FakeApi37AutoCloseableScreenshot(autoOkHw, autoOkGm, secureLayers = false)
        PrivilegedActions.captureDisplayViaWms(
            wms = FakeApi37ScreenCaptureInternal.FakeWindowManager(bufferProvider = { autoOkShot }),
            displayId = 0,
            maxEdge = 1056,
            quality = 68,
            rejectSecure = true,
            computeGrid = false,
            displaySize = 1080 to 2400,
            hardwareRenderer = { _, _, _, _, _ -> CaptureDisplayResult(10, 20, null, "QUJD") },
        )
        assertEquals(1, autoOkShot.closeCount.get())
        assertEquals(0, autoOkHw.closeCount.get())
        assertEquals(0, autoOkGm.closeCount.get())

        val autoSecHw = FakeHardwareBuffer()
        val autoSecGm = FakeHardwareBuffer()
        val autoSecShot =
            FakeApi37AutoCloseableScreenshot(autoSecHw, autoSecGm, secureLayers = true)
        val autoSecErr = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms =
                    FakeApi37ScreenCaptureInternal.FakeWindowManager(
                        bufferProvider = { autoSecShot },
                    ),
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ -> CaptureDisplayResult(1, 1, null, "AA==") },
            )
        }
        assertEquals(PrivilegedActions.ERR_SECURE, autoSecErr.code)
        assertEquals(1, autoSecShot.closeCount.get())
        assertEquals(0, autoSecHw.closeCount.get())
        assertEquals(0, autoSecGm.closeCount.get())
    }

    @Test
    fun casDeliveryHandlesInterruptAfterArrivalDuplicateCallbacksAndWmsThrow() {
        // 1. 回调先抵达并写入 stateRef 后，调用线程在 await 处必定命中 InterruptedException：仍精确关闭 1 次
        val hwInt = FakeHardwareBuffer()
        val gmInt = FakeHardwareBuffer()
        val intWms =
            object {
                @Suppress("unused")
                fun captureDisplay(
                    displayId: Int,
                    args: FakeApi35ScreenCapture.CaptureArgs,
                    listener: FakeApi35ScreenCapture.ScreenCaptureListener,
                ) {
                    listener.deliver(
                        FakeScreenshotWithGainmap(hwInt, gmInt, secureLayers = false),
                        0,
                    )
                    Thread.currentThread().interrupt()
                }
            }
        val intErr = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms = intWms,
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ -> CaptureDisplayResult(1, 1, null, "AA==") },
            )
        }
        assertEquals(PrivilegedActions.ERR_RUNTIME, intErr.code)
        assertTrue("中断标志必须保留", Thread.interrupted())
        assertEquals(1, hwInt.closeCount.get())
        assertEquals(1, gmInt.closeCount.get())

        // 2. 回调重复投递 2 次：首份正常消费关闭 1 次，次份被 CAS 拒绝立即关闭 1 次
        val hwFirst = FakeHardwareBuffer()
        val gmFirst = FakeHardwareBuffer()
        val hwSecond = FakeHardwareBuffer()
        val gmSecond = FakeHardwareBuffer()
        val dupWms =
            object {
                @Suppress("unused")
                fun captureDisplay(
                    displayId: Int,
                    args: FakeApi35ScreenCapture.CaptureArgs,
                    listener: FakeApi35ScreenCapture.ScreenCaptureListener,
                ) {
                    listener.deliver(
                        FakeScreenshotWithGainmap(hwFirst, gmFirst, secureLayers = false),
                        0,
                    )
                    listener.deliver(
                        FakeScreenshotWithGainmap(hwSecond, gmSecond, secureLayers = false),
                        0,
                    )
                }
            }
        PrivilegedActions.captureDisplayViaWms(
            wms = dupWms,
            displayId = 0,
            maxEdge = 1056,
            quality = 68,
            rejectSecure = true,
            computeGrid = false,
            displaySize = 1080 to 2400,
            hardwareRenderer = { _, _, _, _, _ -> CaptureDisplayResult(1, 1, null, "QUJD") },
        )
        assertEquals(1, hwFirst.closeCount.get())
        assertEquals(1, gmFirst.closeCount.get())
        assertEquals(1, hwSecond.closeCount.get())
        assertEquals(1, gmSecond.closeCount.get())

        // 3. captureDisplay 先投递回调再自身抛出异常：stateRef 摘走缓冲并关闭 1 次
        val hwThrow = FakeHardwareBuffer()
        val gmThrow = FakeHardwareBuffer()
        val throwWms =
            object {
                @Suppress("unused")
                fun captureDisplay(
                    displayId: Int,
                    args: FakeApi35ScreenCapture.CaptureArgs,
                    listener: FakeApi35ScreenCapture.ScreenCaptureListener,
                ) {
                    listener.deliver(
                        FakeScreenshotWithGainmap(hwThrow, gmThrow, secureLayers = false),
                        0,
                    )
                    throw SecurityException("late binder security failure")
                }
            }
        val throwErr = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms = throwWms,
                displayId = 0,
                maxEdge = 1056,
                quality = 68,
                rejectSecure = true,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ -> CaptureDisplayResult(1, 1, null, "AA==") },
            )
        }
        assertEquals(PrivilegedActions.ERR_PERM, throwErr.code)
        assertEquals(1, hwThrow.closeCount.get())
        assertEquals(1, gmThrow.closeCount.get())
    }

    @Test
    fun sampleLumaGridMatchesExactReferenceFormula() {
        val w = 16
        val h = 32
        val grid =
            VisionLuma.sampleLumaGridPixels(w, h) { x, y ->
                val r = (x * 13) and 0xFF
                val g = (y * 7) and 0xFF
                val b = ((x + y) * 5) and 0xFF
                (0xFF shl 24) or (r shl 16) or (g shl 8) or b
            }
        assertEquals(VisionLuma.GRID_BYTES, grid.size)
        val expected = ByteArray(128)
        var idx = 0
        for (r in 0 until 16) {
            val y = ((r + 0.5f) * h / 16).toInt().coerceIn(0, h - 1)
            for (c in 0 until 8) {
                val x = ((c + 0.5f) * w / 8).toInt().coerceIn(0, w - 1)
                val red = (x * 13) and 0xFF
                val green = (y * 7) and 0xFF
                val blue = ((x + y) * 5) and 0xFF
                expected[idx++] = ((red * 77 + green * 150 + blue * 29) shr 8).toByte()
            }
        }
        assertArrayEquals(expected, grid)
        assertEquals(0, VisionLuma.sampleLumaGridPixels(0, 10) { _, _ -> 0 }.size)
        assertEquals(0, VisionLuma.sampleLumaGridPixels(10, 0) { _, _ -> 0 }.size)
    }

    @Test
    fun parseCaptureDisplayPayloadHandles400KbBase64DashGridAndMalformedFrames() {
        val rawJpeg = ByteArray(320 * 1024) { ((it * 29 + 11) and 0xFF).toByte() }
        val jpegB64 = Base64.getEncoder().encodeToString(rawJpeg)
        assertTrue("JPEG Base64 必须 > 400KB，当前 ${jpegB64.length}", jpegB64.length > 400_000)

        val grid = ByteArray(VisionLuma.GRID_BYTES) { ((it * 3) and 0xFF).toByte() }
        val withGrid = CaptureDisplayResult(475, 1056, grid, jpegB64)
        val encodedWithGrid = formatCaptureDisplayPayload(withGrid)
        val parsedWithGrid = parseCaptureDisplayPayload(encodedWithGrid)
        assertNotNull(parsedWithGrid)
        assertEquals(withGrid, parsedWithGrid)

        val withoutGrid = CaptureDisplayResult(705, 1568, null, jpegB64)
        val encodedWithoutGrid = formatCaptureDisplayPayload(withoutGrid)
        val parsedWithoutGrid = parseCaptureDisplayPayload(encodedWithoutGrid)
        assertNotNull(parsedWithoutGrid)
        assertEquals(withoutGrid, parsedWithoutGrid)

        val badPayloads =
            listOf(
                "",
                "1080",
                "1080 2400",
                "1080 2400 -",
                "1080 2400 - ",
                " 1080 2400 - QUJD",
                "1080  2400 - QUJD",
                "1080 2400  QUJD",
                "1080 2400 -  QUJD",
                "1080 2400 - QUJD ",
                "1080 2400 - QUJD EXTRA",
                "1080 2400 - QU\tJD",
                "1080 2400 - QU\nJD",
                "1080 2400 - QU\rJD",
                "0 2400 - QUJD",
                "1080 -1 - QUJD",
                "abc 2400 - QUJD",
                "1080 2400 !!!invalid!!! QUJD",
                "1080 2400 ${Base64.getEncoder().encodeToString(ByteArray(12))} QUJD",
            )
        for (bad in badPayloads) {
            assertNull("异常帧必须被拒绝: '$bad'", parseCaptureDisplayPayload(bad))
        }
    }

    @Test
    fun daemonServerEndToEndCaptureDisplayProtocol() {
        val hwNormal = FakeHardwareBuffer()
        val hwSecureReject = FakeHardwareBuffer()
        val hwSecureTile = FakeHardwareBuffer()
        val sampleGrid = ByteArray(VisionLuma.GRID_BYTES) { (it + 5).toByte() }
        val bigJpegB64 = Base64.getEncoder().encodeToString(ByteArray(310 * 1024) { 0x5A })
        val actions =
            PrivilegedActions(
                windowManagerProvider = {
                    FakeApi37ScreenCaptureInternal.FakeWindowManagerByDisplay { displayId ->
                        when (displayId) {
                            0 -> FakeScreenshotHardwareBuffer(hwNormal, secureLayers = false)
                            1 -> FakeScreenshotHardwareBuffer(hwSecureReject, secureLayers = true)
                            else -> FakeScreenshotHardwareBuffer(hwSecureTile, secureLayers = true)
                        }
                    }
                },
                displaySizeProvider = { 1080 to 2400 },
                captureHardwareRenderer = { _, _, _, _, computeGrid ->
                    CaptureDisplayResult(
                        width = 475,
                        height = 1056,
                        lumaGrid = if (computeGrid) sampleGrid else null,
                        jpegBase64 = bigJpegB64,
                    )
                },
            )

        val c2sIn = PipedInputStream(16 * 1024)
        val c2sOut = PipedOutputStream(c2sIn)
        val s2cIn = PipedInputStream(2 * 1024 * 1024)
        val s2cOut = PipedOutputStream(s2cIn)
        val serverThread =
            thread(isDaemon = true) {
                try {
                    PrivilegedDaemon.Server(
                            input = c2sIn,
                            output = s2cOut,
                            handler = PrivilegedDaemon.ActionsCommandHandler(actions),
                            pid = 3001,
                            uid = PrivilegedActions.SYSTEM_UID,
                        )
                        .run()
                } finally {
                    try {
                        s2cOut.close()
                    } catch (_: Throwable) {}
                }
            }

        val reader = s2cIn.bufferedReader(Charsets.UTF_8)
        assertEquals("PD_READY 3001 1000", reader.readLine())

        val requests =
            listOf(
                "1 R capture_display 0 1056 68 1 1",
                "2 R capture_display 1 1056 68 1 0",
                "3 R capture_display 2 1568 85 0 0",
                "4 R capture_display 0 1056 68 2 0",
                "5 R capture_display 0 -10 68 1 0",
            )
        c2sOut.write((requests.joinToString("\n") + "\n").toByteArray(Charsets.UTF_8))
        c2sOut.flush()

        val replies = HashMap<String, String>()
        repeat(requests.size) {
            val line = reader.readLine()
            assertNotNull("unexpected EOF before all replies arrived", line)
            val seq = line!!.substringBefore(' ')
            replies[seq] = line
        }

        c2sOut.write("6 R shutdown\n".toByteArray(Charsets.UTF_8))
        c2sOut.flush()
        assertEquals("6 OK bye", reader.readLine())
        c2sOut.close()
        s2cIn.close()
        serverThread.join(5_000L)

        val ok1 = replies.getValue("1")
        assertTrue(ok1.startsWith("1 OK "))
        val parsed1 = parseCaptureDisplayPayload(ok1.removePrefix("1 OK "))
        assertEquals(CaptureDisplayResult(475, 1056, sampleGrid, bigJpegB64), parsed1)

        val err2 = replies.getValue("2")
        assertTrue("expected ERR SECURE, got: $err2", err2.startsWith("2 ERR SECURE "))

        val ok3 = replies.getValue("3")
        assertTrue(ok3.startsWith("3 OK "))
        val parsed3 = parseCaptureDisplayPayload(ok3.removePrefix("3 OK "))
        assertEquals(CaptureDisplayResult(475, 1056, null, bigJpegB64), parsed3)

        val err4 = replies.getValue("4")
        assertTrue("expected ERR BAD_ARGS, got: $err4", err4.startsWith("4 ERR BAD_ARGS "))

        val err5 = replies.getValue("5")
        assertTrue("expected ERR BAD_ARGS, got: $err5", err5.startsWith("5 ERR BAD_ARGS "))

        assertEquals(1, hwNormal.closeCount.get())
        assertEquals(1, hwSecureReject.closeCount.get())
        assertEquals(1, hwSecureTile.closeCount.get())
    }

    private class FakeReplyParcel(
        private val sizeBytes: Int = 0,
        private val exceptionOnRead: Throwable? = null,
    ) : PrivilegedActions.ReplyParcelHandle {
        var positionSetTo: Int? = null
        var readExceptionCalls = 0
        var recycleCalls = 0

        override fun dataSize(): Int = sizeBytes

        override fun setDataPosition(pos: Int) {
            positionSetTo = pos
        }

        override fun readException() {
            readExceptionCalls++
            exceptionOnRead?.let { throw it }
        }

        override fun recycle() {
            recycleCalls++
        }
    }

    @Suppress("unused")
    private class FakeSyncWmsStub {
        class Proxy(private val remote: IBinder) : IInterface {
            override fun asBinder(): IBinder = remote

            fun captureDisplay(
                displayId: Int,
                args: FakeApi37ScreenCaptureInternal.CaptureArgs,
                listener: FakeApi37ScreenCaptureInternal.ScreenCaptureListener,
            ) {
                throw SecurityException("READ_FRAME_BUFFER denied on sync transact")
            }
        }

        companion object {
            var lastBinderPassed: IBinder? = null
            var lastQueryLocalResult: IInterface? = null
            var returnNull = false
            var throwOnAsInterface = false

            @JvmStatic
            fun asInterface(binder: IBinder): Any? {
                lastBinderPassed = binder
                lastQueryLocalResult = binder.queryLocalInterface("android.view.IWindowManager")
                if (throwOnAsInterface) throw IllegalStateException("broken stub")
                if (returnNull) return null
                return Proxy(binder)
            }
        }
    }

    @Test
    fun transactStrippingOnewayClearsFlagHandlesEmptyReplyAndRethrowsServerException() {
        // 1. oneway (flags=1) + null reply + 0-byte normal server reply: strips FLAG_ONEWAY,
        //    never calls readException(), recycles syncReply once
        val emptyReply = FakeReplyParcel(sizeBytes = 0)
        var capturedFlags = -1
        var capturedReply: Any? = null
        val okEmpty =
            PrivilegedActions.transactStrippingOneway(
                code = 148,
                data = "payload",
                reply = null,
                flags = IBinder.FLAG_ONEWAY or 0x10,
                obtainReply = { emptyReply },
                forward = { _, _, r, f ->
                    capturedFlags = f
                    capturedReply = r
                    true
                },
            )
        assertTrue(okEmpty)
        assertEquals(0x10, capturedFlags)
        assertTrue(capturedReply === emptyReply)
        assertEquals(0, emptyReply.readExceptionCalls)
        assertEquals(1, emptyReply.recycleCalls)

        // 2. Server writes SecurityException (dataSize > 0): resets position to 0, rethrows, and
        //    still recycles syncReply once
        val errReply =
            FakeReplyParcel(
                sizeBytes = 64,
                exceptionOnRead = SecurityException("Requires READ_FRAME_BUFFER"),
            )
        try {
            PrivilegedActions.transactStrippingOneway(
                code = 148,
                data = "payload",
                reply = null,
                flags = IBinder.FLAG_ONEWAY,
                obtainReply = { errReply },
                forward = { _, _, _, f ->
                    assertEquals(0, f)
                    true
                },
            )
            fail("expected SecurityException from syncReply.readException()")
        } catch (e: SecurityException) {
            assertTrue(e.message!!.contains("READ_FRAME_BUFFER"))
        }
        assertEquals(0, errReply.positionSetTo)
        assertEquals(1, errReply.readExceptionCalls)
        assertEquals(1, errReply.recycleCalls)

        // 3. Modified sync ROM writes 4-byte writeNoException(): reads cleanly and recycles once
        val noExReply = FakeReplyParcel(sizeBytes = 4, exceptionOnRead = null)
        assertTrue(
            PrivilegedActions.transactStrippingOneway(
                code = 148,
                data = "payload",
                reply = null,
                flags = IBinder.FLAG_ONEWAY,
                obtainReply = { noExReply },
                forward = { _, _, _, _ -> true },
            ),
        )
        assertEquals(0, noExReply.positionSetTo)
        assertEquals(1, noExReply.readExceptionCalls)
        assertEquals(1, noExReply.recycleCalls)

        // 4. Caller already passed non-null reply: reuses caller reply without allocating/recycling
        var obtainCalled = 0
        var forwardedReply: Any? = null
        assertTrue(
            PrivilegedActions.transactStrippingOneway(
                code = 148,
                data = "payload",
                reply = "caller-reply",
                flags = IBinder.FLAG_ONEWAY,
                obtainReply = {
                    obtainCalled++
                    FakeReplyParcel()
                },
                forward = { _, _, r, f ->
                    assertEquals(0, f)
                    forwardedReply = r
                    true
                },
            ),
        )
        assertEquals(0, obtainCalled)
        assertEquals("caller-reply", forwardedReply)
    }

    @Test
    fun wrapWindowManagerForSyncCaptureWrapsIdempotentlyFallsBackSafelyAndMapsSyncPermError() {
        FakeSyncWmsStub.lastBinderPassed = null
        FakeSyncWmsStub.lastQueryLocalResult = null
        FakeSyncWmsStub.returnNull = false
        FakeSyncWmsStub.throwOnAsInterface = false

        // 1. Non-IInterface fake object passes through untouched
        val plainFake = FakeApi37ScreenCaptureInternal.FakeWindowManager(bufferProvider = { null })
        assertTrue(PrivilegedActions.wrapWindowManagerForSyncCapture(plainFake) === plainFake)

        // 2. IInterface with null asBinder() passes through untouched
        val nullBinderIface =
            object : IInterface {
                override fun asBinder(): IBinder? = null
            }
        assertTrue(
            PrivilegedActions.wrapWindowManagerForSyncCapture(nullBinderIface) === nullBinderIface,
        )

        // 3. Real IInterface Stub$Proxy wraps with SyncFlagBinder (extends Binder,
        //    queryLocalInterface == null) and is idempotent on second call
        val rawBinder = Binder()
        val origProxy = FakeSyncWmsStub.Proxy(rawBinder)
        val wrapped = PrivilegedActions.wrapWindowManagerForSyncCapture(origProxy)
        assertTrue(wrapped is FakeSyncWmsStub.Proxy)
        val syncBinder = (wrapped as FakeSyncWmsStub.Proxy).asBinder()
        assertTrue("SyncFlagBinder must extend android.os.Binder", syncBinder is Binder)
        assertTrue(syncBinder is PrivilegedActions.SyncFlagBinder)
        assertTrue((syncBinder as PrivilegedActions.SyncFlagBinder).delegate === rawBinder)
        assertNull(FakeSyncWmsStub.lastQueryLocalResult)
        assertTrue(PrivilegedActions.wrapWindowManagerForSyncCapture(wrapped) === wrapped)

        // 4. Fallback when Stub.asInterface returns null or throws
        FakeSyncWmsStub.returnNull = true
        assertTrue(PrivilegedActions.wrapWindowManagerForSyncCapture(origProxy) === origProxy)
        FakeSyncWmsStub.returnNull = false
        FakeSyncWmsStub.throwOnAsInterface = true
        assertTrue(PrivilegedActions.wrapWindowManagerForSyncCapture(origProxy) === origProxy)
        FakeSyncWmsStub.throwOnAsInterface = false

        // 5. Synchronous SecurityException maps immediately to ERR_PERM (no 3s timeout hang)
        val startNs = System.nanoTime()
        val permErr = assertActionException {
            PrivilegedActions.captureDisplayViaWms(
                wms = origProxy,
                displayId = 0,
                maxEdge = 1056,
                quality = 80,
                rejectSecure = false,
                computeGrid = false,
                displaySize = 1080 to 2400,
                hardwareRenderer = { _, _, _, _, _ -> CaptureDisplayResult(1, 1, null, "AA==") },
                timeoutMs = 3_000L,
            )
        }
        val elapsedMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - startNs)
        assertEquals(PrivilegedActions.ERR_PERM, permErr.code)
        assertTrue(
            "sync SecurityException must fail immediately, took ${elapsedMs}ms",
            elapsedMs < 1_000L,
        )
    }

    private fun assertActionException(block: () -> Unit): PrivilegedActions.ActionException {
        try {
            block()
        } catch (e: PrivilegedActions.ActionException) {
            return e
        } catch (t: Throwable) {
            fail("expected ActionException, got ${t.javaClass.name}: ${t.message}")
            throw AssertionError("unreachable")
        }
        fail("expected PrivilegedActions.ActionException")
        throw AssertionError("unreachable")
    }
}
