package org.neopbx.telecom

import android.content.ComponentName
import android.content.Context
import android.media.AudioManager
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.telecom.Connection
import android.telecom.ConnectionRequest
import android.telecom.ConnectionService
import android.telecom.DisconnectCause
import android.telecom.PhoneAccount
import android.telecom.PhoneAccountHandle
import android.telecom.TelecomManager
import android.telecom.VideoProfile
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap

/**
 * Self-managed ConnectionService integrating NeoPBX calls with Android Telecom.
 */
class TelecomConnectionService : ConnectionService() {

    private val mainHandler = Handler(Looper.getMainLooper())

    override fun onCreateIncomingConnection(
        connectionManagerPhoneAccount: PhoneAccountHandle?,
        request: ConnectionRequest?,
    ): Connection {
        val extras = request?.extras ?: Bundle.EMPTY
        val explicitCallId = extras.getString(EXTRA_CALL_ID)
        val callId = explicitCallId ?: UUID.randomUUID().toString()
        val coordinator = TelecomRuntime.getCoordinator(applicationContext)
        val managed = coordinator.getCall(callId)
        if (explicitCallId != null && managed == null) {
            // The call already ended before Telecom bound ConnectionService.
            return Connection.createCanceledConnection()
        }

        val handle = managed?.handle
            ?: extras.getString(EXTRA_HANDLE)
            ?: request?.address?.schemeSpecificPart
            ?: ""
        val displayName = managed?.displayName ?: extras.getString(EXTRA_DISPLAY_NAME)
        val hasVideo = managed?.hasVideo ?: extras.getBoolean(EXTRA_HAS_VIDEO, false)

        val connection = TelecomCallConnection(
            callId = callId,
            coordinator = coordinator,
            onDestroyed = { destroyedId, destroyed ->
                ConnectionRegistry.remove(destroyedId, destroyed)
            },
        )
        connection.applyMetadata(handle = handle, displayName = displayName, hasVideo = hasVideo)
        // Return incoming connections in STATE_RINGING so Telecom's handleCreateConnectionComplete
        // agrees with Connection.state, then register and sync any earlier answer/hold/end once
        // ConnectionService has attached the framework listener.
        connection.setRinging()
        mainHandler.post {
            attachAndSyncConnection(callId, connection, coordinator)
        }
        return connection
    }

    override fun onCreateIncomingConnectionFailed(
        connectionManagerPhoneAccount: PhoneAccountHandle?,
        request: ConnectionRequest?,
    ) {
        val extras = request?.extras ?: return
        val callId = extras.getString(EXTRA_CALL_ID) ?: return
        val retryCount = extras.getInt(EXTRA_RETRY_COUNT, 0)
        val appContext = applicationContext
        val coordinator = TelecomRuntime.getCoordinator(appContext)
        // Android Telecom rejects a second incoming call while the first call's asynchronous
        // ringing-to-active transition is still in flight in system_server, and a call that comes
        // right after another ended while it still counts the ended one. Retry once Telecom
        // accepts another incoming call rather than dropping the new call prematurely.
        if (shouldDeferIncomingConnectionFailure(
                retryCount = retryCount,
                hasCall = coordinator.getCall(callId) != null,
                mayBlockBriefly = coordinator.mayBlockIncomingBriefly(callId),
            )
        ) {
            scheduleIncomingRetry(
                appContext = appContext,
                callId = callId,
                nextRetryCount = retryCount + 1,
                deadlineMs = incomingRetryDeadline(
                    extras.getLong(EXTRA_RETRY_DEADLINE, 0L),
                    SystemClock.elapsedRealtime(),
                ),
            )
            return
        }
        coordinator.onSystemConnectionFailed(callId)
    }

    override fun onCreateOutgoingConnection(
        connectionManagerPhoneAccount: PhoneAccountHandle?,
        request: ConnectionRequest?,
    ): Connection {
        val extras = request?.extras ?: Bundle.EMPTY
        val explicitCallId = extras.getString(EXTRA_CALL_ID)
        val callId = explicitCallId ?: UUID.randomUUID().toString()
        val handle = extras.getString(EXTRA_HANDLE) ?: request?.address?.schemeSpecificPart ?: ""
        val displayName = extras.getString(EXTRA_DISPLAY_NAME)
        val hasVideo = extras.getBoolean(
            EXTRA_HAS_VIDEO,
            request?.videoState == VideoProfile.STATE_BIDIRECTIONAL,
        )

        val coordinator = TelecomRuntime.getCoordinator(applicationContext)
        if (explicitCallId != null && coordinator.getCall(callId) == null) {
            return Connection.createCanceledConnection()
        }
        coordinator.onSystemOutgoingCallCreated(callId, handle, hasVideo)
        val managed = coordinator.getCall(callId)
        val connection = TelecomCallConnection(
            callId = callId,
            coordinator = coordinator,
            onDestroyed = { destroyedId, destroyed ->
                ConnectionRegistry.remove(destroyedId, destroyed)
            },
        )
        connection.applyMetadata(
            handle = managed?.handle ?: handle,
            displayName = managed?.displayName ?: displayName,
            hasVideo = managed?.hasVideo ?: hasVideo,
        )
        connection.setDialing()
        mainHandler.post {
            attachAndSyncConnection(callId, connection, coordinator)
        }
        return connection
    }

