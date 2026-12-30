package org.neopbx.telecom

import java.util.UUID

/** State of a call tracked by [TelecomCoordinator]. */
data class ManagedCall(
    val callId: String,
    var handle: String,
    var handleType: WireHandleType,
    var displayName: String?,
    var hasVideo: Boolean,
    val serverId: String?,
    val isOutgoing: Boolean,
    var isConnected: Boolean = false,
    var isHeld: Boolean = false,
    var isMuted: Boolean = false,
    /** What Android itself last said of its microphone during this call: one switch for all calls. */
    var systemMuted: Boolean = false,
    /** The app opened Android's switch again: what Android says of that is not another press. */
    var systemOpened: Boolean = false,
    var groupWithCallId: String? = null,
    /** The caller's picture for the call notification, from the app. */
    var picture: ByteArray? = null,
    /** The app goes on with the call when Telecom refuses it: an emergency call, for one. */
    var goesOnWhenRefused: Boolean = false,
) {
    fun resolvedDisplayName(fallback: String): String {
        val name = displayName?.trim()
        if (!name.isNullOrEmpty()) return name
        val cleanHandle = shownHandle.trim()
        if (cleanHandle.isNotEmpty()) return cleanHandle
        return fallback
    }

    /**
     * The handle as a person knows it: a number without the server after it, which the app
     * adds where Android would take the number alone for an emergency number.
     */
    val shownHandle: String
        get() {
            val number = handle.substringBeforeLast('@')
            return if (number.isNotEmpty() && number.all { it.isDigit() || it in "*#+" }) number else handle
        }
}

/** Schedules a delayed callback for unconnected-call timeouts. */
interface CallTimeoutScheduler {
    fun schedule(delayMs: Long, task: () -> Unit): AutoCloseable
}

object NoCallTimeoutScheduler : CallTimeoutScheduler {
    override fun schedule(delayMs: Long, task: () -> Unit): AutoCloseable = AutoCloseable {}
}

/**
 * Coordinates Android Telecom connections, full-screen call notifications, audio focus/routes,
 * proximity wake lock, push wake payloads and event buffering.
 */
