package org.neopbx.app

import android.Manifest
import android.app.Notification
import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.os.Build
import android.view.View
import androidx.lifecycle.Lifecycle
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.neopbx.telecom.CallActionReceiver
import org.neopbx.telecom.CallForegroundService
import org.neopbx.telecom.CallNotificationManager
import org.neopbx.telecom.IncomingCallActivity
import org.neopbx.telecom.TelecomAudioRoutes
import org.neopbx.telecom.TelecomConnectionService
import org.neopbx.telecom.TelecomCoordinator
import org.neopbx.telecom.TelecomEvent
import org.neopbx.telecom.TelecomRuntime
import org.neopbx.telecom.WireEndReason
import org.neopbx.telecom.WireHandleType
import org.neopbx.telecom.WireIncomingCallRequest
import org.neopbx.telecom.WirePushWakeKind
import org.neopbx.telecom.WirePushWakePayload
import org.neopbx.telecom.WireTelecomConfig
import java.util.concurrent.CopyOnWriteArrayList

@RunWith(AndroidJUnit4::class)
class TelecomInstrumentedTest {

    private lateinit var context: Context
    private lateinit var coordinator: TelecomCoordinator
    private lateinit var notificationManager: NotificationManager
    private val events = CopyOnWriteArrayList<TelecomEvent>()

    @Before
    fun setUp() {
        context = ApplicationProvider.getApplicationContext()
        notificationManager =
            context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager

        // Grant runtime permissions on the test emulator so notifications and Bluetooth work.
        val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            automation.grantRuntimePermission(context.packageName, Manifest.permission.POST_NOTIFICATIONS)
        }
        automation.grantRuntimePermission(context.packageName, Manifest.permission.BLUETOOTH_CONNECT)

        coordinator = TelecomRuntime.getCoordinator(context)
        events.clear()
        coordinator.attachEventSink { events.add(it) }
        coordinator.configure(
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
    }

    @After
    fun tearDown() {
        for (callId in coordinator.activeCallIds()) {
            coordinator.endCall(callId, WireEndReason.LOCAL_ENDED)
        }
        // The next test starts on a phone without this one's calls: their notifications and the
        // routes Telecom reported for them are gone (#1155). Ending a call is quick but not
        // instant, and a test that met the last one's call failed on it now and then.
        InstrumentationRegistry.getInstrumentation().waitForIdleSync()
        val deadline = System.currentTimeMillis() + 5000L
        while (System.currentTimeMillis() < deadline &&
            (notificationManager.activeNotifications.isNotEmpty() || TelecomAudioRoutes.snapshot() != null)
        ) {
            Thread.sleep(50)
        }
        coordinator.detachEventSink()
        assertTrue(
            "The calls of the test are still on the phone: notifications " +
                notificationManager.activeNotifications.map { it.id } +
                ", Telecom routes ${TelecomAudioRoutes.snapshot()}",
            notificationManager.activeNotifications.isEmpty() && TelecomAudioRoutes.snapshot() == null,
        )
    }

