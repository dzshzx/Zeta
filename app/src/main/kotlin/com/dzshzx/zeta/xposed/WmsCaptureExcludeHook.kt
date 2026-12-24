package com.dzshzx.zeta.xposed

import android.content.Context
import android.content.SharedPreferences
import android.database.ContentObserver
import android.graphics.Rect
import android.os.Binder
import android.os.Handler
import android.os.Process
import android.provider.Settings
import android.view.SurfaceControl
import android.view.WindowManager
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.WmsExcludeConfig
import io.github.libxposed.api.XposedInterface
import io.github.libxposed.api.XposedModule
import java.lang.ref.WeakReference
import java.lang.reflect.Constructor
import java.lang.reflect.Field
import java.lang.reflect.InvocationTargetException
import java.lang.reflect.Method
import java.lang.reflect.Modifier
import java.util.Collections
import java.util.IdentityHashMap
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import java.util.function.Consumer

/**
 * Abstract operations on a `SurfaceControl` handle so production invokes real Android `new
 * SurfaceControl(source, callsite)` / `isValid()` / `release()` via reflection while pure JVM unit
 * tests can inject deterministic fakes verifying exact clone & symmetric release counts.
 */
internal interface SurfaceControlOps {
    fun isValid(sc: Any): Boolean

    fun clone(source: Any, callsite: String): Any

    fun release(sc: Any)
}

/**
 * Production `SurfaceControlOps` backed by AOSP `SurfaceControl(SurfaceControl, String)` copy ctor.
 */
internal class ReflectionSurfaceControlOps(
    private val copyCtor: Constructor<*>,
    private val isValidMethod: Method,
    private val releaseMethod: Method,
) : SurfaceControlOps {
    override fun isValid(sc: Any): Boolean = runCatching {
        (isValidMethod.invoke(sc) as? Boolean) == true
    }
        .getOrDefault(false)

    override fun clone(source: Any, callsite: String): Any =
        try {
            copyCtor.newInstance(source, callsite)
        } catch (e: InvocationTargetException) {
            throw e.targetException ?: e
        }

    override fun release(sc: Any) {
        try {
            releaseMethod.invoke(sc)
        } catch (e: InvocationTargetException) {
            throw e.targetException ?: e
        }
    }

    companion object {
        fun create(loader: ClassLoader?): ReflectionSurfaceControlOps? {
            val scClass =
                StructuralMatcher.loadClassOrNull("android.view.SurfaceControl", loader)
                    ?: SurfaceControl::class.java
            val copyCtor =
                runCatching {
                    scClass.getDeclaredConstructor(scClass, String::class.java).apply {
                        isAccessible = true
                    }
                }
                    .getOrNull() ?: return null
            val isValidMethod =
                StructuralMatcher.findMethod(
                    scClass,
                    StructuralMatcher.MethodQuery(
                        names = setOf("isValid"),
                        returnType = Boolean::class.javaPrimitiveType,
                        exactParamTypes = emptyList(),
                    ),
                ) ?: return null
            val releaseMethod =
                StructuralMatcher.findMethod(
                    scClass,
                    StructuralMatcher.MethodQuery(
                        names = setOf("release"),
                        returnType = Void.TYPE,
                        exactParamTypes = emptyList(),
                    ),
                ) ?: return null
            return ReflectionSurfaceControlOps(copyCtor, isValidMethod, releaseMethod)
        }
    }
}

/**
 * Structural signatures for `WindowManagerService.captureDisplay` and its nested
 * `WindowManagerService.getCaptureArgs` across Android 15 (`ScreenCapture$CaptureArgs`) and Android
 * 16-17 / HyperOS 4 (`ScreenCaptureInternal$CaptureArgs`).
 *
 * `getCaptureArgs` is ONLY post-processed via a thread-local scope active during our authorized
 * `captureDisplay` call (to restore cloned exclude handles when OEM ROMs such as HyperOS 4
 * overwrite `mExcludeLayers` with `SurfaceControl.getCastLayer()`), and NEVER injects live window
 * handles.
 */
internal object WmsCaptureExcludeSignature {
    const val WMS_CLASS = "com.android.server.wm.WindowManagerService"
    const val RWC_CLASS = "com.android.server.wm.RootWindowContainer"
    const val DISPLAY_CONTENT_CLASS = "com.android.server.wm.DisplayContent"
    const val WINDOW_STATE_CLASS = "com.android.server.wm.WindowState"

    fun captureDisplayQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("captureDisplay"),
            returnType = Void.TYPE,
            paramTypePrefix = listOf(Int::class.javaPrimitiveType, null, null),
            minParams = 3,
            maxParams = 4,
            predicate = { m ->
                val argsType = m.parameterTypes[1]
                !argsType.isPrimitive && argsType.simpleName.contains("CaptureArgs")
            },
        )

    fun getCaptureArgsQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getCaptureArgs"),
            paramTypePrefix = listOf(Int::class.javaPrimitiveType, null),
            minParams = 2,
            maxParams = 4,
            predicate = { m ->
                val ret = m.returnType
                val argsType = m.parameterTypes[1]
                !ret.isPrimitive &&
                    ret.simpleName.contains("LayerCaptureArgs") &&
                    !argsType.isPrimitive &&
                    argsType.simpleName.contains("CaptureArgs")
            },
        )

    fun isCastModeFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mIsCastMode"),
            fieldType = Boolean::class.javaPrimitiveType,
            assignable = false,
        )

    fun contextFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mContext"),
            fieldType = Context::class.java,
        )

    fun handlerFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mH"),
            fieldType = Handler::class.java,
        )

    fun systemReadyQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("systemReady"),
            returnType = Void.TYPE,
            exactParamTypes = emptyList(),
        )

    fun globalLockFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mGlobalLock"),
            fieldType = Any::class.java,
        )

    fun rootFieldQuery(rwcClass: Class<*>? = null): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mRoot", "mRootWindowContainer"),
            fieldType = rwcClass,
        )

    fun getDisplayContentQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getDisplayContent"),
            exactParamTypes = listOf(Int::class.javaPrimitiveType),
        )

    fun forAllWindowsQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("forAllWindows"),
            exactParamTypes = listOf(Consumer::class.java, Boolean::class.javaPrimitiveType),
        )

    fun isVisibleQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("isVisible", "isVisibleNow"),
            returnType = Boolean::class.javaPrimitiveType,
            exactParamTypes = emptyList(),
        )

    fun attrsFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(preferredNames = listOf("mAttrs"))

    fun getAttrsQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getAttrs"),
            exactParamTypes = emptyList(),
        )

    fun owningPackageQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getOwningPackage"),
            returnType = String::class.java,
            exactParamTypes = emptyList(),
        )

    fun surfaceControlFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(preferredNames = listOf("mSurfaceControl"))

    fun getSurfaceControlQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getSurfaceControl"),
            exactParamTypes = emptyList(),
        )

    fun probe(loader: ClassLoader?): SubsystemProbe {
        val wms = StructuralMatcher.loadClassOrNull(WMS_CLASS, loader)
        val ws = StructuralMatcher.loadClassOrNull(WINDOW_STATE_CLASS, loader)
        val methods =
            wms?.let { StructuralMatcher.findMethods(it, captureDisplayQuery()) }.orEmpty()
        val getArgsMethods =
            wms?.let { StructuralMatcher.findMethods(it, getCaptureArgsQuery()) }.orEmpty()
        val collector = wms?.let { WmsWindowCollector.create(it, ws) }
        val rewriters = methods.count { CaptureArgsRewriter.create(it.parameterTypes[1]) != null }
        val scOps = ReflectionSurfaceControlOps.create(loader)
        val matched = methods.isNotEmpty() && collector != null && rewriters > 0 && scOps != null
        val detail =
            "captureDisplay=${methods.size}, getCaptureArgs=${getArgsMethods.size}, rewriters=$rewriters, collector=${collector != null}, scCopy=${scOps != null}"
        return SubsystemProbe("WmsCaptureExclude", matched, detail)
    }
}

