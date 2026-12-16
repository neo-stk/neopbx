package org.neopbx.app

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioDeviceInfo
import android.media.AudioManager
import android.media.MediaDataSource
import android.media.MediaPlayer
import android.os.Build
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel

/**
 * Plays WAV bytes from memory with scrubbing and speed, without writing audio
 * files to disk or serving them over a local socket.
 *
 * org.neopbx.app/recording_audio (call recordings) routes to the earpiece or
 * speaker itself. org.neopbx.app/voicemail_audio (voicemail and greetings)
 * is built with [ownsRoute] false: the telecom package picks the output, and
 * the audio attributes come from Dart (the app's audio session, as just_audio
 * took them): media on the phone, spoken media from the car (#967).
 */
class RecordingAudio(
    private val context: Context,
    private val channel: String = CHANNEL,
    private val ownsRoute: Boolean = true,
) {
    private var player: MediaPlayer? = null
    private var dataSource: ByteArrayDataSource? = null
    private var useSpeaker: Boolean = false
    private var routeActive: Boolean = false
    private var speed: Float = 1f
    private var bytes: ByteArray? = null
    private var usage: Int = AudioAttributes.USAGE_VOICE_COMMUNICATION
    private var contentType: Int = AudioAttributes.CONTENT_TYPE_SPEECH
    private val audioManager: AudioManager
        get() = context.getSystemService(Context.AUDIO_SERVICE) as AudioManager

    init {
        // Remove any leftover cache files from older builds.
        try {
            context.cacheDir
                .listFiles()
                ?.filter { it.name.startsWith("neopbx_rec_") && it.name.endsWith(".wav") }
                ?.forEach { it.delete() }
        } catch (_: Exception) {
        }
    }

    fun attach(messenger: BinaryMessenger) {
        MethodChannel(messenger, channel).setMethodCallHandler { call, result ->
            when (call.method) {
                "load" -> {
                    val bytes = call.argument<ByteArray>("bytes")
                    val speaker = call.argument<Boolean>("speaker") ?: useSpeaker
                    if (bytes == null || bytes.isEmpty()) {
                        result.error("bad_arguments", "audio bytes are needed", null)
                    } else {
                        takeAttributes(call)
                        load(bytes, speaker, result)
                    }
                }
                "play" -> {
                    applyRoute(useSpeaker)
                    try {
                        if (takeAttributes(call) && player != null) {
                            // Attributes count only from prepare: the same
                            // bytes again, at the same place.
                            val at = player?.currentPosition ?: 0
                            preparePlayer()
                            player?.seekTo(at)
                        }
                        val p = player
                        if (p != null && p.playbackParams.speed != speed) {
                            // A speed other than zero starts a prepared or paused player.
                            p.playbackParams = p.playbackParams.setSpeed(speed)
                        } else {
                            p?.start()
                        }
                        result.success(null)
                    } catch (e: Exception) {
                        result.error("play_failed", e.message, null)
                    }
                }
                "pause" -> {
                    try {
                        if (player?.isPlaying == true) player?.pause()
                        resetRoute()
                        result.success(null)
                    } catch (e: Exception) {
                        result.error("pause_failed", e.message, null)
                    }
                }
                "seek" -> {
                    val pos = call.argument<Int>("positionMs") ?: 0
                    try {
                        player?.seekTo(pos.coerceAtLeast(0))
                        result.success(null)
                    } catch (e: Exception) {
                        result.error("seek_failed", e.message, null)
                    }
                }
                "setSpeed" -> {
                    val next = (call.argument<Double>("speed") ?: 1.0).toFloat()
                    speed = if (next > 0f) next else 1f
                    try {
                        val p = player
                        if (p?.isPlaying == true) {
                            p.playbackParams = p.playbackParams.setSpeed(speed)
                        }
                        result.success(null)
                    } catch (e: Exception) {
                        result.error("speed_failed", e.message, null)
                    }
                }
                "setRoute" -> {
                    val speaker = call.argument<Boolean>("speaker") ?: false
                    useSpeaker = speaker
                    if (player?.isPlaying == true) {
                        applyRoute(speaker)
                    }
                    result.success(null)
                }
                "position" -> {
                    val p = player
                    if (p == null) {
                        result.success(mapOf("positionMs" to 0, "durationMs" to 0, "playing" to false))
                    } else {
                        result.success(
                            mapOf(
                                "positionMs" to p.currentPosition,
                                "durationMs" to p.duration,
                                "playing" to p.isPlaying,
                            ),
                        )
                    }
                }
                "stop" -> {
                    releasePlayer()
                    result.success(null)
                }
                else -> result.notImplemented()
            }
        }
    }

    /** Takes "usage" and "contentType" when the call has them; true when they changed. */
    private fun takeAttributes(call: MethodCall): Boolean {
        val nextUsage = call.argument<Int>("usage") ?: return false
        val nextContent = call.argument<Int>("contentType") ?: contentType
        val changed = nextUsage != usage || nextContent != contentType
        usage = nextUsage
        contentType = nextContent
        return changed
    }

    private fun load(audio: ByteArray, speaker: Boolean, result: MethodChannel.Result) {
        releasePlayer()
        useSpeaker = speaker
        try {
            bytes = audio.copyOf()
            preparePlayer()
            result.success(mapOf("durationMs" to (player?.duration ?: 0)))
        } catch (e: Exception) {
            releasePlayer()
            result.error("load_failed", e.message, null)
        }
    }

    private fun preparePlayer() {
        val audio = bytes ?: return
        releaseMediaPlayer()
        val source = ByteArrayDataSource(audio)
        dataSource = source
        player = MediaPlayer().apply {
            setAudioAttributes(buildAttributes())
            setDataSource(source)
            setOnCompletionListener { resetRoute() }
            prepare()
        }
    }

    private fun buildAttributes(): AudioAttributes =
        AudioAttributes.Builder()
            .setUsage(usage)
            .setContentType(contentType)
            .build()

    @Suppress("DEPRECATION")
    private fun applyRoute(speaker: Boolean) {
        if (!ownsRoute) return
        routeActive = true
        val am = audioManager
        am.mode = AudioManager.MODE_IN_COMMUNICATION
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            val devices = am.availableCommunicationDevices
            val target = if (speaker) {
                devices.firstOrNull { it.type == AudioDeviceInfo.TYPE_BUILTIN_SPEAKER }
            } else {
                devices.firstOrNull {
                    it.type == AudioDeviceInfo.TYPE_BLE_HEADSET ||
                        it.type == AudioDeviceInfo.TYPE_BLUETOOTH_SCO ||
                        it.type == AudioDeviceInfo.TYPE_WIRED_HEADSET ||
                        it.type == AudioDeviceInfo.TYPE_WIRED_HEADPHONES ||
                        it.type == AudioDeviceInfo.TYPE_USB_HEADSET
                } ?: devices.firstOrNull { it.type == AudioDeviceInfo.TYPE_BUILTIN_EARPIECE }
            }
            if (target != null) {
                am.setCommunicationDevice(target)
            } else {
                am.clearCommunicationDevice()
            }
        } else {
            am.isSpeakerphoneOn = speaker
        }
    }

    @Suppress("DEPRECATION")
    private fun resetRoute() {
        if (!routeActive) return
        routeActive = false
        val am = audioManager
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            am.clearCommunicationDevice()
        } else {
            am.isSpeakerphoneOn = false
        }
        am.mode = AudioManager.MODE_NORMAL
    }

    fun releasePlayer() {
        releaseMediaPlayer()
        bytes?.fill(0)
        bytes = null
        resetRoute()
    }

    private fun releaseMediaPlayer() {
        try {
            player?.stop()
        } catch (_: Exception) {
        }
        try {
            player?.release()
        } catch (_: Exception) {
        }
        player = null
        try {
            dataSource?.close()
        } catch (_: Exception) {
        }
        dataSource = null
    }

    private class ByteArrayDataSource(private var data: ByteArray?) : MediaDataSource() {
        override fun readAt(position: Long, buffer: ByteArray, offset: Int, size: Int): Int {
            val src = data ?: return -1
            if (size == 0) return 0
            if (position < 0 || position >= src.size) return -1
            val available = (src.size - position).toInt()
            val toRead = minOf(size, available)
            System.arraycopy(src, position.toInt(), buffer, offset, toRead)
            return toRead
        }

        override fun getSize(): Long = data?.size?.toLong() ?: -1L

        // The owner wipes the bytes; a new player may read them again.
        override fun close() {
            data = null
        }
    }

    companion object {
        const val CHANNEL = "org.neopbx.app/recording_audio"
        const val VOICEMAIL_CHANNEL = "org.neopbx.app/voicemail_audio"
    }
}
