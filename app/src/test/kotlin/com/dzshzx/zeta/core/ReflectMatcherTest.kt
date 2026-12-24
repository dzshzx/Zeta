package com.dzshzx.zeta.core

import com.dzshzx.zeta.xposed.StructuralMatcher
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

class ReflectMatcherTest {
    private interface GrandInterface {
        fun fromGrandInterface(flag: Boolean): Int

        fun sharedDiamond(code: Int): String
    }

    private interface LeftInterface : GrandInterface {
        fun fromLeftInterface(label: CharSequence, count: Int): Boolean
    }

    private interface RightInterface : GrandInterface

    @Suppress("unused")
    private open class BaseTarget {
        private val secretTag: String = "base-secret"
        private val shadowedName: Int = 10
        private val uniqueMarker: UniqueToken = UniqueToken("from-base")
        private val firstLong: Long = 1L
        private val secondLong: Long = 2L
        private val listHolder: ArrayList<String> = arrayListOf("a")

        private fun hiddenBaseAction(id: Int): String = "base-$id"

        open fun launchTask(name: String, displayId: Int): Int = displayId

        open fun legacyMove(taskId: Int, displayId: Int): Boolean = true
    }

    @Suppress("unused")
    private class RomExtendedTarget : BaseTarget(), LeftInterface, RightInterface {
        private val shadowedName: Int = 99
        private val preferredPrimary: String = "primary-val"

        override fun fromGrandInterface(flag: Boolean): Int = if (flag) 1 else 0

        override fun sharedDiamond(code: Int): String = "diamond-$code"

        override fun fromLeftInterface(label: CharSequence, count: Int): Boolean = count > 0

        // 重写父类同签名方法，验证 findMethods 去重后只返回一份且命中子类声明
        override fun launchTask(name: String, displayId: Int): Int = displayId + 100

        // 模拟 ROM 在尾部追加扩展参数的重载
        fun launchTask(
            name: String,
            displayId: Int,
            romExtraFlag: Boolean,
            romReason: Int,
        ): Int = displayId + romReason

        fun moveRootTaskToDisplay(taskId: Int, displayId: Int, miuiExtra: Boolean): Boolean =
            miuiExtra

        fun acceptString(value: String): Int = value.length

        fun acceptCharSequence(value: CharSequence): Int = value.length
    }

    private class UniqueToken(val label: String)

    private object LazyInitRecorder {
        @Volatile var initialized: Boolean = false
    }

    private class LazyInitProbe {
        companion object {
            init {
                LazyInitRecorder.initialized = true
            }
        }
    }

    @Test
    fun findsExactAndPrefixMethodsIncludingRomTailExtensions() {
        val cls = RomExtendedTarget::class.java
        val target = RomExtendedTarget()

        // 精确参数匹配（含返回类型过滤）
        val exact =
            ReflectMatcher.findMethod(
                cls,
                ReflectMatcher.MethodQuery(
                    name = "launchTask",
                    returnType = Int::class.javaPrimitiveType,
                    exactParamTypes = listOf(String::class.java, Int::class.javaPrimitiveType),
                ),
            )
        assertNotNull(exact)
        assertEquals(2, exact!!.parameterCount)
        assertEquals(cls, exact.declaringClass)
        assertEquals(107, exact.invoke(target, "demo", 7))

        // 返回类型不匹配应被排除
        val wrongReturn =
            ReflectMatcher.findMethod(
                cls,
                ReflectMatcher.MethodQuery(
                    name = "launchTask",
                    returnType = Boolean::class.javaPrimitiveType,
                    exactParamTypes = listOf(String::class.java, Int::class.javaPrimitiveType),
                ),
            )
        assertNull(wrongReturn)

        // 前缀匹配应同时命中 2 参与 ROM 扩展 4 参重载，且去重父类同签名方法、按参数数量升序排列
        val prefixed =
            ReflectMatcher.findMethods(
                cls,
                ReflectMatcher.MethodQuery(
                    name = "launchTask",
                    paramTypePrefix = listOf(String::class.java, Int::class.javaPrimitiveType),
                ),
            )
        assertEquals(listOf(2, 4), prefixed.map { it.parameterCount })
        assertEquals(cls, prefixed[0].declaringClass)
        assertEquals(12, prefixed[1].invoke(target, "demo", 5, true, 7))

        // 结合 minParams / maxParams 与通配符 null 参数位
        val romOnly =
            ReflectMatcher.findMethod(
                cls,
                ReflectMatcher.MethodQuery(
                    name = "launchTask",
                    paramTypePrefix = listOf(null, Int::class.javaPrimitiveType),
                    minParams = 3,
                    maxParams = 5,
                    predicate = { it.parameterTypes[2] == Boolean::class.javaPrimitiveType },
                ),
            )
        assertNotNull(romOnly)
        assertEquals(4, romOnly!!.parameterCount)

        // 多候选名应按 names 声明顺序优先，再按参数数量排序
        val multiNames =
            ReflectMatcher.findMethods(
                cls,
                ReflectMatcher.MethodQuery(
                    names = linkedSetOf("moveRootTaskToDisplay", "legacyMove"),
                    returnType = Boolean::class.javaPrimitiveType,
                    paramTypePrefix =
                        listOf(Int::class.javaPrimitiveType, Int::class.javaPrimitiveType),
                ),
            )
        assertEquals(listOf("moveRootTaskToDisplay", "legacyMove"), multiNames.map { it.name })
        assertEquals(listOf(3, 2), multiNames.map { it.parameterCount })
    }

