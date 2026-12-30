package org.neopbx.telecom

import android.app.NotificationManager
import android.media.AudioDeviceInfo
import android.media.AudioManager
import android.telecom.CallAudioState
import android.telecom.CallEndpoint
import android.telecom.DisconnectCause
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

internal class FakeTelecomPort : TelecomPlatformPort {
    var registeredConfig: WireTelecomConfig? = null
    var phoneAccountEnabled: Boolean = true
    val incomingCalls = mutableListOf<String>()
    val outgoingCalls = mutableListOf<String>()
    val updatedNames = mutableMapOf<String, String?>()
    val updatedHandles = mutableMapOf<String, String?>()
    val dialingCalls = mutableListOf<String>()
    val activeCalls = mutableListOf<String>()
    val heldStates = mutableMapOf<String, Boolean>()
    val mutedStates = mutableMapOf<String, Boolean>()
    val disconnected = mutableMapOf<String, WireEndReason>()

    // True: Telecom takes the calls, as on a phone. False: Telecom refuses them.
    var handsToTelecom = false
    var telecomRoutes: Pair<List<WireAudioRoute>, WireAudioRoute?>? = null
    val requestedTelecomRoutes = mutableListOf<String>()

    override fun registerPhoneAccount(config: WireTelecomConfig) {
        registeredConfig = config
    }

    override fun isPhoneAccountEnabled(): Boolean = phoneAccountEnabled

    override fun addNewIncomingCall(
        callId: String,
        handle: String,
        handleType: WireHandleType,
        displayName: String?,
        hasVideo: Boolean,
    ): Boolean {
        incomingCalls.add(callId)
        return handsToTelecom
    }

    override fun placeOutgoingCall(
        callId: String,
        handle: String,
        handleType: WireHandleType,
        displayName: String?,
        hasVideo: Boolean,
    ): Boolean {
        outgoingCalls.add(callId)
        return handsToTelecom
    }

    override fun telecomAudioRoutes(): Pair<List<WireAudioRoute>, WireAudioRoute?>? = telecomRoutes

    override fun requestTelecomAudioRoute(routeId: String): Boolean? {
        val routes = telecomRoutes ?: return null
        val known = routes.first.any { it.id == routeId || it.type.name.equals(routeId, ignoreCase = true) }
        if (known) requestedTelecomRoutes.add(routeId)
        return known
    }

    override fun updateConnection(
        callId: String,
        displayName: String?,
        handle: String?,
        hasVideo: Boolean?,
        supportsHolding: Boolean?,
    ) {
        updatedNames[callId] = displayName
        updatedHandles[callId] = handle
    }

    override fun markConnectionDialing(callId: String) {
        dialingCalls.add(callId)
    }

    override fun markConnectionActive(callId: String) {
        activeCalls.add(callId)
    }

    override fun markConnectionHeld(callId: String, held: Boolean) {
        heldStates[callId] = held
    }

    override fun markConnectionMuted(callId: String, muted: Boolean) {
        mutedStates[callId] = muted
    }

    override fun disconnectConnection(callId: String, reason: WireEndReason) {
        disconnected[callId] = reason
    }
}

internal class FakeNotificationPort : NotificationPort {
    var channelsEnsured = 0
    val incomingNotifications = mutableMapOf<String, String>()
    val ongoingNotifications = mutableMapOf<String, String>()
    val ongoingHandles = mutableMapOf<String, String>()
    val pictures = mutableMapOf<String, ByteArray?>()
    var activeForegroundCallId: String? = null
    val cancelledNotifications = mutableListOf<String>()
    var stopForegroundCalls = 0

    override fun ensureChannels(config: WireTelecomConfig) {
        channelsEnsured++
    }

    override fun showIncomingCallNotification(
        callId: String,
        callerName: String,
        handle: String,
        hasVideo: Boolean,
        picture: ByteArray?,
    ) {
        ongoingNotifications.remove(callId)
        incomingNotifications[callId] = callerName
        pictures[callId] = picture
        activeForegroundCallId = callId
    }

    override fun showOngoingCallNotification(
        callId: String,
        callerName: String,
        handle: String,
        isHeld: Boolean,
        isMuted: Boolean,
        picture: ByteArray?,
    ) {
        incomingNotifications.remove(callId)
        ongoingNotifications[callId] = callerName
        ongoingHandles[callId] = handle
        pictures[callId] = picture
        activeForegroundCallId = callId
    }

    override fun cancelCallNotification(callId: String) {
        incomingNotifications.remove(callId)
        ongoingNotifications.remove(callId)
        cancelledNotifications.add(callId)
    }

    override fun stopForegroundIfIdle() {
        stopForegroundCalls++
    }
}

internal class FakeAudioRouterPort : AudioRouterPort {
    private var routesListener: ((List<WireAudioRoute>, WireAudioRoute?) -> Unit)? = null
    private var focusListener: ((Boolean) -> Unit)? = null

    var focusAcquireCount = 0
    var focusAbandonCount = 0

    // Telecom holds the focus locked: Android denies it.
    var focusLocked = false
    var selectCount = 0
    var routes = mutableListOf(
        WireAudioRoute("earpiece", "Earpiece", WireAudioRouteType.EARPIECE, true),
        WireAudioRoute("speaker", "Speaker", WireAudioRouteType.SPEAKER, false),
        WireAudioRoute("bt-1", "Car handsfree", WireAudioRouteType.BLUETOOTH, false),
    )

    override fun setOnRoutesChanged(listener: (List<WireAudioRoute>, WireAudioRoute?) -> Unit) {
        routesListener = listener
    }

    override fun setOnAudioFocusChanged(listener: (Boolean) -> Unit) {
        focusListener = listener
    }

    override fun acquireAudioFocus(): Boolean {
        if (focusLocked) return false
        focusAcquireCount++
        return true
    }

    override fun abandonAudioFocus() {
        focusAbandonCount++
    }

    override fun getAvailableRoutes(): List<WireAudioRoute> = routes.toList()

    override fun getCurrentRoute(): WireAudioRoute? = routes.firstOrNull { it.isCurrent }

    override fun selectRoute(routeId: String): Boolean {
        selectCount++
        if (routes.none { it.id == routeId }) return false
        routes = routes.map { it.copy(isCurrent = it.id == routeId) }.toMutableList()
        return true
    }

    fun emitExternalFocusChange(active: Boolean) {
        focusListener?.invoke(active)
    }

    fun emitExternalRouteChange() {
        routesListener?.invoke(getAvailableRoutes(), getCurrentRoute())
    }
}

internal class FakeProximityPort : ProximityPort {
    private var listener: ((Boolean) -> Unit)? = null
    var isEnabledState: Boolean = false

    override fun setOnProximityChanged(listener: (Boolean) -> Unit) {
        this.listener = listener
    }

    override fun setEnabled(enabled: Boolean) {
        isEnabledState = enabled
    }

    fun simulateNear(isNear: Boolean) {
        listener?.invoke(isNear)
    }
}

internal class FakePermissionsPort : PermissionsPort {
    var notificationsGranted = true
    var fullScreenIntentGranted = false
    var bluetoothConnectGranted = true
    var batteryOptimizationRestricted = true
    var batterySettingsOpened = 0
    var fullScreenSettingsOpened = 0

    override fun getStatus(
        phoneAccountEnabled: Boolean,
        pushCompiledIn: Boolean,
    ): WirePermissionsStatus {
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
        notificationsGranted = true
        bluetoothConnectGranted = true
        return getStatus(phoneAccountEnabled, pushCompiledIn)
    }

    override fun openBatteryOptimizationSettings() {
        batterySettingsOpened++
    }

    override fun openFullScreenIntentSettings() {
        fullScreenSettingsOpened++
    }
}

internal class FakePushBackend(
    override val isCompiledIn: Boolean,
    private val tokenToReturn: String? = null,
) : AndroidPushBackend {
    override fun fetchToken(onToken: (String?) -> Unit) {
        onToken(tokenToReturn)
    }
}

internal class FakeLocks : CallLocksPort {
    var held = false
    var acquires = 0
    override fun acquire() {
        held = true
        acquires++
    }
    override fun release() {
        held = false
    }
}

internal class FakeRinger : RingerPort {
    var ringing = false
    var starts = 0
    var preferences: Pair<String?, Boolean>? = null
    override fun setPreferences(soundPath: String?, vibrate: Boolean) {
        preferences = soundPath to vibrate
    }
    override fun start() {
        if (!ringing) starts++
        ringing = true
    }
    override fun stop() {
        ringing = false
    }
}

internal class FakeTones : CallTonePort {
    var playing: CallTone? = null
    val played = mutableListOf<CallTone>()
    val dtmf = mutableListOf<Char>()
    var routeChanges: Int = 0
    override fun playDtmf(key: Char) {
        dtmf.add(key)
    }
    override fun play(tone: CallTone) {
        playing = tone
        played.add(tone)
    }
    override fun stop() {
        playing = null
    }
    override fun onRouteChanged() {
        routeChanges++
    }
}

class TelecomCoordinatorTest {

    private class SoundHarness internal constructor(
        val coordinator: TelecomCoordinator,
        val telecomPort: FakeTelecomPort,
        val locks: FakeLocks,
        val ringer: FakeRinger,
        val tones: FakeTones,
    )

    private fun createSoundHarness(): SoundHarness {
        val telecomPort = FakeTelecomPort().apply { handsToTelecom = true }
        val locks = FakeLocks()
        val ringer = FakeRinger()
        val tones = FakeTones()
        val coordinator = TelecomCoordinator(
            telecomPort = telecomPort,
            notificationPort = FakeNotificationPort(),
            audioRouterPort = FakeAudioRouterPort(),
            proximityPort = FakeProximityPort(),
            permissionsPort = FakePermissionsPort(),
            pushBackend = FakePushBackend(false),
            locksPort = locks,
            ringerPort = ringer,
            tonePort = tones,
        )
        return SoundHarness(coordinator, telecomPort, locks, ringer, tones)
    }