/**
 * Merges cloned overlay `SurfaceControl` handles back into a `LayerCaptureArgs` returned by
 * `WindowManagerService.getCaptureArgs(...)` when an OEM implementation (e.g. HyperOS 4 calling
 * `builder.setExcludeLayers(SurfaceControl.getCastLayer())`) overwrote
 * `captureArgs.mExcludeLayers`. On stock AOSP where all cloned handles are already preserved by
 * identity, this is a zero-write no-op.
 */
internal class LayerCaptureArgsMerger
private constructor(
    private val excludeLayersField: Field,
    private val componentType: Class<*>,
) {
    fun ensureExcluded(layerCaptureArgs: Any, clones: List<Any>): Boolean {
        if (clones.isEmpty()) return false
        val existing = excludeLayersField.get(layerCaptureArgs)
        val existingList = ArrayList<Any>()
        if (existing != null) {
            val len = java.lang.reflect.Array.getLength(existing)
            for (i in 0 until len) {
                val item = java.lang.reflect.Array.get(existing, i)
                if (item != null) existingList += item
            }
        }
        val missing = clones.filter { clone -> existingList.none { it === clone } }
        if (missing.isEmpty()) return false
        val merged =
            java.lang.reflect.Array.newInstance(componentType, existingList.size + missing.size)
        var idx = 0
        for (item in existingList) {
            java.lang.reflect.Array.set(merged, idx++, item)
        }
        for (clone in missing) {
            java.lang.reflect.Array.set(merged, idx++, clone)
        }
        excludeLayersField.set(layerCaptureArgs, merged)
        return true
    }

    companion object {
        fun create(layerCaptureArgsClass: Class<*>): LayerCaptureArgsMerger? {
            val field =
                StructuralMatcher.findField(
                    layerCaptureArgsClass,
                    StructuralMatcher.FieldQuery(preferredNames = listOf("mExcludeLayers")),
                ) ?: return null
            val componentType = field.type.componentType ?: return null
            return LayerCaptureArgsMerger(field, componentType)
        }
    }
}

internal class ActiveCaptureExclusionState(
    val clones: List<Any>,
    @Volatile var layerArgsObserved: Boolean = false,
    @Volatile var reappliedOnLayerArgs: Boolean = false,
    @Volatile var mergeFailed: Boolean = false,
)

/**
 * Thread-local bridge between `WindowManagerService.captureDisplay` and its synchronous nested
 * `WindowManagerService.getCaptureArgs` call. Guarantees zero interference with any non-Zeta caller
 * (such as `adb screencap` or `UiAutomator`).
 */
internal class ActiveCaptureExclusionScope {
    private val currentState = ThreadLocal<ActiveCaptureExclusionState?>()

    fun current(): ActiveCaptureExclusionState? = currentState.get()

    inline fun <T> withActive(state: ActiveCaptureExclusionState, block: () -> T): T {
        val prev = currentState.get()
        currentState.set(state)
        return try {
            block()
        } finally {
            if (prev == null) currentState.remove() else currentState.set(prev)
        }
    }

    fun onGetCaptureArgsReturned(
        layerCaptureArgs: Any?,
        merger: LayerCaptureArgsMerger,
    ): Boolean {
        val state = currentState.get() ?: return false
        if (layerCaptureArgs == null) return false
        state.layerArgsObserved = true
        val reapplied = merger.ensureExcluded(layerCaptureArgs, state.clones)
        if (reapplied) state.reappliedOnLayerArgs = true
        return reapplied
    }

    fun handleGetCaptureArgsResult(
        layerCaptureArgs: Any?,
        merger: LayerCaptureArgsMerger,
        breaker: HookCircuitBreaker,
    ): Boolean {
        val state = currentState.get() ?: return false
        if (layerCaptureArgs != null) state.layerArgsObserved = true
        if (breaker.isTripped) return false
        return try {
            onGetCaptureArgsReturned(layerCaptureArgs, merger)
        } catch (t: Throwable) {
            state.mergeFailed = true
            breaker.recordFailure(t)
            false
        }
    }
}

/**
 * Dynamic, version-agnostic rewriter for `CaptureArgs`:
 * - Supports Android 15 (`android.window.ScreenCapture$CaptureArgs`), Android 16-17
 *   (`android.window.ScreenCaptureInternal$CaptureArgs`), and OEM-extended fields by reflecting the
 *   actual parameter type of `captureDisplay(int, CaptureArgs, Listener)` and its nested `Builder`.
 * - Faithfully copies all original fields (never mutating `originalArgs` and never weakening secure
 *   content policies) while merging existing `mExcludeLayers` with newly cloned overlay handles.
 */
