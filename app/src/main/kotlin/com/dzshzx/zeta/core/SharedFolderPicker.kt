package com.dzshzx.zeta.core

import android.net.Uri
import android.provider.DocumentsContract

private const val EXTERNAL_STORAGE_AUTHORITY = "com.android.externalstorage.documents"

/** 选系统文件选择器给的目录：只认内部存储（primary），返回 /storage/emulated/<用户>/... 这样的真实路径。 */
fun SharedFolders.fromTreeUri(uri: Uri): String? {
    if (uri.authority != EXTERNAL_STORAGE_AUTHORITY) return null
    val id = runCatching { DocumentsContract.getTreeDocumentId(uri) }.getOrNull() ?: return null
    if (!id.startsWith("primary:")) return null
    val rest = id.removePrefix("primary:").trim('/')
    return normalize("/storage/emulated/${RootExec.androidUser}/$rest")
}

/** 系统文件选择器初始打开的内部存储目录；不在内部存储下返回 null。 */
fun SharedFolders.treeUri(path: String): Uri? {
    val rest =
        MediaPath.matchEntire(bindSource(path))?.groupValues?.get(1)?.trim('/') ?: return null
    return DocumentsContract.buildDocumentUri(EXTERNAL_STORAGE_AUTHORITY, "primary:$rest")
}
