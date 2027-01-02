package org.neopbx.app

import android.Manifest
import android.app.Activity
import android.content.ClipData
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.webkit.MimeTypeMap
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel
import java.io.File
import java.util.UUID

/**
 * The channel org.neopbx.app/chat_platform: links in the system browser,
 * file and photo pickers, camera capture, open/save for received files and
 * the private cache directory for per-system chat caches.
 */
class ChatPlatform(context: Context) {
    private val appContext: Context = context.applicationContext
    private val mainHandler = Handler(Looper.getMainLooper())
    private var currentActivity: Activity? = null
    private var pendingResult: MethodChannel.Result? = null
    private var pendingRequestCode: Int = 0
    private var pendingCameraFile: File? = null
    private var pendingSaveSource: File? = null

    fun bindActivity(activity: Activity) {
        currentActivity = activity
    }

    fun unbindActivity(activity: Activity) {
        if (currentActivity === activity) {
            currentActivity = null
            val pending = pendingResult
            val code = pendingRequestCode
            clearPending()
            when (code) {
                REQ_PICK_FILES -> pending?.success(emptyList<Map<String, Any>>())
                REQ_SAVE_FILE -> pending?.success(false)
                else -> pending?.success(null)
            }
        }
    }

    fun attach(messenger: BinaryMessenger) {
        MethodChannel(messenger, CHANNEL).setMethodCallHandler { call, result ->
            when (call.method) {
                "openUrl" -> {
                    val raw = call.argument<String>("url")
                    if (raw.isNullOrBlank()) {
                        result.success(false)
                        return@setMethodCallHandler
                    }
                    val uri = Uri.parse(raw)
                    val scheme = uri.scheme?.lowercase()
                    if ((scheme != "http" && scheme != "https") || uri.host.isNullOrBlank()) {
                        result.success(false)
                        return@setMethodCallHandler
                    }
                    val act = currentActivity
                    val intent = Intent(Intent.ACTION_VIEW, uri).apply {
                        addCategory(Intent.CATEGORY_BROWSABLE)
                        if (act == null) addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    }
                    try {
                        (act ?: appContext).startActivity(intent)
                        result.success(true)
                    } catch (_: Exception) {
                        result.success(false)
                    }
                }

                "cacheDir" -> {
                    val dir = File(appContext.cacheDir, "neopbx_chat")
                    dir.mkdirs()
                    result.success(dir.absolutePath)
                }

                "persistentDir" -> {
                    val dir = File(appContext.noBackupFilesDir, "neopbx_chat")
                    dir.mkdirs()
                    result.success(dir.absolutePath)
                }

                "pickFiles" -> {
                    startPending(REQ_PICK_FILES, result)
                    val intent = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                        addCategory(Intent.CATEGORY_OPENABLE)
                        type = "*/*"
                        putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true)
                    }
                    launch(intent, REQ_PICK_FILES, emptyList<Map<String, Any>>())
                }

                "pickPhoto" -> {
                    startPending(REQ_PICK_PHOTO, result)
                    val intent = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                        addCategory(Intent.CATEGORY_OPENABLE)
                        type = "image/*"
                    }
                    launch(intent, REQ_PICK_PHOTO, null)
                }

                "takePhoto" -> {
                    val act = currentActivity
                    if (act == null || !appContext.packageManager.hasSystemFeature(PackageManager.FEATURE_CAMERA_ANY)) {
                        result.error("camera_unavailable", "Camera not available", null)
                        return@setMethodCallHandler
                    }
                    startPending(REQ_TAKE_PHOTO, result)
                    // The camera app opens only once the permission is there (CameraGate)
                    when (cameraGate(act).before()) {
                        CameraGate.Step.CAPTURE -> capturePhoto(act)
                        else -> Unit
                    }
                }

                "openFile" -> {
                    val act = currentActivity
                    val path = call.argument<String>("path")
                    val mimeType = call.argument<String>("mimeType") ?: "*/*"
                    val fileName = call.argument<String>("fileName") ?: ""
                    if (act == null || path.isNullOrBlank()) {
                        result.success(false)
                        return@setMethodCallHandler
                    }
                    val file = File(path)
                    if (!file.exists() || !isSafeToOpen(fileName.ifEmpty { file.name }, mimeType, file.name)) {
                        result.success(false)
                        return@setMethodCallHandler
                    }
                    try {
                        val uri = FileProvider.getUriForFile(appContext, "${appContext.packageName}.fileprovider", file)
                        val intent = Intent(Intent.ACTION_VIEW).apply {
                            setDataAndType(uri, mimeType)
                            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                        }
                        act.startActivity(Intent.createChooser(intent, null))
                        result.success(true)
                    } catch (_: Exception) {
                        result.success(false)
                    }
                }

