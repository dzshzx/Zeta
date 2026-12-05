package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 纯 JVM 单元测试：验证 `AttachPathCore` 的路径可见性判断、共享目录映射与 `media_rw` 组自愈。 */
class AttachPathCoreTest {
    private val shares = listOf(SharedFolder("Download", "/storage/emulated/0/Download"))
    private val rootfs = "/data/local/zeta/debian/rootfs"

    @Test
    fun checkLinuxHealsMediaGroupOnceForLocalSharedPathDenied() {
        var checks = 0
        var healed = 0
        val result =
            AttachPathCore.checkLinux(
                linuxPath = "${SharedFolders.LINUX_ROOT}/Download",
                wantFolder = true,
                isLocal = true,
                checkPath = {
                    checks++
                    if (checks == 1) PathKind.Denied else PathKind.Folder
                },
                ensureMediaGroup = {
                    healed++
                    true
                },
            )
        assertEquals(2, checks)
        assertEquals(1, healed)
        assertEquals(
            PathResolution.Ready("${SharedFolders.LINUX_ROOT}/Download", folder = true),
            result,
        )
    }

    @Test
    fun checkLinuxDoesNotHealForRemoteOrNonSharedPaths() {
        var healed = 0
        val remote =
            AttachPathCore.checkLinux(
                linuxPath = "${SharedFolders.LINUX_ROOT}/Download",
                wantFolder = true,
                isLocal = false,
                checkPath = { PathKind.Denied },
                ensureMediaGroup = {
                    healed++
                    true
                },
            )
        assertEquals(0, healed)
        assertEquals(
            PathResolution.Problem(PathProblemKind.Denied, "${SharedFolders.LINUX_ROOT}/Download"),
            remote,
        )

        val nonShared =
            AttachPathCore.checkLinux(
                linuxPath = "/home/zeta/secret",
                wantFolder = null,
                isLocal = true,
                checkPath = { PathKind.Denied },
                ensureMediaGroup = {
                    healed++
                    true
                },
            )
        assertEquals(0, healed)
        assertEquals(PathResolution.Problem(PathProblemKind.Denied, "/home/zeta/secret"), nonShared)
    }

    @Test
    fun resolveFolderReturnsNeedsShareWhenPhoneDirNotMapped() {
        val result =
            AttachPathCore.resolveFolder(
                path = "/storage/emulated/0/Documents",
                shares = shares,
                rootfs = rootfs,
                checkLinux = { error("不应查询未共享目录") },
            )
        assertTrue(result is PathResolution.NeedsShare)
        assertEquals("Documents", (result as PathResolution.NeedsShare).name)
    }

    @Test
    fun resolvePathFallsBackToMappedPhonePathOrReportsUnsharedPhoneDir() {
        val mapped =
            AttachPathCore.resolvePath(
                input = "/sdcard/Download/a.txt",
                home = "/home/zeta",
                isLocal = true,
                shares = shares,
                rootfs = rootfs,
                checkLinux = { path ->
                    if (path == "${SharedFolders.LINUX_ROOT}/Download/a.txt")
                        PathResolution.Ready(path, folder = false)
                    else PathResolution.Problem(PathProblemKind.Missing, path)
                },
            )
        assertEquals(
            PathResolution.Ready("${SharedFolders.LINUX_ROOT}/Download/a.txt", folder = false),
            mapped,
        )

        val unshared =
            AttachPathCore.resolvePath(
                input = "/sdcard/DCIM",
                home = "/home/zeta",
                isLocal = true,
                shares = shares,
                rootfs = rootfs,
                checkLinux = { path -> PathResolution.Problem(PathProblemKind.Missing, path) },
            )
        assertEquals(PathResolution.Problem(PathProblemKind.PhoneNotShared), unshared)

        val relative =
            AttachPathCore.resolvePath(
                input = "relative/path",
                home = "/home/zeta",
                isLocal = true,
                shares = shares,
                rootfs = rootfs,
                checkLinux = { error("不应查询相对路径") },
            )
        assertEquals(PathResolution.Problem(PathProblemKind.NotAbsolute), relative)
    }

    @Test
    fun shareAndCheckSavesFolderHealsMediaGroupAndChecksVisibility() {
        var saved: List<SharedFolder>? = null
        var mediaHealed = false
        val ok =
            AttachPathCore.shareAndCheck(
                path = "/storage/emulated/0/Pictures",
                name = "Pictures",
                shares = shares,
                rootfs = rootfs,
                saveShares = { saved = it },
                ensureMediaGroup = {
                    mediaHealed = true
                    true
                },
                checkShared = { target ->
                    assertEquals("${SharedFolders.LINUX_ROOT}/Pictures", target)
                    PathKind.Folder
                },
            )
        assertEquals(ShareCheckResult.Ok, ok)
        assertTrue(mediaHealed)
        assertEquals(2, saved?.size)

        var nonMediaHealed = false
        val denied =
            AttachPathCore.shareAndCheck(
                path = "/data/local/tmp/work",
                name = "Work",
                shares = shares,
                rootfs = rootfs,
                saveShares = {},
                ensureMediaGroup = {
                    nonMediaHealed = true
                    true
                },
                checkShared = { PathKind.Denied },
            )
        assertFalse(nonMediaHealed)
        assertEquals(ShareCheckResult.Denied, denied)
    }
}
