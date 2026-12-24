package com.dzshzx.zeta.xposed

import com.dzshzx.zeta.core.ReflectMatcher
import io.github.libxposed.api.XposedInterface
import io.github.libxposed.api.XposedModule
import java.lang.reflect.Field
import java.lang.reflect.Method

/**
 * 面向 AOSP / HyperOS `system_server` 内部类的结构化反射匹配薄委托： 底层匹配实现已抽离至 [ReflectMatcher] 供应用侧与特权守护进程共用，本处保留
 * [ReentrancyGuard] 与 libxposed API 102 `Invoker.Type.ORIGIN` 封装 [OriginCaller]。
 */
internal object StructuralMatcher {
    data class MethodQuery(
        val names: Set<String>,
        val returnType: Class<*>? = null,
        val exactParamTypes: List<Class<*>?>? = null,
        val paramTypePrefix: List<Class<*>?> = emptyList(),
        val minParams: Int = 0,
        val maxParams: Int = Int.MAX_VALUE,
        val predicate: (Method) -> Boolean = { true },
    ) {
        constructor(
            name: String,
            returnType: Class<*>? = null,
            exactParamTypes: List<Class<*>?>? = null,
            paramTypePrefix: List<Class<*>?> = emptyList(),
            minParams: Int = 0,
            maxParams: Int = Int.MAX_VALUE,
            predicate: (Method) -> Boolean = { true },
        ) : this(
            names = setOf(name),
            returnType = returnType,
            exactParamTypes = exactParamTypes,
            paramTypePrefix = paramTypePrefix,
            minParams = minParams,
            maxParams = maxParams,
            predicate = predicate,
        )

        internal fun toReflect(): ReflectMatcher.MethodQuery =
            ReflectMatcher.MethodQuery(
                names = names,
                returnType = returnType,
                exactParamTypes = exactParamTypes,
                paramTypePrefix = paramTypePrefix,
                minParams = minParams,
                maxParams = maxParams,
                predicate = predicate,
            )
    }

    data class FieldQuery(
        val preferredNames: List<String>,
        val fieldType: Class<*>? = null,
        val assignable: Boolean = true,
        val allowTypeOnlyFallback: Boolean = false,
    ) {
        internal fun toReflect(): ReflectMatcher.FieldQuery =
            ReflectMatcher.FieldQuery(
                preferredNames = preferredNames,
                fieldType = fieldType,
                assignable = assignable,
                allowTypeOnlyFallback = allowTypeOnlyFallback,
            )
    }

    fun loadClassOrNull(className: String, loader: ClassLoader?): Class<*>? =
        ReflectMatcher.loadClassOrNull(className, loader)

    fun findMethod(type: Class<*>, query: MethodQuery): Method? =
        ReflectMatcher.findMethod(type, query.toReflect())

    fun findMethods(type: Class<*>, query: MethodQuery): List<Method> =
        ReflectMatcher.findMethods(type, query.toReflect())

    fun findField(type: Class<*>, query: FieldQuery): Field? =
        ReflectMatcher.findField(type, query.toReflect())
}

/**
 * 线程局部防重入守卫：配合 libxposed API 102 `Invoker.Type.ORIGIN` 构成双重防重入保险， 确保 Hook
 * 回调内主动触发框架方法时绝不造成递归死循环或栈溢出。
 */
internal class ReentrancyGuard {
    private val depth = ThreadLocal.withInitial { 0 }

    val isActive: Boolean
        get() = (depth.get() ?: 0) > 0

    inline fun <T> guard(block: () -> T): T {
        val prev = depth.get() ?: 0
        depth.set(prev + 1)
        return try {
            block()
        } finally {
            if (prev <= 0) depth.remove() else depth.set(prev)
        }
    }
}

/** libxposed API 102 `Invoker.Type.ORIGIN` 原方法直调句柄（绕过 Hook 链，且支持 JVM 单元测试替身）。 */
internal fun interface OriginCaller {
    fun invoke(receiver: Any?, vararg args: Any?): Any?
}

internal fun originCaller(module: XposedModule, method: Method): OriginCaller {
    val invoker = bindOriginInvoker(module.getInvoker(method))
    return OriginCaller { receiver, args -> invoker.invoke(receiver, *args) }
}

private fun <T : XposedInterface.Invoker<T, Method>> bindOriginInvoker(
    invoker: XposedInterface.Invoker<T, Method>,
): XposedInterface.Invoker<*, Method> = invoker.setType(XposedInterface.Invoker.Type.ORIGIN)