internal class CaptureArgsRewriter
private constructor(
    val captureArgsClass: Class<*>,
    val excludeComponentType: Class<*>,
    private val builderCtor: Constructor<*>,
    private val buildMethod: Method,
    private val excludeLayersField: Field,
    private val setExcludeLayersMethod: Method?,
    private val builderExcludeLayersField: Field?,
    private val fieldCopiers: List<FieldCopier>,
) {
    private fun interface FieldCopier {
        fun copy(source: Any, builder: Any)
    }

    fun withAddedExcludeLayers(originalArgs: Any?, addedClones: List<Any>): Any {
        val builder = invokeCtor(builderCtor)
        val merged = ArrayList<Any>(addedClones.size + 4)
        if (originalArgs != null) {
            for (copier in fieldCopiers) {
                copier.copy(originalArgs, builder)
            }
            val existing = excludeLayersField.get(originalArgs)
            if (existing != null) {
                val len = java.lang.reflect.Array.getLength(existing)
                for (i in 0 until len) {
                    val item = java.lang.reflect.Array.get(existing, i)
                    if (item != null) merged += item
                }
            }
        }
        merged.addAll(addedClones)
        val typedArray = java.lang.reflect.Array.newInstance(excludeComponentType, merged.size)
        for (i in merged.indices) {
            java.lang.reflect.Array.set(typedArray, i, merged[i])
        }
        if (setExcludeLayersMethod != null) {
            invokeMethod(setExcludeLayersMethod, builder, typedArray)
        } else {
            builderExcludeLayersField!!.set(builder, typedArray)
        }
        return invokeMethod(buildMethod, builder)
            ?: error("CaptureArgs.Builder.build() returned null")
    }

    companion object {
        private const val EXCLUDE_LAYERS_FIELD = "mExcludeLayers"
        private const val FRAME_SCALE_X_FIELD = "mFrameScaleX"
        private const val FRAME_SCALE_Y_FIELD = "mFrameScaleY"

        fun create(captureArgsClass: Class<*>): CaptureArgsRewriter? {
            val excludeLayersField =
                StructuralMatcher.findField(
                    captureArgsClass,
                    StructuralMatcher.FieldQuery(preferredNames = listOf(EXCLUDE_LAYERS_FIELD)),
                ) ?: return null
            val excludeArrayType = excludeLayersField.type
            val componentType = excludeArrayType.componentType ?: return null

            val builderClass =
                captureArgsClass.declaredClasses.firstOrNull { it.simpleName == "Builder" }
                    ?: StructuralMatcher.loadClassOrNull(
                        "${captureArgsClass.name}\$Builder",
                        captureArgsClass.classLoader,
                    )
                    ?: return null
            val builderCtor =
                runCatching { builderClass.getDeclaredConstructor().apply { isAccessible = true } }
                    .getOrNull() ?: return null
            val buildMethod =
                StructuralMatcher.findMethod(
                    builderClass,
                    StructuralMatcher.MethodQuery(
                        names = setOf("build"),
                        exactParamTypes = emptyList(),
                        predicate = { m -> captureArgsClass.isAssignableFrom(m.returnType) },
                    ),
                ) ?: return null
            val setExcludeLayersMethod =
                StructuralMatcher.findMethod(
                    builderClass,
                    StructuralMatcher.MethodQuery(
                        names = setOf("setExcludeLayers"),
                        exactParamTypes = listOf(excludeArrayType),
                    ),
                )
            val builderExcludeLayersField =
                if (setExcludeLayersMethod == null) {
                    StructuralMatcher.findField(
                        builderClass,
                        StructuralMatcher.FieldQuery(
                            preferredNames = listOf(EXCLUDE_LAYERS_FIELD),
                            fieldType = excludeArrayType,
                        ),
                    )
                } else {
                    null
                }
            if (setExcludeLayersMethod == null && builderExcludeLayersField == null) return null

            val fieldCopiers = buildFieldCopiers(captureArgsClass, builderClass)
            return CaptureArgsRewriter(
                captureArgsClass = captureArgsClass,
                excludeComponentType = componentType,
                builderCtor = builderCtor,
                buildMethod = buildMethod,
                excludeLayersField = excludeLayersField,
                setExcludeLayersMethod = setExcludeLayersMethod,
                builderExcludeLayersField = builderExcludeLayersField,
                fieldCopiers = fieldCopiers,
            )
        }

        private fun buildFieldCopiers(
            captureArgsClass: Class<*>,
            builderClass: Class<*>,
        ): List<FieldCopier> {
            val allFields = collectInstanceFields(captureArgsClass)
            val byName = allFields.associateBy { it.name }
            val handled = HashSet<String>()
            handled += EXCLUDE_LAYERS_FIELD

            val copiers = ArrayList<FieldCopier>(allFields.size)

            val scaleX = byName[FRAME_SCALE_X_FIELD]
            val scaleY = byName[FRAME_SCALE_Y_FIELD]
            val setFrameScale =
                if (scaleX != null && scaleY != null) {
                    StructuralMatcher.findMethod(
                        builderClass,
                        StructuralMatcher.MethodQuery(
                            names = setOf("setFrameScale"),
                            exactParamTypes = listOf(scaleX.type, scaleY.type),
                        ),
                    )
                } else {
                    null
                }
            if (scaleX != null && scaleY != null && setFrameScale != null) {
                handled += FRAME_SCALE_X_FIELD
                handled += FRAME_SCALE_Y_FIELD
                copiers += FieldCopier { src, builder ->
                    invokeMethod(setFrameScale, builder, scaleX.get(src), scaleY.get(src))
                }
            }

            for (field in allFields) {
                if (field.name in handled) continue
                val setterName = deriveSetterName(field.name)
                val setter =
                    StructuralMatcher.findMethod(
                        builderClass,
                        StructuralMatcher.MethodQuery(
                            names = setOf(setterName),
                            exactParamTypes = listOf(field.type),
                        ),
                    )
                if (setter != null) {
                    copiers += FieldCopier { src, builder ->
                        invokeMethod(setter, builder, field.get(src))
                    }
                    continue
                }
                val builderField =
                    StructuralMatcher.findField(
                        builderClass,
                        StructuralMatcher.FieldQuery(
                            preferredNames = listOf(field.name),
                            fieldType = field.type,
                            assignable = true,
                        ),
                    )
                if (builderField != null) {
                    if (
                        Modifier.isFinal(builderField.modifiers) &&
                            Rect::class.java.isAssignableFrom(builderField.type)
                    ) {
                        copiers += FieldCopier { src, builder ->
                            val srcRect = field.get(src) as? Rect
                            val dstRect = builderField.get(builder) as? Rect
                            if (srcRect != null && dstRect != null) {
                                dstRect.set(srcRect)
                            }
                        }
                    } else {
                        copiers += FieldCopier { src, builder ->
                            builderField.set(builder, field.get(src))
                        }
                    }
                }
            }
            return copiers
        }

        private fun collectInstanceFields(type: Class<*>): List<Field> {
            val out = ArrayList<Field>()
            val seen = HashSet<String>()
            var current: Class<*>? = type
            while (current != null && current != Any::class.java) {
                for (field in current.declaredFields) {
                    if (Modifier.isStatic(field.modifiers) || field.isSynthetic) continue
                    if (seen.add(field.name)) {
                        field.isAccessible = true
                        out += field
                    }
                }
                current = current.superclass
            }
            return out
        }

        private fun deriveSetterName(fieldName: String): String =
            if (fieldName.length >= 2 && fieldName[0] == 'm' && fieldName[1].isUpperCase()) {
                "set" + fieldName.substring(1)
            } else {
                "set" + fieldName.replaceFirstChar { it.uppercaseChar() }
            }
    }
}

