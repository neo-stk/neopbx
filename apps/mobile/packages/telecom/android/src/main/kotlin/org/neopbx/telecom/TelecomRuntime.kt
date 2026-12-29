package org.neopbx.telecom

import android.content.Context
import android.content.SharedPreferences
import android.content.pm.ApplicationInfo
import android.os.Handler
import android.os.Looper
import org.json.JSONArray
import org.json.JSONObject
import org.neopbx.telecom.push.PlatformPushBackend

private class AndroidMainTimeoutScheduler : CallTimeoutScheduler {
    private val handler = Handler(Looper.getMainLooper())

    override fun schedule(delayMs: Long, task: () -> Unit): AutoCloseable {
        val runnable = Runnable { task() }
        handler.postDelayed(runnable, delayMs)
        return AutoCloseable { handler.removeCallbacks(runnable) }
    }
}

/** Keeps Dart's last call system configuration across process restarts. */
internal class SharedPreferencesConfigStore(context: Context) : TelecomConfigStore {
    private val prefs: SharedPreferences =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    override fun load(): WireTelecomConfig? {
        val raw = prefs.getString(KEY_CONFIG, null) ?: return null
        return try {
            val o = JSONObject(raw)
            WireTelecomConfig(
                appName = o.getString("appName"),
                maxCallGroups = o.getLong("maxCallGroups"),
                maxCallsPerCallGroup = o.getLong("maxCallsPerCallGroup"),
                supportsVideo = o.getBoolean("supportsVideo"),
                includesCallsInRecents = o.getBoolean("includesCallsInRecents"),
                ringtoneSound = o.optString("ringtoneSound").ifEmpty { null },
                iconAssetName = o.optString("iconAssetName").ifEmpty { null },
                provisionalCallerName = o.getString("provisionalCallerName"),
                carSupportEnabled = o.getBoolean("carSupportEnabled"),
                pushServerIds = o.optJSONArray("pushServerIds")?.let { ids ->
                    List(ids.length()) { i -> ids.getString(i) }
                },
            )
        } catch (_: Exception) {
            null
        }
    }

    override fun save(config: WireTelecomConfig) {
        val o = JSONObject()
            .put("appName", config.appName)
            .put("maxCallGroups", config.maxCallGroups)
            .put("maxCallsPerCallGroup", config.maxCallsPerCallGroup)
            .put("supportsVideo", config.supportsVideo)
            .put("includesCallsInRecents", config.includesCallsInRecents)
            .put("ringtoneSound", config.ringtoneSound ?: "")
            .put("iconAssetName", config.iconAssetName ?: "")
            .put("provisionalCallerName", config.provisionalCallerName)
            .put("carSupportEnabled", config.carSupportEnabled)
        config.pushServerIds?.let { o.put("pushServerIds", JSONArray(it)) }
        prefs.edit().putString(KEY_CONFIG, o.toString()).apply()
    }

    companion object {
        const val PREFS = "org.neopbx.telecom"
        private const val KEY_CONFIG = "config"
    }
}

/**
 * The push backend of the build, plus a test token a debug build may be given (the emulator in
 * CI has no Google Play services). A release build never takes a test token.
 */
internal class AppPushBackend(
    private val context: Context,
    private val platform: AndroidPushBackend,
) : AndroidPushBackend {
    override val isCompiledIn: Boolean
        get() = platform.isCompiledIn || testToken() != null

    override fun fetchToken(onToken: (String?) -> Unit) {
        val test = testToken()
        if (test != null) onToken(test) else platform.fetchToken(onToken)
    }

    fun testToken(): String? {
        if (!debuggable(context)) return null
        return context.getSharedPreferences(SharedPreferencesConfigStore.PREFS, Context.MODE_PRIVATE)
            .getString(KEY_TEST_TOKEN, null)
    }

    fun setTestToken(token: String) {
        context.getSharedPreferences(SharedPreferencesConfigStore.PREFS, Context.MODE_PRIVATE)
            .edit().putString(KEY_TEST_TOKEN, token).commit()
    }

    companion object {
        private const val KEY_TEST_TOKEN = "test_push_token"

        fun debuggable(context: Context): Boolean =
            context.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE != 0
    }
}

/**
 * Process-level singleton holding the Android [TelecomCoordinator] and platform adapters.
 *
 * Allows [TelecomConnectionService], [CallActionReceiver] and the optional FCM service to reach
 * the coordinator before or after a FlutterEngine attaches.
 */
