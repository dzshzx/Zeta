package com.dzshzx.zeta

import java.io.File
import java.lang.reflect.Modifier
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

/**
 * 双向守卫 [RobolectricTests] 分类标注：
 * 1. 依赖 [RobolectricTestRunner]（含继承自 [com.dzshzx.zeta.ui.ComposeUiTest]）的具体测试类必须带
 *    `@Category(RobolectricTests::class)`，防止滑入快速合入前检查；
 * 2. 纯 JVM 测试类以及任何测试方法均不得误标 `RobolectricTests`，防止被快速检查错误排除。
 */
class RobolectricCategoryTest {
    @Test
    fun robolectricCategoryMatchesTestRunnerBidirectionally() {
        val location =
            checkNotNull(
                RobolectricCategoryTest::class.java.protectionDomain.codeSource?.location,
            ) {
                "无法定位单元测试编译输出目录"
            }
        val testClassesDir = File(location.toURI())
        assertTrue("单元测试输出目录不存在：$testClassesDir", testClassesDir.isDirectory)

        val loader = RobolectricCategoryTest::class.java.classLoader
        val violations = mutableListOf<String>()
        var concreteCount = 0
        var robolectricCount = 0

        for (className in collectClassNames(testClassesDir)) {
            val cls = Class.forName(className, false, loader)
            if (!isTopLevelConcreteClass(cls)) continue
            concreteCount++
            val usesRobolectric = hasRobolectricRunner(cls)
            if (usesRobolectric) robolectricCount++
            checkClassCategory(cls, usesRobolectric, violations)
            checkMethodCategories(cls, violations)
        }

        assertTrue("未扫描到单元测试类：$testClassesDir", concreteCount > 0)
        assertTrue("未扫描到 Robolectric 测试类：$testClassesDir", robolectricCount > 0)
        if (violations.isNotEmpty()) {
            fail("RobolectricTests 分类标注不一致：\n" + violations.joinToString("\n"))
        }
    }

    private fun collectClassNames(root: File): List<String> =
        root
            .walkTopDown()
            .filter { it.isFile && it.extension == "class" }
            .map { file ->
                file.relativeTo(root).path.removeSuffix(".class").replace(File.separatorChar, '.')
            }
            .sorted()
            .toList()

    private fun isTopLevelConcreteClass(cls: Class<*>): Boolean =
        !cls.isInterface &&
            !Modifier.isAbstract(cls.modifiers) &&
            !cls.isSynthetic &&
            !cls.isAnonymousClass &&
            !cls.isLocalClass &&
            !cls.isMemberClass

    private fun hasRobolectricRunner(cls: Class<*>): Boolean {
        var current: Class<*>? = cls
        while (current != null) {
            val runWith = current.getDeclaredAnnotation(RunWith::class.java)
            if (runWith?.value?.java == RobolectricTestRunner::class.java) {
                return true
            }
            current = current.superclass
        }
        return false
    }

    private fun containsRobolectricCategory(category: Category?): Boolean =
        category?.value?.any { it.java == RobolectricTests::class.java } == true

    private fun checkClassCategory(
        cls: Class<*>,
        usesRobolectric: Boolean,
        violations: MutableList<String>,
    ) {
        val marked = containsRobolectricCategory(cls.getAnnotation(Category::class.java))
        if (usesRobolectric && !marked) {
            violations.add("漏标 @Category(RobolectricTests::class)：${cls.name}")
        } else if (!usesRobolectric && marked) {
            violations.add("纯 JVM 测试类误标 @Category(RobolectricTests::class)：${cls.name}")
        }
    }

    private fun checkMethodCategories(cls: Class<*>, violations: MutableList<String>) {
        for (method in cls.declaredMethods) {
            if (containsRobolectricCategory(method.getAnnotation(Category::class.java))) {
                violations.add(
                    "方法级不得标注 @Category(RobolectricTests::class)：${cls.name}.${method.name}",
                )
            }
        }
    }
}