/**
 * Traverses the target `DisplayContent` under `mGlobalLock`, filters visible
 * `TYPE_ACCESSIBILITY_OVERLAY` windows owned strictly by `modulePackageName`, and clones each live
 * `w.mSurfaceControl` via [SurfaceControlOps.clone] while the lock guarantees the live handle stays
 * valid. Any mid-loop failure releases already-cloned handles before rethrowing (zero leak).
 */
internal class WmsWindowCollector
private constructor(
    private val globalLockField: Field?,
    private val rootField: Field,
    private val getDisplayContentMethod: Method,
    private val forAllWindowsMethod: Method,
    private val isVisibleMethod: Method,
    private val attrsField: Field?,
    private val getAttrsMethod: Method?,
    private val owningPackageMethod: Method?,
    private val surfaceControlField: Field?,
    private val getSurfaceControlMethod: Method?,
) {
    fun collectAndCloneMatchingOverlays(
        wms: Any,
        displayId: Int,
        modulePackageName: String,
        surfaceOps: SurfaceControlOps,
    ): List<Any> {
        val lock = globalLockField?.get(wms)
        return if (lock != null) {
            synchronized(lock) {
                collectLocked(wms, displayId, modulePackageName, surfaceOps)
            }
        } else {
            collectLocked(wms, displayId, modulePackageName, surfaceOps)
        }
    }

    private fun collectLocked(
        wms: Any,
        displayId: Int,
        modulePackageName: String,
        surfaceOps: SurfaceControlOps,
    ): List<Any> {
        val root = rootField.get(wms) ?: return emptyList()
        val displayContent =
            invokeMethod(getDisplayContentMethod, root, displayId) ?: return emptyList()
        val clones = ArrayList<Any>()
        val seenLive = Collections.newSetFromMap(IdentityHashMap<Any, Boolean>())
        try {
            val visitor =
                Consumer<Any> { window ->
                    if (!isMatchingVisibleOverlay(window, modulePackageName)) return@Consumer
                    val liveSc = extractSurfaceControl(window, surfaceOps) ?: return@Consumer
                    if (!seenLive.add(liveSc)) return@Consumer
                    clones += surfaceOps.clone(liveSc, WmsExcludeConfig.CLONE_CALLSITE)
                }
            invokeMethod(forAllWindowsMethod, displayContent, visitor, true)
            return clones
        } catch (t: Throwable) {
            releaseAllQuietly(clones, surfaceOps)
            throw t
        }
    }

    private fun isMatchingVisibleOverlay(window: Any, modulePackageName: String): Boolean {
        val visible = (invokeMethod(isVisibleMethod, window) as? Boolean) == true
        if (!visible) return false
        val attrs =
            when {
                attrsField != null -> attrsField.get(window)
                getAttrsMethod != null -> invokeMethod(getAttrsMethod, window)
                else -> null
            }
        val windowType = extractWindowType(attrs)
        if (windowType != WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY) return false
        val ownerPkg = extractWindowPackage(attrs, window)
        return ownerPkg == modulePackageName
    }

    private fun extractWindowType(attrs: Any?): Int {
        if (attrs == null) return -1
        if (attrs is WindowManager.LayoutParams) return attrs.type
        val typeField =
            StructuralMatcher.findField(
                attrs.javaClass,
                StructuralMatcher.FieldQuery(
                    preferredNames = listOf("type"),
                    fieldType = Int::class.javaPrimitiveType,
                    assignable = false,
                ),
            ) ?: return -1
        return typeField.getInt(attrs)
    }

    private fun extractWindowPackage(attrs: Any?, window: Any): String? {
        val fromAttrs =
            when (attrs) {
                null -> null
                is WindowManager.LayoutParams -> attrs.packageName
                else ->
                    StructuralMatcher.findField(
                            attrs.javaClass,
                            StructuralMatcher.FieldQuery(
                                preferredNames = listOf("packageName"),
                                fieldType = String::class.java,
                            ),
                        )
                        ?.get(attrs) as? String
            }
        if (!fromAttrs.isNullOrEmpty()) return fromAttrs
        return owningPackageMethod?.let { invokeMethod(it, window) as? String }
    }

    private fun extractSurfaceControl(window: Any, surfaceOps: SurfaceControlOps): Any? {
        val fromField = surfaceControlField?.get(window)
        if (fromField != null && surfaceOps.isValid(fromField)) return fromField
        val fromMethod = getSurfaceControlMethod?.let { invokeMethod(it, window) }
        if (fromMethod != null && surfaceOps.isValid(fromMethod)) return fromMethod
        return null
    }

    companion object {
        fun create(wmsClass: Class<*>, windowStateClass: Class<*>?): WmsWindowCollector? {
            if (windowStateClass == null) return null
            val rootField =
                StructuralMatcher.findField(wmsClass, WmsCaptureExcludeSignature.rootFieldQuery())
                    ?: return null
            val rwcClass = rootField.type
            val getDisplayContentMethod =
                StructuralMatcher.findMethod(
                    rwcClass,
                    WmsCaptureExcludeSignature.getDisplayContentQuery(),
                ) ?: return null
            val dcClass = getDisplayContentMethod.returnType
            val forAllWindowsMethod =
                StructuralMatcher.findMethod(
                    dcClass,
                    WmsCaptureExcludeSignature.forAllWindowsQuery(),
                ) ?: return null
            val isVisibleMethod =
                StructuralMatcher.findMethod(
                    windowStateClass,
                    WmsCaptureExcludeSignature.isVisibleQuery(),
                ) ?: return null
            val attrsField =
                StructuralMatcher.findField(
                    windowStateClass,
                    WmsCaptureExcludeSignature.attrsFieldQuery(),
                )
            val getAttrsMethod =
                if (attrsField == null) {
                    StructuralMatcher.findMethod(
                        windowStateClass,
                        WmsCaptureExcludeSignature.getAttrsQuery(),
                    )
                } else {
                    null
                }
            if (attrsField == null && getAttrsMethod == null) return null
            val owningPackageMethod =
                StructuralMatcher.findMethod(
                    windowStateClass,
                    WmsCaptureExcludeSignature.owningPackageQuery(),
                )
            val surfaceControlField =
                StructuralMatcher.findField(
                    windowStateClass,
                    WmsCaptureExcludeSignature.surfaceControlFieldQuery(),
                )
            val getSurfaceControlMethod =
                if (surfaceControlField == null) {
                    StructuralMatcher.findMethod(
                        windowStateClass,
                        WmsCaptureExcludeSignature.getSurfaceControlQuery(),
                    )
                } else {
                    null
                }
            if (surfaceControlField == null && getSurfaceControlMethod == null) return null
            val globalLockField =
                StructuralMatcher.findField(
                    wmsClass,
                    WmsCaptureExcludeSignature.globalLockFieldQuery(),
                )
            return WmsWindowCollector(
                globalLockField = globalLockField,
                rootField = rootField,
                getDisplayContentMethod = getDisplayContentMethod,
                forAllWindowsMethod = forAllWindowsMethod,
                isVisibleMethod = isVisibleMethod,
                attrsField = attrsField,
                getAttrsMethod = getAttrsMethod,
                owningPackageMethod = owningPackageMethod,
                surfaceControlField = surfaceControlField,
                getSurfaceControlMethod = getSurfaceControlMethod,
            )
        }
    }
}

