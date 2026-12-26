package org.neopbx.telecom

import android.app.NotificationManager
import android.content.Context
import android.media.AudioAttributes
import android.media.AudioManager
import android.media.MediaPlayer
import android.media.Ringtone
import android.media.RingtoneManager
import android.net.Uri
import android.os.Build
import android.os.VibrationAttributes
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import android.provider.Settings
import java.io.File
import java.io.FileInputStream

/**
 * Rings for an incoming call. Telecom does not ring for a self-managed ConnectionService: the
 * app must (android.telecom.ConnectionService, "Telecom will NOT play a ringtone or post a
 * notification for your app"). The call notification's channel is silent, so this is the one
 * ring.
 *
 * It follows the phone: the ring tone plays on the ring stream (its volume), not at all in
 * silent or vibrate mode or when Do Not Disturb holds calls back, and it vibrates as the phone
 * vibrates for calls.
 */
class AndroidCallRinger(context: Context) : RingerPort {
    private val appContext = context.applicationContext
    private val audioManager = appContext.getSystemService(Context.AUDIO_SERVICE) as AudioManager
    private val notificationManager =
        appContext.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
    private val lock = Any()
    private var player: MediaPlayer? = null
    private var fallbackRingtone: Ringtone? = null
    private var vibrating = false

    @Volatile
    private var soundPath: String? = null

    @Volatile
    private var vibrateAllowed = true

    override fun setPreferences(soundPath: String?, vibrate: Boolean) {
        this.soundPath = soundPath?.takeIf { it.isNotBlank() }
        this.vibrateAllowed = vibrate
    }

    override fun start() {
        synchronized(lock) {
            if (player != null || fallbackRingtone != null || vibrating) return
            val decision = decide(
                RingInputs(
                    ringerMode = audioManager.ringerMode,
                    interruptionFilter = notificationManager.currentInterruptionFilter,
                    callsAllowedInPriority = callsAllowedInPriority(),
                    ringVolume = audioManager.getStreamVolume(AudioManager.STREAM_RING),
                    vibrateWhenRinging = vibrateWhenRinging(),
                    appVibrates = vibrateAllowed,
                    sdk = Build.VERSION.SDK_INT,
                ),
            )
            CallDiagnostics.record(
                "ringer_start",
                "sound=${decision.sound} vibrate=${decision.vibrate} mode=${audioManager.ringerMode} " +
                    "filter=${notificationManager.currentInterruptionFilter}",
            )
            if (decision.sound) startSound()
            if (decision.vibrate) {
                try {
                    startVibration()
                } catch (error: RuntimeException) {
                    CallDiagnostics.record("ringer_vibrate_failed", error.javaClass.simpleName)
                }
            }
        }
    }

    override fun stop() {
        synchronized(lock) {
            val wasRinging = player != null || fallbackRingtone != null || vibrating
            player?.let {
                try {
                    it.stop()
                } catch (_: IllegalStateException) {
                    // Not prepared yet.
                }
                it.release()
            }
            player = null
            fallbackRingtone?.let {
                try {
                    it.stop()
                } catch (_: RuntimeException) {
                    // Best-effort stop.
                }
            }
            fallbackRingtone = null
            if (vibrating) {
                vibrator()?.cancel()
                vibrating = false
            }
            if (wasRinging) CallDiagnostics.record("ringer_stop")
        }
    }

    private fun startSound() {
        val attributes = AudioAttributes.Builder()
            .setUsage(AudioAttributes.USAGE_NOTIFICATION_RINGTONE)
            .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
            .build()
        val file = soundPath?.let { File(it) }?.takeIf { it.isFile }

        // Settings.System.DEFAULT_RINGTONE_URI goes through SettingsProvider's ringtone cache,
        // avoiding READ_MEDIA_AUDIO on user-chosen external audio files. Fall back to the actual
        // URI and then RingtoneManager (which delegates unreadable content URIs to SystemUI).
        val defaultUri = Settings.System.DEFAULT_RINGTONE_URI
        val actualUri = try {
            RingtoneManager.getActualDefaultRingtoneUri(appContext, RingtoneManager.TYPE_RINGTONE)
        } catch (_: RuntimeException) {
            null
        }
        val sources = mutableListOf<(MediaPlayer) -> Unit>()
        if (file != null) sources.add { mp -> FileInputStream(file).use { mp.setDataSource(it.fd) } }
        for (uri in listOfNotNull(defaultUri, actualUri).distinct()) {
            sources.add { mp -> mp.setDataSource(appContext, uri) }
        }
        playFirst(attributes, sources, actualUri ?: defaultUri)
    }