    private fun incoming(id: String) = WireIncomingCallRequest(
        callId = id,
        handle = "+493023125106",
        handleType = WireHandleType.PHONE_NUMBER,
        displayName = null,
        hasVideo = false,
        serverId = "pbx.example.org",
    )

    @Test
    fun anIncomingCallRingsUntilAnsweredSilencedOrEnded() {
        val h = createSoundHarness()
        h.coordinator.reportIncomingCall(incoming("r1"))
        assertTrue(h.ringer.ringing, "a ringing call rings")
        assertTrue(h.locks.held, "a ringing call holds the wake and Wi-Fi locks")

        h.coordinator.onSystemAnswer("r1")
        assertFalse(h.ringer.ringing, "answered: the ring stops")
        assertTrue(h.locks.held)

        h.coordinator.endCall("r1", WireEndReason.REMOTE_ENDED)
        assertFalse(h.locks.held, "no call: the locks are released")

        h.coordinator.reportIncomingCall(incoming("r2"))
        assertTrue(h.ringer.ringing)
        h.coordinator.onSystemSilence("r2")
        assertFalse(h.ringer.ringing, "the volume key silences the ring")
        h.coordinator.onSystemDecline("r2")
        assertFalse(h.ringer.ringing)
        assertFalse(h.locks.held)

        h.coordinator.reportIncomingCall(incoming("r3"))
        h.coordinator.endCall("r3", WireEndReason.ANSWERED_ELSEWHERE)
        assertFalse(h.ringer.ringing, "answered elsewhere: the ring stops")
    }