/**
 * Pure, dependency-injectable interceptor engine for `WindowManagerService.captureDisplay`:
 * - Authorizes caller by `(callingPid == registeredPid)` + `callingUid in {1000, 2000}` + live
 *   `/proc/<pid>/status` UID verification; all other callers pass through completely untouched;
 * - Clones visible `TYPE_ACCESSIBILITY_OVERLAY` `SurfaceControl`s belonging strictly to
 *   `modulePackageName` and builds a fresh `CaptureArgs` preserving all caller fields;
 * - Enforces Blocker-1 symmetric `release()` ownership:
 *     - `callingUid == SYSTEM_UID (1000)`: WMS skips tail `layerCaptureArgs.release()`, so all
 *       clones are explicitly released in `finally` (both normal return and exception);
 *     - `callingUid != SYSTEM_UID` (e.g. `SHELL_UID 2000`): WMS releases `layerCaptureArgs` on
 *       success so clones are NEVER double-released, and released in `catch` only if construction
 *       or `proceed` throws before WMS reaches its tail release;
 *     - Live window `w.mSurfaceControl` is NEVER passed into `mExcludeLayers` and NEVER released.
 */
internal class WmsCaptureExcludeInterceptor(
    private val modulePackageName: String,
    private val rewriter: CaptureArgsRewriter,
    private val windowCollector: WmsWindowCollector,
    private val surfaceOps: SurfaceControlOps,
    private val breaker: HookCircuitBreaker,
    private val reentrancy: ReentrancyGuard = ReentrancyGuard(),
    private val enabledProvider: () -> Boolean = {
        WmsExcludeConfig.DEFAULT_CAPTURE_EXCLUDE_ENABLED
    },
    private val callingPidProvider: () -> Int = { Binder.getCallingPid() },
    private val callingUidProvider: () -> Int = { Binder.getCallingUid() },
    private val registeredPidProvider: (wms: Any) -> Int?,
    private val procStatusReader: (pid: Int) -> String? = WmsExcludeConfig::readProcStatus,
    private val myPidProvider: () -> Int = { -1 },
    private val allowUnreadableProc: Boolean = false,
    private val exclusionScope: ActiveCaptureExclusionScope? = null,
    private val getCaptureArgsHooked: Boolean = false,
    private val isCastModeProvider: (wms: Any) -> Boolean = { false },
    private val onFirstApplied: (displayId: Int, excludedCount: Int, callingUid: Int) -> Unit =
        { _, _, _ ->
        },
    private val onAppliedDetail:
        (
            displayId: Int,
            excludedCount: Int,
            callingUid: Int,
            procReadable: Boolean,
            reappliedOnLayerArgs: Boolean,
        ) -> Unit =
        { _, _, _, _, _ ->
        },
    private val onSkipped:
        (
            reason: String,
            callingPid: Int,
            callingUid: Int,
            registeredPid: Int?,
            procReadable: Boolean,
            displayId: Int,
        ) -> Unit =
        { _, _, _, _, _, _ ->
        },
) {
    private class PreparedCapture(
        val displayId: Int,
        val modifiedArgs: Array<Any?>,
        val clones: List<Any>,
        val procReadable: Boolean,
    )

    fun intercept(
        wms: Any?,
        rawArgs: Array<Any?>,
        proceedOriginal: () -> Any?,
        proceedModified: (Array<Any?>) -> Any?,
    ): Any? {
        if (
            !enabledProvider() ||
                breaker.isTripped ||
                reentrancy.isActive ||
                wms == null ||
                rawArgs.size < 3
        ) {
            return proceedOriginal()
        }
        val callingUid = callingUidProvider()
        if (!WmsExcludeConfig.isTrustedDaemonUid(callingUid)) {
            return proceedOriginal()
        }
        val callingPid = callingPidProvider()
        if (callingPid <= 0) {
            return proceedOriginal()
        }
        val myPid = myPidProvider()
        if (myPid > 0 && callingPid == myPid) {
            return proceedOriginal()
        }
        val displayId = (rawArgs[0] as? Int) ?: return proceedOriginal()

        val prepared: PreparedCapture? =
            try {
                val registeredPid = registeredPidProvider(wms)
                if (registeredPid == null || callingPid != registeredPid) {
                    if (registeredPid != null) {
                        onSkipped(
                            "pid_mismatch",
                            callingPid,
                            callingUid,
                            registeredPid,
                            false,
                            displayId,
                        )
                    }
                    return proceedOriginal()
                }
                val procStatus = procStatusReader(callingPid)
                val procReadable = procStatus != null
                if (
                    !WmsExcludeConfig.isAuthorizedCaptureCaller(
                        callingPid = callingPid,
                        callingUid = callingUid,
                        registeredPid = registeredPid,
                        procStatusText = procStatus,
                        myPid = myPid,
                        allowUnreadableProc = allowUnreadableProc,
                    )
                ) {
                    onSkipped(
                        "auth_rejected",
                        callingPid,
                        callingUid,
                        registeredPid,
                        procReadable,
                        displayId,
                    )
                    return proceedOriginal()
                }
                val clones =
                    windowCollector.collectAndCloneMatchingOverlays(
                        wms = wms,
                        displayId = displayId,
                        modulePackageName = modulePackageName,
                        surfaceOps = surfaceOps,
                    )
                if (clones.isEmpty()) {
                    breaker.recordSuccess()
                    onSkipped(
                        "no_overlays",
                        callingPid,
                        callingUid,
                        registeredPid,
                        procReadable,
                        displayId,
                    )
                    return proceedOriginal()
                }
                val rewrittenArgs =
                    try {
                        rewriter.withAddedExcludeLayers(rawArgs[1], clones)
                    } catch (t: Throwable) {
                        releaseAllQuietly(clones, surfaceOps)
                        throw t
                    }
                val nextArgs = rawArgs.copyOf()
                nextArgs[1] = rewrittenArgs
                PreparedCapture(
                    displayId = displayId,
                    modifiedArgs = nextArgs,
                    clones = clones,
                    procReadable = procReadable,
                )
            } catch (t: Throwable) {
                breaker.recordFailure(t)
                null
            }

        if (prepared == null) {
            return proceedOriginal()
        }

        onFirstApplied(prepared.displayId, prepared.clones.size, callingUid)

        val state = ActiveCaptureExclusionState(prepared.clones)
        val systemUidCaller = callingUid == WmsExcludeConfig.SYSTEM_UID

        fun runProceed(): Any? =
            if (exclusionScope != null) {
                exclusionScope.withActive(state) {
                    reentrancy.guard { proceedModified(prepared.modifiedArgs) }
                }
            } else {
                reentrancy.guard { proceedModified(prepared.modifiedArgs) }
            }

        val result =
            if (systemUidCaller) {
                try {
                    runProceed()
                } finally {
                    releaseAllQuietly(prepared.clones, surfaceOps)
                }
            } else {
                try {
                    val out = runProceed()
                    val castModeAfter = runCatching { isCastModeProvider(wms) }.getOrDefault(false)
                    if (castModeAfter || (getCaptureArgsHooked && !state.layerArgsObserved)) {
                        releaseAllQuietly(prepared.clones, surfaceOps)
                    }
                    out
                } catch (t: Throwable) {
                    releaseAllQuietly(prepared.clones, surfaceOps)
                    throw t
                }
            }

        if (!state.mergeFailed) {
            breaker.recordSuccess()
        }

        onAppliedDetail(
            prepared.displayId,
            prepared.clones.size,
            callingUid,
            prepared.procReadable,
            state.reappliedOnLayerArgs,
        )
        return result
    }
}

