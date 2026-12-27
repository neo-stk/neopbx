package org.neopbx.app

import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.view.KeyEvent
import io.flutter.embedding.android.FlutterFragmentActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.embedding.engine.FlutterEngineCache
import io.flutter.embedding.engine.dart.DartExecutor
import org.neopbx.telecom.TelecomRuntime

class MainActivity : FlutterFragmentActivity() {
    private val browserSignIn = BrowserSignIn(this)
    private val passkeySignIn = PasskeySignIn(this)
    private val enrolment = Enrolment(this)
    private val diagnostics = Diagnostics(this)
    private val dialClipboard by lazy { DialClipboard(this) }

    override fun onCreate(savedInstanceState: Bundle?) {
        // Telecom owns Android audio focus, mode and communication device routing;
        // disable FlutterWebRTC's internal AudioSwitch so it never steals focus.
        com.cloudwebrtc.webrtc.audio.AudioSwitchManager.setAudioSessionManagementEnabled(false)
        val channels = ensureEngine(applicationContext)
        channels.bindActivity(this)
        super.onCreate(savedInstanceState)
        // Fail closed for app-switcher snapshots before Flutter renders frame 1.
        channels.appSecurity.applyProtection(enabled = true, blockScreenshots = false)
        browserSignIn.registerLauncher()
        enrolment.registerLaunchers()
        if (enrolment.handleIntent(intent)) {
            clearConsumedIntent(intent)
        } else {
            channels.chatNotifications.handleIntent(intent)
        }
    }

    override fun getCachedEngineId(): String = ENGINE_ID

    override fun shouldDestroyEngineWithHost(): Boolean = false

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        // Per-activity UI channels; process-wide channels live on the cached engine in [ProcessChannels].
        val messenger = flutterEngine.dartExecutor.binaryMessenger
        browserSignIn.attach(messenger)
        passkeySignIn.attach(messenger)
        enrolment.attach(messenger)
        diagnostics.attach(messenger)
        dialClipboard.attach(messenger)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        if (browserSignIn.handleRedirect(intent) || enrolment.handleIntent(intent)) {
            clearConsumedIntent(intent)
        } else {
            processChannels?.chatNotifications?.handleIntent(intent)
        }
    }

    private fun clearConsumedIntent(consumed: Intent?) {
        consumed?.data = null
        setIntent(Intent(Intent.ACTION_MAIN))
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent?): Boolean {
        if (keyCode == KeyEvent.KEYCODE_VOLUME_DOWN ||
            keyCode == KeyEvent.KEYCODE_VOLUME_UP ||
            keyCode == KeyEvent.KEYCODE_VOLUME_MUTE
        ) {
            if (TelecomRuntime.getCoordinator(applicationContext).silenceRingingCalls()) {
                return true
            }
        }
        return super.onKeyDown(keyCode, event)
    }

    override fun onPause() {
        browserSignIn.onActivityPaused()
        super.onPause()
    }

    override fun onResume() {
        super.onResume()
        browserSignIn.onActivityResumed()
    }

    @Deprecated("Overrides FlutterFragmentActivity.onActivityResult for document/camera pickers and contacts.")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        val channels = processChannels
        if (channels != null) {
            if (channels.chatPlatform.handleActivityResult(requestCode, resultCode, data)) return
            if (channels.deviceContacts.handleActivityResult(requestCode, resultCode)) return
        }
        @Suppress("DEPRECATION")
        super.onActivityResult(requestCode, resultCode, data)
    }

    override fun onRequestPermissionsResult(
        requestCode: Int,
        permissions: Array<out String>,
        grantResults: IntArray,
    ) {
        val channels = processChannels
        if (channels != null && channels.deviceContacts.handlePermissionsResult(requestCode, permissions, grantResults)) {
            return
        }
        if (channels != null && channels.chatPlatform.handlePermissionsResult(requestCode, grantResults)) {
            return
        }
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        channels?.permissions?.handleRequestResult(requestCode, grantResults)
    }

    override fun onDestroy() {
        browserSignIn.detach()
        passkeySignIn.detach()
        enrolment.detach()
        diagnostics.detach()
        dialClipboard.detach()
        processChannels?.let { channels ->
            channels.recordingAudio.releasePlayer()
            channels.voicemailAudio.releasePlayer()
            channels.unbindActivity(this)
        }
        super.onDestroy()
    }

    private class ProcessChannels(private val appContext: Context) {
        val permissions = Permissions(appContext)
        val appSecurity = AppSecurity()
        val chatPlatform = ChatPlatform(appContext)
        val chatNotifications = ChatNotifications(appContext)
        val deviceContacts = DeviceContacts(appContext)
        val recordingAudio = RecordingAudio(appContext)
        val voicemailAudio = RecordingAudio(appContext, RecordingAudio.VOICEMAIL_CHANNEL, ownsRoute = false)
        val installKey = InstallKey(appContext)
        val phonePlatform = PhonePlatform(appContext)
        val managedAuthorities = ManagedAuthorities(appContext)

        fun attach(engine: FlutterEngine) {
            val messenger = engine.dartExecutor.binaryMessenger
            permissions.attach(messenger)
            appSecurity.attach(messenger)
            chatPlatform.attach(messenger)
            chatNotifications.attach(messenger)
            deviceContacts.attach(messenger)
            recordingAudio.attach(messenger)
            voicemailAudio.attach(messenger)
            installKey.attach(messenger)
            phonePlatform.attach(messenger)
            managedAuthorities.attach(messenger)
            DirectBuild.attach(appContext, messenger)
        }

        fun bindActivity(activity: MainActivity) {
            permissions.bindActivity(activity)
            appSecurity.bindActivity(activity)
            chatPlatform.bindActivity(activity)
            chatNotifications.bindActivity(activity)
            deviceContacts.bindActivity(activity)
        }

        fun unbindActivity(activity: MainActivity) {
            permissions.unbindActivity(activity)
            appSecurity.unbindActivity(activity)
            chatPlatform.unbindActivity(activity)
            chatNotifications.unbindActivity(activity)
            deviceContacts.unbindActivity(activity)
        }
    }

    companion object {
        private const val ENGINE_ID = "org.neopbx.app.engine"
        private var processChannels: ProcessChannels? = null

        /**
         * Starts the engine without a screen, for a push that arrives while the app is closed
         * (set as [TelecomRuntime.backgroundEngineStarter] by [NeoPbxApplication]).
         */
        fun startEngineInBackground(context: Context) {
            ensureEngine(context)
        }

        /**
         * The app's Flutter engine, which runs the calls (SIP and WebRTC in Dart), belongs to the
         * process, not to this activity. Android destroys a background activity when it needs the
         * memory (and "Don't keep activities" always does); an engine destroyed with it would end
         * every call. The call's foreground service keeps the process, so the engine, its
         * process-wide platform channels and the call live on, and the next activity attaches to
         * the same engine again without leaking the destroyed activity.
         */
        @Synchronized
        private fun ensureEngine(context: Context): ProcessChannels {
            val appContext = context.applicationContext
            val cache = FlutterEngineCache.getInstance()
            val existingChannels = processChannels
            if (cache.contains(ENGINE_ID) && existingChannels != null) {
                return existingChannels
            }
            val channels = existingChannels ?: ProcessChannels(appContext).also {
                processChannels = it
            }
            if (!cache.contains(ENGINE_ID)) {
                val engine = FlutterEngine(appContext)
                channels.attach(engine)
                engine.dartExecutor.executeDartEntrypoint(DartExecutor.DartEntrypoint.createDefault())
                cache.put(ENGINE_ID, engine)
            }
            return channels
        }
    }
}