    @Test
    fun findsPrivateSuperclassAndMultiLevelInterfaceMethods() {
        val cls = RomExtendedTarget::class.java
        val target = RomExtendedTarget()

        // 父类 private 方法（自动 setAccessible）
        val hidden =
            ReflectMatcher.findMethod(
                cls,
                ReflectMatcher.MethodQuery(
                    name = "hiddenBaseAction",
                    returnType = String::class.java,
                    exactParamTypes = listOf(Int::class.javaPrimitiveType),
                ),
            )
        assertNotNull(hidden)
        assertEquals("base-42", hidden!!.invoke(target, 42))

        // 仅检查接口层级本身（纯接口类上的继承方法与菱形去重）
        val grandFromLeft =
            ReflectMatcher.findMethod(
                LeftInterface::class.java,
                ReflectMatcher.MethodQuery(
                    name = "fromGrandInterface",
                    returnType = Int::class.javaPrimitiveType,
                    exactParamTypes = listOf(Boolean::class.javaPrimitiveType),
                ),
            )
        assertNotNull(grandFromLeft)
        assertEquals(GrandInterface::class.java, grandFromLeft!!.declaringClass)
        assertEquals(1, grandFromLeft.invoke(target, true))

        val diamondMethods =
            ReflectMatcher.findMethods(
                cls,
                ReflectMatcher.MethodQuery(
                    name = "sharedDiamond",
                    exactParamTypes = listOf(Int::class.javaPrimitiveType),
                ),
            )
        assertEquals("菱形接口继承同一签名应去重为 1 条", 1, diamondMethods.size)
        assertEquals("diamond-9", diamondMethods[0].invoke(target, 9))

        // 可赋值参数匹配：期望 CharSequence 可命中声明为 String 或 CharSequence 的方法
        val assignableMatches =
            ReflectMatcher.findMethods(
                cls,
                ReflectMatcher.MethodQuery(
                    names = linkedSetOf("acceptString", "acceptCharSequence"),
                    exactParamTypes = listOf(CharSequence::class.java),
                ),
            )
        assertEquals(
            listOf("acceptString", "acceptCharSequence"),
            assignableMatches.map { it.name },
        )

        // 反向不可赋值：期望 String 只能命中 String，不能命中宽泛 CharSequence
        val strictStringMatches =
            ReflectMatcher.findMethods(
                cls,
                ReflectMatcher.MethodQuery(
                    names = linkedSetOf("acceptString", "acceptCharSequence"),
                    exactParamTypes = listOf(String::class.java),
                ),
            )
        assertEquals(listOf("acceptString"), strictStringMatches.map { it.name })
    }

    @Test
    fun findsFieldsByPreferredNamesInheritanceChainAndUniqueTypeFallback() {
        val cls = RomExtendedTarget::class.java
        val target = RomExtendedTarget()

        // 按 preferredNames 顺序选择，跳过不存在的候选名
        val preferred =
            ReflectMatcher.findField(
                cls,
                ReflectMatcher.FieldQuery(
                    preferredNames = listOf("nonExistent", "preferredPrimary", "secretTag"),
                    fieldType = String::class.java,
                ),
            )
        assertNotNull(preferred)
        assertEquals("preferredPrimary", preferred!!.name)
        assertEquals("primary-val", preferred.get(target))

        // 子类遮蔽父类同名字段时优先命中子类
        val shadowed =
            ReflectMatcher.findField(
                cls,
                ReflectMatcher.FieldQuery(
                    preferredNames = listOf("shadowedName"),
                    fieldType = Int::class.javaPrimitiveType,
                ),
            )
        assertNotNull(shadowed)
        assertEquals(99, shadowed!!.getInt(target))

        // 沿继承链查找父类 private 字段
        val inherited =
            ReflectMatcher.findField(
                cls,
                ReflectMatcher.FieldQuery(
                    preferredNames = listOf("secretTag"),
                    fieldType = String::class.java,
                ),
            )
        assertNotNull(inherited)
        assertEquals("base-secret", inherited!!.get(target))

        // assignable = true vs false
        val assignableList =
            ReflectMatcher.findField(
                cls,
                ReflectMatcher.FieldQuery(
                    preferredNames = listOf("listHolder"),
                    fieldType = List::class.java,
                    assignable = true,
                ),
            )
        assertNotNull(assignableList)
        val exactList =
            ReflectMatcher.findField(
                cls,
                ReflectMatcher.FieldQuery(
                    preferredNames = listOf("listHolder"),
                    fieldType = List::class.java,
                    assignable = false,
                ),
            )
        assertNull(exactList)

        // 首选名未命中且关闭回退时返回 null
        val noFallback =
            ReflectMatcher.findField(
                cls,
                ReflectMatcher.FieldQuery(
                    preferredNames = listOf("renamedField"),
                    fieldType = UniqueToken::class.java,
                    allowTypeOnlyFallback = false,
                ),
            )
        assertNull(noFallback)

        // 开启唯一类型回退：同类型恰好 1 个字段（位于父类）时命中
        val uniqueFallback =
            ReflectMatcher.findField(
                cls,
                ReflectMatcher.FieldQuery(
                    preferredNames = listOf("renamedField"),
                    fieldType = UniqueToken::class.java,
                    allowTypeOnlyFallback = true,
                ),
            )
        assertNotNull(uniqueFallback)
        assertEquals("uniqueMarker", uniqueFallback!!.name)
        assertEquals("from-base", (uniqueFallback.get(target) as UniqueToken).label)

        // 开启唯一类型回退但存在多个同类型字段（firstLong / secondLong）时必须返回 null 防误绑
        val ambiguousFallback =
            ReflectMatcher.findField(
                cls,
                ReflectMatcher.FieldQuery(
                    preferredNames = listOf("missingLong"),
                    fieldType = Long::class.javaPrimitiveType,
                    allowTypeOnlyFallback = true,
                ),
            )
        assertNull(ambiguousFallback)
    }