/**
 * Pure, unit-testable coordinator for `WmsCaptureExcludeHook`'s `Settings.Secure` PID ACK
 * handshake. Always compares against the live stored ACK string (never skipping via an in-memory
 * cache) so client-side resets to `"0"` before publishing a new daemon PID always elicit a fresh
 * ACK write.
 */
internal class WmsExcludeAckCoordinator(
    private val enabledProvider: () -> Boolean,
    private val isTrippedProvider: () -> Boolean,
    private val registeredPidProvider: () -> Int?,
    private val readAck: () -> String?,
    private val writeAck: (String) -> Unit,
) {
    fun syncAckPid(): String {
        val target =
            if (enabledProvider() && !isTrippedProvider()) {
                (registeredPidProvider() ?: 0).coerceAtLeast(0).toString()
            } else {
                "0"
            }
        if (readAck()?.trim() == target) return target
        try {
            writeAck(target)
        } catch (_: Throwable) {}
        return target
    }
}

/**
 * `WindowManagerService.captureDisplay` 无状态浮层排除 Hook（libxposed API 102，`system` 作用域）：
 * - 严禁直接把活体 `w.mSurfaceControl` 塞进 `mExcludeLayers`（Blocker-1），所有排除层句柄须经副本克隆并遵循对称释放；
 *   `getCaptureArgs` 仅作为线程局部 OEM 保活后置钩子（如 HyperOS 4 覆写 `mExcludeLayers` 时补回已克隆句柄），绝不干涉非 Zeta 调用方；
 * - 仅对本变体已登记且核实 UID 为 `1000/2000` 的外部特权守护调用生效，绝不干扰 `adb screencap`、`UiAutomator` 或其他系统/应用截屏方；
 * - 独立 `HookCircuitBreaker`（连续 3 次异常自动熔断解绑并静默回落主进程无浮层截屏路径）；
 * - 通过 `Settings.Secure` 回执键（[WmsExcludeConfig.daemonPidAckSecureKey]）向本包主进程确认 Hook
 *   已装好、已启用、未熔断且匹配当前 `daemonPid`，热关闭或熔断时立即回写 `"0"`。
 */
internal object WmsCaptureExcludeHook {
    private val enabled = AtomicBoolean(WmsExcludeConfig.DEFAULT_CAPTURE_EXCLUDE_ENABLED)
    private val reentrancy = ReentrancyGuard()
    private val loggedFirstApply = AtomicBoolean(false)
    private val loggedSkipReasons = ConcurrentHashMap.newKeySet<String>()
    private val observerRegistered = AtomicBoolean(false)
    @Volatile private var prefListener: SharedPreferences.OnSharedPreferenceChangeListener? = null
    @Volatile private var activeBreaker: HookCircuitBreaker? = null
    @Volatile private var activeAckSync: (() -> Unit)? = null
    @Volatile private var activeHandlerRef: WeakReference<Handler>? = null
    @Volatile private var activeContextRef: WeakReference<Context>? = null

    internal fun readPidFromPrefs(prefs: SharedPreferences?): Int? {
        if (prefs == null) return null
        val fromMap = runCatching { prefs.all[WmsExcludeConfig.KEY_DAEMON_CAPTURE_PID] }.getOrNull()
        when (fromMap) {
            is Int -> return fromMap.takeIf { it > 0 }
            is Long -> return fromMap.toInt().takeIf { it > 0 && it.toLong() == fromMap }
            is String -> return WmsExcludeConfig.parsePidString(fromMap)
        }
        val intVal = runCatching {
            prefs.getInt(WmsExcludeConfig.KEY_DAEMON_CAPTURE_PID, -1)
        }
            .getOrDefault(-1)
        if (intVal > 0) return intVal
        val strVal = runCatching {
            prefs.getString(WmsExcludeConfig.KEY_DAEMON_CAPTURE_PID, null)
        }
            .getOrNull()
        return WmsExcludeConfig.parsePidString(strVal)
    }

    internal fun resolveRegisteredPid(
        prefs: SharedPreferences?,
        securePidProvider: () -> String?,
    ): Int? {
        if (prefs != null) {
            val hasKey = runCatching {
                prefs.contains(WmsExcludeConfig.KEY_DAEMON_CAPTURE_PID)
            }
                .getOrDefault(false)
            if (hasKey) return readPidFromPrefs(prefs)
        }
        return WmsExcludeConfig.parsePidString(securePidProvider())
    }