class TelecomCoordinator(
    private val telecomPort: TelecomPlatformPort,
    private val notificationPort: NotificationPort,
    private val audioRouterPort: AudioRouterPort,
    private val proximityPort: ProximityPort,
    private val permissionsPort: PermissionsPort,
    private val pushBackend: AndroidPushBackend,
    private val locksPort: CallLocksPort = NoCallLocks,
    private val ringerPort: RingerPort = NoRinger,
    private val tonePort: CallTonePort = NoCallTones,
    private val timeoutScheduler: CallTimeoutScheduler = NoCallTimeoutScheduler,
    private val unconnectedCallTimeoutMs: Long = DEFAULT_UNCONNECTED_CALL_TIMEOUT_MS,
    private val configStore: TelecomConfigStore = NoTelecomConfigStore,
    private val clockMs: () -> Long = System::currentTimeMillis,
) {
    private val lock = Any()
    private val notificationSyncLock = Any()
    private val calls = LinkedHashMap<String, ManagedCall>()
    private val pushKeyToCallId = LinkedHashMap<String, String>()
    private val unconnectedTimeouts = HashMap<String, AutoCloseable>()
    private val bufferedEvents = ArrayList<TelecomEvent>()

    // Wakes of the last minutes, which Dart takes when it starts: a wake that
    // starts the process may reach the engine before Dart listens.
    private val recentWakes = ArrayDeque<Pair<Long, TelecomEvent.PushWakeReceived>>()

    // Calls Android Telecom carries. Telecom then owns the audio mode, focus and route of the
    // call; the app's own AudioManager focus and routing are only for calls Telecom refused.
    private val telecomBacked = HashSet<String>()
    private var hadTelecomBackedCalls = false

    // When the last call ended here; Telecom lets go of it a moment later.
    private var lastCallEndedAtMs: Long? = null
    private var pendingTelecomRouteId: String? = null
    private var lastTelecomRouteKey: String? = null

    // Incoming calls whose ring the person silenced with a volume key.
    private val silencedCalls = HashSet<String>()
    private var playingCallWaitingTone = false

    private var config = WireTelecomConfig(
        appName = "NeoPBX",
        maxCallGroups = 2L,
        maxCallsPerCallGroup = 2L,
        supportsVideo = true,
        includesCallsInRecents = true,
        ringtoneSound = null,
        iconAssetName = null,
        provisionalCallerName = "Incoming call",
        carSupportEnabled = true,
    )

    // Whether Dart configured the call system in this process. A push that starts the process
    // rings with the stored configuration and registers the phone account itself.
    private var configuredInProcess = false

    private var eventSink: ((TelecomEvent) -> Unit)? = null
    private var activeSinkId: UUID? = null
    private val callStateListeners = LinkedHashMap<UUID, (String, ManagedCall?) -> Unit>()
    private var callBegins: (() -> Unit)? = null
    private var fcmToken: String? = null
    private var audioFocusHeld: Boolean = false

    // Android granted the focus and it was not given back, also while another app has it for a
    // moment: the call mode stays on until then.
    private var audioFocusTaken: Boolean = false

    // The next try for the focus Telecom still holds, and the call it is for.
    private var focusRetry: Pair<String, AutoCloseable>? = null

    init {
        configStore.load()?.let { config = it }
        audioRouterPort.setOnRoutesChanged { routes, current ->
            // While Telecom carries a call or reports its routes, AudioManager's view is not the call's.
            val hasTelecomCall = synchronized(lock) { telecomBacked.isNotEmpty() }
            if (!hasTelecomCall && telecomPort.telecomAudioRoutes() == null) {
                emit(TelecomEvent.AudioRoutesChanged(routes, current))
            }
        }
        audioRouterPort.setOnAudioFocusChanged { active ->
            synchronized(lock) {
                audioFocusHeld = active
            }
            emit(TelecomEvent.AudioSessionStateChanged(active))
        }
        proximityPort.setOnProximityChanged { isNear ->
            emit(TelecomEvent.ProximityChanged(isNear))
        }
    }

    fun attachEventSink(sink: (TelecomEvent) -> Unit): UUID {
        val sinkId = UUID.randomUUID()
        val pending: List<TelecomEvent>
        synchronized(lock) {
            activeSinkId = sinkId
            eventSink = sink
            pending = ArrayList(bufferedEvents)
            bufferedEvents.clear()
        }
        for (event in pending) {
            sink(event)
        }
        return sinkId
    }

    fun detachEventSink(sinkId: UUID? = null) {
        synchronized(lock) {
            if (sinkId != null && activeSinkId != sinkId) {
                return
            }
            activeSinkId = null
            eventSink = null
        }
    }

    fun rebufferEventsAtFront(events: List<TelecomEvent>) {
        if (events.isEmpty()) return
        synchronized(lock) {
            bufferedEvents.addAll(0, events)
        }
    }

    fun addCallStateListener(listener: (String, ManagedCall?) -> Unit): UUID {
        val id = UUID.randomUUID()
        synchronized(lock) {
            callStateListeners[id] = listener
        }
        return id
    }

    /** [listener] hears of every call the moment it begins, ringing or dialled, before anything else does. */
    fun onCallBegins(listener: () -> Unit) {
        synchronized(lock) { callBegins = listener }
    }

    private fun callBegan() {
        synchronized(lock) { callBegins }?.invoke()
    }

    fun removeCallStateListener(id: UUID) {
        synchronized(lock) {
            callStateListeners.remove(id)
        }
    }

    fun activeCallIds(): List<String> = synchronized(lock) { calls.keys.toList() }

    fun getCall(callId: String): ManagedCall? = synchronized(lock) { calls[callId]?.copy() }

    fun hasOtherConnectedCall(excludingCallId: String): Boolean = synchronized(lock) {
        calls.values.any { it.callId != excludingCallId && it.isConnected }
    }

    /**
     * Whether Telecom may refuse a new incoming call only for a moment: another call is
     * connected (its change from ringing to active may be on its way), or one ended just now and
     * Telecom still counts it as ringing (#887).
     */
    fun mayBlockIncomingBriefly(callId: String): Boolean = synchronized(lock) {
        val endedAt = lastCallEndedAtMs
        hasOtherConnectedCall(callId) ||
            (endedAt != null && clockMs() - endedAt in 0 until ENDED_CALL_LINGERS_MS)
    }

    fun currentConfig(): WireTelecomConfig = synchronized(lock) { config }

    fun configure(newConfig: WireTelecomConfig) {
        val merged = synchronized(lock) {
            // A config without the list of phone systems keeps the last one: Dart
            // configures before it has read which systems are signed in.
            val kept = if (newConfig.pushServerIds == null) newConfig.copy(pushServerIds = config.pushServerIds) else newConfig
            config = kept
            configuredInProcess = true
            kept
        }
        configStore.save(merged)
        notificationPort.ensureChannels(merged)
        telecomPort.registerPhoneAccount(merged)
    }

    /** Whether Dart listens for events (its engine runs and attached the plugin). */
    fun hasEventSink(): Boolean = synchronized(lock) { eventSink != null }

    private fun ensureConfiguredForPush() {
        val stored = synchronized(lock) {
            if (configuredInProcess) return
            configuredInProcess = true
            config
        }
        notificationPort.ensureChannels(stored)
        telecomPort.registerPhoneAccount(stored)
    }

    fun reportIncomingCall(request: WireIncomingCallRequest) {
        synchronized(lock) {
            ensureCapacityLocked(request.callId)
            val call = ManagedCall(
                callId = request.callId,
                handle = request.handle,
                handleType = request.handleType,
                displayName = request.displayName,
                hasVideo = request.hasVideo,
                serverId = request.serverId,
                isOutgoing = false,
            )
            calls[request.callId] = call
        }
        callBegan()
        locksPort.acquire()
        notificationPort.ensureChannels(currentConfig())
        val handed = telecomPort.addNewIncomingCall(
            callId = request.callId,
            handle = request.handle,
            handleType = request.handleType,
            displayName = request.displayName,
            hasVideo = request.hasVideo,
        )
        markTelecomBacked(request.callId, handed)
        scheduleUnconnectedTimeout(request.callId)
        // Post incoming call notification immediately so locked screens and emulators show it even
        // if TelecomConnectionService delays onShowIncomingCallUi.
        syncForegroundNotification(preferredCallId = request.callId)
        syncRinger()
    }

    fun startOutgoingCall(request: WireOutgoingCallRequest) {
        val callsToHold = mutableListOf<String>()
        synchronized(lock) {
            // An emergency call runs also as the third one, and is then a full call too
            if (!request.goesOnWhenRefused) ensureCapacityLocked(request.callId)
            for (existing in calls.values) {
                if (!existing.isHeld && existing.isConnected) {
                    existing.isHeld = true
                    callsToHold.add(existing.callId)
                }
            }
            val call = ManagedCall(
                callId = request.callId,
                handle = request.handle,
                handleType = request.handleType,
                displayName = request.displayName,
                hasVideo = request.hasVideo,
                serverId = request.serverId,
                isOutgoing = true,
                goesOnWhenRefused = request.goesOnWhenRefused,
            )
            calls[request.callId] = call
        }
        callBegan()

        for (heldId in callsToHold) {
            telecomPort.markConnectionHeld(heldId, true)
            emit(TelecomEvent.CallHeld(heldId, true))
        }

        locksPort.acquire()
        notificationPort.ensureChannels(currentConfig())
        val handed = telecomPort.placeOutgoingCall(
            callId = request.callId,
            handle = request.handle,
            handleType = request.handleType,
            displayName = request.displayName,
            hasVideo = request.hasVideo,
        )
        markTelecomBacked(request.callId, handed)
        scheduleUnconnectedTimeout(request.callId)
        acquireAudioFocusIfNeeded(request.callId)
        syncForegroundNotification(preferredCallId = request.callId)
    }

    fun updateCall(update: WireCallUpdate) {
        val snapshot: ManagedCall
        synchronized(lock) {
            val call = calls[update.callId]
                ?: throw TelecomError("call_not_found", "No active call with id ${update.callId}")
            update.displayName?.let { call.displayName = it }
            update.handle?.let { call.handle = it }
            update.handleType?.let { call.handleType = it }
            update.hasVideo?.let { call.hasVideo = it }
            update.picture?.let { call.picture = it }
            update.goesOnWhenRefused?.let { call.goesOnWhenRefused = it }
            // The app alone ends such a call, however long it rings
            if (call.goesOnWhenRefused) unconnectedTimeouts.remove(update.callId)?.close()
            snapshot = call.copy()
        }

        telecomPort.updateConnection(
            callId = snapshot.callId,
            displayName = snapshot.displayName,
            // As the call was placed: the number alone may be an emergency number to Android
            handle = snapshot.handle,
            hasVideo = snapshot.hasVideo,
            supportsHolding = update.supportsHolding,
        )
        syncForegroundNotification(preferredCallId = snapshot.callId)
        notifyCallStateChanged(snapshot.callId, snapshot)
    }

    fun reportOutgoingCallConnecting(callId: String) {
        synchronized(lock) {
            requireCallLocked(callId)
        }
        telecomPort.markConnectionDialing(callId)
    }

    fun reportCallConnected(callId: String) {
        val snapshot: ManagedCall
        val timeout: AutoCloseable?
        synchronized(lock) {
            val call = requireCallLocked(callId)
            call.isConnected = true
            call.isHeld = false
            timeout = unconnectedTimeouts.remove(callId)
            snapshot = call.copy()
        }
        timeout?.close()
        acquireAudioFocusIfNeeded(callId)
        telecomPort.markConnectionActive(callId)
        syncForegroundNotification(preferredCallId = snapshot.callId)
        notifyCallStateChanged(snapshot.callId, snapshot)
        syncRinger()
    }

    fun setHeld(callId: String, held: Boolean) {
        synchronized(lock) {
            val call = requireCallLocked(callId)
            call.isHeld = held
        }
        if (!held) acquireAudioFocusOnceFree(callId)
        telecomPort.markConnectionHeld(callId, held)
        syncForegroundNotification(preferredCallId = if (held) null else callId)
        emit(TelecomEvent.CallHeld(callId, held))
    }

    fun setMuted(callId: String, muted: Boolean) {
        synchronized(lock) {
            val call = requireCallLocked(callId)
            call.isMuted = muted
            // Android's own switch is opened with it
            if (!muted) systemOpenedLocked()
        }
        telecomPort.markConnectionMuted(callId, muted)
        syncForegroundNotification(preferredCallId = callId)
        emit(TelecomEvent.CallMuted(callId, muted))
    }

    fun swapCalls(activeCallId: String, heldCallId: String) {
        val newHeldSnapshot: ManagedCall
        val newActiveSnapshot: ManagedCall
        synchronized(lock) {
            val active = requireCallLocked(activeCallId)
            val held = requireCallLocked(heldCallId)
            active.isHeld = true
            held.isHeld = false
            held.isConnected = true
            newHeldSnapshot = active.copy()
            newActiveSnapshot = held.copy()
        }
        telecomPort.markConnectionHeld(activeCallId, true)
        telecomPort.markConnectionHeld(heldCallId, false)
        acquireAudioFocusOnceFree(heldCallId)
        syncForegroundNotification(preferredCallId = newActiveSnapshot.callId)
        emit(TelecomEvent.CallHeld(newHeldSnapshot.callId, true))
        emit(TelecomEvent.CallHeld(newActiveSnapshot.callId, false))
        emit(
            TelecomEvent.CallsSwapped(
                activeCallId = newActiveSnapshot.callId,
                heldCallId = newHeldSnapshot.callId,
            ),
        )
    }

    fun groupCalls(callId: String, groupWithCallId: String) {
        synchronized(lock) {
            val first = requireCallLocked(callId)
            val second = requireCallLocked(groupWithCallId)
            first.groupWithCallId = groupWithCallId
            second.groupWithCallId = callId
            first.isHeld = false
            second.isHeld = false
        }
        telecomPort.markConnectionActive(callId)
        telecomPort.markConnectionActive(groupWithCallId)
        acquireAudioFocusOnceFree(callId)
        acquireAudioFocusOnceFree(groupWithCallId)
        emit(TelecomEvent.CallsGrouped(callId, groupWithCallId))
    }

    fun endCall(callId: String, reason: WireEndReason) {
        val removed = synchronized(lock) {
            removeCallLocked(callId)
        } ?: return

        telecomPort.disconnectConnection(removed.callId, reason)
        syncForegroundNotification(cancelledCallId = removed.callId)
        notifyCallStateChanged(removed.callId, null)
        syncRinger()
        cleanupIfIdle()
    }

    // --- System / ConnectionService / Notification Action Callbacks ---

    fun onShowIncomingCallUi(callId: String) {
        synchronized(notificationSyncLock) {
            val snapshot: ManagedCall
            val fallback: String
            synchronized(lock) {
                val call = calls[callId] ?: return
                if (call.isConnected || call.isOutgoing) return
                snapshot = call.copy()
                fallback = config.provisionalCallerName
            }
            notificationPort.showIncomingCallNotification(
                callId = snapshot.callId,
                callerName = snapshot.resolvedDisplayName(fallback),
                handle = snapshot.shownHandle,
                hasVideo = snapshot.hasVideo,
                picture = snapshot.picture,
            )
        }
    }

    fun onSystemAnswer(callId: String) {
        val callsToHold = mutableListOf<String>()
        val snapshot: ManagedCall
        val timeout: AutoCloseable?
        synchronized(lock) {
            val call = calls[callId] ?: return
            for (other in calls.values) {
                if (other.callId != callId && !other.isHeld && other.isConnected) {
                    other.isHeld = true
                    callsToHold.add(other.callId)
                }
            }
            call.isConnected = true
            call.isHeld = false
            timeout = unconnectedTimeouts.remove(callId)
            snapshot = call.copy()
        }
        timeout?.close()

        for (heldId in callsToHold) {
            telecomPort.markConnectionHeld(heldId, true)
            emit(TelecomEvent.CallHeld(heldId, true))
        }

        acquireAudioFocusIfNeeded(callId)
        telecomPort.markConnectionActive(callId)
        syncForegroundNotification(preferredCallId = snapshot.callId)
        notifyCallStateChanged(callId, snapshot)
        syncRinger()
        emit(TelecomEvent.CallAnswered(callId))
        if (callsToHold.size == 1) {
            emit(TelecomEvent.CallsSwapped(activeCallId = callId, heldCallId = callsToHold[0]))
        }
    }

    fun onSystemDecline(callId: String) {
        val removed = synchronized(lock) {
            removeCallLocked(callId)
        } ?: return

        telecomPort.disconnectConnection(removed.callId, WireEndReason.DECLINED)
        syncForegroundNotification(cancelledCallId = removed.callId)
        notifyCallStateChanged(removed.callId, null)
        syncRinger()
        emit(TelecomEvent.CallEnded(removed.callId, WireEndReason.DECLINED))
        cleanupIfIdle()
    }

    fun onSystemDisconnect(callId: String, reason: WireEndReason = WireEndReason.LOCAL_ENDED) {
        // Telecom gave the call up; nobody hung up
        if (reason == WireEndReason.FAILED && goOnWithoutTelecom(callId)) return
        val removed = synchronized(lock) {
            removeCallLocked(callId)
        } ?: return

        telecomPort.disconnectConnection(removed.callId, reason)
        syncForegroundNotification(cancelledCallId = removed.callId)
        notifyCallStateChanged(removed.callId, null)
        syncRinger()
        emit(TelecomEvent.CallEnded(removed.callId, reason))
        cleanupIfIdle()
    }

    fun onSystemHold(callId: String, held: Boolean) {
        synchronized(lock) {
            val call = calls[callId] ?: return
            if (call.isHeld == held) return
            call.isHeld = held
        }
        if (!held) acquireAudioFocusOnceFree(callId)
        telecomPort.markConnectionHeld(callId, held)
        syncForegroundNotification(preferredCallId = if (held) null else callId)
        emit(TelecomEvent.CallHeld(callId, held))
    }

    /**
     * A mute from a headset, a car or Android's call screen, which Android tells every call. It has one
     * switch for all of them, so beside another call it would silence an emergency call too: that switch is
     * opened again at once, and the app mutes the other call itself.
     */
    fun onSystemMute(callId: String, muted: Boolean) {
        val open: Boolean
        synchronized(lock) {
            val call = calls[callId] ?: return
            if (call.systemMuted == muted) return
            call.systemMuted = muted
            if (!muted && call.systemOpened) {
                call.systemOpened = false
                return
            }
            call.isMuted = muted
            open = muted && calls.size > 1 && calls.values.any { it.goesOnWhenRefused }
            if (open) systemOpenedLocked()
        }
        if (open) telecomPort.markConnectionMuted(callId, false)
        emit(TelecomEvent.CallMuted(callId, muted))
    }

    private fun systemOpenedLocked() {
        for (call in calls.values) if (call.systemMuted) call.systemOpened = true
    }

    fun onSystemDtmf(callId: String, digits: String) {
        synchronized(lock) {
            if (!calls.containsKey(callId)) return
        }
        emit(TelecomEvent.CallDtmf(callId, digits))
    }

    fun onSystemOutgoingCallCreated(callId: String, handle: String, hasVideo: Boolean) {
        val isNew: Boolean
        synchronized(lock) {
            if (calls.containsKey(callId)) {
                isNew = false
            } else {
                calls[callId] = ManagedCall(
                    callId = callId,
                    handle = handle,
                    handleType = WireHandleType.PHONE_NUMBER,
                    displayName = null,
                    hasVideo = hasVideo,
                    serverId = null,
                    isOutgoing = true,
                )
                // Telecom created this call itself (a car or a watch dialled).
                telecomBacked.add(callId)
                hadTelecomBackedCalls = true
                isNew = true
            }
        }
        if (isNew) {
            callBegan()
            locksPort.acquire()
            scheduleUnconnectedTimeout(callId)
            emit(TelecomEvent.OutgoingCallStarted(callId, handle, hasVideo))
        }
    }

    fun onSystemConnectionFailed(callId: String) {
        if (goOnWithoutTelecom(callId)) return
        val removed = synchronized(lock) {
            // Telecom never took this call, so it does not count it as one that just ended
            removeCallLocked(callId, telecomHadIt = false)
        } ?: return

        syncForegroundNotification(cancelledCallId = removed.callId)
        notifyCallStateChanged(removed.callId, null)
        syncRinger()
        emit(TelecomEvent.CallEnded(removed.callId, WireEndReason.FAILED))
        cleanupIfIdle()
    }

    /**
     * Keeps a call Telecom refused or gave up, when the app goes on with it: the notification, the
     * foreground service and the locks stay, and the app takes the audio focus and the route
     * itself, as for a call Telecom never got. Answers false for any other call.
     */
    private fun goOnWithoutTelecom(callId: String): Boolean {
        val alone: Boolean
        val pendingRoute: String?
        synchronized(lock) {
            val call = calls[callId]
            if (call?.goesOnWhenRefused != true) return false
            telecomBacked.remove(callId)
            alone = telecomBacked.isEmpty()
            pendingRoute = pendingTelecomRouteId
            if (alone) pendingTelecomRouteId = null
        }
        CallDiagnostics.record("telecom_refused_call_goes_on")
        acquireAudioFocusOnceFree(callId)
        syncForegroundNotification(preferredCallId = callId)
        if (alone && telecomPort.telecomAudioRoutes() == null) {
            // Speaker, pressed while Telecom still had to answer
            if (pendingRoute != null) audioRouterPort.selectRoute(pendingRoute)
            emit(
                TelecomEvent.AudioRoutesChanged(
                    routes = audioRouterPort.getAvailableRoutes(),
                    current = audioRouterPort.getCurrentRoute(),
                ),
            )
        }
        return true
    }

    // --- Audio and Proximity ---

    fun getAudioRoutes(): List<WireAudioRoute> =
        telecomPort.telecomAudioRoutes()?.first ?: audioRouterPort.getAvailableRoutes()

    fun getCurrentAudioRoute(): WireAudioRoute? {
        val telecom = telecomPort.telecomAudioRoutes()
        return if (telecom != null) telecom.second else audioRouterPort.getCurrentRoute()
    }

    /**
     * Switches the call's audio route. While Telecom carries the call, Telecom is asked and the
     * new route is reported when Telecom has switched (onCallEndpointChanged or
     * onCallAudioStateChanged): the app shows the route the phone uses, not the one it asked for.
     */
    fun setAudioRoute(routeId: String) {
        when (telecomPort.requestTelecomAudioRoute(routeId)) {
            true -> {
                synchronized(lock) { pendingTelecomRouteId = null }
                return
            }
            false -> throw TelecomError("route_not_found", "Unknown audio route $routeId")
            null -> {
                val waitingForTelecom = synchronized(lock) {
                    if (telecomBacked.isNotEmpty()) {
                        pendingTelecomRouteId = routeId
                        true
                    } else {
                        false
                    }
                }
                if (waitingForTelecom) return
            }
        }
        val selected = audioRouterPort.selectRoute(routeId)
        if (!selected) {
            throw TelecomError("route_not_found", "Unknown audio route $routeId")
        }
        emit(
            TelecomEvent.AudioRoutesChanged(
                routes = audioRouterPort.getAvailableRoutes(),
                current = audioRouterPort.getCurrentRoute(),
            ),
        )
    }

    /** Telecom reported new routes or a new current route for the call. */
    fun onTelecomAudioRoutesChanged(routes: Pair<List<WireAudioRoute>, WireAudioRoute?>?) {
        if (routes == null) return
        emit(TelecomEvent.AudioRoutesChanged(routes.first, routes.second))
        val current = routes.second
        val routeChanged = synchronized(lock) {
            val nextKey = current?.let { "${it.type}:${it.id}" }
            if (nextKey != null && nextKey != lastTelecomRouteKey) {
                lastTelecomRouteKey = nextKey
                true
            } else {
                false
            }
        }
        if (routeChanged) {
            tonePort.onRouteChanged()
        }
        val pending = synchronized(lock) {
            val id = pendingTelecomRouteId
            pendingTelecomRouteId = null
            id
        }
        if (pending != null) {
            telecomPort.requestTelecomAudioRoute(pending)
        }
    }

    /** Silences every currently ringing incoming call (for example when a volume key is pressed). */
    fun silenceRingingCalls(): Boolean {
        val silencedAny = synchronized(lock) {
            var changed = false
            for (call in calls.values) {
                if (!call.isOutgoing && !call.isConnected) {
                    if (silencedCalls.add(call.callId)) changed = true
                }
            }
            changed
        }
        if (silencedAny) syncRinger()
        return silencedAny
    }

    /** The volume key silenced the ring of an incoming call. */
    fun onSystemSilence(callId: String) {
        synchronized(lock) {
            if (!calls.containsKey(callId)) return
            silencedCalls.add(callId)
        }
        syncRinger()
    }

    /** The ring tone file (null for the phone's ring tone) and whether the app may vibrate. */
    fun setRingPreferences(soundPath: String?, vibrate: Boolean) {
        ringerPort.setPreferences(soundPath, vibrate)
    }

    /** Plays a call tone (ring-back, busy, ended) on the call's own stream. */
    fun playTone(tone: CallTone) {
        synchronized(lock) { playingCallWaitingTone = false }
        tonePort.play(tone)
    }

    /** The local tone of a key pressed on the in-call keypad. */
    fun playDtmf(key: Char) {
        tonePort.playDtmf(key)
    }

    fun stopTone() {
        synchronized(lock) { playingCallWaitingTone = false }
        tonePort.stop()
    }

    /**
     * Rings while an incoming call rings and no call is connected; with a connected call, the
     * call-waiting tone plays in the call instead of the ring.
     */
    private fun syncRinger() {
        val ring: Boolean
        val waitTone: Boolean
        val stopWaitTone: Boolean
        synchronized(lock) {
            val ringing = calls.values.any {
                !it.isOutgoing && !it.isConnected && !silencedCalls.contains(it.callId)
            }
            val talking = calls.values.any { it.isConnected }
            ring = ringing && !talking
            val wantWaitTone = ringing && talking
            waitTone = wantWaitTone && !playingCallWaitingTone
            stopWaitTone = !wantWaitTone && playingCallWaitingTone
            if (waitTone) playingCallWaitingTone = true
            if (stopWaitTone) playingCallWaitingTone = false
        }
        if (ring) ringerPort.start() else ringerPort.stop()
        if (waitTone) tonePort.play(CallTone.CALL_WAITING)
        if (stopWaitTone) tonePort.stop()
    }

    fun setProximityEnabled(enabled: Boolean) {
        proximityPort.setEnabled(enabled)
    }

    // --- Push and Permissions ---

    fun registerForPush(): WirePushTokens {
        if (pushBackend.isCompiledIn) {
            pushBackend.fetchToken { token ->
                synchronized(lock) {
                    fcmToken = token
                }
                emit(TelecomEvent.PushTokensChanged(currentPushTokens()))
            }
        }
        val tokens = currentPushTokens()
        emit(TelecomEvent.PushTokensChanged(tokens))
        return tokens
    }

    fun onNewFcmToken(token: String?) {
        synchronized(lock) {
            fcmToken = token
        }
        emit(TelecomEvent.PushTokensChanged(currentPushTokens()))
    }

    fun handleFcmDataMessage(data: Map<String, String>) {
        val payload = PushMessageParser.parse(data) ?: return
        handlePushPayload(payload)
    }

    /** The wakes of the last [RECENT_WAKE_MS], each handed out once. */
    fun takeRecentWakes(): List<TelecomEvent.PushWakeReceived> = synchronized(lock) {
        val oldest = clockMs() - RECENT_WAKE_MS
        val out = recentWakes.filter { it.first >= oldest }.map { it.second }
        recentWakes.clear()
        out
    }

    private fun emitWake(event: TelecomEvent.PushWakeReceived) {
        synchronized(lock) {
            recentWakes.addLast(clockMs() to event)
            while (recentWakes.size > MAX_RECENT_WAKES) recentWakes.removeFirst()
        }
        emit(event)
    }

    fun simulatePush(payload: WirePushWakePayload) {
        handlePushPayload(payload)
    }

    /**
     * Rings, ends or passes on a wake. Answers false for a wake of a phone system this phone
     * does not know (#869): it rings nothing, and Dart need not start for it.
     */
    fun handlePushPayload(payload: WirePushWakePayload): Boolean {
        val known = synchronized(lock) { config.pushServerIds }
        if (known != null && payload.serverId !in known) {
            CallDiagnostics.record("push_unknown_system", "kind=${payload.kind.name.lowercase()}")
            return false
        }
        val key = "${payload.serverId}:${payload.handle}"
        when (payload.kind) {
            WirePushWakeKind.INCOMING_CALL -> {
                val existingCallId = synchronized(lock) {
                    val byId = payload.callId?.takeIf { calls.containsKey(it) }
                    val byKey = pushKeyToCallId[key]?.takeIf { calls.containsKey(it) }
                    byId ?: byKey
                }
                if (existingCallId != null) {
                    emit(TelecomEvent.PushWakeReceived(payload, existingCallId))
                    return true
                }

                val callId = payload.callId ?: UUID.randomUUID().toString()
                if (payload.alreadyEnded) {
                    emit(TelecomEvent.CallEnded(callId, WireEndReason.ANSWERED_ELSEWHERE))
                    emit(TelecomEvent.PushWakeReceived(payload, callId))
                    return true
                }

                val provisionalName: String
                val atCapacity: Boolean
                synchronized(lock) {
                    val limit = config.maxCallGroups.toInt().coerceIn(1, 2)
                    atCapacity = calls.size >= limit
                    provisionalName = config.provisionalCallerName
                    if (!atCapacity) {
                        pushKeyToCallId[key] = callId
                    }
                }
                if (atCapacity) {
                    emit(TelecomEvent.CallEnded(callId, WireEndReason.FAILED))
                    emit(TelecomEvent.PushWakeReceived(payload, callId))
                    return true
                }

                ensureConfiguredForPush()
                reportIncomingCall(
                    WireIncomingCallRequest(
                        callId = callId,
                        // The wake's handle is an opaque id, not the caller: the call shows
                        // no number until Dart names the caller from the server.
                        handle = "",
                        handleType = WireHandleType.GENERIC,
                        displayName = provisionalName,
                        hasVideo = payload.hasVideo,
                        serverId = payload.serverId,
                    ),
                )
                emitWake(TelecomEvent.PushWakeReceived(payload, callId))
            }

            WirePushWakeKind.CALL_ENDED_ELSEWHERE -> {
                val existingId = synchronized(lock) {
                    payload.callId ?: pushKeyToCallId.remove(key)
                }
                if (existingId != null) {
                    onSystemDisconnect(existingId, WireEndReason.ANSWERED_ELSEWHERE)
                }
                emit(TelecomEvent.PushWakeReceived(payload, existingId))
            }

            WirePushWakeKind.ALERT -> {
                emitWake(TelecomEvent.PushWakeReceived(payload, null))
            }
        }
        return true
    }

    fun getPermissionsStatus(): WirePermissionsStatus {
        return permissionsPort.getStatus(
            phoneAccountEnabled = telecomPort.isPhoneAccountEnabled(),
            pushCompiledIn = pushBackend.isCompiledIn,
        )
    }

    suspend fun requestPermissions(): WirePermissionsStatus {
        return permissionsPort.requestPermissions(
            phoneAccountEnabled = telecomPort.isPhoneAccountEnabled(),
            pushCompiledIn = pushBackend.isCompiledIn,
        )
    }

    fun openBatteryOptimizationSettings() {
        permissionsPort.openBatteryOptimizationSettings()
    }

    fun openFullScreenIntentSettings() {
        permissionsPort.openFullScreenIntentSettings()
    }

    // --- Internal Helpers ---

    private fun currentPushTokens(): WirePushTokens = synchronized(lock) {
        WirePushTokens(
            voipToken = null,
            alertToken = null,
            fcmToken = if (pushBackend.isCompiledIn) fcmToken else null,
            pushCompiledIn = pushBackend.isCompiledIn,
        )
    }

    private fun ensureCapacityLocked(excludingCallId: String) {
        val limit = config.maxCallGroups.toInt().coerceIn(1, 2)
        val count = calls.keys.count { it != excludingCallId }
        if (count >= limit) {
            throw TelecomError("call_limit_reached", "Maximum of $limit active call group(s) reached")
        }
    }

    private fun requireCallLocked(callId: String): ManagedCall {
        return calls[callId]
            ?: throw TelecomError("call_not_found", "No active call with id $callId")
    }

    private fun syncForegroundNotification(
        preferredCallId: String? = null,
        cancelledCallId: String? = null,
    ) {
        synchronized(notificationSyncLock) {
            val foreground: ManagedCall?
            val fallback: String
            synchronized(lock) {
                foreground = pickForegroundCallLocked(preferredCallId)
                fallback = config.provisionalCallerName
            }
            if (foreground != null) {
                refreshCallNotification(foreground, fallback)
            }
            if (cancelledCallId != null) {
                val stillActive = synchronized(lock) { calls.containsKey(cancelledCallId) }
                if (!stillActive) {
                    notificationPort.cancelCallNotification(cancelledCallId)
                }
            }
        }
    }

    private fun pickForegroundCallLocked(preferredCallId: String? = null): ManagedCall? {
        val preferred = preferredCallId?.let { calls[it] }
        val ringing = preferred?.takeIf { !it.isOutgoing && !it.isConnected }
            ?: calls.values.firstOrNull { !it.isOutgoing && !it.isConnected }
        if (ringing != null) return ringing.copy()

        val active = preferred?.takeIf { it.isConnected && !it.isHeld }
            ?: calls.values.firstOrNull { it.isConnected && !it.isHeld }
        if (active != null) return active.copy()

        val dialing = preferred?.takeIf { it.isOutgoing && !it.isConnected }
            ?: calls.values.firstOrNull { it.isOutgoing && !it.isConnected }
        if (dialing != null) return dialing.copy()

        return (preferred ?: calls.values.firstOrNull())?.copy()
    }

    private fun refreshCallNotification(snapshot: ManagedCall, fallback: String) {
        val callerName = snapshot.resolvedDisplayName(fallback)
        if (!snapshot.isOutgoing && !snapshot.isConnected) {
            notificationPort.showIncomingCallNotification(
                callId = snapshot.callId,
                callerName = callerName,
                handle = snapshot.shownHandle,
                hasVideo = snapshot.hasVideo,
                picture = snapshot.picture,
            )
        } else {
            notificationPort.showOngoingCallNotification(
                callId = snapshot.callId,
                callerName = callerName,
                handle = snapshot.shownHandle,
                isHeld = snapshot.isHeld,
                isMuted = snapshot.isMuted,
                picture = snapshot.picture,
            )
        }
    }

    private fun notifyCallStateChanged(callId: String, snapshot: ManagedCall?) {
        val listeners = synchronized(lock) { callStateListeners.values.toList() }
        for (listener in listeners) {
            listener(callId, snapshot)
        }
    }

    private fun markTelecomBacked(callId: String, handed: Boolean) {
        synchronized(lock) {
            if (handed && calls.containsKey(callId)) {
                telecomBacked.add(callId)
                hadTelecomBackedCalls = true
            } else {
                telecomBacked.remove(callId)
            }
        }
    }

    private fun scheduleUnconnectedTimeout(callId: String) {
        if (unconnectedCallTimeoutMs <= 0L) return
        // The app alone ends such a call, however long it rings
        if (synchronized(lock) { calls[callId]?.goesOnWhenRefused == true }) return
        val handle = timeoutScheduler.schedule(unconnectedCallTimeoutMs) {
            onUnconnectedCallTimeout(callId)
        }
        val stale: AutoCloseable?
        val alreadyDone: Boolean
        synchronized(lock) {
            val call = calls[callId]
            if (call == null || call.isConnected) {
                stale = handle
                alreadyDone = true
            } else {
                stale = unconnectedTimeouts.put(callId, handle)
                alreadyDone = false
            }
        }
        if (alreadyDone) {
            stale?.close()
        } else {
            stale?.close()
        }
    }

    private fun onUnconnectedCallTimeout(callId: String) {
        val timedOut = synchronized(lock) {
            val call = calls[callId]
            if (call == null || call.isConnected) {
                null
            } else {
                removeCallLocked(callId)
            }
        } ?: return

        val reason = if (timedOut.isOutgoing) WireEndReason.FAILED else WireEndReason.UNANSWERED
        CallDiagnostics.record("call_unconnected_timeout", "outgoing=${timedOut.isOutgoing}")
        if (timedOut.isOutgoing) {
            stopTone()
        }
        telecomPort.disconnectConnection(timedOut.callId, reason)
        syncForegroundNotification(cancelledCallId = timedOut.callId)
        notifyCallStateChanged(timedOut.callId, null)
        syncRinger()
        emit(TelecomEvent.CallEnded(timedOut.callId, reason))
        cleanupIfIdle()
    }

    private fun removeCallLocked(callId: String, telecomHadIt: Boolean = true): ManagedCall? {
        telecomBacked.remove(callId)
        focusRetry?.takeIf { it.first == callId }?.let {
            it.second.close()
            focusRetry = null
        }
        silencedCalls.remove(callId)
        unconnectedTimeouts.remove(callId)?.close()
        val removed = calls.remove(callId)
        if (removed != null && telecomHadIt) lastCallEndedAtMs = clockMs()
        val keysToRemove = pushKeyToCallId.filterValues { it == callId }.keys
        for (k in keysToRemove) {
            pushKeyToCallId.remove(k)
        }
        return removed
    }

    private fun acquireAudioFocusIfNeeded(callId: String) {
        // Telecom sets MODE_IN_COMMUNICATION and takes focus for the calls it carries; taking
        // them here as well makes the app the mode owner and breaks Telecom's routing.
        val shouldAcquire = synchronized(lock) { !audioFocusHeld && !telecomBacked.contains(callId) }
        if (shouldAcquire) {
            val granted = audioRouterPort.acquireAudioFocus()
            if (granted) {
                synchronized(lock) {
                    audioFocusHeld = true
                    audioFocusTaken = true
                }
                emit(TelecomEvent.AudioSessionStateChanged(true))
            }
        }
    }

    /**
     * Takes the audio focus for a call that is there, not held and not Telecom's, as soon as
     * Telecom lets go of it: for a moment after it refused or ended a call it still holds the focus locked, and
     * Android denies it to everyone else.
     */
    private fun acquireAudioFocusOnceFree(callId: String, triesLeft: Int = FOCUS_TRIES) {
        synchronized(lock) {
            if (calls[callId]?.isHeld != false || callId in telecomBacked) return
            focusRetry?.second?.close()
            focusRetry = null
        }
        acquireAudioFocusIfNeeded(callId)
        synchronized(lock) {
            if (triesLeft > 0 && !audioFocusHeld && calls.containsKey(callId)) {
                focusRetry = callId to timeoutScheduler.schedule(FOCUS_RETRY_MS) {
                    acquireAudioFocusOnceFree(callId, triesLeft - 1)
                }
            }
        }
    }

    private fun cleanupIfIdle() {
        val isIdle: Boolean
        val hadFocus: Boolean
        val hadTelecom: Boolean
        val withoutFocus: String?
        synchronized(notificationSyncLock) {
            synchronized(lock) {
                isIdle = calls.isEmpty()
                hadFocus = audioFocusTaken
                hadTelecom = hadTelecomBackedCalls
                // A call Telecom does not carry, which could not have the focus beside the one that
                // ended, or shared its next try with it
                withoutFocus = if (!audioFocusHeld) {
                    calls.values.firstOrNull {
                        !it.isHeld && (it.isOutgoing || it.isConnected) && it.callId !in telecomBacked
                    }?.callId
                } else {
                    null
                }
                if (isIdle) {
                    audioFocusHeld = false
                    audioFocusTaken = false
                    hadTelecomBackedCalls = false
                    pendingTelecomRouteId = null
                    lastTelecomRouteKey = null
                }
            }
            if (isIdle) {
                notificationPort.stopForegroundIfIdle()
            }
        }
        if (withoutFocus != null) acquireAudioFocusOnceFree(withoutFocus)
        if (isIdle) {
            ringerPort.stop()
            locksPort.release()
            proximityPort.setEnabled(false)
            if (hadFocus) {
                audioRouterPort.abandonAudioFocus()
                emit(TelecomEvent.AudioSessionStateChanged(false))
            }
            if (hadTelecom && telecomPort.telecomAudioRoutes() == null) {
                emit(
                    TelecomEvent.AudioRoutesChanged(
                        routes = audioRouterPort.getAvailableRoutes(),
                        current = audioRouterPort.getCurrentRoute(),
                    ),
                )
            }
        }
    }

    private fun emit(event: TelecomEvent) {
        val sink = synchronized(lock) {
            val current = eventSink
            if (current == null) {
                bufferedEvents.add(event)
            }
            current
        }
        sink?.invoke(event)
    }

    companion object {
        const val DEFAULT_UNCONNECTED_CALL_TIMEOUT_MS = 120_000L

        // How long after a call Telecom may still refuse the next one because of it.
        private const val ENDED_CALL_LINGERS_MS = 5_000L
        const val RECENT_WAKE_MS = 120_000L

        // How often, and for how long, the app asks for the audio focus Telecom still holds.
        private const val FOCUS_RETRY_MS = 250L
        private const val FOCUS_TRIES = 40
        const val MAX_RECENT_WAKES = 20
    }
}