    @Test
    fun mergedManifestDeclaresRequiredPermissionsServicesAndAndroidAuto() {
        val pm = context.packageManager
        val pkgName = context.packageName

        @Suppress("DEPRECATION")
        val pkgInfo = pm.getPackageInfo(
            pkgName,
            PackageManager.GET_PERMISSIONS or
                PackageManager.GET_SERVICES or
                PackageManager.GET_ACTIVITIES or
                PackageManager.GET_META_DATA,
        )

        val permissions = pkgInfo.requestedPermissions?.toSet() ?: emptySet()
        val requiredPermissions = setOf(
            Manifest.permission.MANAGE_OWN_CALLS,
            Manifest.permission.FOREGROUND_SERVICE,
            "android.permission.FOREGROUND_SERVICE_PHONE_CALL",
            "android.permission.FOREGROUND_SERVICE_MICROPHONE",
            Manifest.permission.VIBRATE,
            "android.permission.POST_NOTIFICATIONS",
            Manifest.permission.USE_FULL_SCREEN_INTENT,
            Manifest.permission.BLUETOOTH_CONNECT,
            Manifest.permission.MODIFY_AUDIO_SETTINGS,
            Manifest.permission.WAKE_LOCK,
        )
        for (permission in requiredPermissions) {
            assertTrue("Missing merged manifest permission: $permission", permissions.contains(permission))
        }

        val services = pkgInfo.services?.associateBy { it.name } ?: emptyMap()
        val connectionService = services[TelecomConnectionService::class.java.name]
        assertNotNull("TelecomConnectionService missing from merged manifest", connectionService)
        assertEquals(
            Manifest.permission.BIND_TELECOM_CONNECTION_SERVICE,
            connectionService?.permission,
        )

        val foregroundService = services[CallForegroundService::class.java.name]
        assertNotNull("CallForegroundService missing from merged manifest", foregroundService)
        assertTrue(
            "CallForegroundService must declare foregroundServiceType=phoneCall",
            ((foregroundService?.foregroundServiceType ?: 0) and
                ServiceInfo.FOREGROUND_SERVICE_TYPE_PHONE_CALL) != 0,
        )
        // Without the microphone type Android silences the call's microphone once the app
        // leaves the screen.
        assertTrue(
            "CallForegroundService must declare foregroundServiceType=microphone",
            ((foregroundService?.foregroundServiceType ?: 0) and
                ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE) != 0,
        )

        // Without google-services.json, Firebase Messaging is compiled out and absent from manifest.
        assertNull(
            "TelecomFirebaseMessagingService must not be in manifest without google-services.json",
            services["org.neopbx.telecom.push.TelecomFirebaseMessagingService"],
        )
        assertFalse(TelecomRuntime.getPushBackend(context).isCompiledIn)

        val activities = pkgInfo.activities?.map { it.name }?.toSet() ?: emptySet()
        assertTrue(
            "IncomingCallActivity missing from merged manifest",
            activities.contains(IncomingCallActivity::class.java.name),
        )

        val metaData = pkgInfo.applicationInfo?.metaData
        assertNotNull("Application meta-data missing", metaData)
        assertTrue(
            "Android Auto com.google.android.gms.car.application metadata missing",
            metaData!!.containsKey("com.google.android.gms.car.application"),
        )
    }

    @Test
    fun incomingCallShowsNotificationAndAnswerActionProducesEvent() {
        val callId = "inst-call-1"
        coordinator.reportIncomingCall(
            WireIncomingCallRequest(
                callId = callId,
                handle = "+493023125101",
                handleType = WireHandleType.PHONE_NUMBER,
                displayName = "Jonas Richter, Fernhill IT",
                hasVideo = false,
                serverId = "pbx.example.org",
            ),
        )

        val notificationId = CallNotificationManager.notificationIdFor(callId)
        val active = waitForNotification(notificationId)
        assertNotNull("Incoming call notification was not posted", active)
        assertEquals(Notification.CATEGORY_CALL, active!!.category)
        assertEquals(CallNotificationManager.CHANNEL_INCOMING_CALLS, active.channelId)
        assertNotNull("Incoming call notification must include fullScreenIntent", active.fullScreenIntent)
        assertTrue("Incoming call notification must include Answer/Decline actions", (active.actions?.size ?: 0) >= 2)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            // Answer opens a screen: a call answered by a broadcast gets no microphone once
            // the app is in the background.
            assertTrue(
                "The notification's Answer must open the incoming call screen",
                active.actions!!.any { it.actionIntent.isActivity },
            )
        }

        // Invoke the Answer receiver path wired to the notification's Answer button.
        val receiver = CallActionReceiver()
        receiver.onReceive(
            context,
            Intent(CallActionReceiver.ACTION_ANSWER).apply {
                putExtra(CallActionReceiver.EXTRA_CALL_ID, callId)
            },
        )

        assertTrue(
            "Expected CallAnswered event after Answer action",
            events.contains(TelecomEvent.CallAnswered(callId)),
        )

        val ongoing = waitForNotificationChannel(
            notificationId,
            CallNotificationManager.CHANNEL_ONGOING_CALLS,
        )
        assertNotNull("Notification did not transition to ongoing calls channel", ongoing)