    fun install(module: XposedModule, loader: ClassLoader, variant: AppVariant) {
        val log = ModuleLog(module, WmsExcludeConfig.captureExcludeTag(variant))
        var breaker: HookCircuitBreaker? = null
        try {
            val prefs = runCatching {
                module.getRemotePreferences(WmsExcludeConfig.PREFS_GROUP)
            }
                .getOrNull()
            enabled.set(
                prefs?.getBoolean(
                    WmsExcludeConfig.KEY_CAPTURE_EXCLUDE_ENABLED,
                    WmsExcludeConfig.DEFAULT_CAPTURE_EXCLUDE_ENABLED,
                ) ?: WmsExcludeConfig.DEFAULT_CAPTURE_EXCLUDE_ENABLED,
            )
            attachPrefsListener(prefs, log)

            val probe = WmsCaptureExcludeSignature.probe(loader)
            log.info(
                "签名探测：${probe.subsystem}=${if (probe.matched) "OK" else "SKIP"}(${probe.detail})",
            )

            val wmsClass =
                StructuralMatcher.loadClassOrNull(WmsCaptureExcludeSignature.WMS_CLASS, loader)
            val wsClass =
                StructuralMatcher.loadClassOrNull(
                    WmsCaptureExcludeSignature.WINDOW_STATE_CLASS,
                    loader,
                )
            if (wmsClass == null || wsClass == null) {
                log.info("没装：系统里没有 WindowManagerService 或 WindowState")
                return
            }

            val captureMethods =
                StructuralMatcher.findMethods(
                    wmsClass,
                    WmsCaptureExcludeSignature.captureDisplayQuery(),
                )
            if (captureMethods.isEmpty()) {
                log.info(
                    "没装：captureDisplay 签名对不上，系统里有的是：${available(wmsClass, "captureDisplay")}",
                )
                return
            }

            val windowCollector = WmsWindowCollector.create(wmsClass, wsClass)
            val surfaceOps = ReflectionSurfaceControlOps.create(loader)
            if (windowCollector == null || surfaceOps == null) {
                log.info(
                    "没装：窗口遍历器或 SurfaceControl 克隆构造器不可用（collector=${windowCollector != null}, scCopy=${surfaceOps != null}）",
                )
                return
            }

            val contextField =
                StructuralMatcher.findField(
                    wmsClass,
                    WmsCaptureExcludeSignature.contextFieldQuery(),
                )
            val handlerField =
                StructuralMatcher.findField(
                    wmsClass,
                    WmsCaptureExcludeSignature.handlerFieldQuery(),
                )
            val secureKey = WmsExcludeConfig.daemonPidSecureKey(variant)
            val ackSecureKey = WmsExcludeConfig.daemonPidAckSecureKey(variant)
            val registeredPidProvider: (Any) -> Int? = { wms ->
                resolveRegisteredPid(prefs) {
                    val context = runCatching { contextField?.get(wms) as? Context }.getOrNull()
                    if (context == null) null
                    else withSystemIdentity { readSecureString(context.contentResolver, secureKey) }
                }
            }

            lateinit var createdBreaker: HookCircuitBreaker
            val syncAckForContext: (Context) -> Unit = { ctx ->
                val coordinator =
                    WmsExcludeAckCoordinator(
                        enabledProvider = { enabled.get() },
                        isTrippedProvider = { createdBreaker.isTripped },
                        registeredPidProvider = {
                            resolveRegisteredPid(prefs) {
                                withSystemIdentity {
                                    readSecureString(ctx.contentResolver, secureKey)
                                }
                            }
                        },
                        readAck = {
                            withSystemIdentity {
                                readSecureString(ctx.contentResolver, ackSecureKey)
                            }
                        },
                        writeAck = { value ->
                            withSystemIdentity {
                                writeSecureString(ctx.contentResolver, ackSecureKey, value)
                            }
                        },
                    )
                coordinator.syncAckPid()
            }
            val syncAckNow: () -> Unit = {
                val ctx = activeContextRef?.get()
                if (ctx != null) {
                    try {
                        syncAckForContext(ctx)
                    } catch (_: Throwable) {}
                }
            }
            createdBreaker =
                HookCircuitBreaker("WmsCaptureExclude") { sub, err ->
                    syncAckNow()
                    log.info(
                        "熔断已解绑[$sub]：连续异常触发静默降级至应用层浮层隐藏（${err.javaClass.simpleName}: ${err.message}）",
                    )
                }
            breaker = createdBreaker
            activeBreaker = createdBreaker
            activeAckSync = syncAckNow
            loggedFirstApply.set(false)
            loggedSkipReasons.clear()
            observerRegistered.set(false)

            val exclusionScope = ActiveCaptureExclusionScope()
            val isCastModeField =
                StructuralMatcher.findField(
                    wmsClass,
                    WmsCaptureExcludeSignature.isCastModeFieldQuery(),
                )
            val isCastModeProvider: (Any) -> Boolean = { wms ->
                if (isCastModeField == null) false
                else runCatching { isCastModeField.getBoolean(wms) }.getOrDefault(false)
            }

            // Hook getCaptureArgs(...) strictly as a thread-local OEM preservation post-hook
            // (e.g. HyperOS 4 overwrites LayerCaptureArgs.mExcludeLayers with getCastLayer()).
            val getCaptureArgsMethods =
                StructuralMatcher.findMethods(
                    wmsClass,
                    WmsCaptureExcludeSignature.getCaptureArgsQuery(),
                )
            val getArgsHookedDescriptions = ArrayList<String>()
            getCaptureArgsMethods.forEachIndexed { idx, getArgsMethod ->
                val merger =
                    LayerCaptureArgsMerger.create(getArgsMethod.returnType) ?: return@forEachIndexed
                val getArgsHandle =
                    module
                        .hook(getArgsMethod)
                        .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                        .setId(
                            "${variant.packageName}.wms.capture-exclude.getCaptureArgs.${getArgsMethod.parameterCount}-$idx",
                        )
                        .intercept { chain ->
                            val res = chain.proceed()
                            exclusionScope.handleGetCaptureArgsResult(res, merger, createdBreaker)
                            res
                        }
                createdBreaker.register(getArgsHandle)
                getArgsHookedDescriptions += getArgsMethod.describe()
            }
            val getCaptureArgsHooked = getArgsHookedDescriptions.isNotEmpty()

            val ensureAckObserver: (Any?) -> Unit = ensure@{ wms ->
                if (wms == null) return@ensure
                val context =
                    runCatching { contextField?.get(wms) as? Context }.getOrNull() ?: return@ensure
                activeContextRef = WeakReference(context)
                val handler = runCatching { handlerField?.get(wms) as? Handler }.getOrNull()
                if (handler != null) activeHandlerRef = WeakReference(handler)
                if (!observerRegistered.compareAndSet(false, true)) return@ensure
                if (handler == null) {
                    observerRegistered.set(false)
                    try {
                        syncAckForContext(context)
                    } catch (_: Throwable) {}
                    return@ensure
                }
                handler.post {
                    try {
                        withSystemIdentity {
                            syncAckForContext(context)
                            context.contentResolver.registerContentObserver(
                                Settings.Secure.getUriFor(secureKey),
                                false,
                                object : ContentObserver(handler) {
                                    override fun onChange(selfChange: Boolean) {
                                        try {
                                            withSystemIdentity { syncAckForContext(context) }
                                        } catch (_: Throwable) {}
                                    }
                                },
                            )
                        }
                    } catch (_: Throwable) {
                        observerRegistered.set(false)
                    }
                }
            }

            val hookedDescriptions = ArrayList<String>()
            captureMethods.forEachIndexed { idx, method ->
                val rewriter =
                    CaptureArgsRewriter.create(method.parameterTypes[1]) ?: return@forEachIndexed
                val interceptor =
                    WmsCaptureExcludeInterceptor(
                        modulePackageName = variant.packageName,
                        rewriter = rewriter,
                        windowCollector = windowCollector,
                        surfaceOps = surfaceOps,
                        breaker = createdBreaker,
                        reentrancy = reentrancy,
                        enabledProvider = { enabled.get() },
                        registeredPidProvider = registeredPidProvider,
                        myPidProvider = { Process.myPid() },
                        allowUnreadableProc = true,
                        exclusionScope = exclusionScope,
                        getCaptureArgsHooked = getCaptureArgsHooked,
                        isCastModeProvider = isCastModeProvider,
                        onAppliedDetail = {
                            displayId,
                            excludedCount,
                            callingUid,
                            procReadable,
                            reapplied ->
                            if (loggedFirstApply.compareAndSet(false, true)) {
                                log.info(
                                    "首次生效：displayId=$displayId excluded=$excludedCount callingUid=$callingUid procReadable=$procReadable layerReapplied=$reapplied args=${rewriter.captureArgsClass.name}",
                                )
                            }
                        },
                        onSkipped = {
                            reason,
                            callingPid,
                            callingUid,
                            registeredPid,
                            procReadable,
                            displayId ->
                            if (!loggedFirstApply.get() && loggedSkipReasons.add(reason)) {
                                log.info(
                                    "首次跳过：reason=$reason callingPid=$callingPid callingUid=$callingUid registeredPid=$registeredPid procReadable=$procReadable displayId=$displayId",
                                )
                            }
                        },
                    )
                val handle =
                    module
                        .hook(method)
                        .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                        .setId(
                            "${variant.packageName}.wms.capture-exclude.${method.parameterCount}-$idx",
                        )
                        .intercept { chain ->
                            val wms = chain.getThisObject()
                            if (!observerRegistered.get()) ensureAckObserver(wms)
                            interceptor.intercept(
                                wms = wms,
                                rawArgs = chain.getArgs().toTypedArray(),
                                proceedOriginal = { chain.proceed() },
                                proceedModified = { nextArgs -> chain.proceed(nextArgs) },
                            )
                        }
                createdBreaker.register(handle)
                hookedDescriptions += "${method.describe()}[${rewriter.captureArgsClass.name}]"
            }

            if (hookedDescriptions.isEmpty()) {
                createdBreaker.unhookAll()
                activeAckSync = null
                log.info("没装：CaptureArgs 反射构造器不匹配")
                return
            }
            val systemReadyMethod =
                StructuralMatcher.findMethod(
                    wmsClass,
                    WmsCaptureExcludeSignature.systemReadyQuery(),
                )
            if (systemReadyMethod != null) {
                val readyHandle =
                    module
                        .hook(systemReadyMethod)
                        .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                        .setId("${variant.packageName}.wms.capture-exclude.systemReady")
                        .intercept { chain ->
                            val res = chain.proceed()
                            try {
                                ensureAckObserver(chain.getThisObject())
                            } catch (_: Throwable) {}
                            res
                        }
                createdBreaker.register(readyHandle)
            }
            if (getArgsHookedDescriptions.isNotEmpty()) {
                log.info(
                    "装上了(${variant.packageName})：${hookedDescriptions.joinToString("；")}；OEM保活=${getArgsHookedDescriptions.joinToString(",")}",
                )
            } else {
                log.info("装上了(${variant.packageName})：${hookedDescriptions.joinToString("；")}")
            }
        } catch (t: Throwable) {
            breaker?.unhookAll()
            activeAckSync = null
            log.info("没装：安装异常已回滚（${t.javaClass.simpleName}: ${t.message}）")
        }
    }