    @Test
    fun loadClassOrNullHandlesPresentMissingAndNoInitWithLoader() {
        val loader = ReflectMatcherTest::class.java.classLoader
        assertSame(String::class.java, ReflectMatcher.loadClassOrNull("java.lang.String"))
        assertSame(
            ReflectMatcherTest::class.java,
            ReflectMatcher.loadClassOrNull(ReflectMatcherTest::class.java.name, loader),
        )
        assertNull(ReflectMatcher.loadClassOrNull("com.dzshzx.zeta.DoesNotExistAtAll"))
        assertNull(ReflectMatcher.loadClassOrNull("com.dzshzx.zeta.DoesNotExistAtAll", loader))

        // 指定 loader 时使用 initialize = false，不触发类静态初始化块
        val probeCls = ReflectMatcher.loadClassOrNull(LazyInitProbe::class.java.name, loader)
        assertNotNull(probeCls)
        assertFalse("loadClassOrNull 指定 loader 时不应触发 <clinit>", LazyInitRecorder.initialized)
    }

    @Test
    fun structuralMatcherThinDelegationMatchesReflectMatcherEquivalently() {
        val cls = RomExtendedTarget::class.java
        val loader = cls.classLoader

        assertEquals(
            ReflectMatcher.loadClassOrNull(cls.name, loader),
            StructuralMatcher.loadClassOrNull(cls.name, loader),
        )
        assertEquals(
            ReflectMatcher.loadClassOrNull("com.example.Missing", loader),
            StructuralMatcher.loadClassOrNull("com.example.Missing", loader),
        )

        val names = linkedSetOf("moveRootTaskToDisplay", "legacyMove")
        val prefix = listOf(Int::class.javaPrimitiveType, Int::class.javaPrimitiveType)
        val rMethods =
            ReflectMatcher.findMethods(
                cls,
                ReflectMatcher.MethodQuery(
                    names = names,
                    returnType = Boolean::class.javaPrimitiveType,
                    paramTypePrefix = prefix,
                ),
            )
        val sMethods =
            StructuralMatcher.findMethods(
                cls,
                StructuralMatcher.MethodQuery(
                    names = names,
                    returnType = Boolean::class.javaPrimitiveType,
                    paramTypePrefix = prefix,
                ),
            )
        assertEquals(rMethods, sMethods)

        val rMethod =
            ReflectMatcher.findMethod(
                cls,
                ReflectMatcher.MethodQuery(
                    name = "launchTask",
                    exactParamTypes = listOf(String::class.java, Int::class.javaPrimitiveType),
                ),
            )
        val sMethod =
            StructuralMatcher.findMethod(
                cls,
                StructuralMatcher.MethodQuery(
                    name = "launchTask",
                    exactParamTypes = listOf(String::class.java, Int::class.javaPrimitiveType),
                ),
            )
        assertEquals(rMethod, sMethod)

        val rField =
            ReflectMatcher.findField(
                cls,
                ReflectMatcher.FieldQuery(
                    preferredNames = listOf("unknownName"),
                    fieldType = UniqueToken::class.java,
                    allowTypeOnlyFallback = true,
                ),
            )
        val sField =
            StructuralMatcher.findField(
                cls,
                StructuralMatcher.FieldQuery(
                    preferredNames = listOf("unknownName"),
                    fieldType = UniqueToken::class.java,
                    allowTypeOnlyFallback = true,
                ),
            )
        assertEquals(rField, sField)
    }
}
