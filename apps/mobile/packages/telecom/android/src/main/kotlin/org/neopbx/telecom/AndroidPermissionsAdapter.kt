package org.neopbx.telecom

import android.Manifest
import android.app.Activity
import android.app.ActivityManager
import android.app.NotificationManager
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat
import io.flutter.plugin.common.PluginRegistry
import kotlinx.coroutines.CompletableDeferred

/**
 * Checks and requests calling permissions and opens system settings for battery optimization and
 * Android 14 full-screen intent approval.
 */
class AndroidPermissionsAdapter(
    context: Context,
) : PermissionsPort, PluginRegistry.RequestPermissionsResultListener {
    private val appContext = context.applicationContext
    private val notificationManager =
        appContext.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
    private val powerManager = appContext.getSystemService(Context.POWER_SERVICE) as PowerManager
    private val activityManager =
        appContext.getSystemService(Context.ACTIVITY_SERVICE) as? ActivityManager

    private var activity: Activity? = null
    private var pendingRequest: CompletableDeferred<Unit>? = null

    fun attachActivity(activity: Activity?) {
        this.activity = activity
    }

    override fun getStatus(
        phoneAccountEnabled: Boolean,
        pushCompiledIn: Boolean,
    ): WirePermissionsStatus {
        val runtimeNotifAllowed = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            ContextCompat.checkSelfPermission(
                appContext,
                Manifest.permission.POST_NOTIFICATIONS,
            ) == PackageManager.PERMISSION_GRANTED
        } else {
            true
        }
        val incomingChannel =
            notificationManager.getNotificationChannel(CallNotificationManager.CHANNEL_INCOMING_CALLS)
        val channelEnabled =
            incomingChannel == null || incomingChannel.importance != NotificationManager.IMPORTANCE_NONE
        val notificationsGranted =
            runtimeNotifAllowed && notificationManager.areNotificationsEnabled() && channelEnabled

        val fullScreenIntentGranted =
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                notificationManager.canUseFullScreenIntent()
            } else {
                true
            }

        val bluetoothConnectGranted = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            ContextCompat.checkSelfPermission(
                appContext,
                Manifest.permission.BLUETOOTH_CONNECT,
            ) == PackageManager.PERMISSION_GRANTED
        } else {
            true
        }

        val backgroundRestricted = activityManager?.isBackgroundRestricted == true
        val batteryOptimizationRestricted =
            !powerManager.isIgnoringBatteryOptimizations(appContext.packageName) ||
                backgroundRestricted

        return WirePermissionsStatus(
            notificationsGranted = notificationsGranted,
            fullScreenIntentGranted = fullScreenIntentGranted,
            bluetoothConnectGranted = bluetoothConnectGranted,
            batteryOptimizationRestricted = batteryOptimizationRestricted,
            phoneAccountEnabled = phoneAccountEnabled,
            pushCompiledIn = pushCompiledIn,
        )
    }

    override suspend fun requestPermissions(
        phoneAccountEnabled: Boolean,
        pushCompiledIn: Boolean,
    ): WirePermissionsStatus {
        val currentActivity = activity
            ?: return getStatus(phoneAccountEnabled, pushCompiledIn)

        val missing = ArrayList<String>()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(
                appContext,
                Manifest.permission.POST_NOTIFICATIONS,
            ) != PackageManager.PERMISSION_GRANTED
        ) {
            missing.add(Manifest.permission.POST_NOTIFICATIONS)
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S &&
            ContextCompat.checkSelfPermission(
                appContext,
                Manifest.permission.BLUETOOTH_CONNECT,
            ) != PackageManager.PERMISSION_GRANTED
        ) {
            missing.add(Manifest.permission.BLUETOOTH_CONNECT)
        }

        if (missing.isNotEmpty()) {
            val deferred = CompletableDeferred<Unit>()
            // A request made while the dialog of another is open takes its place: the first still gets its answer
            pendingRequest?.complete(Unit)
            pendingRequest = deferred
            ActivityCompat.requestPermissions(
                currentActivity,
                missing.toTypedArray(),
                REQUEST_CODE_PERMISSIONS,
            )
            deferred.await()
        }

        return getStatus(phoneAccountEnabled, pushCompiledIn)
    }

    override fun openBatteryOptimizationSettings() {
        val intent = Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        startSettingsWithFallback(intent)
    }

    override fun openFullScreenIntentSettings() {
        val intent = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            Intent(Settings.ACTION_MANAGE_APP_USE_FULL_SCREEN_INTENT).apply {
                data = Uri.fromParts("package", appContext.packageName, null)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
        } else {
            Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).apply {
                putExtra(Settings.EXTRA_APP_PACKAGE, appContext.packageName)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
        }
        startSettingsWithFallback(intent)
    }

    private fun startSettingsWithFallback(primary: Intent) {
        try {
            appContext.startActivity(primary)
        } catch (_: ActivityNotFoundException) {
            val fallback = Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS).apply {
                data = Uri.fromParts("package", appContext.packageName, null)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            try {
                appContext.startActivity(fallback)
            } catch (_: RuntimeException) {
                // Settings activity unavailable on headless test images.
            }
        } catch (_: RuntimeException) {
            // Settings activity unavailable on headless test images.
        }
    }

    override fun onRequestPermissionsResult(
        requestCode: Int,
        permissions: Array<out String>,
        grantResults: IntArray,
    ): Boolean {
        if (requestCode != REQUEST_CODE_PERMISSIONS) {
            return false
        }
        pendingRequest?.complete(Unit)
        pendingRequest = null
        return true
    }

    companion object {
        private const val REQUEST_CODE_PERMISSIONS = 41201
    }
}
