package com.dzshzx.zeta.core

import java.lang.reflect.Field
import java.lang.reflect.Method
import java.util.ArrayDeque

/**
 * 面向 AOSP / HyperOS 隐藏系统接口与 `system_server` 内部类的结构化反射匹配器（纯 JVM 可测，不绑定具体 Android 版本或 ROM 私有类名后缀）。
 *
 * 匹配原则：
 * - 方法按「候选名称 + 返回类型 + 精确参数/参数前缀 + 可选附加谓词」沿类继承链与接口层级查找，容忍 ROM 在尾部追加扩展参数；
 * - 字段按「首选名列表 + 类型匹配」沿类继承链查找，可选回退到同类型唯一字段。
 */
internal object ReflectMatcher {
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

    fun loadClassOrNull(className: String, loader: ClassLoader? = null): Class<*>? = runCatching {
        if (loader != null) Class.forName(className, false, loader) else Class.forName(className)
    }
        .getOrNull()

    fun findMethod(type: Class<*>, query: MethodQuery): Method? =
        findMethods(type, query).firstOrNull()

    fun findMethods(type: Class<*>, query: MethodQuery): List<Method> {
        val matches = ArrayList<Method>()
        val seen = HashSet<String>()
        val visitedTypes = HashSet<Class<*>>()
        val ifaceQueue = ArrayDeque<Class<*>>()

        fun inspect(holder: Class<*>) {
            for (method in holder.declaredMethods) {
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
        }

        var current: Class<*>? = type
        while (current != null && current != Any::class.java) {
            if (visitedTypes.add(current)) {
                inspect(current)
                for (iface in current.interfaces) {
                    if (iface !in visitedTypes) ifaceQueue.addLast(iface)
                }
            }
            current = current.superclass
        }
        while (ifaceQueue.isNotEmpty()) {
            val iface = ifaceQueue.removeFirst()
            if (!visitedTypes.add(iface)) continue
            inspect(iface)
            for (parent in iface.interfaces) {
                if (parent !in visitedTypes) ifaceQueue.addLast(parent)
            }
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