        // End via Hang up action.
        receiver.onReceive(
            context,
            Intent(CallActionReceiver.ACTION_HANGUP).apply {
                putExtra(CallActionReceiver.EXTRA_CALL_ID, callId)
            },
        )
        assertTrue(
            events.contains(TelecomEvent.CallEnded(callId, WireEndReason.LOCAL_ENDED)),
        )
    }

    @Test
    fun twoCallsSupportHoldAndSwapOnDevice() {
        val call1 = "inst-two-1"
        val call2 = "inst-two-2"
        val notifId1 = CallNotificationManager.notificationIdFor(call1)
        val notifId2 = CallNotificationManager.notificationIdFor(call2)

        coordinator.reportIncomingCall(
            WireIncomingCallRequest(
                callId = call1,
                handle = "+493023125101",
                handleType = WireHandleType.PHONE_NUMBER,
                displayName = "Jonas Richter",
                hasVideo = false,
                serverId = "pbx.example.org",
            ),
        )
        coordinator.onSystemAnswer(call1)
        assertNotNull(
            "First call ongoing notification must be posted before second call arrives",
            waitForNotificationChannel(notifId1, CallNotificationManager.CHANNEL_ONGOING_CALLS),
        )

        coordinator.reportIncomingCall(
            WireIncomingCallRequest(
                callId = call2,
                handle = "+493023125102",
                handleType = WireHandleType.PHONE_NUMBER,
                displayName = "Klara Hoffmann",
                hasVideo = false,
                serverId = "pbx.example.org",
            ),
        )
        coordinator.onSystemAnswer(call2)
        assertNotNull(
            "Second call ongoing notification must be posted before ending it",
            waitForNotificationChannel(notifId2, CallNotificationManager.CHANNEL_ONGOING_CALLS),
        )

        assertEquals(true, coordinator.getCall(call1)?.isHeld)
        assertEquals(false, coordinator.getCall(call2)?.isHeld)
        assertTrue(events.contains(TelecomEvent.CallHeld(call1, true)))
        assertTrue(events.contains(TelecomEvent.CallsSwapped(activeCallId = call2, heldCallId = call1)))

        coordinator.swapCalls(activeCallId = call2, heldCallId = call1)
        assertEquals(false, coordinator.getCall(call1)?.isHeld)
        assertEquals(true, coordinator.getCall(call2)?.isHeld)
        assertTrue(events.contains(TelecomEvent.CallsSwapped(activeCallId = call1, heldCallId = call2)))

        // Ending call2 while call1 stays active must dismiss call2's notification and keep call1's ongoing notification.
        coordinator.endCall(call2, WireEndReason.REMOTE_ENDED)
        // A late Telecom onShowIncomingCallUi callback for an already-answered call must not
        // replace its ongoing notification with an incoming ringing notification.
        coordinator.onShowIncomingCallUi(call1)
        assertTrue("Ended second call notification must be dismissed", waitForNotificationGone(notifId2))
        assertNotNull(
            "Surviving first call ongoing notification must remain posted",
            waitForNotificationChannel(notifId1, CallNotificationManager.CHANNEL_ONGOING_CALLS),
        )
    }

    @Test
    fun audioRoutesListDevicesAndSwitchCommunicationDevice() {
        val routes = coordinator.getAudioRoutes()
        assertTrue("Expected at least one available communication audio device", routes.isNotEmpty())

        val target = routes.firstOrNull { !it.isCurrent } ?: routes.first()
        coordinator.setAudioRoute(target.id)

        val current = coordinator.getCurrentAudioRoute()
        assertNotNull(current)
        assertEquals(target.id, current?.id)
        assertTrue(events.any { it is TelecomEvent.AudioRoutesChanged })
    }

    @Test
    fun simulatedPushCreatesNotificationAndEndedElsewhereDismissesIt() {
        coordinator.simulatePush(
            WirePushWakePayload(
                handle = "opaque-inst-9",
                serverId = "pbx.example.org",
                kind = WirePushWakeKind.INCOMING_CALL,
                callId = "inst-push-1",
                alreadyEnded = false,
                hasVideo = false,
            ),
        )

        val notificationId = CallNotificationManager.notificationIdFor("inst-push-1")
        assertNotNull("The push's call has no notification; events $events", waitForNotification(notificationId))
        assertTrue(
            "No wake event; events $events",
            events.any { it is TelecomEvent.PushWakeReceived && it.provisionalCallId == "inst-push-1" },
        )

        val activityIntent = Intent(context, IncomingCallActivity::class.java).apply {
            putExtra(IncomingCallActivity.EXTRA_CALL_ID, "inst-push-1")
            putExtra(IncomingCallActivity.EXTRA_CALLER_NAME, "Incoming call")
            putExtra(IncomingCallActivity.EXTRA_HANDLE, "opaque-inst-9")
        }
        ActivityScenario.launch<IncomingCallActivity>(activityIntent).use { scenario ->
            coordinator.simulatePush(
                WirePushWakePayload(
                    handle = "opaque-inst-9",
                    serverId = "pbx.example.org",
                    kind = WirePushWakeKind.CALL_ENDED_ELSEWHERE,
                    callId = null,
                    alreadyEnded = false,
                    hasVideo = false,
                ),
            )
            assertTrue(
                "The push's call did not end as answered elsewhere; events $events",
                events.contains(TelecomEvent.CallEnded("inst-push-1", WireEndReason.ANSWERED_ELSEWHERE)),
            )
            assertTrue(waitForNotificationGone(notificationId))
            val deadline = System.currentTimeMillis() + 3000L
            while (scenario.state != Lifecycle.State.DESTROYED && System.currentTimeMillis() < deadline) {
                Thread.sleep(50)
            }
            assertEquals(Lifecycle.State.DESTROYED, scenario.state)
        }
    }

    @Test
    fun aTapOnAnswerAnswersTheCallAtOnce() {
        coordinator.simulatePush(
            WirePushWakePayload(
                handle = "opaque-inst-10",
                serverId = "pbx.example.org",
                kind = WirePushWakeKind.INCOMING_CALL,
                callId = "inst-answer-1",
                alreadyEnded = false,
                hasVideo = false,
            ),
        )
        val activityIntent = Intent(context, IncomingCallActivity::class.java).apply {
            putExtra(IncomingCallActivity.EXTRA_CALL_ID, "inst-answer-1")
        }
        ActivityScenario.launch<IncomingCallActivity>(activityIntent).use { scenario ->
            scenario.onActivity { activity ->
                val found = arrayListOf<View>()
                activity.window.decorView.findViewsWithText(found, "Answer", View.FIND_VIEWS_WITH_CONTENT_DESCRIPTION)
                // The call is answered when the tap returns: this block holds the main thread, so
                // nothing that Android would deliver later can have answered it.
                assertTrue("No Answer button", found.first { it.isClickable }.performClick())
                assertTrue(
                    "The tap did not answer the call; events $events",
                    events.contains(TelecomEvent.CallAnswered("inst-answer-1")),
                )
            }
        }
    }

    private fun waitForNotification(notificationId: Int, timeoutMs: Long = 3000L): Notification? {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (System.currentTimeMillis() < deadline) {
            val found = notificationManager.activeNotifications
                .firstOrNull { it.id == notificationId }
                ?.notification
            if (found != null) return found
            Thread.sleep(50)
        }
        return null
    }

    private fun waitForNotificationChannel(
        notificationId: Int,
        channelId: String,
        timeoutMs: Long = 3000L,
    ): Notification? {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (System.currentTimeMillis() < deadline) {
            val found = notificationManager.activeNotifications
                .firstOrNull { it.id == notificationId && it.notification.channelId == channelId }
                ?.notification
            if (found != null) return found
            Thread.sleep(50)
        }
        return null
    }

    private fun waitForNotificationGone(notificationId: Int, timeoutMs: Long = 3000L): Boolean {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (System.currentTimeMillis() < deadline) {
            val exists = notificationManager.activeNotifications.any { it.id == notificationId }
            if (!exists) return true
            Thread.sleep(50)
        }
        return false
    }
}