    private fun attachPrefsListener(prefs: SharedPreferences?, log: ModuleLog) {
        if (prefs == null) return
        val listener = SharedPreferences.OnSharedPreferenceChangeListener { sp, key ->
            when (key) {
                WmsExcludeConfig.KEY_CAPTURE_EXCLUDE_ENABLED -> {
                    val next = sp.getBoolean(key, WmsExcludeConfig.DEFAULT_CAPTURE_EXCLUDE_ENABLED)
                    enabled.set(next)
                    dispatchAckSync()
                    log.info("热切换：wms_capture_exclude_enabled=$next")
                }
                WmsExcludeConfig.KEY_DAEMON_CAPTURE_PID -> dispatchAckSync()
            }
        }
        prefListener = listener
        try {
            prefs.registerOnSharedPreferenceChangeListener(listener)
        } catch (_: Throwable) {}
    }

    private fun dispatchAckSync() {
        val sync = activeAckSync ?: return
        val handler = activeHandlerRef?.get()
        if (handler != null) {
            handler.post(sync)
        } else {
            sync()
        }
    }
}

private fun releaseAllQuietly(clones: List<Any>, surfaceOps: SurfaceControlOps) {
    for (sc in clones) {
        try {
            surfaceOps.release(sc)
        } catch (_: Throwable) {}
    }
}

private fun invokeCtor(ctor: Constructor<*>, vararg args: Any?): Any =
    try {
        ctor.newInstance(*args)
    } catch (e: InvocationTargetException) {
        throw e.targetException ?: e
    }

private fun invokeMethod(method: Method, receiver: Any?, vararg args: Any?): Any? =
    try {
        method.invoke(receiver, *args)
    } catch (e: InvocationTargetException) {
        throw e.targetException ?: e
    }