    @Test
    fun everyCallSaysThatItBeginsWhoeverStartsIt() {
        val h = createSoundHarness()
        var begun = 0
        h.coordinator.onCallBegins { begun++ }
        h.coordinator.reportIncomingCall(incoming("b1"))
        assertEquals(1, begun, "an incoming call")
        h.coordinator.onSystemAnswer("b1")
        h.coordinator.endCall("b1", WireEndReason.REMOTE_ENDED)
        assertEquals(1, begun, "what becomes of it is no new call")
        h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest("b2", "+493023125107", WireHandleType.PHONE_NUMBER, null, false, null, false),
        )
        assertEquals(2, begun, "a call from the app")
        h.coordinator.endCall("b2", WireEndReason.LOCAL_ENDED)
        h.coordinator.onSystemOutgoingCallCreated("b3", "+493023125107", hasVideo = false)
        assertEquals(3, begun, "a call from a car or a watch")
    }

    @Test
    fun aSecondCallDuringACallPlaysTheCallWaitingToneInsteadOfRinging() {
        val h = createSoundHarness()
        h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest("o1", "+493023125107", WireHandleType.PHONE_NUMBER, null, false, null, false),
        )
        h.coordinator.reportCallConnected("o1")
        assertTrue(h.locks.held, "an outgoing call holds the locks")
        h.coordinator.reportIncomingCall(incoming("w1"))
        assertFalse(h.ringer.ringing, "no loud ring into a running call")
        assertEquals(CallTone.CALL_WAITING, h.tones.playing)

        h.coordinator.onSystemDecline("w1")
        assertNull(h.tones.playing, "the waiting call left: the tone stops")

        h.coordinator.setRingPreferences("/data/ring.wav", vibrate = false)
        assertEquals("/data/ring.wav" to false, h.ringer.preferences)
        h.coordinator.playTone(CallTone.BUSY)
        assertEquals(CallTone.BUSY, h.tones.playing)
        h.coordinator.stopTone()
        assertNull(h.tones.playing)
    }

    @Test
    fun theRingFollowsTheRingerModeAndDoNotDisturb() {
        fun decide(
            mode: Int = AudioManager.RINGER_MODE_NORMAL,
            filter: Int = NotificationManager.INTERRUPTION_FILTER_ALL,
            callsInPriority: Boolean = false,
            volume: Int = 5,
            vibrateWhenRinging: Boolean = false,
            appVibrates: Boolean = true,
            sdk: Int = 34,
        ) = AndroidCallRinger.decide(
            AndroidCallRinger.RingInputs(mode, filter, callsInPriority, volume, vibrateWhenRinging, appVibrates, sdk),
        )

        assertEquals(AndroidCallRinger.RingDecision(sound = true, vibrate = true), decide())
        assertEquals(AndroidCallRinger.RingDecision(sound = false, vibrate = false), decide(mode = AudioManager.RINGER_MODE_SILENT))
        assertEquals(AndroidCallRinger.RingDecision(sound = false, vibrate = true), decide(mode = AudioManager.RINGER_MODE_VIBRATE))
        assertEquals(AndroidCallRinger.RingDecision(sound = false, vibrate = true), decide(volume = 0))
        assertEquals(
            AndroidCallRinger.RingDecision(sound = false, vibrate = false),
            decide(filter = NotificationManager.INTERRUPTION_FILTER_NONE),
        )
        assertEquals(
            AndroidCallRinger.RingDecision(sound = false, vibrate = false),
            decide(filter = NotificationManager.INTERRUPTION_FILTER_PRIORITY, callsInPriority = false),
        )
        assertEquals(
            AndroidCallRinger.RingDecision(sound = true, vibrate = true),
            decide(filter = NotificationManager.INTERRUPTION_FILTER_PRIORITY, callsInPriority = true),
        )
        assertEquals(AndroidCallRinger.RingDecision(sound = true, vibrate = false), decide(appVibrates = false))
        assertEquals(AndroidCallRinger.RingDecision(sound = true, vibrate = false), decide(sdk = 30))
        assertEquals(AndroidCallRinger.RingDecision(sound = true, vibrate = true), decide(sdk = 30, vibrateWhenRinging = true))
    }

    @Test
    fun callTonesFollowTheirCadenceAt425Hz() {
        val ringback = CallTone.pcm(CallTone.RINGBACK)
        assertEquals(5 * CallTone.SAMPLE_RATE, ringback.size)
        val onePeriod = CallTone.SAMPLE_RATE
        assertTrue(ringback.take(onePeriod).any { kotlin.math.abs(it.toInt()) > 5000 }, "1 s of tone")
        assertTrue(ringback.drop(onePeriod + 10).all { it.toInt() == 0 }, "4 s of silence")
        // Zero crossings of the tone part: 425 Hz gives 850 per second, a little
        // fewer with the soft edges; 440 Hz would give 880.
        val crossings = ringback.take(onePeriod).zipWithNext().count { (a, b) -> (a < 0) != (b < 0) && a.toInt() != 0 }
        assertTrue(crossings in 810..860, "425 Hz: $crossings crossings")
        assertEquals(960 * CallTone.SAMPLE_RATE / 1000, CallTone.pcm(CallTone.BUSY).size)
        assertTrue(CallTone.RINGBACK.loops)
        assertFalse(CallTone.ENDED.loops)
        assertEquals(CallTone.CALL_WAITING, CallTone.fromName("call_waiting"))
    }

    @Test
    fun keypadKeysMapToTheirDtmfTonesAndLabelsFollowTheApp() {
        assertEquals(android.media.ToneGenerator.TONE_DTMF_5, dtmfToneFor('5'))
        assertEquals(android.media.ToneGenerator.TONE_DTMF_P, dtmfToneFor('#'))
        assertEquals(android.media.ToneGenerator.TONE_DTMF_S, dtmfToneFor('*'))
        assertNull(dtmfToneFor('x'))
        val h = createSoundHarness()
        h.coordinator.playDtmf('7')
        assertEquals(listOf('7'), h.tones.dtmf)

        TelecomLabels.apply(mapOf("answer" to "Annehmen", "decline" to "", "onHold" to "Gehalten"))
        assertEquals("Annehmen", TelecomLabels.answer)
        assertEquals("Decline", TelecomLabels.decline, "an empty text keeps the current one")
        assertEquals("Gehalten", TelecomLabels.onHold)
        TelecomLabels.apply(mapOf("answer" to "Answer", "onHold" to "On hold"))
    }

    private fun createHarness(
        pushCompiledIn: Boolean = false,
        fcmToken: String? = null,
        clockMs: () -> Long = System::currentTimeMillis,
    ): TestHarness {
        val telecomPort = FakeTelecomPort()
        val notificationPort = FakeNotificationPort()
        val audioRouterPort = FakeAudioRouterPort()
        val proximityPort = FakeProximityPort()
        val permissionsPort = FakePermissionsPort()
        val pushBackend = FakePushBackend(pushCompiledIn, fcmToken)
        val coordinator = TelecomCoordinator(
            telecomPort = telecomPort,
            notificationPort = notificationPort,
            audioRouterPort = audioRouterPort,
            proximityPort = proximityPort,
            permissionsPort = permissionsPort,
            pushBackend = pushBackend,
            clockMs = clockMs,
        )
        return TestHarness(
            coordinator = coordinator,
            telecomPort = telecomPort,
            notificationPort = notificationPort,
            audioRouterPort = audioRouterPort,
            proximityPort = proximityPort,
            permissionsPort = permissionsPort,
        )
    }

    private data class TestHarness(
        val coordinator: TelecomCoordinator,
        val telecomPort: FakeTelecomPort,
        val notificationPort: FakeNotificationPort,
        val audioRouterPort: FakeAudioRouterPort,
        val proximityPort: FakeProximityPort,
        val permissionsPort: FakePermissionsPort,
    )

    @Test
    fun incomingCallLifecycleUpdatesDisplayNameAnswersAndCleansUpOnEnd() {
        val h = createHarness()
        val events = mutableListOf<TelecomEvent>()
        h.coordinator.attachEventSink(events::add)

        h.coordinator.reportIncomingCall(
            WireIncomingCallRequest(
                callId = "call-1",
                handle = "+493023125101",
                handleType = WireHandleType.PHONE_NUMBER,
                displayName = null,
                hasVideo = false,
                serverId = "pbx.example.org",
            ),
        )
        assertEquals(listOf("call-1"), h.telecomPort.incomingCalls)
        assertEquals("+493023125101", h.notificationPort.incomingNotifications["call-1"])

        h.coordinator.updateCall(
            WireCallUpdate(callId = "call-1", displayName = "Anna Weber, Fernhill IT"),
        )
        assertEquals("Anna Weber, Fernhill IT", h.telecomPort.updatedNames["call-1"])
        assertEquals("Anna Weber, Fernhill IT", h.notificationPort.incomingNotifications["call-1"])

        h.coordinator.onSystemAnswer("call-1")
        assertTrue(events.contains(TelecomEvent.CallAnswered("call-1")))
        assertEquals(1, h.audioRouterPort.focusAcquireCount)
        assertEquals("Anna Weber, Fernhill IT", h.notificationPort.ongoingNotifications["call-1"])

        h.coordinator.setProximityEnabled(true)
        assertTrue(h.proximityPort.isEnabledState)

        h.coordinator.endCall("call-1", WireEndReason.REMOTE_ENDED)
        assertEquals(WireEndReason.REMOTE_ENDED, h.telecomPort.disconnected["call-1"])
        assertFalse(h.proximityPort.isEnabledState)
        assertEquals(1, h.audioRouterPort.focusAbandonCount)
        assertEquals(1, h.notificationPort.stopForegroundCalls)
    }

    @Test
    fun aColleaguesPictureShowsInTheRingingAndTheAnsweredCallNotification() {
        val h = createHarness()
        h.coordinator.reportIncomingCall(
            WireIncomingCallRequest(
                callId = "call-7",
                handle = "201",
                handleType = WireHandleType.PHONE_NUMBER,
                displayName = "Anna Weber",
                hasVideo = false,
                serverId = "pbx.example.org",
            ),
        )
        assertEquals(null, h.notificationPort.pictures["call-7"])

        val picture = byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47)
        h.coordinator.updateCall(WireCallUpdate(callId = "call-7", picture = picture))
        assertTrue(picture.contentEquals(h.notificationPort.pictures["call-7"]))
        assertEquals("Anna Weber", h.notificationPort.incomingNotifications["call-7"])

        // A later update without a picture keeps it.
        h.coordinator.updateCall(WireCallUpdate(callId = "call-7", displayName = "Anna Weber, Fernhill IT"))
        h.coordinator.onSystemAnswer("call-7")
        assertEquals("Anna Weber, Fernhill IT", h.notificationPort.ongoingNotifications["call-7"])
        assertTrue(picture.contentEquals(h.notificationPort.pictures["call-7"]))
    }

    @Test
    fun twoCallsHoldFirstOnSecondAnswerSwapGroupAndRespectMaxCallGroups() {
        val h = createHarness()
        val events = mutableListOf<TelecomEvent>()
        h.coordinator.attachEventSink(events::add)

        h.coordinator.configure(
            WireTelecomConfig(
                appName = "NeoPBX",
                maxCallGroups = 1L,
                maxCallsPerCallGroup = 1L,
                supportsVideo = false,
                includesCallsInRecents = false,
                ringtoneSound = null,
                iconAssetName = null,
                provisionalCallerName = "Incoming call",
                carSupportEnabled = true,
            ),
        )
        assertEquals(false, h.telecomPort.registeredConfig?.includesCallsInRecents)

        h.coordinator.reportIncomingCall(
            WireIncomingCallRequest("c1", "+493023125101", WireHandleType.PHONE_NUMBER, "A", false, null),
        )
        assertFailsWith<TelecomError> {
            h.coordinator.reportIncomingCall(
                WireIncomingCallRequest("c2", "+493023125102", WireHandleType.PHONE_NUMBER, "B", false, null),
            )
        }

        h.coordinator.configure(
            WireTelecomConfig(
                appName = "NeoPBX",
                maxCallGroups = 2L,
                maxCallsPerCallGroup = 2L,
                supportsVideo = true,
                includesCallsInRecents = true,
                ringtoneSound = null,
                iconAssetName = null,
                provisionalCallerName = "Incoming call",
                carSupportEnabled = true,
            ),
        )
        h.coordinator.onSystemAnswer("c1")
        h.coordinator.reportIncomingCall(
            WireIncomingCallRequest("c2", "+493023125102", WireHandleType.PHONE_NUMBER, "B", false, null),
        )
        h.coordinator.onSystemAnswer("c2")

        assertEquals(true, h.telecomPort.heldStates["c1"])
        assertTrue(events.contains(TelecomEvent.CallHeld("c1", true)))
        assertTrue(events.contains(TelecomEvent.CallAnswered("c2")))
        assertTrue(events.contains(TelecomEvent.CallsSwapped("c2", "c1")))

        h.coordinator.swapCalls("c2", "c1")
        assertEquals(true, h.telecomPort.heldStates["c2"])
        assertEquals(false, h.telecomPort.heldStates["c1"])
        assertTrue(events.contains(TelecomEvent.CallsSwapped("c1", "c2")))

        h.coordinator.groupCalls("c1", "c2")
        assertTrue(events.contains(TelecomEvent.CallsGrouped("c1", "c2")))

        // Ending call 2 while call 1 remains active must re-promote call 1's ongoing notification.
        h.notificationPort.ongoingNotifications.clear()
        h.coordinator.onSystemDisconnect("c2", WireEndReason.REMOTE_ENDED)
        assertEquals("A", h.notificationPort.ongoingNotifications["c1"])
        assertTrue(h.notificationPort.cancelledNotifications.contains("c2"))
        assertEquals(0, h.notificationPort.stopForegroundCalls)
    }

    @Test
    fun lateShowIncomingCallUiDoesNotOverwriteAnsweredOrOutgoingNotification() {
        val h = createHarness()
        h.coordinator.reportIncomingCall(
            WireIncomingCallRequest("c1", "+493023125101", WireHandleType.PHONE_NUMBER, "Anna Weber", false, null),
        )
        h.coordinator.onSystemAnswer("c1")
        assertNull(h.notificationPort.incomingNotifications["c1"])
        assertEquals("Anna Weber", h.notificationPort.ongoingNotifications["c1"])

        // Android Telecom can deliver onShowIncomingCallUi after the call is already answered.
        h.coordinator.onShowIncomingCallUi("c1")
        assertNull(h.notificationPort.incomingNotifications["c1"])
        assertEquals("Anna Weber", h.notificationPort.ongoingNotifications["c1"])

        // Outgoing calls must also ignore onShowIncomingCallUi.
        h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest("c2", "+493023125102", WireHandleType.PHONE_NUMBER, "Klara Hoffmann", false, null, false),
        )
        h.coordinator.onShowIncomingCallUi("c2")
        assertNull(h.notificationPort.incomingNotifications["c2"])
        assertEquals("Klara Hoffmann", h.notificationPort.ongoingNotifications["c2"])
    }

    /** An extension with the digits of a help line is a call to 142@<server> for Android. */
    @Test
    fun anAddressStaysOnTheConnectionAndTheNumberIsShown() {
        val h = createHarness()
        h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest("a1", "142@pbx.fernhill.example", WireHandleType.GENERIC, null, false, null, false),
        )
        h.coordinator.reportCallConnected("a1")
        assertEquals("142", h.notificationPort.ongoingNotifications["a1"])
        assertEquals("142", h.notificationPort.ongoingHandles["a1"])
        h.coordinator.updateCall(WireCallUpdate("a1", displayName = "Workshop"))
        assertEquals("Workshop", h.notificationPort.ongoingNotifications["a1"])
        assertEquals("142", h.notificationPort.ongoingHandles["a1"])
        assertEquals("142@pbx.fernhill.example", h.telecomPort.updatedHandles["a1"])

        // An address that is no number is shown whole
        h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest("a2", "lea@fernhill.example", WireHandleType.GENERIC, null, false, null, false),
        )
        assertEquals("lea@fernhill.example", h.notificationPort.ongoingNotifications["a2"])
    }

    @Test
    fun incomingConnectionFailureDefersOnlyWhenAnotherCallIsConnected() {
        val h = createHarness()
        h.coordinator.reportIncomingCall(
            WireIncomingCallRequest("c1", "+493023125101", WireHandleType.PHONE_NUMBER, "Anna Weber", false, null),
        )
        h.coordinator.reportIncomingCall(
            WireIncomingCallRequest("c2", "+493023125102", WireHandleType.PHONE_NUMBER, "Klara Hoffmann", false, null),
        )
        // Neither call is connected yet.
        assertFalse(h.coordinator.hasOtherConnectedCall("c2"))
        assertFalse(
            TelecomConnectionService.shouldDeferIncomingConnectionFailure(
                retryCount = 0,
                hasCall = h.coordinator.getCall("c2") != null,
                mayBlockBriefly = h.coordinator.mayBlockIncomingBriefly("c2"),
            ),
        )

        // Once c1 is answered (and even when held), a transient Telecom rejection of c2 defers.
        h.coordinator.onSystemAnswer("c1")
        assertTrue(h.coordinator.hasOtherConnectedCall("c2"))
        assertFalse(h.coordinator.hasOtherConnectedCall("c1"))
        assertTrue(
            TelecomConnectionService.shouldDeferIncomingConnectionFailure(
                retryCount = 0,
                hasCall = h.coordinator.getCall("c2") != null,
                mayBlockBriefly = h.coordinator.mayBlockIncomingBriefly("c2"),
            ),
        )
        h.coordinator.setHeld("c1", true)
        assertTrue(h.coordinator.hasOtherConnectedCall("c2"))

        // Exhausted retries or ended calls must not defer.
        assertFalse(
            TelecomConnectionService.shouldDeferIncomingConnectionFailure(
                retryCount = 2,
                hasCall = true,
                mayBlockBriefly = true,
            ),
        )
        assertFalse(
            TelecomConnectionService.shouldDeferIncomingConnectionFailure(
                retryCount = 0,
                hasCall = false,
                mayBlockBriefly = true,
            ),
        )
    }

    @Test
    fun incomingConnectionFailureDefersRightAfterAnotherCallEnded() {
        var now = 1_000_000L
        val h = createHarness(clockMs = { now })
        h.coordinator.reportIncomingCall(
            WireIncomingCallRequest("c1", "+493023125101", WireHandleType.PHONE_NUMBER, "Anna Weber", false, null),
        )
        assertFalse(h.coordinator.mayBlockIncomingBriefly("c2"))
        h.coordinator.endCall("c1", WireEndReason.REMOTE_ENDED)
        now += 200
        assertTrue(h.coordinator.mayBlockIncomingBriefly("c2"))
        now += 10_000
        assertFalse(h.coordinator.mayBlockIncomingBriefly("c2"))
    }

    @Test
    fun aCallTheSystemRefusedDoesNotCountAsJustEnded() {
        val h = createHarness()
        h.coordinator.reportIncomingCall(
            WireIncomingCallRequest("c1", "+493023125101", WireHandleType.PHONE_NUMBER, "Anna Weber", false, null),
        )
        h.coordinator.onSystemConnectionFailed("c1")
        assertFalse(h.coordinator.mayBlockIncomingBriefly("c2"))
    }

    @Test
    fun theRetriesOfARefusedCallShareOneDeadline() {
        val first = TelecomConnectionService.incomingRetryDeadline(0L, 10_000L)
        assertEquals(12_500L, first)
        assertEquals(first, TelecomConnectionService.incomingRetryDeadline(first, 12_400L))
    }

    @Test
    fun systemHoldEchoOnAlreadyHeldCallDoesNotClobberActiveCallNotification() {
        val h = createHarness()
        val events = mutableListOf<TelecomEvent>()
        h.coordinator.attachEventSink(events::add)

        h.coordinator.reportIncomingCall(
            WireIncomingCallRequest("c1", "+493023125101", WireHandleType.PHONE_NUMBER, "Anna Weber", false, null),
        )
        h.coordinator.onSystemAnswer("c1")
        h.coordinator.reportIncomingCall(
            WireIncomingCallRequest("c2", "+493023125102", WireHandleType.PHONE_NUMBER, "Klara Hoffmann", false, null),
        )
        h.coordinator.onSystemAnswer("c2")
        assertEquals("c2", h.notificationPort.activeForegroundCallId)

        val holdEventsBefore = events.count { it == TelecomEvent.CallHeld("c1", true) }
        // Android Telecom invokes Connection.onHold() on c1 after c2 becomes active.
        h.coordinator.onSystemHold("c1", true)
        assertEquals(holdEventsBefore, events.count { it == TelecomEvent.CallHeld("c1", true) })
        assertEquals("c2", h.notificationPort.activeForegroundCallId)

        // Holding an active call while another call is active must keep the active call in foreground.
        h.coordinator.groupCalls("c1", "c2")
        h.coordinator.setHeld("c1", true)
        assertEquals("c2", h.notificationPort.activeForegroundCallId)
    }

    @Test
    fun otherAppCallHoldFocusLossAndResumeAreHandledCleanly() {
        val h = createHarness()
        val events = mutableListOf<TelecomEvent>()
        h.coordinator.attachEventSink(events::add)

        h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest("c1", "+493023125103", WireHandleType.PHONE_NUMBER, "Fernhill IT", false, null, false),
        )
        h.coordinator.reportOutgoingCallConnecting("c1")
        h.coordinator.reportCallConnected("c1")
        assertEquals(1, h.audioRouterPort.focusAcquireCount)

        // App-initiated hold and mute emit events matching iOS CallKit parity.
        h.coordinator.setMuted("c1", true)
        assertTrue(events.contains(TelecomEvent.CallMuted("c1", true)))

        // Cellular or other VoIP call asks Telecom to hold our call and takes audio focus.
        h.coordinator.onSystemHold("c1", true)
        h.audioRouterPort.emitExternalFocusChange(false)
        assertTrue(events.contains(TelecomEvent.CallHeld("c1", true)))
        assertTrue(events.contains(TelecomEvent.AudioSessionStateChanged(false)))

        // Cellular call ends and our call resumes: audio focus must be re-acquired.
        h.coordinator.onSystemHold("c1", false)
        assertEquals(2, h.audioRouterPort.focusAcquireCount)
        assertTrue(events.contains(TelecomEvent.CallHeld("c1", false)))

        // Cellular or other VoIP call asks Telecom to end our call ("end and accept").
        h.coordinator.onSystemDisconnect("c1", WireEndReason.LOCAL_ENDED)
        assertTrue(events.contains(TelecomEvent.CallEnded("c1", WireEndReason.LOCAL_ENDED)))
        assertTrue(h.coordinator.activeCallIds().isEmpty())
    }

    @Test
    fun androidsOwnMuteIsHeardOfAtEachPressAndTheAppsMuteStaysOverARouteChange() {
        val h = createHarness()
        val events = mutableListOf<TelecomEvent>()
        h.coordinator.attachEventSink(events::add)
        for (id in listOf("c1", "c2")) {
            h.coordinator.startOutgoingCall(
                WireOutgoingCallRequest(id, "+493023125103", WireHandleType.PHONE_NUMBER, "Fernhill IT", false, null, false),
            )
        }

        // Muted in the app: what Android says of its own switch with a new route changes nothing
        h.coordinator.setMuted("c1", true)
        events.clear()
        h.coordinator.onSystemMute("c1", false)
        assertEquals(emptyList<TelecomEvent>(), events)

        // A press on the headset, opened again by the app; what Android says of that is no press
        h.coordinator.onSystemMute("c1", true)
        h.coordinator.setMuted("c2", false)
        h.coordinator.onSystemMute("c1", false)
        h.coordinator.onSystemMute("c1", true)
        assertEquals(
            listOf<TelecomEvent>(
                TelecomEvent.CallMuted("c1", true),
                TelecomEvent.CallMuted("c2", false),
                TelecomEvent.CallMuted("c1", true),
            ),
            events,
        )
    }

    @Test
    fun aMuteBesideAnEmergencyCallIsOpenedAgainAtOnce() {
        val h = createHarness()
        val events = mutableListOf<TelecomEvent>()
        h.coordinator.attachEventSink(events::add)
        fun start(id: String, emergency: Boolean) = h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest(id, "+493023125103", WireHandleType.PHONE_NUMBER, "Fernhill IT", false, null, emergency),
        )

        // Alone it stays muted, as any call
        start("e", emergency = true)
        h.coordinator.onSystemMute("e", true)
        assertTrue(h.telecomPort.mutedStates.isEmpty())
        h.coordinator.onSystemMute("e", false)
        start("c", emergency = false)
        events.clear()

        // Android tells every call, and twice at times; one press is one mute
        repeat(2) {
            for (id in listOf("e", "c", "c")) h.coordinator.onSystemMute(id, true)
            assertEquals(false, h.telecomPort.mutedStates["e"])
            for (id in listOf("e", "c", "c")) h.coordinator.onSystemMute(id, false)
        }
        assertEquals(
            listOf<TelecomEvent>(
                TelecomEvent.CallMuted("e", true),
                TelecomEvent.CallMuted("c", true),
                TelecomEvent.CallMuted("e", true),
                TelecomEvent.CallMuted("c", true),
            ),
            events,
        )
    }

    @Test
    fun pushDataMessageWakesCallAndEndedElsewhereCancelsIt() {
        val h = createHarness()
        val events = mutableListOf<TelecomEvent>()

        // Buffer events while Flutter is detached, then flush on attach.
        h.coordinator.handleFcmDataMessage(
            mapOf(
                "handle" to "opaque-77",
                "server_id" to "pbx.example.org",
                "kind" to "incoming_call",
            ),
        )
        assertEquals(1, h.telecomPort.incomingCalls.size)
        val provisionalCallId = h.telecomPort.incomingCalls.single()
        assertEquals("Incoming call", h.notificationPort.incomingNotifications[provisionalCallId])
        // The wake's handle is not the caller's number: the call screen shows none.
        assertEquals("", h.coordinator.getCall(provisionalCallId)?.handle)

        h.coordinator.attachEventSink(events::add)
        val wakeEvent = events.filterIsInstance<TelecomEvent.PushWakeReceived>().single()
        assertEquals(provisionalCallId, wakeEvent.provisionalCallId)
        assertEquals("opaque-77", wakeEvent.payload.handle)

        h.coordinator.updateCall(WireCallUpdate(callId = provisionalCallId, displayName = "Anna Weber"))

        // Duplicate incoming push for the same active call must not overwrite displayName or add a 2nd connection.
        h.coordinator.handleFcmDataMessage(
            mapOf(
                "handle" to "opaque-77",
                "server_id" to "pbx.example.org",
                "kind" to "incoming_call",
            ),
        )
        assertEquals(1, h.telecomPort.incomingCalls.size)
        assertEquals("Anna Weber", h.coordinator.getCall(provisionalCallId)?.displayName)

        // When call limit is reached, an extra FCM push must not throw uncaught TelecomError.
        h.coordinator.configure(
            WireTelecomConfig("NeoPBX", 1L, 1L, true, true, null, null, "Incoming call", true),
        )
        h.coordinator.handleFcmDataMessage(
            mapOf(
                "handle" to "opaque-overflow",
                "server_id" to "pbx.example.org",
                "kind" to "incoming_call",
                "call_id" to "overflow-call",
            ),
        )
        assertTrue(events.contains(TelecomEvent.CallEnded("overflow-call", WireEndReason.FAILED)))
        assertEquals(listOf(provisionalCallId), h.coordinator.activeCallIds())

        h.coordinator.handleFcmDataMessage(
            mapOf(
                "handle" to "opaque-77",
                "server_id" to "pbx.example.org",
                "kind" to "ended_elsewhere",
            ),
        )
        assertEquals(
            WireEndReason.ANSWERED_ELSEWHERE,
            h.telecomPort.disconnected[provisionalCallId],
        )
        assertTrue(
            events.contains(
                TelecomEvent.CallEnded(provisionalCallId, WireEndReason.ANSWERED_ELSEWHERE),
            ),
        )
        assertNull(h.notificationPort.incomingNotifications[provisionalCallId])
    }

    @Test
    fun chatAndVoicemailWakesNeverRingAndUnknownKindsAreDropped() {
        assertEquals(
            WirePushWakeKind.ALERT,
            PushMessageParser.parse(mapOf("handle" to "h1", "server_id" to "s", "kind" to "message"))?.kind,
        )
        assertEquals(
            WirePushWakeKind.ALERT,
            PushMessageParser.parse(mapOf("handle" to "h2", "server_id" to "s", "kind" to "voicemail"))?.kind,
        )
        assertEquals(
            WirePushWakeKind.ALERT,
            PushMessageParser.parse(mapOf("handle" to "h4", "server_id" to "s", "kind" to "fax"))?.kind,
        )
        assertNull(PushMessageParser.parse(mapOf("handle" to "h3", "server_id" to "s", "kind" to "telex")))

        val h = createHarness()
        val events = mutableListOf<TelecomEvent>()
        h.coordinator.attachEventSink(events::add)
        h.coordinator.handleFcmDataMessage(mapOf("handle" to "h1", "server_id" to "s", "kind" to "message"))
        h.coordinator.handleFcmDataMessage(mapOf("handle" to "h2", "server_id" to "s", "kind" to "voicemail"))
        h.coordinator.handleFcmDataMessage(mapOf("handle" to "h3", "server_id" to "s", "kind" to "telex"))
        assertTrue(h.telecomPort.incomingCalls.isEmpty(), "a message or voicemail wake rang")
        val wakes = events.filterIsInstance<TelecomEvent.PushWakeReceived>()
        assertEquals(listOf("h1", "h2"), wakes.map { it.payload.handle })
        assertTrue(wakes.all { it.provisionalCallId == null })
    }

    @Test
    fun recentWakesAreHandedOutOnceAndOldOnesAreForgotten() {
        var now = 1_000_000L
        val coordinator = TelecomCoordinator(
            telecomPort = FakeTelecomPort(),
            notificationPort = FakeNotificationPort(),
            audioRouterPort = FakeAudioRouterPort(),
            proximityPort = FakeProximityPort(),
            permissionsPort = FakePermissionsPort(),
            pushBackend = FakePushBackend(true, "t"),
            clockMs = { now },
        )
        coordinator.handleFcmDataMessage(mapOf("handle" to "old", "server_id" to "s", "kind" to "message"))
        now += TelecomCoordinator.RECENT_WAKE_MS + 1
        coordinator.handleFcmDataMessage(mapOf("handle" to "call", "server_id" to "s", "kind" to "incoming_call"))
        coordinator.handleFcmDataMessage(mapOf("handle" to "chat", "server_id" to "s", "kind" to "message"))

        val taken = coordinator.takeRecentWakes()
        assertEquals(listOf("call", "chat"), taken.map { it.payload.handle })
        assertNotNull(taken.first().provisionalCallId, "the call wake names the ringing call")
        assertTrue(coordinator.takeRecentWakes().isEmpty(), "a wake is handed out once")
    }

    private class MemoryConfigStore(var stored: WireTelecomConfig? = null) : TelecomConfigStore {
        override fun load(): WireTelecomConfig? = stored
        override fun save(config: WireTelecomConfig) {
            stored = config
        }
    }

    @Test
    fun aPushForAPhoneSystemThePhoneLeftRingsNothing() {
        val store = MemoryConfigStore(
            WireTelecomConfig("NeoPBX", 2L, 2L, false, true, null, null, "NeoPBX call", true, listOf("srv-office")),
        )
        val telecomPort = FakeTelecomPort()
        val coordinator = TelecomCoordinator(
            telecomPort = telecomPort,
            notificationPort = FakeNotificationPort(),
            audioRouterPort = FakeAudioRouterPort(),
            proximityPort = FakeProximityPort(),
            permissionsPort = FakePermissionsPort(),
            pushBackend = FakePushBackend(true, "t"),
            configStore = store,
        )
        val events = mutableListOf<TelecomEvent>()
        coordinator.attachEventSink(events::add)
        fun push(server: String, handle: String) = coordinator.handlePushPayload(
            PushMessageParser.parse(mapOf("handle" to handle, "server_id" to server, "kind" to "incoming_call"))!!,
        )

        // Before Dart runs, the list kept from its last configuration decides.
        assertFalse(push("srv-left", "h-1"), "a push of a phone system the phone left was taken")
        assertTrue(telecomPort.incomingCalls.isEmpty(), "a push of a phone system the phone left rang")
        assertTrue(events.isEmpty())
        assertTrue(push("srv-office", "h-2"))
        assertEquals(1, telecomPort.incomingCalls.size)

        // Dart configures without the list first: the list stays.
        coordinator.configure(WireTelecomConfig("NeoPBX", 2L, 2L, false, true, null, null, "NeoPBX call", true))
        assertEquals(listOf("srv-office"), store.stored?.pushServerIds)
        assertFalse(push("srv-left", "h-3"))
        // Signed in again: it rings.
        coordinator.configure(
            WireTelecomConfig("NeoPBX", 2L, 2L, false, true, null, null, "NeoPBX call", true, listOf("srv-office", "srv-left")),
        )
        assertTrue(push("srv-left", "h-4"))
        assertEquals(2, telecomPort.incomingCalls.size)
    }

    @Test
    fun aPushBeforeDartRunsRingsWithTheStoredLanguageAndRegistersTheAccount() {
        val store = MemoryConfigStore(
            WireTelecomConfig("NeoPBX", 2L, 2L, false, true, null, null, "NeoPBX-Anruf", true),
        )
        val telecomPort = FakeTelecomPort()
        val notificationPort = FakeNotificationPort()
        val coordinator = TelecomCoordinator(
            telecomPort = telecomPort,
            notificationPort = notificationPort,
            audioRouterPort = FakeAudioRouterPort(),
            proximityPort = FakeProximityPort(),
            permissionsPort = FakePermissionsPort(),
            pushBackend = FakePushBackend(true, "t"),
            configStore = store,
        )
        assertFalse(coordinator.hasEventSink())
        coordinator.handleFcmDataMessage(mapOf("handle" to "cold-1", "server_id" to "s", "kind" to "incoming_call"))
        val callId = telecomPort.incomingCalls.single()
        assertEquals("NeoPBX-Anruf", notificationPort.incomingNotifications[callId])
        assertEquals("NeoPBX-Anruf", telecomPort.registeredConfig?.provisionalCallerName)
        assertTrue(notificationPort.channelsEnsured > 0, "the call channels were not made")

        // Dart configures later: the new text is kept for the next cold start.
        coordinator.configure(WireTelecomConfig("NeoPBX", 2L, 2L, false, true, null, null, "Appel NeoPBX", true))
        assertEquals("Appel NeoPBX", store.stored?.provisionalCallerName)
        coordinator.attachEventSink { }
        assertTrue(coordinator.hasEventSink())
    }

    @Test
    fun pushParserIgnoresMalformedPayloadAndHandlesAlreadyEnded() {
        assertNull(PushMessageParser.parse(mapOf("server_id" to "pbx.example.org")))
        assertNull(PushMessageParser.parse(mapOf("handle" to "   \r\n  ")))

        val parsed = PushMessageParser.parse(
            mapOf(
                "handle" to "  opaque-gone\r\n ",
                "server_id" to " pbx.example.org ",
                "kind" to "call",
                "already_ended" to "true",
                "call_id" to "gone-1",
            ),
        )
        assertNotNull(parsed)
        assertEquals("opaque-gone", parsed.handle)
        assertEquals("pbx.example.org", parsed.serverId)
        assertEquals(WirePushWakeKind.INCOMING_CALL, parsed.kind)
        assertTrue(parsed.alreadyEnded)

        val h = createHarness()
        val events = mutableListOf<TelecomEvent>()
        h.coordinator.attachEventSink(events::add)
        h.coordinator.simulatePush(parsed)

        assertTrue(h.telecomPort.incomingCalls.isEmpty())
        assertTrue(
            events.contains(TelecomEvent.CallEnded("gone-1", WireEndReason.ANSWERED_ELSEWHERE)),
        )
    }

    @Test
    fun audioRoutesSelectionMappingAndBatteryPermissionsWork() = runTest {
        val h = createHarness(pushCompiledIn = false)
        val events = mutableListOf<TelecomEvent>()
        h.coordinator.attachEventSink(events::add)

        h.coordinator.setAudioRoute("speaker")
        assertEquals("speaker", h.coordinator.getCurrentAudioRoute()?.id)
        assertTrue(events.any { it is TelecomEvent.AudioRoutesChanged })

        assertFailsWith<TelecomError> {
            h.coordinator.setAudioRoute("unknown-device")
        }

        assertEquals(
            WireAudioRouteType.EARPIECE,
            AndroidAudioRouter.mapDeviceType(AudioDeviceInfo.TYPE_BUILTIN_EARPIECE, inCarMode = false),
        )
        assertEquals(
            WireAudioRouteType.SPEAKER,
            AndroidAudioRouter.mapDeviceType(AudioDeviceInfo.TYPE_BUILTIN_SPEAKER, inCarMode = false),
        )
        assertEquals(
            WireAudioRouteType.BLUETOOTH,
            AndroidAudioRouter.mapDeviceType(AudioDeviceInfo.TYPE_BLUETOOTH_SCO, inCarMode = false),
        )
        assertEquals(
            WireAudioRouteType.WIRED,
            AndroidAudioRouter.mapDeviceType(AudioDeviceInfo.TYPE_WIRED_HEADSET, inCarMode = false),
        )
        assertEquals(
            WireAudioRouteType.CAR,
            AndroidAudioRouter.mapDeviceType(AudioDeviceInfo.TYPE_BLUETOOTH_SCO, inCarMode = true),
        )
        assertEquals(
            WireAudioRouteType.CAR,
            AndroidAudioRouter.mapDeviceType(AudioDeviceInfo.TYPE_BUS, inCarMode = false),
        )

        val tokens = h.coordinator.registerForPush()
        assertFalse(tokens.pushCompiledIn)
        assertNull(tokens.fcmToken)

        val perms = h.coordinator.getPermissionsStatus()
        assertTrue(perms.batteryOptimizationRestricted)
        assertFalse(perms.fullScreenIntentGranted)
        assertFalse(perms.pushCompiledIn)

        h.coordinator.openBatteryOptimizationSettings()
        h.coordinator.openFullScreenIntentSettings()
        assertEquals(1, h.permissionsPort.batterySettingsOpened)
        assertEquals(1, h.permissionsPort.fullScreenSettingsOpened)

        assertEquals(DisconnectCause.REMOTE, TelecomCallConnection.mapDisconnectCause(WireEndReason.REMOTE_ENDED))
        assertEquals(DisconnectCause.ANSWERED_ELSEWHERE, TelecomCallConnection.mapDisconnectCause(WireEndReason.ANSWERED_ELSEWHERE))
        assertEquals(DisconnectCause.REJECTED, TelecomCallConnection.mapDisconnectCause(WireEndReason.DECLINED))
        assertEquals(DisconnectCause.MISSED, TelecomCallConnection.mapDisconnectCause(WireEndReason.UNANSWERED))
        assertEquals(DisconnectCause.ERROR, TelecomCallConnection.mapDisconnectCause(WireEndReason.FAILED))
    }

    @Test
    fun callsTelecomCarriesUseTelecomsRoutesAndLeaveFocusAndModeToTelecom() {
        val h = createHarness()
        h.telecomPort.handsToTelecom = true
        val events = mutableListOf<TelecomEvent>()
        h.coordinator.attachEventSink(events::add)

        h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest("t1", "+493023125104", WireHandleType.PHONE_NUMBER, "Fernhill IT", false, null, false),
        )
        h.coordinator.reportCallConnected("t1")
        h.coordinator.setHeld("t1", true)
        h.coordinator.setHeld("t1", false)
        // Telecom sets the mode and takes focus for its calls; the app must not.
        assertEquals(0, h.audioRouterPort.focusAcquireCount)

        val earpiece = WireAudioRoute("ep:1", "Earpiece", WireAudioRouteType.EARPIECE, true)
        val speaker = WireAudioRoute("ep:2", "Speaker", WireAudioRouteType.SPEAKER, false)
        h.telecomPort.telecomRoutes = listOf(earpiece, speaker) to earpiece
        events.clear()

        // The person picks the speaker: Telecom is asked, AudioManager is not touched, and the
        // app keeps showing the earpiece until Telecom reports the switch.
        h.coordinator.setAudioRoute("speaker")
        assertEquals(listOf("speaker"), h.telecomPort.requestedTelecomRoutes)
        assertEquals(0, h.audioRouterPort.selectCount)
        assertTrue(events.none { it is TelecomEvent.AudioRoutesChanged })
        assertEquals("ep:1", h.coordinator.getCurrentAudioRoute()?.id)
        assertEquals(listOf("ep:1", "ep:2"), h.coordinator.getAudioRoutes().map { it.id })

        // AudioManager's own view is not the call's while Telecom reports routes.
        h.audioRouterPort.emitExternalRouteChange()
        assertTrue(events.none { it is TelecomEvent.AudioRoutesChanged })

        val switched = listOf(earpiece.copy(isCurrent = false), speaker.copy(isCurrent = true)) to
            speaker.copy(isCurrent = true)
        h.telecomPort.telecomRoutes = switched
        h.coordinator.onTelecomAudioRoutesChanged(switched)
        assertEquals(
            TelecomEvent.AudioRoutesChanged(switched.first, switched.second),
            events.single { it is TelecomEvent.AudioRoutesChanged },
        )
        assertEquals("ep:2", h.coordinator.getCurrentAudioRoute()?.id)

        assertFailsWith<TelecomError> { h.coordinator.setAudioRoute("ep:9") }
        h.coordinator.endCall("t1", WireEndReason.LOCAL_ENDED)
        assertEquals(0, h.audioRouterPort.focusAbandonCount)
    }

    @Test
    fun callsTelecomRefusesKeepTheAppsOwnFocusAndRouting() {
        val h = createHarness()
        h.telecomPort.handsToTelecom = false
        h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest("n1", "+493023125105", WireHandleType.PHONE_NUMBER, null, false, null, false),
        )
        assertEquals(1, h.audioRouterPort.focusAcquireCount)
        h.coordinator.setAudioRoute("speaker")
        assertEquals(1, h.audioRouterPort.selectCount)
        assertEquals("speaker", h.coordinator.getCurrentAudioRoute()?.id)
    }

    private class RefusedHarness {
        val scheduled = mutableListOf<() -> Unit>()
        val audio = FakeAudioRouterPort()
        val notifications = FakeNotificationPort()
        val locks = FakeLocks()
        val coordinator = TelecomCoordinator(
            telecomPort = FakeTelecomPort().apply { handsToTelecom = true },
            notificationPort = notifications,
            audioRouterPort = audio,
            proximityPort = FakeProximityPort(),
            permissionsPort = FakePermissionsPort(),
            pushBackend = FakePushBackend(false),
            locksPort = locks,
            timeoutScheduler = object : CallTimeoutScheduler {
                override fun schedule(delayMs: Long, task: () -> Unit): AutoCloseable {
                    scheduled.add(task)
                    return AutoCloseable { scheduled.remove(task) }
                }
            },
        )
        fun place(id: String, goesOn: Boolean, handle: String = "142@pbx.fernhill.example") =
            coordinator.startOutgoingCall(
                WireOutgoingCallRequest(id, handle, WireHandleType.GENERIC, null, false, null, goesOn),
            )
    }

    @Test
    fun aRefusedCallThatEndsBeforeTheFocusIsFreeTakesNoFocusAfterwards() {
        val h = RefusedHarness()
        h.place("e", goesOn = true)
        h.audio.focusLocked = true
        h.coordinator.onSystemConnectionFailed("e")
        h.coordinator.endCall("e", WireEndReason.REMOTE_ENDED)
        assertTrue(h.scheduled.isEmpty())
        h.audio.focusLocked = false
        while (h.scheduled.isNotEmpty()) h.scheduled.removeAt(0).invoke()
        assertEquals(h.audio.focusAcquireCount, h.audio.focusAbandonCount)
    }

    @Test
    fun aRefusedCallGivesTheFocusBackAfterAnotherAppTookItForAMoment() {
        val h = RefusedHarness()
        h.place("e", goesOn = true)
        h.coordinator.onSystemConnectionFailed("e")
        h.audio.emitExternalFocusChange(false)
        h.coordinator.endCall("e", WireEndReason.REMOTE_ENDED)
        assertEquals(1, h.audio.focusAbandonCount)
    }

    @Test
    fun aRefusedCallTakesTheFocusWhenTheHeldTelecomCallEnds() {
        val h = RefusedHarness()
        h.place("a", goesOn = false, handle = "201")
        h.coordinator.reportCallConnected("a")
        h.place("e", goesOn = true)
        h.audio.focusLocked = true
        h.coordinator.onSystemConnectionFailed("e")
        repeat(60) { if (h.scheduled.isNotEmpty()) h.scheduled.removeAt(0).invoke() }
        h.coordinator.reportCallConnected("e")
        h.coordinator.endCall("a", WireEndReason.REMOTE_ENDED)
        h.audio.focusLocked = false
        repeat(60) { if (h.scheduled.isNotEmpty()) h.scheduled.removeAt(0).invoke() }
        assertTrue(h.audio.focusAcquireCount >= 1)
    }

    /** A held call Telecom does not carry has no focus while Telecom locks it: whoever takes it up asks until it is free. */
    @Test
    fun aRefusedCallTakenUpAgainTakesTheFocusOnceItIsFree() {
        val takeUp = listOf<(TelecomCoordinator) -> Unit>(
            { it.setHeld("e", false) },
            { it.onSystemHold("e", false) },
            { it.swapCalls("a", "e") },
            { it.groupCalls("a", "e") },
        )
        for ((n, up) in takeUp.withIndex()) {
            val h = RefusedHarness()
            h.audio.focusLocked = true
            h.place("e", goesOn = true)
            h.coordinator.onSystemConnectionFailed("e")
            h.coordinator.reportCallConnected("e")
            h.place("a", goesOn = false, handle = "201")
            h.coordinator.reportCallConnected("a")
            assertTrue(h.coordinator.getCall("e")!!.isHeld)
            while (h.scheduled.isNotEmpty()) h.scheduled.removeAt(0).invoke()

            up(h.coordinator)
            h.audio.focusLocked = false
            while (h.scheduled.isNotEmpty()) h.scheduled.removeAt(0).invoke()
            assertEquals(1, h.audio.focusAcquireCount, "way $n")
        }
    }

    /** Two refused calls share the next try for the focus: the one that stays goes on with it. */
    @Test
    fun aRefusedCallTakesTheFocusWhenTheOtherRefusedOneEndsFirst() {
        val h = RefusedHarness()
        h.audio.focusLocked = true
        for (id in listOf("e1", "e2")) {
            h.place(id, goesOn = true)
            h.coordinator.onSystemConnectionFailed(id)
        }
        h.coordinator.endCall("e2", WireEndReason.REMOTE_ENDED)
        h.audio.focusLocked = false
        while (h.scheduled.isNotEmpty()) h.scheduled.removeAt(0).invoke()
        assertEquals(1, h.audio.focusAcquireCount)
    }

    @Test
    fun anEmergencyCallIsAFullCallBesideTwoOthers() {
        val h = RefusedHarness()
        for (id in listOf("a", "b")) {
            h.place(id, goesOn = false, handle = "20$id")
            h.coordinator.reportCallConnected(id)
        }
        assertFailsWith<TelecomError> { h.place("c", goesOn = false, handle = "203") }
        h.place("e", goesOn = true)
        h.coordinator.onSystemConnectionFailed("e")
        assertEquals("142", h.notifications.ongoingHandles["e"])
        assertEquals(1, h.audio.focusAcquireCount)
        assertTrue(h.coordinator.getCall("b")!!.isHeld)
    }

    /** An emergency call Telecom refuses after it took it keeps everything a call has (#3162). */
    @Test
    fun aCallThatGoesOnKeepsItsNotificationSoundAndLocksWhenTelecomRefusesIt() {
        val scheduled = mutableListOf<() -> Unit>()
        val telecomPort = FakeTelecomPort().apply { handsToTelecom = true }
        val notifications = FakeNotificationPort()
        val audio = FakeAudioRouterPort()
        val locks = FakeLocks()
        val coordinator = TelecomCoordinator(
            telecomPort = telecomPort,
            notificationPort = notifications,
            audioRouterPort = audio,
            proximityPort = FakeProximityPort(),
            permissionsPort = FakePermissionsPort(),
            pushBackend = FakePushBackend(false),
            locksPort = locks,
            timeoutScheduler = object : CallTimeoutScheduler {
                override fun schedule(delayMs: Long, task: () -> Unit): AutoCloseable {
                    scheduled.add(task)
                    return AutoCloseable { scheduled.remove(task) }
                }
            },
        )
        val events = mutableListOf<TelecomEvent>()
        coordinator.attachEventSink(events::add)
        fun place(id: String, goesOn: Boolean) = coordinator.startOutgoingCall(
            WireOutgoingCallRequest(id, "142@pbx.fernhill.example", WireHandleType.GENERIC, "142", false, null, goesOn),
        )

        val refusals = listOf<(String) -> Unit>(
            coordinator::onSystemConnectionFailed,
            { coordinator.onSystemDisconnect(it, WireEndReason.FAILED) },
        )
        for ((n, refuse) in refusals.withIndex()) {
            val id = "e$n"
            place(id, goesOn = true)
            assertEquals(n, audio.focusAcquireCount, "Telecom has the sound")
            coordinator.setAudioRoute("speaker")
            assertEquals(n, audio.selectCount)

            // Telecom lets go of the sound a moment after it refused the call
            audio.focusLocked = true
            refuse(id)
            assertEquals(1, scheduled.size)
            scheduled.removeAt(0).invoke()
            assertEquals(n, audio.focusAcquireCount)
            audio.focusLocked = false
            scheduled.removeAt(0).invoke()
            assertNotNull(coordinator.getCall(id))
            assertEquals("142", notifications.ongoingHandles[id])
            assertEquals(id, notifications.activeForegroundCallId)
            assertFalse(notifications.cancelledNotifications.contains(id))
            assertEquals(n, notifications.stopForegroundCalls)
            assertTrue(locks.held)
            assertEquals(n + 1, audio.focusAcquireCount)
            assertEquals("speaker", coordinator.getCurrentAudioRoute()?.id)
            assertTrue(events.none { it is TelecomEvent.CallEnded && it.callId == id })
            // However long it rings, only the app or the person ends it
            assertTrue(scheduled.isEmpty())

            coordinator.reportCallConnected(id)
            coordinator.setHeld(id, true)
            coordinator.setHeld(id, false)
            assertEquals(n + 1, audio.focusAcquireCount)
            // Hang-up of the notification
            coordinator.onSystemDisconnect(id)
            assertTrue(scheduled.isEmpty())
            assertTrue(events.contains(TelecomEvent.CallEnded(id, WireEndReason.LOCAL_ENDED)))
            assertFalse(notifications.ongoingNotifications.containsKey(id))
            assertFalse(locks.held)
            assertEquals(n + 1, audio.focusAbandonCount)
        }

        // One a car or a watch started is marked once the app knows its number
        coordinator.onSystemOutgoingCallCreated("car", "142", false)
        assertEquals(1, scheduled.size)
        val limit = scheduled.single()
        coordinator.updateCall(WireCallUpdate("car", goesOnWhenRefused = true))
        assertTrue(scheduled.isEmpty())
        coordinator.onSystemDisconnect("car", WireEndReason.FAILED)
        assertNotNull(coordinator.getCall("car"))
        coordinator.onSystemDisconnect("car")
        assertNull(coordinator.getCall("car"))
        coordinator.onSystemOutgoingCallCreated("car-2", "201", false)
        assertFalse(scheduled.single() === limit)
        coordinator.updateCall(WireCallUpdate("car-2", displayName = "Fernhill IT"))
        assertEquals(1, scheduled.size)
        coordinator.onSystemDisconnect("car-2")

        // Any other call ends with the refusal
        for ((n, refuse) in refusals.withIndex()) {
            place("o$n", goesOn = false)
            refuse("o$n")
            assertNull(coordinator.getCall("o$n"))
            assertTrue(events.contains(TelecomEvent.CallEnded("o$n", WireEndReason.FAILED)))
            assertFalse(locks.held)
        }
    }

    @Test
    fun telecomAudioStateMapsToRoutes() {
        val mask = CallAudioState.ROUTE_EARPIECE or CallAudioState.ROUTE_SPEAKER or CallAudioState.ROUTE_BLUETOOTH
        val (routes, current) = TelecomAudioRoutes.fromAudioState(
            supportedRouteMask = mask,
            route = CallAudioState.ROUTE_BLUETOOTH,
            bluetooth = listOf("00:11" to "Car kit", "00:22" to null),
            activeBluetooth = "00:22",
        )
        assertEquals(
            listOf(
                WireAudioRouteType.EARPIECE,
                WireAudioRouteType.SPEAKER,
                WireAudioRouteType.BLUETOOTH,
                WireAudioRouteType.BLUETOOTH,
            ),
            routes.map { it.type },
        )
        assertEquals("bt:00:22", current)
        assertEquals("Bluetooth", routes.last().name)
        assertEquals("Car kit", routes[2].name)

        val (speakerRoutes, speakerCurrent) = TelecomAudioRoutes.fromAudioState(
            supportedRouteMask = CallAudioState.ROUTE_EARPIECE or CallAudioState.ROUTE_SPEAKER,
            route = CallAudioState.ROUTE_SPEAKER,
            bluetooth = emptyList(),
            activeBluetooth = null,
        )
        val (wire, wireCurrent) = TelecomAudioRoutes.toWire(speakerRoutes, speakerCurrent)
        assertEquals(WireAudioRouteType.SPEAKER, wireCurrent?.type)
        assertEquals(1, wire.count { it.isCurrent })

        assertEquals(CallAudioState.ROUTE_SPEAKER, TelecomAudioRoutes.legacyRouteFor("route:${CallAudioState.ROUTE_SPEAKER}"))
        assertEquals(CallAudioState.ROUTE_BLUETOOTH, TelecomAudioRoutes.legacyRouteFor("bt:00:11"))
        assertNull(TelecomAudioRoutes.legacyRouteFor("route:3"))
        assertNull(TelecomAudioRoutes.legacyRouteFor("ep:1"))
        assertEquals("route:8", TelecomAudioRoutes.resolve(speakerRoutes, "SPEAKER")?.id)

        assertEquals(WireAudioRouteType.SPEAKER, TelecomAudioRoutes.typeOfEndpoint(CallEndpoint.TYPE_SPEAKER))
        assertEquals(WireAudioRouteType.EARPIECE, TelecomAudioRoutes.typeOfEndpoint(CallEndpoint.TYPE_EARPIECE))
        assertEquals(WireAudioRouteType.BLUETOOTH, TelecomAudioRoutes.typeOfEndpoint(CallEndpoint.TYPE_BLUETOOTH))
        assertEquals(WireAudioRouteType.WIRED, TelecomAudioRoutes.typeOfEndpoint(CallEndpoint.TYPE_WIRED_HEADSET))
    }

    @Test
    fun telecomSetupAndTeardownRouteRacesQueuePendingRouteAndRestoreIdleRoutes() {
        val h = createHarness()
        h.telecomPort.handsToTelecom = true
        val events = mutableListOf<TelecomEvent>()
        h.coordinator.attachEventSink(events::add)

        // Start a Telecom-backed call before TelecomConnectionService has delivered endpoints.
        h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest("t-setup", "+493023125108", WireHandleType.PHONE_NUMBER, "Setup Race", false, null, false),
        )
        // Early route selection during setup must NOT touch AudioManager; it queues for Telecom.
        h.coordinator.setAudioRoute("speaker")
        assertEquals(0, h.audioRouterPort.selectCount)
        assertTrue(h.telecomPort.requestedTelecomRoutes.isEmpty())
        h.audioRouterPort.emitExternalRouteChange()
        assertTrue(events.none { it is TelecomEvent.AudioRoutesChanged })

        // Telecom binds and reports initial endpoints: queued speaker request is sent immediately.
        val earpiece = WireAudioRoute("ep:1", "Earpiece", WireAudioRouteType.EARPIECE, true)
        val speaker = WireAudioRoute("ep:2", "Speaker", WireAudioRouteType.SPEAKER, false)
        val initial = listOf(earpiece, speaker) to earpiece
        h.telecomPort.telecomRoutes = initial
        h.coordinator.onTelecomAudioRoutesChanged(initial)
        assertEquals(listOf("speaker"), h.telecomPort.requestedTelecomRoutes)

        // Call tears down and Telecom clears its routes: idle AudioManager routes are restored.
        events.clear()
        h.telecomPort.telecomRoutes = null
        h.coordinator.endCall("t-setup", WireEndReason.LOCAL_ENDED)
        val restored = events.filterIsInstance<TelecomEvent.AudioRoutesChanged>().single()
        assertEquals("earpiece", restored.current?.id)
    }

    @Test
    fun twoConnectionRouteTrackerKeepsActiveCallRoutesWhenSecondCallRingsOrEnds() {
        val priorities = mutableMapOf("c1" to 4, "c2" to 2)
        val tracker = TelecomAudioRoutes.RouteTracker<String> { key -> priorities[key] ?: 0 }
        val ep1 = TelecomAudioRoutes.Endpoint("ep:ear", WireAudioRouteType.EARPIECE, "Earpiece")
        val ep2 = TelecomAudioRoutes.Endpoint("ep:spk", WireAudioRouteType.SPEAKER, "Speaker")

        // Call 1 is active on Speaker.
        tracker.update("c1", listOf(ep1, ep2), "ep:spk")
        assertEquals("ep:spk", tracker.snapshot()?.second?.id)

        // Call 2 arrives ringing on Earpiece: active Call 1 remains the route owner.
        tracker.update("c2", listOf(ep1, ep2), "ep:ear")
        assertEquals("ep:spk", tracker.snapshot()?.second?.id)
        assertEquals("c1", tracker.activeTarget("earpiece")?.first)

        // Call 2 is declined and destroyed: Call 1's routes remain intact instead of wiping to null.
        val afterDecline = tracker.clear("c2")
        assertEquals("ep:spk", afterDecline?.second?.id)
        assertEquals("c1", tracker.activeTarget("speaker")?.first)

        // Call 1 ends: tracker clears completely.
        assertNull(tracker.clear("c1"))
        assertFalse(tracker.hasActiveRoutes())
    }

    @Test
    fun routeTrackerIgnoresALateRouteCallbackOfAnEndedConnection() {
        val ended = mutableSetOf<String>()
        val tracker = TelecomAudioRoutes.RouteTracker<String>(isGone = { it in ended }) { 4 }
        val ep1 = TelecomAudioRoutes.Endpoint("ep:ear", WireAudioRouteType.EARPIECE, "Earpiece")
        val ep2 = TelecomAudioRoutes.Endpoint("ep:spk", WireAudioRouteType.SPEAKER, "Speaker")
        tracker.update("c1", listOf(ep1, ep2), "ep:spk")

        // The call ends and its connection is cleared; Telecom then still reports its endpoints.
        ended += "c1"
        assertNull(tracker.clear("c1"))
        assertNull(tracker.update("c1", listOf(ep1, ep2), null))
        assertNull(tracker.update("c1", null, "ep:ear"))
        assertFalse(tracker.hasActiveRoutes())
        assertNull(tracker.activeTarget("speaker"))
    }

    @Test
    fun unconnectedCallsTimeOutStoppingRingerTonesAndReleasingLocks() {
        val scheduled = mutableListOf<Pair<Long, () -> Unit>>()
        val scheduler = object : CallTimeoutScheduler {
            override fun schedule(delayMs: Long, task: () -> Unit): AutoCloseable {
                val entry = delayMs to task
                scheduled.add(entry)
                return AutoCloseable { scheduled.remove(entry) }
            }
        }
        val telecomPort = FakeTelecomPort().apply { handsToTelecom = true }
        val notifications = FakeNotificationPort()
        val locks = FakeLocks()
        val ringer = FakeRinger()
        val tones = FakeTones()
        val coordinator = TelecomCoordinator(
            telecomPort = telecomPort,
            notificationPort = notifications,
            audioRouterPort = FakeAudioRouterPort(),
            proximityPort = FakeProximityPort(),
            permissionsPort = FakePermissionsPort(),
            pushBackend = FakePushBackend(false),
            locksPort = locks,
            ringerPort = ringer,
            tonePort = tones,
            timeoutScheduler = scheduler,
            unconnectedCallTimeoutMs = 120_000L,
        )
        val events = mutableListOf<TelecomEvent>()
        coordinator.attachEventSink(events::add)

        // Incoming call never answered (or Dart crashed while ringing): times out cleanly.
        coordinator.reportIncomingCall(incoming("stuck-in"))
        assertTrue(ringer.ringing)
        assertTrue(locks.held)
        assertEquals(1, scheduled.size)

        // Silence via volume key helper works before timeout too.
        assertTrue(coordinator.silenceRingingCalls())
        assertFalse(ringer.ringing)

        scheduled.removeAt(0).second.invoke()
        assertFalse(locks.held)
        assertEquals(WireEndReason.UNANSWERED, telecomPort.disconnected["stuck-in"])
        assertTrue(events.contains(TelecomEvent.CallEnded("stuck-in", WireEndReason.UNANSWERED)))
        assertEquals(1, notifications.stopForegroundCalls)

        // Connected calls cancel their unconnected watchdog so long talks never time out at 2 min.
        coordinator.startOutgoingCall(
            WireOutgoingCallRequest("connected-out", "+493023125109", WireHandleType.PHONE_NUMBER, null, false, null, false),
        )
        coordinator.playTone(CallTone.RINGBACK)
        assertEquals(1, scheduled.size)
        coordinator.reportCallConnected("connected-out")
        assertTrue(scheduled.isEmpty())
        coordinator.endCall("connected-out", WireEndReason.LOCAL_ENDED)
        assertFalse(locks.held)
    }

    @Test
    fun telecomRouteActivationNotifiesTonePlayerOncePerDistinctActiveRoute() {
        val h = createSoundHarness()
        val speaker = WireAudioRoute("ep-spk", "Speaker", WireAudioRouteType.SPEAKER, true)
        val bluetooth = WireAudioRoute("ep-bt", "Headset", WireAudioRouteType.BLUETOOTH, true)

        h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest("out-route", "201", WireHandleType.GENERIC, "201", false, null, false),
        )
        h.coordinator.playTone(CallTone.RINGBACK)

        // Endpoints list without an active endpoint yet does not trigger a reopen.
        h.coordinator.onTelecomAudioRoutesChanged(listOf(speaker.copy(isCurrent = false)) to null)
        assertEquals(0, h.tones.routeChanges)

        // First active endpoint triggers one reopen; duplicate callbacks for the same route do not.
        h.coordinator.onTelecomAudioRoutesChanged(listOf(speaker) to speaker)
        h.coordinator.onTelecomAudioRoutesChanged(listOf(speaker) to speaker)
        assertEquals(1, h.tones.routeChanges)

        // Switching to Bluetooth triggers a second reopen.
        h.coordinator.onTelecomAudioRoutesChanged(listOf(speaker.copy(isCurrent = false), bluetooth) to bluetooth)
        assertEquals(2, h.tones.routeChanges)

        // Ending all calls resets the route key for the next call.
        h.coordinator.endCall("out-route", WireEndReason.LOCAL_ENDED)
        h.coordinator.startOutgoingCall(
            WireOutgoingCallRequest("out-route-2", "201", WireHandleType.GENERIC, "201", false, null, false),
        )
        h.coordinator.onTelecomAudioRoutesChanged(listOf(speaker) to speaker)
        assertEquals(3, h.tones.routeChanges)
    }

    private class FakeToneTrack(
        private val capacitySamples: Int = 24_000,
    ) : ToneAudioTrack {
        private val lock = Any()
        private var buffered = 0
        private var writtenSamples = 0L

        @Volatile
        var stalled = false

        @Volatile
        var started = false

        @Volatile
        var aborted = false

        @Volatile
        var released = false

        fun totalWritten(): Long = synchronized(lock) { writtenSamples }

        fun drainAll() {
            synchronized(lock) { buffered = 0 }
        }

        override fun writeNonBlocking(samples: ShortArray, offset: Int, count: Int): Int {
            synchronized(lock) {
                if (stalled) return 0
                val space = (capacitySamples - buffered).coerceAtLeast(0)
                val accepted = minOf(count, space)
                writtenSamples += accepted
                buffered += accepted
                return accepted
            }
        }

        override fun start() {
            started = true
        }

        override fun abort() {
            aborted = true
        }

        override fun release() {
            released = true
        }
    }

    @Test
    fun streamingTonePlayerLoopsAcrossRouteSwitchAndStallAndDrainsOneShot() {
        val created = java.util.concurrent.CopyOnWriteArrayList<FakeToneTrack>()
        val player = AndroidCallTonePlayer(
            context = null,
            trackFactory = { FakeToneTrack().also { created.add(it) } },
            pollMs = 2L,
            // Longer than this test may be kept from draining the full track on a busy machine
            stallReopenMs = 1_000L,
            oneShotDrainMs = 10L,
        )

        val ringbackSamples = CallTone.pcm(CallTone.RINGBACK).size.toLong()
        player.play(CallTone.RINGBACK)
        assertEquals(1, created.size)
        assertTrue(created[0].started)

        // Wait until the streaming loop wraps past one full 5-second period.
        val wrapDeadline = System.currentTimeMillis() + 2_000L
        while (created[0].totalWritten() <= ringbackSamples + 10_000L && System.currentTimeMillis() < wrapDeadline) {
            created[0].drainAll()
            Thread.sleep(2L)
        }
        assertTrue(created[0].totalWritten() > ringbackSamples, "Expected ring-back stream to loop past one period")

        // Route change reopens a second track and releases the first.
        player.onRouteChanged()
        val routeDeadline = System.currentTimeMillis() + 2_000L
        while (created.size < 2 && System.currentTimeMillis() < routeDeadline) {
            created[0].drainAll()
            Thread.sleep(2L)
        }
        assertEquals(2, created.size)
        assertTrue(created[0].released)
        assertTrue(created[1].started)

        // Stalling the active track past stallReopenMs reopens a third track automatically.
        created[1].stalled = true
        val stallDeadline = System.currentTimeMillis() + 10_000L
        while (created.size < 3 && System.currentTimeMillis() < stallDeadline) {
            Thread.sleep(5L)
        }
        assertEquals(3, created.size)
        assertTrue(created[1].released)
        assertTrue(created[2].started)

        player.stop()
        val releaseDeadline = System.currentTimeMillis() + 1_000L
        while (!created[2].released && System.currentTimeMillis() < releaseDeadline) {
            Thread.sleep(5L)
        }
        assertTrue(created[2].aborted)
        assertTrue(created[2].released)

        // Non-looping ENDED writes one period and finishes without looping.
        val endedSamples = CallTone.pcm(CallTone.ENDED).size.toLong()
        player.play(CallTone.ENDED)
        assertEquals(4, created.size)
        val oneShotTrack = created[3]
        val endDeadline = System.currentTimeMillis() + 2_000L
        while (!oneShotTrack.released && System.currentTimeMillis() < endDeadline) {
            oneShotTrack.drainAll()
            Thread.sleep(2L)
        }
        assertTrue(oneShotTrack.released)
        assertEquals(endedSamples, oneShotTrack.totalWritten())
    }
}