    override fun onCreateOutgoingConnectionFailed(
        connectionManagerPhoneAccount: PhoneAccountHandle?,
        request: ConnectionRequest?,
    ) {
        val callId = request?.extras?.getString(EXTRA_CALL_ID) ?: return
        TelecomRuntime.getCoordinator(applicationContext).onSystemConnectionFailed(callId)
    }

    companion object {
        const val ACCOUNT_ID = "neopbx_self_managed"
        const val EXTRA_CALL_ID = "org.neopbx.telecom.EXTRA_CALL_ID"
        const val EXTRA_HANDLE = "org.neopbx.telecom.EXTRA_HANDLE"
        const val EXTRA_DISPLAY_NAME = "org.neopbx.telecom.EXTRA_DISPLAY_NAME"
        const val EXTRA_HAS_VIDEO = "org.neopbx.telecom.EXTRA_HAS_VIDEO"
        const val EXTRA_RETRY_COUNT = "org.neopbx.telecom.EXTRA_RETRY_COUNT"
        const val EXTRA_RETRY_DEADLINE = "org.neopbx.telecom.EXTRA_RETRY_DEADLINE"

        private const val MAX_INCOMING_RETRIES = 2
        private const val INCOMING_RETRY_POLL_MS = 100L
        private const val INCOMING_RETRY_TIMEOUT_MS = 2500L

        private val retryHandler by lazy { Handler(Looper.getMainLooper()) }

        fun phoneAccountHandle(context: Context): PhoneAccountHandle {
            return PhoneAccountHandle(
                ComponentName(context.applicationContext, TelecomConnectionService::class.java),
                ACCOUNT_ID,
            )
        }

        internal fun buildIncomingCallExtras(
            callId: String,
            handle: String,
            handleType: WireHandleType,
            displayName: String?,
            hasVideo: Boolean,
            retryCount: Int = 0,
            retryDeadlineMs: Long = 0L,
        ): Bundle {
            val scheme = when (handleType) {
                WireHandleType.PHONE_NUMBER -> PhoneAccount.SCHEME_TEL
                WireHandleType.GENERIC, WireHandleType.EMAIL -> PhoneAccount.SCHEME_SIP
            }
            val addressUri = Uri.fromParts(scheme, handle.ifBlank { "unknown" }, null)
            return Bundle().apply {
                putString(EXTRA_CALL_ID, callId)
                putString(EXTRA_HANDLE, handle)
                putString(EXTRA_DISPLAY_NAME, displayName)
                putBoolean(EXTRA_HAS_VIDEO, hasVideo)
                putInt(EXTRA_RETRY_COUNT, retryCount)
                putLong(EXTRA_RETRY_DEADLINE, retryDeadlineMs)
                putParcelable(TelecomManager.EXTRA_INCOMING_CALL_ADDRESS, addressUri)
                if (hasVideo) {
                    putInt(
                        TelecomManager.EXTRA_INCOMING_VIDEO_STATE,
                        VideoProfile.STATE_BIDIRECTIONAL,
                    )
                }
            }
        }

        /** When the retries of a call end: set at its first refusal and kept for the later ones. */
        internal fun incomingRetryDeadline(earlierMs: Long, nowMs: Long): Long =
            if (earlierMs > 0L) earlierMs else nowMs + INCOMING_RETRY_TIMEOUT_MS

        internal fun shouldDeferIncomingConnectionFailure(
            retryCount: Int,
            hasCall: Boolean,
            mayBlockBriefly: Boolean,
        ): Boolean {
            return retryCount < MAX_INCOMING_RETRIES && hasCall && mayBlockBriefly
        }

        private fun scheduleIncomingRetry(
            appContext: Context,
            callId: String,
            nextRetryCount: Int,
            deadlineMs: Long,
        ) {
            retryHandler.postDelayed(
                {
                    val coordinator = TelecomRuntime.getCoordinator(appContext)
                    val current = coordinator.getCall(callId) ?: return@postDelayed
                    if (ConnectionRegistry.get(callId) != null) {
                        return@postDelayed
                    }
                    val telecomManager =
                        appContext.getSystemService(Context.TELECOM_SERVICE) as TelecomManager
                    val accountHandle = phoneAccountHandle(appContext)
                    val permitted = try {
                        telecomManager.isIncomingCallPermitted(accountHandle)
                    } catch (_: RuntimeException) {
                        true
                    }
                    if (!permitted) {
                        if (SystemClock.elapsedRealtime() < deadlineMs) {
                            scheduleIncomingRetry(appContext, callId, nextRetryCount, deadlineMs)
                        } else {
                            coordinator.onSystemConnectionFailed(callId)
                        }
                        return@postDelayed
                    }
                    val retryExtras = buildIncomingCallExtras(
                        callId = current.callId,
                        handle = current.handle,
                        handleType = current.handleType,
                        displayName = current.displayName,
                        hasVideo = current.hasVideo,
                        retryCount = nextRetryCount,
                        retryDeadlineMs = deadlineMs,
                    )
                    try {
                        telecomManager.addNewIncomingCall(accountHandle, retryExtras)
                    } catch (_: SecurityException) {
                        coordinator.onSystemConnectionFailed(callId)
                    } catch (_: UnsupportedOperationException) {
                        coordinator.onSystemConnectionFailed(callId)
                    }
                },
                INCOMING_RETRY_POLL_MS,
            )
        }

        internal fun attachAndSyncConnection(
            callId: String,
            connection: TelecomCallConnection,
            coordinator: TelecomCoordinator,
        ) {
            if (connection.state == Connection.STATE_DISCONNECTED) {
                return
            }
            if (ConnectionRegistry.get(callId) === connection) {
                return
            }
            ConnectionRegistry.put(callId, connection)
            val current = coordinator.getCall(callId)
            if (current == null) {
                connection.disconnectWithReason(WireEndReason.LOCAL_ENDED)
                return
            }
            if (connection.state == Connection.STATE_DISCONNECTED) {
                ConnectionRegistry.remove(callId, connection)
                return
            }
            connection.applyMetadata(
                handle = current.handle,
                displayName = current.displayName,
                hasVideo = current.hasVideo,
            )
            when {
                current.isHeld -> {
                    if (connection.state == Connection.STATE_RINGING ||
                        connection.state == Connection.STATE_DIALING
                    ) {
                        connection.setActive()
                    }
                    if (connection.state != Connection.STATE_HOLDING &&
                        connection.state != Connection.STATE_DISCONNECTED
                    ) {
                        connection.setOnHold()
                    }
                }
                current.isConnected -> {
                    if (connection.state != Connection.STATE_ACTIVE &&
                        connection.state != Connection.STATE_DISCONNECTED
                    ) {
                        connection.setActive()
                    }
                }
            }
        }
    }
}

