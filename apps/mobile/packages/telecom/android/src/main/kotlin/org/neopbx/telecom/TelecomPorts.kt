package org.neopbx.telecom

/** Domain exception converted to Pigeon [FlutterError] at the plugin boundary. */
class TelecomError(val code: String, override val message: String) : RuntimeException(message) {
    fun toFlutterError(): FlutterError = FlutterError(code, message, null)
}

/** Internal typed event emitted by [TelecomCoordinator] to Flutter. */
sealed interface TelecomEvent {
    data class CallAnswered(val callId: String) : TelecomEvent
    data class CallEnded(val callId: String, val reason: WireEndReason) : TelecomEvent
    data class CallHeld(val callId: String, val held: Boolean) : TelecomEvent
    data class CallMuted(val callId: String, val muted: Boolean) : TelecomEvent
    data class CallDtmf(val callId: String, val digits: String) : TelecomEvent
    data class CallsGrouped(val callId: String, val groupWithCallId: String?) : TelecomEvent
    data class CallsSwapped(val activeCallId: String, val heldCallId: String) : TelecomEvent
    data class OutgoingCallStarted(
        val callId: String,
        val handle: String,
        val hasVideo: Boolean,
    ) : TelecomEvent
    data class AudioSessionStateChanged(val active: Boolean) : TelecomEvent
    data class AudioRoutesChanged(
        val routes: List<WireAudioRoute>,
        val current: WireAudioRoute?,
    ) : TelecomEvent
    data class ProximityChanged(val isNear: Boolean) : TelecomEvent
    data class PushTokensChanged(val tokens: WirePushTokens) : TelecomEvent
    data class PushWakeReceived(
        val payload: WirePushWakePayload,
        val provisionalCallId: String?,
    ) : TelecomEvent
}

/** Parses push relay data maps (FCM data messages or simulated maps). */
object PushMessageParser {
    fun parse(data: Map<String, String>): WirePushWakePayload? {
        val handle = sanitizeField(data["handle"]) ?: return null
        val serverId = sanitizeField(data["server_id"]) ?: sanitizeField(data["serverId"]) ?: ""
        val kindRaw = (sanitizeField(data["kind"], maxLength = 64) ?: "incoming_call").lowercase()
        // The relay's kinds are incoming_call, ended_elsewhere, message, voicemail, fax and knock
        // (docs/push-relay.md). A kind this app does not know never rings.
        val kind = when (kindRaw) {
            "incoming_call", "call" -> WirePushWakeKind.INCOMING_CALL
            "ended_elsewhere", "call_ended_elsewhere", "cancel" ->
                WirePushWakeKind.CALL_ENDED_ELSEWHERE
            "message", "voicemail", "fax", "knock", "alert", "chat", "missed" -> WirePushWakeKind.ALERT
            else -> return null
        }
        val callId = sanitizeField(data["call_id"]) ?: sanitizeField(data["callId"])
        val alreadyEnded = parseBool(data["already_ended"] ?: data["alreadyEnded"])
        val hasVideo = parseBool(data["has_video"] ?: data["hasVideo"])
        return WirePushWakePayload(
            handle = handle,
            serverId = serverId,
            kind = kind,
            callId = callId,
            alreadyEnded = alreadyEnded,
            hasVideo = hasVideo,
        )
    }

    private fun sanitizeField(raw: String?, maxLength: Int = 256): String? {
        if (raw == null) return null
        val cleaned = buildString(raw.length) {
            for (ch in raw) {
                if (ch.code >= 0x20 && ch.code != 0x7F) {
                    append(ch)
                }
            }
        }.trim()
        if (cleaned.isEmpty()) return null
        return if (cleaned.length <= maxLength) cleaned else cleaned.substring(0, maxLength)
    }

    private fun parseBool(raw: String?): Boolean {
        if (raw == null) return false
        return raw.equals("true", ignoreCase = true) || raw == "1"
    }
}

/**
 * Keeps the last configuration Dart gave, so a push that starts the process before Dart runs
 * rings with the person's language and settings.
 */
interface TelecomConfigStore {
    fun load(): WireTelecomConfig?
    fun save(config: WireTelecomConfig)
}

