package org.neopbx.app

import android.app.ActivityManager
import android.app.AlarmManager
import android.app.ApplicationExitInfo
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import android.content.pm.ServiceInfo
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.os.SystemClock
import android.provider.Settings
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel

/**
 * The channel org.neopbx.app/stay_connected: without push the app rings only while it runs, so a
 * foreground service keeps it running while somebody is signed in (docs/mobile.md, "Without push").
 * Dart says when it is wanted and what the notification says; both are kept on the phone, so that the
 * service comes back after a restart or an update before Dart runs.
 */
object StayConnected {
    private const val CHANNEL = "org.neopbx.app/stay_connected"
    private const val OFFLINE_ID = 41302
    private const val TAG = "StayConnected"

    private const val CHECK_MS = 4 * 60_000L

    /** Without the right to exact alarms Android wakes a sleeping phone about every 9 minutes at most. */
    private const val CHECK_INEXACT_MS = 10 * 60_000L

    private var channel: MethodChannel? = null
    private val main = Handler(Looper.getMainLooper())

    fun attach(context: Context, messenger: BinaryMessenger) {
        val app = context.applicationContext
        channel = MethodChannel(messenger, CHANNEL).also {
            it.setMethodCallHandler { call, result ->
                when (call.method) {
                    "start" -> {
                        prefs(app).edit()
                            .putBoolean("wanted", true)
                            .putString("channel", call.argument<String>("channel"))
                            .putString("title", call.argument<String>("title"))
                            .putString("text", call.argument<String>("text"))
                            .putString("offline", call.argument<String>("offline"))
                            .putString("offlineText", call.argument<String>("offlineText"))
                            .apply()
                        result.success(start(app))
                    }
                    "stop" -> {
                        prefs(app).edit().putBoolean("wanted", false).apply()
                        cancelCheck(app)
                        clearOffline(app)
                        app.stopService(Intent(app, StayConnectedService::class.java))
                        result.success(null)
                    }
                    "askBattery" -> result.success(askBattery(app))
                    "missedSince" -> result.success(missedSince(app))
                    else -> result.notImplemented()
                }
            }
        }
    }

    fun prefs(context: Context): SharedPreferences =
        context.getSharedPreferences("stay_connected", Context.MODE_PRIVATE)

    fun wanted(context: Context) = prefs(context).getBoolean("wanted", false)

    /**
     * Since when nothing rang, in milliseconds since 1970, when the person opens the app after it was
     * stopped; null when it ran, or was away no longer than between two looks. Android lets an app that was
     * stopped by force say nothing before that.
     */
    private fun missedSince(context: Context): Long? = MissedCalls.since(
        wanted = wanted(context),
        serviceRan = StayConnectedReceiver.started,
        lastRan = prefs(context).getLong("ran", 0),
        now = System.currentTimeMillis(),
        upFor = SystemClock.elapsedRealtime(),
    )

    fun ran(context: Context) = prefs(context).edit().putLong("ran", System.currentTimeMillis()).apply()

    /** Starts the service, or gives the running one its new notification. */
    fun start(context: Context): Boolean = try {
        ContextCompat.startForegroundService(context, Intent(context, StayConnectedService::class.java))
        true
    } catch (e: RuntimeException) {
        // From the background Android allows it after a restart or an update and from an exact alarm; where
        // it still does not, the person is told: only opening the app helps then
        Log.w(TAG, "not started", e)
        sayOffline(context)
        false
    }

    fun sayOffline(context: Context) {
        val prefs = prefs(context)
        val title = prefs.getString("offline", null) ?: return
        val manager = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        manager.notify(OFFLINE_ID, StayConnectedService.notification(context, title, prefs.getString("offlineText", null), runs = false))
    }

    fun clearOffline(context: Context) {
        (context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager).cancel(OFFLINE_ID)
    }

    /** Asks Dart whether every phone system still answers; [done] once it knows or after [limitMs]. */
    fun check(limitMs: Long, done: () -> Unit) {
        var open = true
        val finish = Runnable {
            if (open) {
                open = false
                done()
            }
        }
        main.postDelayed(finish, limitMs)
        val to = channel ?: return
        to.invokeMethod(
            "check",
            null,
            object : MethodChannel.Result {
                override fun success(result: Any?) = finish.run()
                override fun error(code: String, message: String?, details: Any?) = finish.run()
                override fun notImplemented() = finish.run()
            },
        )
    }