/** Process-wide active Connection lookup keyed by callId. */
internal object ConnectionRegistry {
    private val connections = ConcurrentHashMap<String, TelecomCallConnection>()

    fun put(callId: String, connection: TelecomCallConnection) {
        connections[callId] = connection
    }

    fun get(callId: String): TelecomCallConnection? = connections[callId]

    fun remove(callId: String, connection: TelecomCallConnection? = null) {
        if (connection == null) {
            connections.remove(callId)
        } else {
            connections.remove(callId, connection)
        }
    }
}

/** Production [TelecomPlatformPort] backed by Android's [TelecomManager]. */
class AndroidTelecomAdapter(context: Context) : TelecomPlatformPort {
    private val appContext = context.applicationContext
    private val telecomManager =
        appContext.getSystemService(Context.TELECOM_SERVICE) as TelecomManager
    private val accountHandle: PhoneAccountHandle =
        TelecomConnectionService.phoneAccountHandle(appContext)
    @Volatile
    private var accountRegistered = false

    override fun registerPhoneAccount(config: WireTelecomConfig) {
        var capabilities = PhoneAccount.CAPABILITY_SELF_MANAGED
        if (config.supportsVideo) {
            capabilities = capabilities or PhoneAccount.CAPABILITY_VIDEO_CALLING
        }
        val extras = Bundle().apply {
            putBoolean(PhoneAccount.EXTRA_LOG_SELF_MANAGED_CALLS, config.includesCallsInRecents)
        }
        val account = PhoneAccount.Builder(accountHandle, config.appName)
            .setCapabilities(capabilities)
            .setExtras(extras)
            .addSupportedUriScheme(PhoneAccount.SCHEME_TEL)
            .addSupportedUriScheme(PhoneAccount.SCHEME_SIP)
            .build()
        try {
            telecomManager.registerPhoneAccount(account)
            accountRegistered = true
        } catch (_: SecurityException) {
            accountRegistered = false
        } catch (_: UnsupportedOperationException) {
            accountRegistered = false
        }
    }

    override fun isPhoneAccountEnabled(): Boolean {
        return try {
            val account = telecomManager.getPhoneAccount(accountHandle)
            account != null || accountRegistered
        } catch (_: SecurityException) {
            accountRegistered
        }
    }

