package org.neopbx.neopbx_car

import android.app.KeyguardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.test.core.app.ApplicationProvider
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34])
class CarVoiceAndPluginTest {
    private val contacts = listOf(
        WireVoiceContact(
            id = "fav-lea",
            name = "Lea Brandt",
            number = "+49 30 23125 202",
            phoneSystemId = "fernhill",
        ),
        WireVoiceContact(
            id = "fav-jonas-1",
            name = "Jonas Weber",
            number = "+49 30 23125 234",
            phoneSystemId = "fernhill",
        ),
        WireVoiceContact(
            id = "fav-jonas-2",
            name = "Jonas Klein",
            number = "+49 30 23125 235",
            phoneSystemId = "fernhill",
        ),
    )

    @Test
    fun parsesDeepLinkAndResolvesUniqueFirstName() {
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse("neopbx://call?name=Lea"))
        val request = CarVoiceIntentParser.parse(intent, contacts)

        assertNotNull(request)
        assertEquals("+49 30 23125 202", request!!.number)
        assertEquals("Lea Brandt", request.personName)
        assertEquals("fav-lea", request.contactId)
        assertEquals("fernhill", request.phoneSystemId)
        assertEquals(WireCarOrigin.GOOGLE_ASSISTANT, request.origin)
    }

    @Test
    fun keepsNameUnresolvedWhenFirstNameIsAmbiguous() {
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse("neopbx://call?name=Jonas"))
        val request = CarVoiceIntentParser.parse(intent, contacts)

        assertNotNull(request)
        assertNull(request!!.number)
        assertEquals("Jonas", request.personName)
        assertEquals(WireCarOrigin.GOOGLE_ASSISTANT, request.origin)
    }

    @Test
    fun parsesTelCallAndCallbackIntents() {
        val callIntent = Intent(Intent.ACTION_CALL, Uri.parse("tel:+493023125417"))
        val callReq = CarVoiceIntentParser.parse(callIntent, contacts)
        assertEquals("+493023125417", callReq?.number)

        val callbackIntent = Intent(CarVoiceIntentParser.ACTION_TELECOM_CALL_BACK, Uri.parse("tel:03023125234"))
        val callbackReq = CarVoiceIntentParser.parse(callbackIntent, contacts)
        assertEquals("03023125234", callbackReq?.number)
    }

    @Test
    fun ignoresNonCallIntents() {
        val mainIntent = Intent(Intent.ACTION_MAIN)
        assertNull(CarVoiceIntentParser.parse(mainIntent, contacts))
        assertNull(CarVoiceIntentParser.parse(null, contacts))
    }

    @Test
    fun buildsAssistantShortcutWithCallDeepLinkWithoutLeakingRawNumber() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val shortcut = CarContactShortcuts.buildShortcut(context, contacts.first())

        assertEquals("neopbx_call_fav-lea", shortcut.id)
        assertEquals("Lea Brandt", shortcut.shortLabel.toString())
        assertEquals(
            "neopbx://call?contactId=fav-lea&name=Lea%20Brandt&phoneSystemId=fernhill",
            shortcut.intent.dataString,
        )
        assertFalse(shortcut.intent.dataString!!.contains("23125"))

        val parsed = CarVoiceIntentParser.parse(shortcut.intent, contacts)
        assertNotNull(parsed)
        assertEquals("+49 30 23125 202", parsed!!.number)
        assertEquals("fav-lea", parsed.contactId)
    }

    @Test
    fun rejectsArbitraryNumberInjectionInDeepLink() {
        val injectedOnlyNumber = Intent(
            Intent.ACTION_VIEW,
            Uri.parse("neopbx://call?number=%2B49900066666"),
        )
        assertNull(CarVoiceIntentParser.parse(injectedOnlyNumber, contacts))

        val injectedWithUnknownName = Intent(
            Intent.ACTION_VIEW,
            Uri.parse("neopbx://call?name=Attacker&number=%2B49900066666"),
        )
        val parsed = CarVoiceIntentParser.parse(injectedWithUnknownName, contacts)
        assertNotNull(parsed)
        assertNull(parsed!!.number)
        assertEquals("Attacker", parsed.personName)
    }

    @Test
    fun activityIntentGuardBlocksLockedPhoneHistoryReplayAndDuplicateDispatch() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val keyguard = context.getSystemService(KeyguardManager::class.java)!!
        val store = CarDataStore()
        store.updateVoiceContacts(contacts)
        val plugin = NeopbxCarPlugin(store)

        // Locked phone blocks phone-side activity intents.
        shadowOf(keyguard).setIsDeviceLocked(true)
        val lockedIntent = Intent(Intent.ACTION_VIEW, Uri.parse("neopbx://call?name=Lea"))
        assertFalse(plugin.handleActivityIntent(lockedIntent, context))
        assertTrue(store.takePendingCallRequests().isEmpty())

        // Unlocked phone rejects intents replayed from Recent Apps history.
        shadowOf(keyguard).setIsDeviceLocked(false)
        val historyIntent = Intent(Intent.ACTION_VIEW, Uri.parse("neopbx://call?name=Lea")).apply {
            addFlags(Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY)
        }
        assertFalse(plugin.handleActivityIntent(historyIntent, context))
        assertTrue(store.takePendingCallRequests().isEmpty())

        // Fresh unlocked voice intent dispatches once and is marked consumed against rotation replay.
        val validIntent = Intent(Intent.ACTION_VIEW, Uri.parse("neopbx://call?name=Lea"))
        assertTrue(plugin.handleActivityIntent(validIntent, context))
        assertEquals(1, store.takePendingCallRequests().size)
        assertFalse(plugin.handleActivityIntent(validIntent, context))
        assertTrue(store.takePendingCallRequests().isEmpty())

        // App-locked snapshot also blocks phone-side activity intents.
        store.updateModel(CarDataStore.startingModel().copy(blocked = true, revision = 1L))
        val appLockedIntent = Intent(Intent.ACTION_VIEW, Uri.parse("neopbx://call?name=Lea"))
        assertFalse(plugin.handleActivityIntent(appLockedIntent, context))
        assertTrue(store.takePendingCallRequests().isEmpty())
    }

    @Test
    fun onlyTheAppsOwnShortcutsPlaceACallOtherAppsOnlyOpenIt() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val store = CarDataStore()
        store.updateVoiceContacts(contacts)
        val plugin = NeopbxCarPlugin(store)

        // Another app sends neopbx://call: the request is passed on to open the app, not trusted.
        assertTrue(plugin.handleActivityIntent(Intent(Intent.ACTION_VIEW, Uri.parse("neopbx://call?name=Lea")), context))
        assertFalse(store.takePendingCallRequests().single().trusted)

        // A forged token is not trusted either.
        val forged = Intent(Intent.ACTION_VIEW, Uri.parse("neopbx://call?name=Lea")).apply {
            putExtra(CarContactShortcuts.EXTRA_SHORTCUT_TOKEN, "forged")
        }
        assertTrue(plugin.handleActivityIntent(forged, context))
        assertFalse(store.takePendingCallRequests().single().trusted)

        // The app's own shortcut carries the install's token and places the call.
        val own = CarContactShortcuts.buildShortcut(context, contacts[0]).intent
        assertTrue(plugin.handleActivityIntent(Intent(own), context))
        val call = store.takePendingCallRequests().single()
        assertTrue(call.trusted)
        assertEquals("+49 30 23125 202", call.number)
        assertEquals(CarContactShortcuts.shortcutToken(context), CarContactShortcuts.shortcutToken(context))
    }

    @Test
    fun theCarServiceAcceptsOnlyAllowlistedHostsAlsoInDebugBuilds() {
        val app = ApplicationProvider.getApplicationContext<android.app.Application>()
        app.applicationInfo.flags = app.applicationInfo.flags or android.content.pm.ApplicationInfo.FLAG_DEBUGGABLE
        val service = org.robolectric.Robolectric.buildService(NeoPbxCarAppService::class.java).create().get()
        val validator = service.createHostValidator()
        val stranger = androidx.car.app.HostInfo("com.example.not.a.car", android.os.Process.myUid() + 1)
        assertFalse(validator.isValidHost(stranger))
        assertFalse(validator == androidx.car.app.validation.HostValidator.ALLOW_ALL_HOSTS_VALIDATOR)
    }

    @Test
    fun pluginCapabilitiesReportAndroidAutoWithoutKeypad() {
        val store = CarDataStore()
        val plugin = NeopbxCarPlugin(store)

        val caps = plugin.getCapabilities()
        assertEquals(WireCarPlatform.ANDROID_AUTO, caps.platform)
        assertTrue(caps.carUiEnabled)
        assertTrue(caps.voiceCallingSupported)
        assertEquals(4L, caps.maxTabs)
        assertEquals(12L, caps.maxListItems)
    }
}
