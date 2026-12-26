package org.neopbx.app

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.os.Handler
import android.os.Looper
import androidx.activity.ComponentActivity
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.contract.ActivityResultContracts
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel
import java.io.ByteArrayOutputStream
import java.nio.charset.StandardCharsets
import java.util.concurrent.Executors

/**
 * The channel org.neopbx.app/enrolment: QR code scanning via QrScanActivity
 * (asking camera permission only on first use), `.enrolment` setup file
 * picking, and incoming `neopbx://enrol#...` deep links.
 */
class Enrolment(private val activity: ComponentActivity) {
    private val mainHandler = Handler(Looper.getMainLooper())
    private val ioExecutor = Executors.newSingleThreadExecutor()
    private var channel: MethodChannel? = null
    private var qrLauncher: ActivityResultLauncher<Intent>? = null
    private var fileLauncher: ActivityResultLauncher<Intent>? = null
    private var pendingQr: MethodChannel.Result? = null
    private var pendingFile: MethodChannel.Result? = null
    private var initialLink: String? = null

    fun registerLaunchers() {
        qrLauncher = activity.registerForActivityResult(
            ActivityResultContracts.StartActivityForResult(),
        ) { res ->
            val waiting = pendingQr
            pendingQr = null
            if (waiting == null) return@registerForActivityResult
            if (res.resultCode == Activity.RESULT_OK) {
                val value = res.data?.getStringExtra(QrScanActivity.EXTRA_VALUE)
                res.data?.removeExtra(QrScanActivity.EXTRA_VALUE)
                val safe = if (value != null && value.length > MAX_SETUP_FILE_BYTES) {
                    "neopbx://enrol#oversized"
                } else {
                    value
                }
                waiting.success(safe)
            } else if (res.data?.getBooleanExtra(QrScanActivity.EXTRA_DENIED, false) == true) {
                waiting.error("camera_denied", null, null)
            } else if (res.data?.getBooleanExtra(QrScanActivity.EXTRA_UNAVAILABLE, false) == true) {
                waiting.error("camera_unavailable", null, null)
            } else {
                waiting.success(null)
            }
        }

        fileLauncher = activity.registerForActivityResult(
            ActivityResultContracts.StartActivityForResult(),
        ) { res ->
            val waiting = pendingFile
            pendingFile = null
            if (waiting == null) return@registerForActivityResult
            val uri = if (res.resultCode == Activity.RESULT_OK) res.data?.data else null
            if (uri == null) {
                waiting.success(null)
                return@registerForActivityResult
            }
            readSetupFile(uri, waiting)
        }
    }

    fun attach(messenger: BinaryMessenger) {
        val ch = MethodChannel(messenger, "org.neopbx.app/enrolment")
        channel = ch
        ch.setMethodCallHandler { call, result ->
            when (call.method) {
                "scanQrCode" -> {
                    val launcher = qrLauncher
                    if (launcher == null) {
                        result.error("camera_unavailable", null, null)
                        return@setMethodCallHandler
                    }
                    pendingQr?.success(null)
                    pendingQr = result
                    launcher.launch(Intent(activity, QrScanActivity::class.java))
                }
                "pickSetupFile" -> {
                    val launcher = fileLauncher
                    if (launcher == null) {
                        result.error("file_read_failed", null, null)
                        return@setMethodCallHandler
                    }
                    pendingFile?.success(null)
                    pendingFile = result
                    val intent = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                        addCategory(Intent.CATEGORY_OPENABLE)
                        type = "*/*"
                    }
                    launcher.launch(intent)
                }
                "takeInitialLink" -> {
                    val link = initialLink
                    initialLink = null
                    result.success(link)
                }
                else -> result.notImplemented()
            }
        }
    }

    fun handleIntent(intent: Intent?): Boolean {
        val data = intent?.data ?: return false
        if (!data.scheme.equals("neopbx", ignoreCase = true) ||
            !(data.host.equals("enrol", ignoreCase = true) || data.host.equals("invite", ignoreCase = true))
        ) {
            return false
        }
        val raw = data.toString()
        val safe = if (raw.length > MAX_SETUP_FILE_BYTES) "neopbx://enrol#oversized" else raw
        val ch = channel
        if (ch != null) {
            mainHandler.post { ch.invokeMethod("onLink", safe) }
        } else {
            initialLink = safe
        }
        return true
    }

    private fun readSetupFile(uri: Uri, result: MethodChannel.Result) {
        ioExecutor.execute {
            try {
                val input = activity.contentResolver.openInputStream(uri)
                if (input == null) {
                    mainHandler.post { result.error("file_read_failed", "Could not open file.", null) }
                    return@execute
                }
                val out = ByteArrayOutputStream()
                val buf = ByteArray(1024)
                input.use { stream ->
                    while (true) {
                        val n = stream.read(buf)
                        if (n <= 0) break
                        if (out.size() + n > MAX_SETUP_FILE_BYTES) {
                            mainHandler.post { result.error("file_too_large", "Setup file is too large.", null) }
                            return@execute
                        }
                        out.write(buf, 0, n)
                    }
                }
                val text = String(out.toByteArray(), StandardCharsets.UTF_8)
                mainHandler.post { result.success(text) }
            } catch (e: Exception) {
                mainHandler.post { result.error("file_read_failed", e.message, null) }
            }
        }
    }

    fun detach() {
        channel?.setMethodCallHandler(null)
        channel = null
        // The engine lives on without the activity: whoever waits hears that nothing came, and a
        // setup file still being read answers when it is done.
        pendingQr?.success(null)
        pendingQr = null
        pendingFile?.success(null)
        pendingFile = null
        ioExecutor.shutdown()
    }

    companion object {
        private const val MAX_SETUP_FILE_BYTES = 8192
    }
}
