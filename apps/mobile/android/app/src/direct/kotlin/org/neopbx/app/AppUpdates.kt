package org.neopbx.app

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.RestrictionsManager
import android.content.pm.PackageInfo
import android.content.pm.PackageInstaller
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import io.flutter.plugin.common.StandardMethodCodec
import org.neopbx.telecom.TelecomRuntime
import java.io.File
import java.io.IOException
import java.security.MessageDigest

/**
 * The channel org.neopbx.app/updates: the last checks of an update the app downloaded and its hand-over
 * to Android (PackageInstaller). lib/features/updates finds, checks and downloads it.
 */
class AppUpdates private constructor(private val context: Context) {
    private var channel: MethodChannel? = null
    private val main = Handler(Looper.getMainLooper())

    /** The session Android has or asks about; -1 for none. */
    @Volatile private var session = -1

    /** Android shows its question about [session]. */
    @Volatile private var asking = false

    private fun attach(messenger: BinaryMessenger) {
        // Reading and copying the APK takes a while
        channel = MethodChannel(messenger, CHANNEL, StandardMethodCodec.INSTANCE, messenger.makeBackgroundTaskQueue())
            .also { it.setMethodCallHandler(::onCall) }
        // A call that starts while Android asks: the person's yes must not end it
        TelecomRuntime.getCoordinator(context).onCallBegins {
            if (session != -1) {
                abandon()
                failed("busy")
            }
        }
    }

    private fun onCall(call: MethodCall, result: MethodChannel.Result) {
        when (call.method) {
            "info" -> result.success(info())
            "unmetered" -> result.success(unmetered())
            "mayInstall" -> result.success(context.packageManager.canRequestPackageInstalls())
            "askMayInstall" -> result.success(askMayInstall())
            "giveUp" -> result.success(giveUp())
            "install" -> result.success(
                install(
                    File(call.argument<String>("path").orEmpty()),
                    call.argument<String>("sha256").orEmpty(),
                    call.argument<String>("certificate").orEmpty(),
                    call.argument<Number>("versionCode")?.toLong() ?: -1,
                ),
            )
            else -> result.notImplemented()
        }
    }

    private fun info(): Map<String, Any?> {
        val own = own()
        val restrictions = context.getSystemService(Context.RESTRICTIONS_SERVICE) as RestrictionsManager
        return mapOf(
            "certificates" to own.certificates,
            "versionCode" to own.versionCode,
            "fromAnotherApp" to UpdateCheck.fromAnotherApp(installer(), context.packageName),
            "allowed" to (restrictions.applicationRestrictions?.getBoolean(POLICY, true) ?: true),
            "abis" to Build.SUPPORTED_ABIS.toList(),
        )
    }