    /** Plays the first of [sources] that can be played, else [fallbackUri] as a Ringtone. */
    private fun playFirst(attributes: AudioAttributes, sources: List<(MediaPlayer) -> Unit>, fallbackUri: Uri?) {
        for ((i, source) in sources.withIndex()) {
            val next = { playFirst(attributes, sources.drop(i + 1), fallbackUri) }
            if (tryStartMediaPlayer(attributes, source, next)) return
        }
        if (fallbackUri == null) return
        try {
            val ringtone = RingtoneManager.getRingtone(appContext, fallbackUri) ?: return
            ringtone.audioAttributes = attributes
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                ringtone.isLooping = true
            }
            ringtone.play()
            fallbackRingtone = ringtone
        } catch (error: RuntimeException) {
            CallDiagnostics.record("ringer_failed", error.javaClass.simpleName)
        }
    }

    private fun tryStartMediaPlayer(
        attributes: AudioAttributes,
        configureSource: (MediaPlayer) -> Unit,
        onFailed: () -> Unit,
    ): Boolean {
        val mp = MediaPlayer()
        return try {
            mp.setAudioAttributes(attributes)
            configureSource(mp)
            mp.isLooping = true
            mp.setOnPreparedListener { prepared ->
                synchronized(lock) {
                    if (player === prepared) prepared.start()
                }
            }
            mp.setOnErrorListener { failed, what, extra ->
                CallDiagnostics.record("ringer_error", "what=$what extra=$extra")
                // Audio the phone cannot play fails only here, while it is prepared.
                synchronized(lock) {
                    if (player === failed) {
                        player = null
                        failed.release()
                        onFailed()
                    }
                }
                true
            }
            player = mp
            mp.prepareAsync()
            true
        } catch (error: Exception) {
            CallDiagnostics.record("ringer_failed", error.javaClass.simpleName)
            mp.release()
            player = null
            false
        }
    }

    private fun startVibration() {
        val vibrator = vibrator() ?: return
        if (!vibrator.hasVibrator()) return
        val effect = VibrationEffect.createWaveform(VIBRATION_PATTERN, 0)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            // The ringtone usage makes Android apply the person's ring vibration setting.
            vibrator.vibrate(effect, VibrationAttributes.createForUsage(VibrationAttributes.USAGE_RINGTONE))
        } else {
            @Suppress("DEPRECATION")
            vibrator.vibrate(
                effect,
                AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_NOTIFICATION_RINGTONE)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                    .build(),
            )
        }
        vibrating = true
    }

    private fun vibrator(): Vibrator? {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            (appContext.getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as? VibratorManager)?.defaultVibrator
        } else {
            @Suppress("DEPRECATION")
            appContext.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator
        }
    }

    private fun callsAllowedInPriority(): Boolean {
        val policy = try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                // consolidatedNotificationPolicy needs no Do Not Disturb policy access permission
                // and includes active automatic/scheduled Zen rules.
                notificationManager.consolidatedNotificationPolicy
            } else {
                notificationManager.notificationPolicy
            }
        } catch (_: SecurityException) {
            return false
        } ?: return false
        val callsCategory = policy.priorityCategories and
            NotificationManager.Policy.PRIORITY_CATEGORY_CALLS != 0
        // A caller of a phone system is no starred contact of the phone: only "anyone" lets
        // it through.
        return callsCategory && policy.priorityCallSenders == NotificationManager.Policy.PRIORITY_SENDERS_ANY
    }

    private fun vibrateWhenRinging(): Boolean {
        return try {
            @Suppress("DEPRECATION")
            Settings.System.getInt(appContext.contentResolver, Settings.System.VIBRATE_WHEN_RINGING, 0) != 0
        } catch (_: RuntimeException) {
            false
        }
    }

    data class RingInputs(
        val ringerMode: Int,
        val interruptionFilter: Int,
        val callsAllowedInPriority: Boolean,
        val ringVolume: Int,
        val vibrateWhenRinging: Boolean,
        val appVibrates: Boolean,
        val sdk: Int,
    )

    data class RingDecision(val sound: Boolean, val vibrate: Boolean)

    companion object {
        private val VIBRATION_PATTERN = longArrayOf(0L, 1000L, 1000L)

        /** Whether the phone, as it is set now, lets a call ring out loud and vibrate. */
        fun decide(inputs: RingInputs): RingDecision {
            val dndAllows = when (inputs.interruptionFilter) {
                NotificationManager.INTERRUPTION_FILTER_NONE,
                NotificationManager.INTERRUPTION_FILTER_ALARMS -> false
                NotificationManager.INTERRUPTION_FILTER_PRIORITY -> inputs.callsAllowedInPriority
                else -> true
            }
            if (!dndAllows || inputs.ringerMode == AudioManager.RINGER_MODE_SILENT) {
                return RingDecision(sound = false, vibrate = false)
            }
            val sound = inputs.ringerMode == AudioManager.RINGER_MODE_NORMAL && inputs.ringVolume > 0
            // From Android 13 the system itself applies the ring vibration setting to
            // vibrations with the ringtone usage; before, it is a setting the app reads.
            val phoneVibrates = inputs.ringerMode == AudioManager.RINGER_MODE_VIBRATE ||
                inputs.sdk >= Build.VERSION_CODES.TIRAMISU ||
                inputs.vibrateWhenRinging
            return RingDecision(sound = sound, vibrate = phoneVibrates && inputs.appVibrates)
        }
    }
}

/** Rings for an incoming call. */
interface RingerPort {
    fun setPreferences(soundPath: String?, vibrate: Boolean)
    fun start()
    fun stop()
}

object NoRinger : RingerPort {
    override fun setPreferences(soundPath: String?, vibrate: Boolean) = Unit
    override fun start() = Unit
    override fun stop() = Unit
}
