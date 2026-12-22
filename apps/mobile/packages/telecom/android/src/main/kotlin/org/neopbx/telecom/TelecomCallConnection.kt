package org.neopbx.telecom

import android.bluetooth.BluetoothDevice
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.telecom.CallAudioState
import android.telecom.CallEndpoint
import android.telecom.Connection
import android.telecom.DisconnectCause
import android.telecom.TelecomManager
import android.telecom.VideoProfile
import java.util.concurrent.Executor

/**
 * Self-managed Android Telecom Connection representing one NeoPBX call.
 *
 * Bridges system actions (answer, reject, hold/unhold from another app or cellular call,
 * disconnect, DTMF, audio endpoint and mute updates) to [TelecomCoordinator].
 */
class TelecomCallConnection(
    val callId: String,
    private val coordinator: TelecomCoordinator,
    private val onDestroyed: (String, TelecomCallConnection) -> Unit,
) : Connection() {

    private val mainHandler = Handler(Looper.getMainLooper())
    private val bluetoothDevices = HashMap<String, BluetoothDevice>()

    init {
        connectionProperties = PROPERTY_SELF_MANAGED
        connectionCapabilities =
            CAPABILITY_HOLD or CAPABILITY_SUPPORT_HOLD or CAPABILITY_MUTE
        audioModeIsVoip = true
    }

    fun applyMetadata(
        handle: String?,
        displayName: String?,
        hasVideo: Boolean?,
        supportsHolding: Boolean? = null,
    ) {
        if (!handle.isNullOrEmpty()) {
            val scheme = if (handle.contains("@")) "sip" else "tel"
            setAddress(Uri.fromParts(scheme, handle, null), TelecomManager.PRESENTATION_ALLOWED)
        }
        if (!displayName.isNullOrEmpty()) {
            setCallerDisplayName(displayName, TelecomManager.PRESENTATION_ALLOWED)
        }
        if (hasVideo != null) {
            videoState = if (hasVideo) {
                VideoProfile.STATE_BIDIRECTIONAL
            } else {
                VideoProfile.STATE_AUDIO_ONLY
            }
        }
        if (supportsHolding != null) {
            connectionCapabilities = if (supportsHolding) {
                connectionCapabilities or CAPABILITY_HOLD or CAPABILITY_SUPPORT_HOLD
            } else {
                connectionCapabilities and (CAPABILITY_HOLD or CAPABILITY_SUPPORT_HOLD).inv()
            }
        }
    }

    fun disconnectWithReason(reason: WireEndReason) {
        if (state == STATE_DISCONNECTED) {
            return
        }
        setDisconnected(DisconnectCause(mapDisconnectCause(reason)))
        destroyConnection()
    }

    private fun destroyConnection() {
        val remainingRoutes = TelecomAudioRoutes.clear(this)
        // Android looks a connection up and then uses it, on the main thread. Destroyed on
        // another thread in between, it is null there and the app crashes.
        if (Looper.myLooper() == Looper.getMainLooper()) destroy() else mainHandler.post { destroy() }
        onDestroyed(callId, this)
        if (remainingRoutes != null) {
            coordinator.onTelecomAudioRoutesChanged(remainingRoutes)
        }
    }

    internal fun mainExecutor(): Executor = Executor { runnable -> mainHandler.post(runnable) }

    internal fun bluetoothDeviceFor(address: String): BluetoothDevice? =
        synchronized(bluetoothDevices) { bluetoothDevices[address] }

    override fun onShowIncomingCallUi() {
        TelecomConnectionService.attachAndSyncConnection(callId, this, coordinator)
        coordinator.onShowIncomingCallUi(callId)
    }

    override fun onAnswer() {
        CallDiagnostics.record("telecom_answer")
        setActive()
        coordinator.onSystemAnswer(callId)
    }

    override fun onAnswer(videoState: Int) {
        CallDiagnostics.record("telecom_answer")
        this.videoState = videoState
        setActive()
        coordinator.onSystemAnswer(callId)
    }

    override fun onReject() {
        CallDiagnostics.record("telecom_reject")
        setDisconnected(DisconnectCause(DisconnectCause.REJECTED))
        destroyConnection()
        coordinator.onSystemDecline(callId)
    }

    override fun onReject(rejectReason: Int) {
        onReject()
    }

    override fun onReject(replyMessage: String?) {
        onReject()
    }

    override fun onDisconnect() {
        CallDiagnostics.record("telecom_disconnect")
        setDisconnected(DisconnectCause(DisconnectCause.LOCAL))
        destroyConnection()
        coordinator.onSystemDisconnect(callId, WireEndReason.LOCAL_ENDED)
    }

    override fun onAbort() {
        CallDiagnostics.record("telecom_abort")
        setDisconnected(DisconnectCause(DisconnectCause.CANCELED))
        destroyConnection()
        coordinator.onSystemDisconnect(callId, WireEndReason.FAILED)
    }

    override fun onHold() {
        CallDiagnostics.record("telecom_hold")
        setOnHold()
        coordinator.onSystemHold(callId, true)
    }

    override fun onUnhold() {
        CallDiagnostics.record("telecom_unhold")
        setActive()
        coordinator.onSystemHold(callId, false)
    }

    override fun onPlayDtmfTone(c: Char) {
        coordinator.onSystemDtmf(callId, c.toString())
    }

    override fun onSilence() {
        // The volume key while it rings: the ring stops, the call keeps ringing on screen.
        CallDiagnostics.record("telecom_silence")
        coordinator.onSystemSilence(callId)
    }

    override fun onCallEndpointChanged(callEndpoint: CallEndpoint) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            super.onCallEndpointChanged(callEndpoint)
            val id = TelecomAudioRoutes.ENDPOINT_PREFIX + callEndpoint.identifier.toString()
            val type = TelecomAudioRoutes.typeOfEndpoint(callEndpoint.endpointType)
            val name = callEndpoint.endpointName.toString().trim()
            val endpoint = TelecomAudioRoutes.Endpoint(
                id = id,
                type = type,
                name = name.ifEmpty { TelecomAudioRoutes.defaultEndpointName(type) },
            )
            CallDiagnostics.record("telecom_endpoint", "type=${type.name.lowercase()}")
            coordinator.onTelecomAudioRoutesChanged(
                TelecomAudioRoutes.update(
                    connection = this,
                    newRoutes = null,
                    newCurrentId = id,
                    currentEndpoint = endpoint,
                    currentNative = callEndpoint,
                ),
            )
        }
    }

    override fun onAvailableCallEndpointsChanged(availableEndpoints: MutableList<CallEndpoint>) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            super.onAvailableCallEndpointsChanged(availableEndpoints)
            val natives = LinkedHashMap<String, Any>()
            val mapped = availableEndpoints.map { endpoint ->
                val id = TelecomAudioRoutes.ENDPOINT_PREFIX + endpoint.identifier.toString()
                natives[id] = endpoint
                val type = TelecomAudioRoutes.typeOfEndpoint(endpoint.endpointType)
                val name = endpoint.endpointName.toString().trim()
                TelecomAudioRoutes.Endpoint(
                    id = id,
                    type = type,
                    name = name.ifEmpty { TelecomAudioRoutes.defaultEndpointName(type) },
                )
            }
            CallDiagnostics.record(
                "telecom_endpoints",
                "types=" + mapped.joinToString(",") { it.type.name.lowercase() },
            )
            coordinator.onTelecomAudioRoutesChanged(TelecomAudioRoutes.update(this, mapped, null, natives))
        }
    }

    override fun onMuteStateChanged(isMuted: Boolean) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            super.onMuteStateChanged(isMuted)
            CallDiagnostics.record("telecom_mute", "muted=$isMuted")
            coordinator.onSystemMute(callId, isMuted)
        }
    }

    @Deprecated("Deprecated in Android API 34 in favor of onCallEndpointChanged")
    @Suppress("DEPRECATION")
    override fun onCallAudioStateChanged(state: CallAudioState?) {
        super.onCallAudioStateChanged(state)
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.UPSIDE_DOWN_CAKE && state != null) {
            val devices = state.supportedBluetoothDevices.toList()
            synchronized(bluetoothDevices) {
                bluetoothDevices.clear()
                for (device in devices) bluetoothDevices[device.address] = device
            }
            val (routes, current) = TelecomAudioRoutes.fromAudioState(
                supportedRouteMask = state.supportedRouteMask,
                route = state.route,
                bluetooth = devices.map { it.address to bluetoothName(it) },
                activeBluetooth = state.activeBluetoothDevice?.address,
            )
            CallDiagnostics.record(
                "telecom_audio_state",
                "route=${state.route} mask=${state.supportedRouteMask} muted=${state.isMuted}",
            )
            coordinator.onTelecomAudioRoutesChanged(TelecomAudioRoutes.update(this, routes, current))
            coordinator.onSystemMute(callId, state.isMuted)
        }
    }

    private fun bluetoothName(device: BluetoothDevice): String? {
        return try {
            device.name
        } catch (_: SecurityException) {
            // BLUETOOTH_CONNECT not granted (Android 12 and later).
            null
        }
    }

    companion object {
        fun mapDisconnectCause(reason: WireEndReason): Int {
            return when (reason) {
                WireEndReason.REMOTE_ENDED -> DisconnectCause.REMOTE
                WireEndReason.LOCAL_ENDED -> DisconnectCause.LOCAL
                WireEndReason.ANSWERED_ELSEWHERE -> DisconnectCause.ANSWERED_ELSEWHERE
                WireEndReason.DECLINED -> DisconnectCause.REJECTED
                WireEndReason.DECLINED_ELSEWHERE -> DisconnectCause.REJECTED
                WireEndReason.UNANSWERED -> DisconnectCause.MISSED
                WireEndReason.FAILED -> DisconnectCause.ERROR
            }
        }
    }
}