    override fun addNewIncomingCall(
        callId: String,
        handle: String,
        handleType: WireHandleType,
        displayName: String?,
        hasVideo: Boolean,
    ): Boolean {
        ensureRegistered()
        val extras = TelecomConnectionService.buildIncomingCallExtras(
            callId = callId,
            handle = handle,
            handleType = handleType,
            displayName = displayName,
            hasVideo = hasVideo,
        )
        return try {
            telecomManager.addNewIncomingCall(accountHandle, extras)
            CallDiagnostics.record("telecom_add_incoming")
            true
        } catch (error: SecurityException) {
            // Device or emulator without full telecom telephony stack still shows notification.
            CallDiagnostics.record("telecom_add_incoming_refused", error.javaClass.simpleName)
            false
        } catch (error: UnsupportedOperationException) {
            // Handled via notification fallback on headless emulators.
            CallDiagnostics.record("telecom_add_incoming_refused", error.javaClass.simpleName)
            false
        }
    }

    override fun placeOutgoingCall(
        callId: String,
        handle: String,
        handleType: WireHandleType,
        displayName: String?,
        hasVideo: Boolean,
    ): Boolean {
        ensureRegistered()
        val callExtras = Bundle().apply {
            putString(TelecomConnectionService.EXTRA_CALL_ID, callId)
            putString(TelecomConnectionService.EXTRA_HANDLE, handle)
            putString(TelecomConnectionService.EXTRA_DISPLAY_NAME, displayName)
            putBoolean(TelecomConnectionService.EXTRA_HAS_VIDEO, hasVideo)
        }
        val extras = Bundle().apply {
            putParcelable(TelecomManager.EXTRA_PHONE_ACCOUNT_HANDLE, accountHandle)
            putBundle(TelecomManager.EXTRA_OUTGOING_CALL_EXTRAS, callExtras)
            if (hasVideo) {
                putInt(TelecomManager.EXTRA_START_CALL_WITH_VIDEO_STATE, VideoProfile.STATE_BIDIRECTIONAL)
            }
        }
        return try {
            telecomManager.placeCall(buildAddressUri(handle, handleType), extras)
            CallDiagnostics.record("telecom_place_call")
            true
        } catch (error: SecurityException) {
            // Handled gracefully when MANAGE_OWN_CALLS is restricted on emulator images.
            CallDiagnostics.record("telecom_place_call_refused", error.javaClass.simpleName)
            false
        } catch (error: UnsupportedOperationException) {
            // Handled gracefully on devices without telephony.
            CallDiagnostics.record("telecom_place_call_refused", error.javaClass.simpleName)
            false
        }
    }

    override fun telecomAudioRoutes(): Pair<List<WireAudioRoute>, WireAudioRoute?>? =
        TelecomAudioRoutes.snapshot()

    override fun requestTelecomAudioRoute(routeId: String): Boolean? =
        TelecomAudioRoutes.request(routeId)

    override fun updateConnection(
        callId: String,
        displayName: String?,
        handle: String?,
        hasVideo: Boolean?,
        supportsHolding: Boolean?,
    ) {
        ConnectionRegistry.get(callId)?.applyMetadata(
            handle = handle,
            displayName = displayName,
            hasVideo = hasVideo,
            supportsHolding = supportsHolding,
        )
    }

    override fun markConnectionDialing(callId: String) {
        ConnectionRegistry.get(callId)?.setDialing()
    }

    override fun markConnectionActive(callId: String) {
        ConnectionRegistry.get(callId)?.setActive()
    }

    override fun markConnectionHeld(callId: String, held: Boolean) {
        val connection = ConnectionRegistry.get(callId) ?: return
        if (held) {
            connection.setOnHold()
        } else {
            connection.setActive()
        }
    }

    override fun markConnectionMuted(callId: String, muted: Boolean) {
        // The app mutes its calls itself. Android's own switch, set by a headset or a car, silences all
        // of them and has to be opened again
        if (muted) return
        val audio = appContext.getSystemService(Context.AUDIO_SERVICE) as? AudioManager ?: return
        if (audio.isMicrophoneMute) audio.isMicrophoneMute = false
    }

    override fun disconnectConnection(callId: String, reason: WireEndReason) {
        ConnectionRegistry.get(callId)?.disconnectWithReason(reason)
    }

    private fun ensureRegistered() {
        if (!accountRegistered) {
            registerPhoneAccount(TelecomRuntime.getCoordinator(appContext).currentConfig())
        }
    }

    private fun buildAddressUri(handle: String, handleType: WireHandleType): Uri {
        val scheme = when (handleType) {
            WireHandleType.PHONE_NUMBER -> PhoneAccount.SCHEME_TEL
            WireHandleType.GENERIC, WireHandleType.EMAIL -> PhoneAccount.SCHEME_SIP
        }
        return Uri.fromParts(scheme, handle.ifBlank { "unknown" }, null)
    }
}
