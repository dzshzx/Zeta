package com.dzshzx.zeta.phone

import android.app.AppOpsManager
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Bundle
import android.os.IBinder
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class PrivilegedActionsSignatureTest {
    @Suppress("unused")
    private class Standard12ParamAtm(
        private val returnCode: Int = 0,
        private val toThrow: Throwable? = null,
    ) {
        var capturedCallingPackage: String? = null
        var capturedIntent: Intent? = null
        var capturedOptions: Bundle? = null
        var capturedUserId: Int = -1
        var callCount: Int = 0

        fun startActivityAsUser(
            caller: Any?,
            callingPackage: String?,
            callingFeatureId: String?,
            intent: Intent?,
            resolvedType: String?,
            resultTo: IBinder?,
            resultWho: String?,
            requestCode: Int,
            startFlags: Int,
            profilerInfo: Any?,
            bOptions: Bundle?,
            userId: Int,
        ): Int {
            callCount++
            capturedCallingPackage = callingPackage
            capturedIntent = intent
            capturedOptions = bOptions
            capturedUserId = userId
            toThrow?.let { throw it }
            return returnCode
        }
    }

    @Suppress("unused")
    private class RomExtended15ParamAtm(private val returnCode: Int = 0) {
        var capturedCallingPackage: String? = null
        var capturedUserId: Int = -1
        var capturedTailBool: Boolean = true
        var capturedTailInt: Int = 99
        var capturedTailString: String? = "non-null"

        fun startActivityAsUser(
            caller: Any?,
            callingPackage: String?,
            callingFeatureId: String?,
            intent: Intent?,
            resolvedType: String?,
            resultTo: IBinder?,
            resultWho: String?,
            requestCode: Int,
            startFlags: Int,
            profilerInfo: Any?,
            bOptions: Bundle?,
            userId: Int,
            miuiExtraFlag: Boolean,
            hyperOsMode: Int,
            romTag: String?,
        ): Int {
            capturedCallingPackage = callingPackage
            capturedUserId = userId
            capturedTailBool = miuiExtraFlag
            capturedTailInt = hyperOsMode
            capturedTailString = romTag
            return returnCode
        }
    }

    @Suppress("unused")
    private class FakeComponent(private val pkg: String, private val cls: String) {
        fun flattenToString(): String = "$pkg/$cls"

        fun getPackageName(): String = pkg
    }

    @Suppress("unused")
    private class FakeRootTaskInfoStandard(
        val taskId: Int,
        val displayId: Int,
        val visible: Boolean,
        val topActivity: Any?,
        val baseActivity: Any?,
        val childTaskNames: Array<String>?,
    )

    @Suppress("unused")
    private class FakeRootTaskInfoLegacyNames(
        val id: Int,
        val displayId: Int,
        val isVisible: Boolean,
        val topActivity: Any?,
        val baseActivity: Any?,
        val childTaskNames: Array<String>?,
    )

    @Suppress("unused")
    private class FakeAtmTasks(private val infos: List<Any?>) {
        fun getAllRootTaskInfos(): List<Any?> = infos
    }

    @Suppress("unused")
    private class FakeOpEntryMethod(private val opCode: Int, private val mode: Int) {
        fun getOp(): Int = opCode

        fun getMode(): Int = mode
    }

    @Suppress("unused")
    private class FakeOpEntryField(private val mOp: Int, private val mode: Int) {
        fun getMode(): Int = mode
    }

    @Suppress("unused")
    private class FakePackageOps(private val ops: List<Any>) {
        fun getOps(): List<Any> = ops
    }

    @Suppress("unused")
    private class FakePmLongUid(private val uidMap: Map<Pair<String, Int>, Int>) {
        var lastFlags: Long = -1L

        fun getPackageUid(packageName: String, flags: Long, userId: Int): Int {
            lastFlags = flags
            return uidMap[packageName to userId] ?: -1
        }
    }

    @Suppress("unused")
    private class FakePmIntUid(private val uidMap: Map<Pair<String, Int>, Int>) {
        var lastFlags: Int = -1

        fun getPackageUid(packageName: String, flags: Int, userId: Int): Int {
            lastFlags = flags
            return uidMap[packageName to userId] ?: -1
        }
    }

    @Suppress("unused")
    private class FakeAppOpsService(
        private val uidOpsResult: List<Any>? = null,
        private val pkgOpsResult: List<Any>? = null,
        private val setModeError: Throwable? = null,
    ) {
        var lastSetOp: Int = -1
        var lastSetUid: Int = -1
        var lastSetPkg: String? = null
        var lastSetMode: Int = -1

        fun getUidOps(uid: Int, ops: IntArray?): List<Any>? = uidOpsResult

        fun getOpsForPackage(uid: Int, packageName: String, ops: IntArray?): List<Any>? =
            pkgOpsResult

        fun setMode(code: Int, uid: Int, packageName: String, mode: Int) {
            setModeError?.let { throw it }
            lastSetOp = code
            lastSetUid = uid
            lastSetPkg = packageName
            lastSetMode = mode
        }
    }

    @Suppress("unused") private class FakeActivityInfo(val packageName: String?, val name: String?)

    @Suppress("unused") private class FakeResolveInfo(val activityInfo: FakeActivityInfo?)

    @Suppress("unused")
    private class FakePmLongResolve(private val result: Any?) {
        var capturedFlags: Long = -1L
        var capturedUserId: Int = -1

        fun resolveIntent(intent: Intent?, resolvedType: String?, flags: Long, userId: Int): Any? {
            capturedFlags = flags
            capturedUserId = userId
            return result
        }
    }

    @Suppress("unused")
    private class FakePmIntResolve(private val result: Any?) {
        var capturedFlags: Int = -1
        var capturedUserId: Int = -1

        fun resolveIntent(intent: Intent?, resolvedType: String?, flags: Int, userId: Int): Any? {
            capturedFlags = flags
            capturedUserId = userId
            return result
        }
    }

    @Suppress("unused")
    private class FakeStatusBarModern {
        val calls = ArrayList<String>()

        fun collapsePanels() {
            calls += "collapse"
        }

        fun expandNotificationsPanel() {
            calls += "expand_notifications"
        }

        fun expandSettingsPanel(subPanel: String?) {
            calls += "expand_settings_1arg:$subPanel"
        }
    }

    @Suppress("unused")
    private class FakeStatusBarLegacy {
        val calls = ArrayList<String>()

        fun expandSettingsPanel() {
            calls += "expand_settings_0arg"
        }
    }

    @Suppress("unused") private class FakeDisplayInfo(val logicalWidth: Int, val logicalHeight: Int)

    @Suppress("unused")
    private class FakeDisplayManagerGlobal(private val map: Map<Int, Any?>) {
        var lastDisplayId: Int = -1

        fun getDisplayInfo(displayId: Int): Any? {
            lastDisplayId = displayId
            return map[displayId]
        }
    }

    @Test
    fun startActivityAsUserUsesDynamicCallingPackageUserIdAndToleratesRomTailParams() {
        val intent = Intent()
        val bundle = Bundle()

        // 1. uid=1000 -> callingPackage="android"，第 12 参 userId=10
        val atmSystem = Standard12ParamAtm(returnCode = 0)
        var builderArgs: Triple<Int, Boolean, String>? = null
        val rc1 =
            PrivilegedActions.startActivityViaAtm(
                atm = atmSystem,
                uid = PrivilegedActions.SYSTEM_UID,
                intent = intent,
                displayId = 5,
                userId = 10,
                noAnim = true,
                optionsBuilder = { d, noAnim, pkg ->
                    builderArgs = Triple(d, noAnim, pkg)
                    bundle
                },
            )
        assertEquals(0, rc1)
        assertEquals(PrivilegedActions.SYSTEM_PACKAGE, atmSystem.capturedCallingPackage)
        assertEquals(10, atmSystem.capturedUserId)
        assertSame(intent, atmSystem.capturedIntent)
        assertSame(bundle, atmSystem.capturedOptions)
        assertEquals(Triple(5, true, "android"), builderArgs)

        // 2. uid=2000 -> callingPackage="com.android.shell"，第 12 参 userId=0
        val atmShell = Standard12ParamAtm(returnCode = 2)
        val rc2 =
            PrivilegedActions.startActivityViaAtm(
                atm = atmShell,
                uid = PrivilegedActions.SHELL_UID,
                intent = intent,
                displayId = 0,
                userId = 0,
                noAnim = false,
                optionsBuilder = { _, _, _ -> null },
            )
        assertEquals(2, rc2)
        assertEquals(PrivilegedActions.SHELL_PACKAGE, atmShell.capturedCallingPackage)
        assertEquals(0, atmShell.capturedUserId)
        assertNull(atmShell.capturedOptions)

        // 3. ROM 尾部扩展参数（15 参含基础类型 boolean/int）不触发拆箱异常且前 12 参精准传值
        val atmRom = RomExtended15ParamAtm(returnCode = 0)
        val rc3 =
            PrivilegedActions.startActivityViaAtm(
                atm = atmRom,
                uid = PrivilegedActions.SHELL_UID,
                intent = intent,
                displayId = 3,
                userId = 999,
                noAnim = true,
                optionsBuilder = { _, _, _ -> bundle },
            )
        assertEquals(0, rc3)
        assertEquals("com.android.shell", atmRom.capturedCallingPackage)
        assertEquals(999, atmRom.capturedUserId)
        assertFalse("尾部 boolean 扩展参应自动填 false", atmRom.capturedTailBool)
        assertEquals("尾部 int 扩展参应自动填 0", 0, atmRom.capturedTailInt)
        assertNull("尾部引用扩展参应自动填 null", atmRom.capturedTailString)

        // 4. 负返回码抛 ERR_RUNTIME
        val atmNeg = Standard12ParamAtm(returnCode = -96)
        val negErr = assertActionException {
            PrivilegedActions.startActivityViaAtm(
                atm = atmNeg,
                uid = PrivilegedActions.SYSTEM_UID,
                intent = intent,
                displayId = 0,
                userId = 0,
                noAnim = false,
                optionsBuilder = { _, _, _ -> null },
            )
        }
        assertEquals(PrivilegedActions.ERR_RUNTIME, negErr.code)

        // 5. SecurityException 映射 ERR_PERM
        val atmPerm =
            Standard12ParamAtm(
                toThrow = SecurityException("START_ACTIVITIES_FROM_BACKGROUND denied"),
            )
        val permErr = assertActionException {
            PrivilegedActions.startActivityViaAtm(
                atm = atmPerm,
                uid = PrivilegedActions.SHELL_UID,
                intent = intent,
                displayId = 0,
                userId = 0,
                noAnim = false,
                optionsBuilder = { _, _, _ -> null },
            )
        }
        assertEquals(PrivilegedActions.ERR_PERM, permErr.code)
    }

    @Test
    fun listTasksViaAtmAndTsvCodecRoundTripFaithfully() {
        val fakeAtm =
            FakeAtmTasks(
                listOf(
                    FakeRootTaskInfoStandard(
                        taskId = 101,
                        displayId = 0,
                        visible = true,
                        topActivity = FakeComponent("com.example.alpha", "com.example.alpha.Main"),
                        baseActivity = null,
                        childTaskNames = null,
                    ),
                    FakeRootTaskInfoLegacyNames(
                        id = 202,
                        displayId = 8,
                        isVisible = true,
                        topActivity = null,
                        baseActivity = FakeComponent("com.example.base", "com.example.base.Root"),
                        childTaskNames =
                            arrayOf(
                                "com.example.bottom/.Bottom",
                                "com.example.top/.Top",
                            ),
                    ),
                    FakeRootTaskInfoStandard(
                        taskId = 203,
                        displayId = 8,
                        visible = true,
                        topActivity = null,
                        baseActivity = null,
                        childTaskNames = arrayOf("com.example.bottom/.Bottom", "unknown"),
                    ),
                    FakeRootTaskInfoStandard(
                        taskId = 204,
                        displayId = 0,
                        visible = true,
                        topActivity = null,
                        baseActivity = null,
                        childTaskNames = arrayOf("unknown"),
                    ),
                    FakeRootTaskInfoStandard(
                        taskId = 303,
                        displayId = 0,
                        visible = false,
                        topActivity = null,
                        baseActivity =
                            FakeComponent("com.example.onlybase", "com.example.onlybase.Entry"),
                        childTaskNames = emptyArray(),
                    ),
                    FakeRootTaskInfoStandard(
                        taskId = 404,
                        displayId = -1,
                        visible = true,
                        topActivity = null,
                        baseActivity = null,
                        childTaskNames = null,
                    ),
                    null,
                ),
            )

        val tasks = PrivilegedActions.listTasksViaAtm(fakeAtm)
        assertEquals(6, tasks.size)

        assertTaskEquals(
            RootTask(101, 0, "com.example.alpha", true, "com.example.alpha/com.example.alpha.Main"),
            tasks[0],
        )
        // AOSP childTaskNames 按从底到顶填充，必须命中末尾栈顶 com.example.top
        assertTaskEquals(
            RootTask(202, 8, "com.example.top", true, "com.example.top/.Top"),
            tasks[1],
        )
        // 末尾为 "unknown" 空壳哨兵时继续向栈底回退命中有效组件
        assertTaskEquals(
            RootTask(203, 8, "com.example.bottom", true, "com.example.bottom/.Bottom"),
            tasks[2],
        )
        // 仅含 "unknown" 且无 topActivity/baseActivity 时绝不误认为包名，且 visible 必须为 false
        assertTaskEquals(
            RootTask(204, 0, null, false, null),
            tasks[3],
        )
        assertTaskEquals(
            RootTask(303, 0, "com.example.onlybase", false, null),
            tasks[4],
        )
        assertTaskEquals(
            RootTask(404, -1, null, false, null),
            tasks[5],
        )

        // encodeTasksTsv / decodeTasksTsv 往返一致
        val encoded = PrivilegedActions.encodeTasksTsv(tasks)
        assertTrue(encoded.isNotEmpty())
        val decoded = PrivilegedActions.decodeTasksTsv(encoded)
        assertEquals(tasks.size, decoded.size)
        for (i in tasks.indices) {
            assertTaskEquals(tasks[i], decoded[i])
        }

        // 空列表往返一致
        assertEquals("", PrivilegedActions.encodeTasksTsv(emptyList()))
        assertTrue(PrivilegedActions.decodeTasksTsv("").isEmpty())
    }

    @Test
    fun appOpsGetAndSetHandleNoUidNullDefaultFallbackAndExistingModes() {
        val pmLong = FakePmLongUid(mapOf(("com.example.music" to 0) to 10_234))

        // 1. 未安装应用 getPackageUid < 0 抛 ERR_NO_UID
        val noUidGet = assertActionException {
            PrivilegedActions.getAppOpsViaService(
                pm = pmLong,
                appOps = FakeAppOpsService(),
                packageName = "com.example.missing",
                userId = 0,
                opCode = PrivilegedActions.OP_TAKE_AUDIO_FOCUS,
                defaultModeResolver = { AppOpsManager.MODE_FOREGROUND },
            )
        }
        assertEquals(PrivilegedActions.ERR_NO_UID, noUidGet.code)

        val noUidSet = assertActionException {
            PrivilegedActions.setAppOpsViaService(
                pm = pmLong,
                appOps = FakeAppOpsService(),
                packageName = "com.example.missing",
                userId = 0,
                opCode = PrivilegedActions.OP_TAKE_AUDIO_FOCUS,
                modeName = "ignore",
            )
        }
        assertEquals(PrivilegedActions.ERR_NO_UID, noUidSet.code)

        // 2. 新装应用 getOpsForPackage / getUidOps 返回 null 时，自动经 defaultModeResolver 补齐 defaultMode
        val freshResult =
            PrivilegedActions.getAppOpsViaService(
                pm = pmLong,
                appOps = FakeAppOpsService(uidOpsResult = null, pkgOpsResult = null),
                packageName = "com.example.music",
                userId = 0,
                opCode = PrivilegedActions.OP_TAKE_AUDIO_FOCUS,
                defaultModeResolver = { op ->
                    assertEquals(PrivilegedActions.OP_TAKE_AUDIO_FOCUS, op)
                    AppOpsManager.MODE_FOREGROUND
                },
            )
        assertEquals(
            PrivilegedActions.AppOpsModesResult(
                packageMode = null,
                uidMode = null,
                defaultMode = "foreground",
            ),
            freshResult,
        )

        // 3. 同时存在 uidMode（走 mOp 字段回退）与 packageMode（走 getOp 方法且混入无关 op 过滤）
        val appOpsWithModes =
            FakeAppOpsService(
                uidOpsResult =
                    listOf(
                        FakePackageOps(
                            listOf(
                                FakeOpEntryField(mOp = 99, mode = AppOpsManager.MODE_ALLOWED),
                                FakeOpEntryField(
                                    mOp = PrivilegedActions.OP_TAKE_AUDIO_FOCUS,
                                    mode = AppOpsManager.MODE_IGNORED,
                                ),
                            ),
                        ),
                    ),
                pkgOpsResult =
                    listOf(
                        FakePackageOps(
                            listOf(
                                FakeOpEntryMethod(opCode = 12, mode = AppOpsManager.MODE_ERRORED),
                                FakeOpEntryMethod(
                                    opCode = PrivilegedActions.OP_TAKE_AUDIO_FOCUS,
                                    mode = AppOpsManager.MODE_ALLOWED,
                                ),
                            ),
                        ),
                    ),
            )
        val parsed =
            PrivilegedActions.getAppOpsViaService(
                pm = pmLong,
                appOps = appOpsWithModes,
                packageName = "com.example.music",
                userId = 0,
                opCode = PrivilegedActions.OP_TAKE_AUDIO_FOCUS,
                defaultModeResolver = { AppOpsManager.MODE_DEFAULT },
            )
        assertEquals(
            PrivilegedActions.AppOpsModesResult(
                packageMode = "allow",
                uidMode = "ignore",
                defaultMode = "default",
            ),
            parsed,
        )

        // 4. setAppOpsViaService（兼容 int flags 版 getPackageUid）精确写 mode 与异常映射
        val pmInt = FakePmIntUid(mapOf(("com.example.music" to 10) to 1_010_234))
        val setTarget = FakeAppOpsService()
        PrivilegedActions.setAppOpsViaService(
            pm = pmInt,
            appOps = setTarget,
            packageName = "com.example.music",
            userId = 10,
            opCode = PrivilegedActions.OP_TAKE_AUDIO_FOCUS,
            modeName = "ignore",
        )
        assertEquals(0, pmInt.lastFlags)
        assertEquals(PrivilegedActions.OP_TAKE_AUDIO_FOCUS, setTarget.lastSetOp)
        assertEquals(1_010_234, setTarget.lastSetUid)
        assertEquals("com.example.music", setTarget.lastSetPkg)
        assertEquals(AppOpsManager.MODE_IGNORED, setTarget.lastSetMode)

        val badModeErr = assertActionException {
            PrivilegedActions.setAppOpsViaService(
                pm = pmInt,
                appOps = setTarget,
                packageName = "com.example.music",
                userId = 10,
                opCode = PrivilegedActions.OP_TAKE_AUDIO_FOCUS,
                modeName = "bogus_mode",
            )
        }
        assertEquals(PrivilegedActions.ERR_BAD_ARGS, badModeErr.code)

        val permErr = assertActionException {
            PrivilegedActions.setAppOpsViaService(
                pm = pmInt,
                appOps =
                    FakeAppOpsService(setModeError = SecurityException("UPDATE_APP_OPS_STATS")),
                packageName = "com.example.music",
                userId = 10,
                opCode = PrivilegedActions.OP_TAKE_AUDIO_FOCUS,
                modeName = "allow",
            )
        }
        assertEquals(PrivilegedActions.ERR_PERM, permErr.code)
    }

    @Test
    fun resolveActivityViaPmSupportsLongAndIntFlagsOverloads() {
        val intent = Intent()

        // 1. long flags 重载（Android 13+）
        val pmLong =
            FakePmLongResolve(
                FakeResolveInfo(FakeActivityInfo("com.example.shop", "com.example.shop.Home")),
            )
        val resolvedLong = PrivilegedActions.resolveActivityViaPm(pmLong, intent, userId = 10)
        assertEquals("com.example.shop/com.example.shop.Home", resolvedLong)
        assertEquals(PackageManager.MATCH_DEFAULT_ONLY.toLong(), pmLong.capturedFlags)
        assertEquals(10, pmLong.capturedUserId)

        // 2. int flags 重载回退
        val pmInt =
            FakePmIntResolve(
                FakeResolveInfo(FakeActivityInfo("com.example.legacy", "com.example.legacy.Main")),
            )
        val resolvedInt = PrivilegedActions.resolveActivityViaPm(pmInt, intent, userId = 0)
        assertEquals("com.example.legacy/com.example.legacy.Main", resolvedInt)
        assertEquals(PackageManager.MATCH_DEFAULT_ONLY, pmInt.capturedFlags)
        assertEquals(0, pmInt.capturedUserId)

        // 3. 未命中或 activityInfo 为空返回 null
        assertNull(PrivilegedActions.resolveActivityViaPm(FakePmLongResolve(null), intent, 0))
        assertNull(
            PrivilegedActions.resolveActivityViaPm(
                FakePmIntResolve(FakeResolveInfo(activityInfo = null)),
                intent,
                0,
            ),
        )
    }

    @Test
    fun statusBarViaServiceDispatchesAllActionsAndFallsBackForZeroArgSettings() {
        val modern = FakeStatusBarModern()
        PrivilegedActions.statusBarViaService(modern, "collapse")
        PrivilegedActions.statusBarViaService(modern, "expand_notifications")
        PrivilegedActions.statusBarViaService(modern, "expand_settings")
        assertEquals(
            listOf("collapse", "expand_notifications", "expand_settings_1arg:null"),
            modern.calls,
        )

        val legacy = FakeStatusBarLegacy()
        PrivilegedActions.statusBarViaService(legacy, "expand_settings")
        assertEquals(listOf("expand_settings_0arg"), legacy.calls)

        val badAction = assertActionException {
            PrivilegedActions.statusBarViaService(modern, "unsupported_action")
        }
        assertEquals(PrivilegedActions.ERR_BAD_ARGS, badAction.code)
    }

    @Test
    fun displaySizeViaGlobalReadsLogicalDimensionsAndRejectsInvalidDisplays() {
        val global =
            FakeDisplayManagerGlobal(
                mapOf(
                    0 to FakeDisplayInfo(1200, 2670),
                    2 to FakeDisplayInfo(0, 1920),
                    3 to null,
                ),
            )

        assertEquals(1200 to 2670, PrivilegedActions.displaySizeViaGlobal(global, 0))
        assertEquals(0, global.lastDisplayId)

        assertNull("零宽度显示信息应返回 null", PrivilegedActions.displaySizeViaGlobal(global, 2))
        assertNull("不存在的 displayId 应返回 null", PrivilegedActions.displaySizeViaGlobal(global, 3))
        assertNull(PrivilegedActions.displaySizeViaGlobal(global, 99))

        val missingErr = assertActionException {
            PrivilegedActions.displaySizeViaGlobal(Any(), 0)
        }
        assertEquals(PrivilegedActions.ERR_NO_SERVICE, missingErr.code)
    }

    private fun assertTaskEquals(expected: RootTask, actual: RootTask) {
        assertEquals("task.id", expected.id, actual.id)
        assertEquals("task.displayId", expected.displayId, actual.displayId)
        assertEquals("task.packageName", expected.packageName, actual.packageName)
        assertEquals("task.visible", expected.visible, actual.visible)
        assertEquals("task.topActivity", expected.topActivity, actual.topActivity)
    }

    private fun assertActionException(block: () -> Unit): PrivilegedActions.ActionException {
        try {
            block()
        } catch (e: PrivilegedActions.ActionException) {
            assertNotNull(e.message)
            return e
        }
        fail("预期抛出 PrivilegedActions.ActionException")
        throw AssertionError("unreachable")
    }
}