    /**
     * The next look at the connection. A sleeping phone stops the app's own timers, so the registration
     * would run out; an alarm wakes it for the few seconds a new one takes. An exact one may also start the
     * service again when Android ended the app (Android 12 and later).
     */
    fun scheduleCheck(context: Context) {
        val alarms = context.getSystemService(Context.ALARM_SERVICE) as AlarmManager
        val now = SystemClock.elapsedRealtime()
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.S || alarms.canScheduleExactAlarms()) {
            alarms.setExactAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, now + CHECK_MS, checkIntent(context))
        } else {
            alarms.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, now + CHECK_INEXACT_MS, checkIntent(context))
        }
    }

    private fun cancelCheck(context: Context) {
        (context.getSystemService(Context.ALARM_SERVICE) as AlarmManager).cancel(checkIntent(context))
    }

    private fun checkIntent(context: Context) = PendingIntent.getBroadcast(
        context,
        0,
        Intent(context, StayConnectedReceiver::class.java).setAction(StayConnectedReceiver.CHECK),
        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
    )

    fun power(context: Context) = context.getSystemService(Context.POWER_SERVICE) as PowerManager

    /** Android's own question whether the app may run in the background; false when there is none to ask. */
    private fun askBattery(context: Context): Boolean {
        if (power(context).isIgnoringBatteryOptimizations(context.packageName)) return false
        return try {
            @Suppress("BatteryLife") // Not in a store's build: the app's only way to ring is its connection
            val ask = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS)
            context.startActivity(
                ask.setData(Uri.fromParts("package", context.packageName, null)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            )
            true
        } catch (_: RuntimeException) {
            false
        }
    }
}

/** Holds the app's process, and with it the Flutter engine and its connections. */
class StayConnectedService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        try {
            val prefs = StayConnected.prefs(this)
            ServiceCompat.startForeground(
                this,
                NOTIFICATION_ID,
                notification(this, prefs.getString("title", null) ?: "NeoPBX", prefs.getString("text", null)),
                if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE else 0,
            )
        } catch (e: RuntimeException) {
            Log.w("StayConnected", "no foreground service", e)
            stopSelf()
            return START_NOT_STICKY
        }
        if (!StayConnected.wanted(this)) {
            stopSelf()
            return START_NOT_STICKY
        }
        StayConnected.clearOffline(this)
        StayConnected.ran(this)
        StayConnectedReceiver.started = true
        // Started by a restart, an update or Android itself: the engine signs in without a screen
        MainActivity.startEngineInBackground(this)
        StayConnected.scheduleCheck(this)
        return START_STICKY
    }

    companion object {
        private const val CHANNEL_ID = "org.neopbx.app.connection"
        private const val NOTIFICATION_ID = 41301

        fun notification(context: Context, title: String, text: String?, runs: Boolean = true): Notification {
            val manager = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            // Low: no sound, no icon in front of the calls' own
            manager.createNotificationChannel(
                NotificationChannel(CHANNEL_ID, StayConnected.prefs(context).getString("channel", null) ?: "NeoPBX", NotificationManager.IMPORTANCE_LOW)
                    .apply { setShowBadge(false) },
            )
            val open = PendingIntent.getActivity(
                context,
                0,
                Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
            return NotificationCompat.Builder(context, CHANNEL_ID)
                .setSmallIcon(R.drawable.ic_stat_neopbx)
                .setColor(ContextCompat.getColor(context, R.color.neopbx_notification_accent))
                .setContentTitle(title)
                .setContentText(text)
                .setContentIntent(open)
                .setOngoing(runs)
                .setAutoCancel(!runs)
                .setShowWhen(false)
                .setSilent(true)
                .setCategory(NotificationCompat.CATEGORY_SERVICE)
                .setVisibility(NotificationCompat.VISIBILITY_SECRET)
                .build()
        }
    }
}

/** Brings the service back after a restart of the phone and an update of the app, and looks at the connection. */
class StayConnectedReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val app = context.applicationContext
        if (!StayConnected.wanted(app)) return
        when (intent.action) {
            Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED -> StayConnected.start(app)
            CHECK -> {
                // The person ended the app with Android's Stop button: it stays ended until they open it
                if (stoppedByPerson(app)) return StayConnected.sayOffline(app)
                StayConnected.scheduleCheck(app)
                StayConnected.start(app)
                // The phone stays awake until every phone system answered, at most this long
                val awake = StayConnected.power(app).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "neopbx:check")
                awake.acquire(LIMIT_MS + 1000)
                val pending = goAsync()
                StayConnected.check(LIMIT_MS) {
                    if (awake.isHeld) awake.release()
                    pending.finish()
                }
            }
        }
    }

    private fun stoppedByPerson(context: Context): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R || started) return false
        val manager = context.getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager
        val last = manager.getHistoricalProcessExitReasons(context.packageName, 0, 1).firstOrNull()
        return last != null && MissedCalls.stopped(last.reason == ApplicationExitInfo.REASON_USER_REQUESTED, last.description)
    }

    companion object {
        const val CHECK = "org.neopbx.app.CHECK_CONNECTION"

        /** A broadcast may take 10 seconds. */
        private const val LIMIT_MS = 8_000L

        /** Whether the service ran in this process: then nobody ended it. */
        @Volatile var started = false
    }
}