object TelecomRuntime {
    @Volatile
    private var initialized = false
    private lateinit var coordinator: TelecomCoordinator
    private lateinit var permissionsAdapter: AndroidPermissionsAdapter
    private lateinit var pushBackend: AppPushBackend
    private val mainHandler by lazy { Handler(Looper.getMainLooper()) }

    @Volatile
    var androidAutoBrowsingHook: AndroidAutoBrowsingHook? = null

    /**
     * Starts the app's Flutter engine without a screen. The app sets it before any push can
     * arrive (its Application class); a push that finds no Dart listener calls it on the main
     * thread, so the app's Dart code fetches the call and registers while the phone rings (#718).
     */
    @Volatile
    var backgroundEngineStarter: ((Context) -> Unit)? = null

    /**
     * The host app's small icon for call notifications (a one-colour drawable) and the colour
     * resource of their accent, set in its Application. Without them the system's call icons.
     */
    @Volatile
    var notificationSmallIcon: Int? = null

    @Volatile
    var notificationAccentColor: Int? = null

    /** The host app's small icon for notifications, or [fallback]. */
    fun smallIcon(fallback: Int): Int = notificationSmallIcon ?: fallback

    /** The host app's accent for notifications, null for the system's. */
    fun accentColor(context: Context): Int? = notificationAccentColor?.let { color ->
        try {
            context.getColor(color)
        } catch (_: android.content.res.Resources.NotFoundException) {
            null
        }
    }

    fun getCoordinator(context: Context): TelecomCoordinator {
        ensureInitialized(context)
        return coordinator
    }

    fun getPermissionsAdapter(context: Context): AndroidPermissionsAdapter {
        ensureInitialized(context)
        return permissionsAdapter
    }

    fun getPushBackend(context: Context): AndroidPushBackend {
        ensureInitialized(context)
        return pushBackend
    }

    /**
     * One push data message, from Firebase or from a debug build's test entry: rings or ends the
     * call at once, then makes sure Dart runs to fetch what the wake is about.
     */
    fun handlePushData(context: Context, data: Map<String, String>) {
        val coordinator = getCoordinator(context)
        val payload = PushMessageParser.parse(data) ?: return
        // A push for a phone system this phone left rings nothing and starts no Dart (#869).
        if (!coordinator.handlePushPayload(payload)) return
        if (payload.kind == WirePushWakeKind.CALL_ENDED_ELSEWHERE && !coordinator.hasEventSink()) {
            // Nothing for Dart to do: the call left the screen above.
            return
        }
        ensureDartRunning(context)
    }

    /** A new push token from Firebase. */
    fun handleNewToken(context: Context, token: String?) {
        getCoordinator(context).onNewFcmToken(token)
    }

    /** Debug builds only: use [token] as this install's push token (no Play services). */
    fun useTestPushToken(context: Context, token: String): Boolean {
        if (!AppPushBackend.debuggable(context)) return false
        ensureInitialized(context)
        pushBackend.setTestToken(token)
        coordinator.onNewFcmToken(token)
        return true
    }

    private fun ensureDartRunning(context: Context) {
        val appContext = context.applicationContext
        val starter = backgroundEngineStarter ?: return
        if (coordinator.hasEventSink()) return
        if (Looper.myLooper() == Looper.getMainLooper()) {
            starter(appContext)
        } else {
            mainHandler.post { starter(appContext) }
        }
    }

    private fun ensureInitialized(context: Context) {
        if (initialized) return
        synchronized(this) {
            if (initialized) return
            val appContext = context.applicationContext
            TelecomLabels.load(appContext)
            AppVisibility.register(appContext)
            AppVisibility.addListener { visible ->
                if (visible) CallForegroundService.onAppVisible()
            }
            val telecomAdapter = AndroidTelecomAdapter(appContext)
            val notificationManager = CallNotificationManager(appContext)
            val audioRouter = AndroidAudioRouter(appContext)
            val proximityController = AndroidProximityController(appContext)
            val permissions = AndroidPermissionsAdapter(appContext)
            val push = AppPushBackend(appContext, PlatformPushBackend(appContext))

            permissionsAdapter = permissions
            pushBackend = push
            coordinator = TelecomCoordinator(
                telecomPort = telecomAdapter,
                notificationPort = notificationManager,
                audioRouterPort = audioRouter,
                proximityPort = proximityController,
                permissionsPort = permissions,
                pushBackend = push,
                locksPort = AndroidCallLocks(appContext),
                ringerPort = AndroidCallRinger(appContext),
                tonePort = AndroidCallTonePlayer(appContext),
                timeoutScheduler = AndroidMainTimeoutScheduler(),
                configStore = SharedPreferencesConfigStore(appContext),
            )
            initialized = true
        }
    }
}