                "shareFile" -> {
                    val act = currentActivity
                    val path = call.argument<String>("path")
                    val mimeType = call.argument<String>("mimeType") ?: "application/octet-stream"
                    val fileName = call.argument<String>("fileName") ?: ""
                    if (act == null || path.isNullOrBlank()) {
                        result.success(false)
                        return@setMethodCallHandler
                    }
                    val file = File(path)
                    if (!file.exists() || !isSafeToOpen(fileName.ifEmpty { file.name }, mimeType, file.name)) {
                        result.success(false)
                        return@setMethodCallHandler
                    }
                    try {
                        // The share sheet: apps that send the file on, not a viewer (ACTION_VIEW)
                        val uri = FileProvider.getUriForFile(appContext, "${appContext.packageName}.fileprovider", file)
                        val intent = Intent(Intent.ACTION_SEND).apply {
                            type = mimeType
                            putExtra(Intent.EXTRA_STREAM, uri)
                            clipData = ClipData.newRawUri(fileName.ifEmpty { file.name }, uri)
                            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                        }
                        act.startActivity(Intent.createChooser(intent, null))
                        result.success(true)
                    } catch (_: Exception) {
                        result.success(false)
                    }
                }

                "deleteTempFile" -> {
                    val path = call.argument<String>("path")
                    if (!path.isNullOrBlank()) {
                        deleteTempFile(path)
                    }
                    result.success(null)
                }

                "clearTempFiles" -> {
                    clearTempFiles()
                    result.success(null)
                }

