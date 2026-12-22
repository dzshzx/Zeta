package com.dzshzx.zeta.xposed

import io.github.libxposed.api.XposedInterface
import io.github.libxposed.api.XposedModule
import java.lang.reflect.Field
import java.lang.reflect.Method

/**
 * 面向 AOSP / HyperOS system_server 内部类的结构化反射匹配器（纯 JVM 可测，不绑定具体 Android 版本或 ROM 私有类名后缀）。
 *
 * 匹配原则：
 * - 方法按「候选名称 + 返回类型 + 参数前缀/精确参数 + 可选附加谓词」查找，容忍 ROM 在尾部追加参数（如 HyperOS 4 扩展参数）；
 * - 字段按「首选名列表 + 类型匹配」查找，允许回退到同类型唯一字段；
 * - 统一提供线程局部重入守卫 [ReentrancyGuard] 与 libxposed API 102 `Invoker.Type.ORIGIN` 封装 [OriginCaller]。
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
    }

    data class FieldQuery(
        val preferredNames: List<String>,
        val fieldType: Class<*>? = null,
        val assignable: Boolean = true,
        val allowTypeOnlyFallback: Boolean = false,
    )

    fun loadClassOrNull(className: String, loader: ClassLoader?): Class<*>? = runCatching {
        Class.forName(className, false, loader)
    }
        .getOrNull()

    fun findMethod(type: Class<*>, query: MethodQuery): Method? =
        findMethods(type, query).firstOrNull()

    fun findMethods(type: Class<*>, query: MethodQuery): List<Method> {
        val matches = ArrayList<Method>()
        val seen = HashSet<String>()
        var current: Class<*>? = type
        while (current != null && current != Any::class.java) {
            for (method in current.declaredMethods) {
                if (!matchesMethod(method, query)) continue
                val key =
                    method.name +
                        method.parameterTypes.joinToString(",", "(", ")") { it.name } +
                        ":" +
                        method.returnType.name
                if (seen.add(key)) {
                    method.isAccessible = true
                    matches += method
                }
            }
            current = current.superclass
        }
        val nameOrder = query.names.toList()
        return matches.sortedWith(
            compareBy<Method>(
                { idx -> nameOrder.indexOf(idx.name).let { if (it < 0) Int.MAX_VALUE else it } },
                { it.parameterCount },
            ),
        )
    }

    fun findField(type: Class<*>, query: FieldQuery): Field? {
        val all = collectFields(type)
        for (preferred in query.preferredNames) {
            val found = all.firstOrNull { it.name == preferred && matchesFieldType(it, query) }
            if (found != null) {
                found.isAccessible = true
                return found
            }
        }
        if (query.allowTypeOnlyFallback && query.fieldType != null) {
            val byType = all.filter { matchesFieldType(it, query) }
            if (byType.size == 1) {
                byType[0].isAccessible = true
                return byType[0]
            }
        }
        return null
    }

    private fun collectFields(type: Class<*>): List<Field> {
        val out = ArrayList<Field>()
        var current: Class<*>? = type
        while (current != null && current != Any::class.java) {
            out.addAll(current.declaredFields)
            current = current.superclass
        }
        return out
    }

    private fun matchesFieldType(field: Field, query: FieldQuery): Boolean {
        val expected = query.fieldType ?: return true
        return if (query.assignable) expected.isAssignableFrom(field.type)
        else field.type == expected
    }

    private fun matchesMethod(method: Method, query: MethodQuery): Boolean {
        if (query.names.isNotEmpty() && method.name !in query.names) return false
        if (query.returnType != null && method.returnType != query.returnType) return false
        val params = method.parameterTypes
        if (params.size < query.minParams || params.size > query.maxParams) return false
        val exact = query.exactParamTypes
        if (exact != null) {
            if (params.size != exact.size) return false
            for (i in exact.indices) {
                val want = exact[i] ?: continue
                if (!matchesParam(params[i], want)) return false
            }
        } else if (query.paramTypePrefix.isNotEmpty()) {
            if (params.size < query.paramTypePrefix.size) return false
            for (i in query.paramTypePrefix.indices) {
                val want = query.paramTypePrefix[i] ?: continue
                if (!matchesParam(params[i], want)) return false
            }
        }
        return query.predicate(method)
    }

    private fun matchesParam(actual: Class<*>, expected: Class<*>): Boolean =
        actual == expected || expected.isAssignableFrom(actual)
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
