package com.dzshzx.zeta.core

import java.io.File

/**
 * Shared constants and pure JVM validation helpers for LSPosed `WmsCaptureExcludeHook` and
 * `VirtualDisplayNoAnim` (shared between the main app process and `system_server` hooks).
 */
object WmsExcludeConfig {
    /** Shared RemotePreferences group across Zeta LSPosed hooks. */
    const val PREFS_GROUP = "zeta_xposed"

    /** RemotePreferences key storing the active privileged daemon PID for capture exclusion. */
    const val KEY_DAEMON_CAPTURE_PID = "daemon_capture_pid"

    /** RemotePreferences hot-toggle key for `VirtualDisplayNoAnim` (default enabled). */
    const val KEY_VD_NO_ANIM_ENABLED = "vd_no_anim_enabled"

    /** RemotePreferences hot-toggle key for `WmsCaptureExcludeHook` (default enabled). */
    const val KEY_CAPTURE_EXCLUDE_ENABLED = "wms_capture_exclude_enabled"

    const val DEFAULT_VD_NO_ANIM_ENABLED = true
    const val DEFAULT_CAPTURE_EXCLUDE_ENABLED = true

    const val SYSTEM_UID = 1000
    const val SHELL_UID = 2000

    /**
     * Callsite label passed to `new SurfaceControl(source, callsite)` for cloned overlay handles.
     */
    const val CLONE_CALLSITE = "ZetaCaptureExclude"

    private val WHITESPACE = Regex("\\s+")

    /** Per-variant `Settings.Secure` fallback key storing the active privileged daemon PID. */
    fun daemonPidSecureKey(variant: AppVariant): String =
        "zeta_daemon_capture_pid_${variant.linuxName}"

    /**
     * Per-variant `Settings.Secure` key written by `WmsCaptureExcludeHook` to acknowledge that the
     * hook is installed, enabled, untripped, and watching the given daemon PID.
     */
    fun daemonPidAckSecureKey(variant: AppVariant): String =
        "zeta_wms_exclude_ack_pid_${variant.linuxName}"

    /** Per-variant log tag for `WmsCaptureExcludeHook` (separates release and dev builds). */
    fun captureExcludeTag(variant: AppVariant): String =
        if (variant.isDev) "ZetaDevCaptureExclude" else "ZetaCaptureExclude"

    /**
     * Parses a positive PID from a raw string (`null`, blank, `"null"`, invalid, or `<= 0` ->
     * null).
     */
    fun parsePidString(raw: String?): Int? {
        val trimmed = raw?.trim().orEmpty()
        if (trimmed.isEmpty() || trimmed == "null") return null
        val pid = trimmed.toIntOrNull() ?: return null
        return pid.takeIf { it > 0 }
    }

    /** Only `SYSTEM_UID (1000)` and `SHELL_UID (2000)` are authorized privileged daemon UIDs. */
    fun isTrustedDaemonUid(uid: Int): Boolean = uid == SYSTEM_UID || uid == SHELL_UID

    /**
     * Parses the `Uid:` line from Linux `/proc/<pid>/status` (`Uid:\treal\teffective\tsaved\tfs`).
     * Returns the verified UID when real UID is non-negative and matches effective UID (if
     * present); returns `null` if missing, malformed, negative, or mismatched.
     */
    fun parseProcStatusUid(statusText: String?): Int? {
        if (statusText.isNullOrEmpty()) return null
        for (line in statusText.lineSequence()) {
            if (!line.startsWith("Uid:")) continue
            val rest = line.substring(4).trim()
            if (rest.isEmpty()) return null
            val parts = rest.split(WHITESPACE)
            val realUid = parts[0].toIntOrNull() ?: return null
            if (realUid < 0) return null
            if (parts.size >= 2) {
                val effectiveUid = parts[1].toIntOrNull() ?: return null
                if (effectiveUid != realUid) return null
            }
            return realUid
        }
        return null
    }

    /** Returns `true` iff `/proc/<pid>/status` verifies the process UID is `1000` or `2000`. */
    fun hasTrustedProcStatusUid(statusText: String?): Boolean {
        val uid = parseProcStatusUid(statusText) ?: return false
        return isTrustedDaemonUid(uid)
    }

    /**
     * Authorizes a `WindowManagerService.captureDisplay` caller before excluding Zeta overlays:
     * 1. `callingPid` must be positive, strictly match this variant's registered `daemonPid`, and
     *    never equal `myPid` (in-process `system_server` calls);
     * 2. `callingUid` (kernel-authenticated by Binder) must be `SYSTEM_UID (1000)` or `SHELL_UID
     *    (2000)`;
     * 3. When `/proc/<callingPid>/status` is readable (`procStatusText != null`), it must confirm
     *    the live process UID is trusted and equals `callingUid`. When unreadable (`procStatusText
     *    == null`, e.g. Magisk/KernelSU SELinux `/proc` isolation), fallback to the
     *    kernel-authenticated Binder PID+UID only when `allowUnreadableProc == true && myPid > 0 &&
     *    callingPid != myPid`.
     */
    fun isAuthorizedCaptureCaller(
        callingPid: Int,
        callingUid: Int,
        registeredPid: Int?,
        procStatusText: String?,
        myPid: Int = -1,
        allowUnreadableProc: Boolean = false,
    ): Boolean {
        if (callingPid <= 0 || registeredPid == null || registeredPid <= 0) return false
        if (myPid > 0 && callingPid == myPid) return false
        if (callingPid != registeredPid) return false
        if (!isTrustedDaemonUid(callingUid)) return false
        if (procStatusText == null) {
            return allowUnreadableProc && myPid > 0
        }
        val procUid = parseProcStatusUid(procStatusText) ?: return false
        return isTrustedDaemonUid(procUid) && procUid == callingUid
    }

    /** Reads `/proc/<pid>/status` safely; returns `null` when unreadable or process has exited. */
    fun readProcStatus(pid: Int): String? {
        if (pid <= 0) return null
        return runCatching { File("/proc/$pid/status").readText() }.getOrNull()
    }
}