    private fun installer(): String? = try {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            context.packageManager.getInstallSourceInfo(context.packageName).installingPackageName
        } else {
            @Suppress("DEPRECATION")
            context.packageManager.getInstallerPackageName(context.packageName)
        }
    } catch (_: Exception) {
        null
    }

    private fun unmetered(): Boolean {
        val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        val caps = cm.getNetworkCapabilities(cm.activeNetwork ?: return false) ?: return false
        return caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
    }

    /** Android's page where a person allows this app to install its updates, once. */
    private fun askMayInstall(): Boolean = try {
        val page = Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.fromParts("package", context.packageName, null))
        context.startActivity(page.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        true
    } catch (_: RuntimeException) {
        false
    }

    private fun own(): AppIdentity = identity(context.packageManager.getPackageInfo(context.packageName, CERTIFICATES))

    private fun archive(apk: File): AppIdentity? {
        val pm = context.packageManager
        val info = pm.getPackageArchiveInfo(apk.path, CERTIFICATES) ?: return null
        if (info.signingInfo != null) return identity(info)
        // Android 9 reads the signers of an APK that is not installed only the old way
        @Suppress("DEPRECATION")
        val old = pm.getPackageArchiveInfo(apk.path, PackageManager.GET_SIGNATURES) ?: return null
        @Suppress("DEPRECATION")
        return AppIdentity(old.packageName, old.signatures.orEmpty().map { sha256(it.toByteArray()) }, old.longVersionCode)
    }

    private fun identity(info: PackageInfo) = AppIdentity(
        info.packageName,
        info.signingInfo?.apkContentsSigners.orEmpty().map { sha256(it.toByteArray()) },
        info.longVersionCode,
    )

    /** "started" once Android has the APK; else why it did not get it. What became of it comes as "failed". */
    private fun install(apk: File, sha256: String, certificate: String, versionCode: Long): String {
        if (session != -1) return "busy"
        try {
            UpdateCheck.problem(own(), archive(apk), certificate, versionCode)?.let { return it }
        } catch (_: Exception) {
            return "package"
        }
        val installer = context.packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
            setAppPackageName(context.packageName)
            setSize(apk.length())
            setInstallReason(PackageManager.INSTALL_REASON_USER)
            // The person tapped Update already; Android 9 to 11 ask once more
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
            }
        }
        val id = try {
            installer.createSession(params)
        } catch (_: Exception) {
            return "failed"
        }
        session = id
        try {
            installer.openSession(id).use { open ->
                val digest = MessageDigest.getInstance("SHA-256")
                open.openWrite("neopbx.apk", 0, apk.length()).use { out ->
                    apk.inputStream().use { input ->
                        val buffer = ByteArray(1 shl 16)
                        while (true) {
                            val n = input.read(buffer)
                            if (n < 0) break
                            digest.update(buffer, 0, n)
                            out.write(buffer, 0, n)
                        }
                    }
                    open.fsync(out)
                }
                // What Android got is what the signed list names, whatever became of the file meanwhile
                if (hex(digest.digest()) != sha256) {
                    abandon()
                    return "changed"
                }
                if (callUp()) {
                    abandon()
                    return "busy"
                }
                val status = Intent(context, AppUpdateReceiver::class.java).setPackage(context.packageName)
                val mutable = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) PendingIntent.FLAG_MUTABLE else 0
                open.commit(
                    PendingIntent.getBroadcast(context, id, status, PendingIntent.FLAG_UPDATE_CURRENT or mutable).intentSender,
                )
            }
            return "started"
        } catch (e: IOException) {
            abandon()
            return if (apk.length() > context.cacheDir.usableSpace) "no_space" else "failed"
        } catch (_: RuntimeException) {
            abandon()
            return "failed"
        }
    }

    private fun callUp() = TelecomRuntime.getCoordinator(context).activeCallIds().isNotEmpty()

    /** The person is back in the app and Android's question is still open: it is taken back. */
    private fun giveUp(): Boolean {
        if (!asking || !unanswered()) return false
        abandon()
        return true
    }

    /**
     * Whether Android still waits for the person's word on [session]. The APK handed over is 0.8 of a
     * session's progress, and the installation after a yes starts at 0.9. A session that is gone has its
     * answer on the way.
     */
    private fun unanswered(): Boolean = try {
        (context.packageManager.packageInstaller.getSessionInfo(session)?.progress ?: 1f) < 0.85f
    } catch (_: RuntimeException) {
        false
    }

    private fun abandon() {
        asking = false
        val id = session
        if (id == -1) return
        session = -1
        try {
            context.packageManager.packageInstaller.abandonSession(id)
        } catch (_: RuntimeException) {
            // Gone already
        }
    }

    /** Android's word on [session]; the app itself is gone before it could hear of a success. */
    fun onStatus(intent: Intent) {
        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        if (status == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            @Suppress("DEPRECATION")
            val ask = intent.getParcelableExtra<Intent>(Intent.EXTRA_INTENT)
            if (ask == null || session == -1 || callUp()) {
                abandon()
                return failed("busy")
            }
            asking = true
            try {
                // A question left with Home is still open: without CLEAR_TASK Android shows that one again, and
                // a yes to it is a yes to the session that was taken back
                context.startActivity(ask.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK))
            } catch (_: RuntimeException) {
                abandon()
                failed("failed")
            }
            return
        }
        // Taken back already, and said why
        if (session == -1) return
        session = -1
        asking = false
        if (status == PackageInstaller.STATUS_SUCCESS) return
        val verification = if (intent.hasExtra(VERIFICATION)) intent.getIntExtra(VERIFICATION, 0) else null
        failed(UpdateCheck.failure(status, verification))
    }

    private fun failed(reason: String) {
        main.post { channel?.invokeMethod("failed", reason) }
    }

    companion object {
        private const val CHANNEL = "org.neopbx.app/updates"

        /** The administrator's switch in the device management (res/xml/app_restrictions.xml). */
        private const val POLICY = "app_updates"
        private const val CERTIFICATES = PackageManager.GET_SIGNING_CERTIFICATES

        /** PackageInstaller.EXTRA_DEVELOPER_VERIFICATION_FAILURE_REASON (Android 16 QPR2 and later). */
        private const val VERIFICATION = "android.content.pm.extra.DEVELOPER_VERIFICATION_FAILURE_REASON"

        private var instance: AppUpdates? = null

        fun attach(context: Context, messenger: BinaryMessenger) {
            val updates = instance ?: AppUpdates(context.applicationContext).also { instance = it }
            updates.attach(messenger)
        }

        fun current(): AppUpdates? = instance

        private fun sha256(bytes: ByteArray): String = hex(MessageDigest.getInstance("SHA-256").digest(bytes))

        private fun hex(bytes: ByteArray): String = bytes.joinToString("") { "%02x".format(it) }
    }
}

/** Android's answers about a session. */
class AppUpdateReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        AppUpdates.current()?.onStatus(intent)
    }
}