                "saveFile" -> {
                    val path = call.argument<String>("path")
                    val mimeType = call.argument<String>("mimeType") ?: "application/octet-stream"
                    val fileName = call.argument<String>("fileName") ?: "file"
                    if (path.isNullOrBlank()) {
                        result.success(false)
                        return@setMethodCallHandler
                    }
                    val source = File(path)
                    if (!source.exists()) {
                        result.success(false)
                        return@setMethodCallHandler
                    }
                    pendingSaveSource = source
                    startPending(REQ_SAVE_FILE, result)
                    val intent = Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
                        addCategory(Intent.CATEGORY_OPENABLE)
                        type = mimeType
                        putExtra(Intent.EXTRA_TITLE, fileName)
                    }
                    launch(intent, REQ_SAVE_FILE, false)
                }

                else -> result.notImplemented()
            }
        }
    }

    fun handleActivityResult(requestCode: Int, resultCode: Int, data: Intent?): Boolean {
        if (pendingResult == null || requestCode != pendingRequestCode) return false
        val callback = pendingResult
        val cameraFile = pendingCameraFile
        val saveSource = pendingSaveSource
        clearPending()

        when (requestCode) {
            REQ_PICK_FILES -> {
                if (resultCode != Activity.RESULT_OK || data == null) {
                    callback?.success(emptyList<Map<String, Any>>())
                    return true
                }
                val uris = mutableListOf<Uri>()
                val clip = data.clipData
                if (clip != null) {
                    for (i in 0 until clip.itemCount) {
                        clip.getItemAt(i)?.uri?.let(uris::add)
                    }
                } else {
                    data.data?.let(uris::add)
                }
                Thread {
                    val files = uris.mapNotNull(::copyUriToCache)
                    mainHandler.post { callback?.success(files) }
                }.start()
                return true
            }

            REQ_PICK_PHOTO -> {
                val uri = data?.data
                if (resultCode != Activity.RESULT_OK || uri == null) {
                    callback?.success(null)
                    return true
                }
                Thread {
                    val stripped = try {
                        PhotoMetadataStripper.stripUriToCache(appContext, uri)
                    } catch (_: Throwable) {
                        null
                    }
                    mainHandler.post {
                        if (stripped != null) {
                            callback?.success(stripped)
                        } else {
                            callback?.error("photo_unsupported", "Photo metadata could not be removed", null)
                        }
                    }
                }.start()
                return true
            }

            REQ_TAKE_PHOTO -> {
                if (resultCode != Activity.RESULT_OK || cameraFile == null || !cameraFile.exists() || cameraFile.length() == 0L) {
                    cameraFile?.delete()
                    callback?.success(null)
                    return true
                }
                Thread {
                    val stripped = try {
                        PhotoMetadataStripper.stripFileToCache(appContext, cameraFile, cameraFile.name, "image/jpeg")
                    } catch (_: Throwable) {
                        null
                    } finally {
                        cameraFile.delete()
                    }
                    mainHandler.post {
                        if (stripped != null) {
                            callback?.success(stripped)
                        } else {
                            callback?.error("photo_unsupported", "Photo metadata could not be removed", null)
                        }
                    }
                }.start()
                return true
            }

            REQ_SAVE_FILE -> {
                val destUri = data?.data
                if (resultCode != Activity.RESULT_OK || destUri == null || saveSource == null) {
                    callback?.success(false)
                    return true
                }
                Thread {
                    val saved = try {
                        appContext.contentResolver.openOutputStream(destUri)?.use { out ->
                            saveSource.inputStream().use { input -> input.copyTo(out) }
                        } != null
                    } catch (_: Exception) {
                        false
                    }
                    mainHandler.post { callback?.success(saved) }
                }.start()
                return true
            }
        }
        return false
    }

    private fun cameraGate(act: Activity) = CameraGate(
        granted = {
            ContextCompat.checkSelfPermission(appContext, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED
        },
        request = { ActivityCompat.requestPermissions(act, arrayOf(Manifest.permission.CAMERA), REQ_CAMERA_PERMISSION) },
        wouldAskAgain = { ActivityCompat.shouldShowRequestPermissionRationale(act, Manifest.permission.CAMERA) },
    )

    /**
     * Android's answer to the camera question of takePhoto: the camera app
     * opens, or the photo ends with camera_denied ("once" when the next
     * photo asks again, "for_good" when only the phone's settings help).
     */
    fun handlePermissionsResult(requestCode: Int, grantResults: IntArray): Boolean {
        if (requestCode != REQ_CAMERA_PERMISSION) return false
        val act = currentActivity
        if (pendingResult == null || pendingRequestCode != REQ_TAKE_PHOTO || act == null) return true
        val allowed = grantResults.isNotEmpty() && grantResults[0] == PackageManager.PERMISSION_GRANTED
        when (cameraGate(act).answered(allowed)) {
            CameraGate.Step.CAPTURE -> capturePhoto(act)
            CameraGate.Step.REFUSED_FOR_GOOD -> failPhoto("camera_denied", "for_good")
            else -> failPhoto("camera_denied", "once")
        }
        return true
    }

    private fun failPhoto(code: String, details: String?) {
        val callback = pendingResult
        clearPending()
        callback?.error(code, null, details)
    }

    /** Opens the phone's camera app for a photo into the private cache; the pending result waits for it */
    private fun capturePhoto(act: Activity) {
        val dir = File(appContext.cacheDir, "chat_picked").apply { mkdirs() }
        val file = File(dir, "photo_${System.currentTimeMillis()}_${UUID.randomUUID()}.jpg")
        val uri = FileProvider.getUriForFile(appContext, "${appContext.packageName}.fileprovider", file)
        val intent = Intent(MediaStore.ACTION_IMAGE_CAPTURE).apply {
            putExtra(MediaStore.EXTRA_OUTPUT, uri)
            addFlags(Intent.FLAG_GRANT_WRITE_URI_PERMISSION or Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        if (intent.resolveActivity(appContext.packageManager) == null) {
            failPhoto("camera_unavailable", null)
            return
        }
        pendingCameraFile = file
        try {
            @Suppress("DEPRECATION")
            act.startActivityForResult(intent, REQ_TAKE_PHOTO)
        } catch (_: SecurityException) {
            // The permission went between the check and the start
            failPhoto("camera_denied", "once")
        } catch (_: Exception) {
            failPhoto("camera_unavailable", null)
        }
    }

    private fun startPending(code: Int, result: MethodChannel.Result) {
        pendingResult?.success(null)
        pendingResult = result
        pendingRequestCode = code
    }

    private fun clearPending() {
        pendingResult = null
        pendingRequestCode = 0
        pendingCameraFile = null
        pendingSaveSource = null
    }

    private fun launch(intent: Intent, code: Int, fallback: Any?) {
        val act = currentActivity
        if (act == null) {
            val callback = pendingResult
            clearPending()
            callback?.success(fallback)
            return
        }
        try {
            @Suppress("DEPRECATION")
            act.startActivityForResult(intent, code)
        } catch (_: Exception) {
            val callback = pendingResult
            clearPending()
            callback?.success(fallback)
        }
    }

    /** Copies a picked file into the private cache, off the main thread; null when it cannot be read */
    private fun copyUriToCache(uri: Uri): Map<String, Any>? = try {
        copyToCache(uri)
    } catch (_: Exception) {
        null
    }

    private fun copyToCache(uri: Uri): Map<String, Any>? {
        val resolver = appContext.contentResolver
        var name = "file"
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { cursor ->
            if (cursor.moveToFirst()) {
                val idx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                if (idx >= 0) {
                    val value = cursor.getString(idx)
                    if (!value.isNullOrBlank()) name = value
                }
            }
        }
        val mime = resolver.getType(uri)
            ?: MimeTypeMap.getSingleton().getMimeTypeFromExtension(name.substringAfterLast('.', "").lowercase())
            ?: "application/octet-stream"
        val dir = File(appContext.cacheDir, "chat_picked").apply { mkdirs() }
        val safe = name.replace(Regex("[^A-Za-z0-9._-]"), "_")
        val dest = File(dir, "${UUID.randomUUID()}_$safe")
        return try {
            resolver.openInputStream(uri)?.use { input ->
                dest.outputStream().use { out -> input.copyTo(out) }
            } ?: return null
            mapOf(
                "path" to dest.absolutePath,
                "name" to name,
                "mimeType" to mime,
                "sizeBytes" to dest.length(),
            )
        } catch (_: Exception) {
            dest.delete()
            null
        }
    }

    private fun deleteTempFile(path: String) {
        try {
            val dir = File(appContext.cacheDir, "chat_picked").canonicalFile
            val target = File(path).canonicalFile
            if (target.parentFile == dir && target.isFile) {
                target.delete()
            }
        } catch (_: Exception) {
            // Best-effort cleanup.
        }
    }

    private fun clearTempFiles() {
        try {
            val dir = File(appContext.cacheDir, "chat_picked")
            if (dir.exists()) {
                dir.deleteRecursively()
            }
        } catch (_: Exception) {
            // Best-effort cleanup.
        }
    }

    companion object {
        private const val CHANNEL = "org.neopbx.app/chat_platform"
        private const val REQ_PICK_FILES = 4101
        private const val REQ_PICK_PHOTO = 4102
        private const val REQ_TAKE_PHOTO = 4103
        private const val REQ_SAVE_FILE = 4104
        private const val REQ_CAMERA_PERMISSION = 4131

        private val BLOCKED_OPEN_EXT = setOf(
            "apk", "aab", "dex", "jar", "html", "htm", "xhtml", "svg", "svgz",
            "mobileconfig", "exe", "msi", "bat", "cmd", "com", "scr", "ps1", "vbs", "js", "mjs", "sh",
        )
        private val BLOCKED_OPEN_MIME = setOf(
            "application/vnd.android.package-archive",
            "text/html",
            "application/xhtml+xml",
            "image/svg+xml",
            "application/x-apple-aspen-config",
            "text/javascript",
            "application/javascript",
            "application/x-msdownload",
            "application/x-sh",
        )

        /** The ending of [name] in the characters a stored file's name has. */
        private fun extensionOf(name: String): String =
            name.substringAfterLast('.', "").lowercase().replace(Regex("[^a-z0-9-]+"), "_")

        /** Whether another app may get the attachment; [stored], its file, ends as [fileName] does. */
        internal fun isSafeToOpen(fileName: String, mimeType: String, stored: String): Boolean {
            // The stored file's ending counts as it is on disk
            val ext = extensionOf(fileName.trimEnd { it == '.' || it.isWhitespace() })
            if (ext in BLOCKED_OPEN_EXT || extensionOf(stored) != ext) return false
            val cleanMime = mimeType.substringBefore(';').trim().lowercase()
            if (cleanMime in BLOCKED_OPEN_MIME) return false
            return true
        }
    }
}