object NoTelecomConfigStore : TelecomConfigStore {
    override fun load(): WireTelecomConfig? = null
    override fun save(config: WireTelecomConfig) = Unit
}

/** Compile-time swappable Android push backend (FCM when google-services.json exists, stub otherwise). */
interface AndroidPushBackend {
    val isCompiledIn: Boolean
    fun fetchToken(onToken: (String?) -> Unit)
}

/** Abstraction over Android TelecomManager and self-managed ConnectionService. */
interface TelecomPlatformPort {
    fun registerPhoneAccount(config: WireTelecomConfig)
    fun isPhoneAccountEnabled(): Boolean

    /** Hands an incoming call to Telecom; false when Telecom refused it (no telecom on the device). */
    fun addNewIncomingCall(
        callId: String,
        handle: String,
        handleType: WireHandleType,
        displayName: String?,
        hasVideo: Boolean,
    ): Boolean

    /** Hands an outgoing call to Telecom; false when Telecom refused it. */
    fun placeOutgoingCall(
        callId: String,
        handle: String,
        handleType: WireHandleType,
        displayName: String?,
        hasVideo: Boolean,
    ): Boolean

    /**
     * The routes Telecom reports for the call's connection, or null while no connection reported
     * any. While Telecom carries the call, these are the routes the call really uses.
     */
    fun telecomAudioRoutes(): Pair<List<WireAudioRoute>, WireAudioRoute?>? = null

    /** Asks Telecom for a route: null without a reporting connection, false for an unknown route. */
    fun requestTelecomAudioRoute(routeId: String): Boolean? = null
    fun updateConnection(
        callId: String,
        displayName: String?,
        handle: String?,
        hasVideo: Boolean?,
        supportsHolding: Boolean? = null,
    )
    fun markConnectionDialing(callId: String)
    fun markConnectionActive(callId: String)
    fun markConnectionHeld(callId: String, held: Boolean)
    fun markConnectionMuted(callId: String, muted: Boolean)
    fun disconnectConnection(callId: String, reason: WireEndReason)
}

/** Abstraction over incoming and ongoing call notifications and the foreground service. */
interface NotificationPort {
    fun ensureChannels(config: WireTelecomConfig)
    fun showIncomingCallNotification(
        callId: String,
        callerName: String,
        handle: String,
        hasVideo: Boolean,
        picture: ByteArray? = null,
    )
    fun showOngoingCallNotification(
        callId: String,
        callerName: String,
        handle: String,
        isHeld: Boolean,
        isMuted: Boolean,
        picture: ByteArray? = null,
    )
    fun cancelCallNotification(callId: String)
    fun stopForegroundIfIdle()
}

/** Abstraction over Android AudioManager communication devices and audio focus. */
interface AudioRouterPort {
    fun setOnRoutesChanged(listener: (List<WireAudioRoute>, WireAudioRoute?) -> Unit)
    fun setOnAudioFocusChanged(listener: (Boolean) -> Unit)
    fun acquireAudioFocus(): Boolean
    fun abandonAudioFocus()
    fun getAvailableRoutes(): List<WireAudioRoute>
    fun getCurrentRoute(): WireAudioRoute?
    fun selectRoute(routeId: String): Boolean
}

/** Abstraction over proximity screen-off wake lock and proximity sensor. */
interface ProximityPort {
    fun setOnProximityChanged(listener: (Boolean) -> Unit)
    fun setEnabled(enabled: Boolean)
}

/** Abstraction over runtime permissions, battery optimization and settings intents. */
interface PermissionsPort {
    fun getStatus(phoneAccountEnabled: Boolean, pushCompiledIn: Boolean): WirePermissionsStatus
    suspend fun requestPermissions(
        phoneAccountEnabled: Boolean,
        pushCompiledIn: Boolean,
    ): WirePermissionsStatus
    fun openBatteryOptimizationSettings()
    fun openFullScreenIntentSettings()
}

/** The wake and Wi-Fi locks a ringing or running call holds. */
interface CallLocksPort {
    fun acquire()
    fun release()
}

object NoCallLocks : CallLocksPort {
    override fun acquire() = Unit
    override fun release() = Unit
}
