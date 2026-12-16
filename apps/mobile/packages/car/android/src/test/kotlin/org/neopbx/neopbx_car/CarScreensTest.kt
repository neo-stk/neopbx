package org.neopbx.neopbx_car

import android.content.Intent
import androidx.car.app.HandshakeInfo
import androidx.car.app.OnDoneCallback
import androidx.car.app.model.Action
import androidx.car.app.model.ListTemplate
import androidx.car.app.model.MessageTemplate
import androidx.car.app.model.PaneTemplate
import androidx.car.app.model.Row
import androidx.car.app.model.TabTemplate
import androidx.car.app.testing.ScreenController
import androidx.car.app.testing.SessionController
import androidx.car.app.testing.TestCarContext
import androidx.lifecycle.Lifecycle
import androidx.test.core.app.ApplicationProvider
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34])
class CarScreensTest {
    private lateinit var store: CarDataStore
    private lateinit var carContext: TestCarContext
    private val done = object : OnDoneCallback {}

    @Before
    fun setUp() {
        store = CarDataStore()
        carContext = TestCarContext.createCarContext(ApplicationProvider.getApplicationContext())
        carContext.updateHandshakeInfo(HandshakeInfo("org.neopbx.test.host", 7))
    }

    @After
    fun tearDown() = store.resetForTesting()

    private fun item(
        id: String,
        title: String,
        texts: List<String> = emptyList(),
        action: String? = null,
        screen: String? = null,
        icon: WireCarIcon = WireCarIcon.CALL,
        picture: ByteArray? = null,
    ) = WireCarItem(id = id, title = title, texts = texts, icon = icon, actionId = action, screenId = screen, selected = false, picture = picture)

    private fun list(id: String, title: String, vararg sections: WireCarSection, empty: String = "Nothing") = WireCarScreen(
        id = id,
        kind = WireCarScreenKind.LIST,
        title = title,
        sections = sections.toList(),
        buttons = emptyList(),
        message = null,
        emptyText = empty,
    )

    private fun section(title: String?, vararg items: WireCarItem) = WireCarSection(title = title, items = items.toList())

    /** The model the Dart builder makes for Fernhill IT, cut down to what these tests read. */
    private fun model(
        favourites: List<WireCarItem> = listOf(
            item("f:201", "Jonas Weber", listOf("Free, 201"), action = "call|201|Jonas%20Weber", icon = WireCarIcon.AVAILABLE),
            item("f:202", "Lea Brandt", listOf("On a call, 202"), screen = "person/f:202"),
        ),
        incoming: Boolean = false,
    ): WireCarModel {
        val screens = mutableListOf(
            list("favourites", "Favourites", section(null, *favourites.toTypedArray()), empty = "No favourites yet"),
            list(
                "recent",
                "Recent",
                section("Missed", item("r:c2", "+49 30 23125 017", listOf("Missed, 08:55"), action = "call|%2B49%2030%2023125%20017|")),
                section("Other calls", item("r:c1", "Jonas Weber", listOf("Outgoing, 09:12"), action = "call|201|Jonas%20Weber")),
            ),
            list("voicemail", "Voicemail", section(null, item("v:v1", "Lena Brandt", listOf("New, 09:42, 00:14"), screen = "vm/v1"))),
            list("more", "More", section(null, item("team", "Team", screen = "team"))),
            list(
                "person/f:202",
                "Lea Brandt",
                section(null, item("n0", "202", listOf("Call"), action = "call|202|Lea%20Brandt"), item("n1", "+49 30 23125 417", listOf("Mobile"), action = "call|%2B49%2030%2023125%20417|Lea%20Brandt")),
            ),
            list(
                "vm/v1",
                "Lena Brandt",
                section(null, item("play", "Play", action = "vm.play|v1"), item("delete", "Delete", action = "vm.delete|v1")),
            ),
            list("team", "Team", empty = "No colleagues"),
        )
        if (incoming) {
            screens += WireCarScreen(
                id = "incoming",
                kind = WireCarScreenKind.PANE,
                title = "Incoming call",
                sections = emptyList(),
                buttons = listOf(
                    WireCarButton(actionId = "call.answer", title = "Answer", icon = WireCarIcon.ANSWER, primary = true),
                    WireCarButton(actionId = "call.decline", title = "Decline", icon = WireCarIcon.DECLINE, primary = false),
                ),
                message = "Jonas Weber, Called Support",
                emptyText = "",
            )
        }
        return WireCarModel(
            tabs = listOf(
                WireCarTab("Favourites", WireCarIcon.FAVOURITE, "favourites", false),
                WireCarTab("Recent", WireCarIcon.RECENT, "recent", true),
                WireCarTab("Voicemail", WireCarIcon.VOICEMAIL, "voicemail", true),
                WireCarTab("More", WireCarIcon.MORE, "more", false),
            ),
            rootScreenId = "favourites",
            screens = screens,
            blocked = false,
            languageCode = "en",
            revision = 1L,
        )
    }

    private fun message(title: String, text: String) = WireCarModel(
        tabs = emptyList(),
        rootScreenId = "notice",
        screens = listOf(
            WireCarScreen("notice", WireCarScreenKind.MESSAGE, title, emptyList(), emptyList(), text, ""),
        ),
        blocked = true,
        languageCode = "en",
        revision = 2L,
    )

    private fun root(limit: Int = 12): CarRootScreen {
        val screen = CarRootScreen(carContext, store) { limit }
        ScreenController(screen).moveToState(Lifecycle.State.RESUMED)
        return screen
    }

    private fun rows(template: ListTemplate): List<Row> {
        val single = template.singleList
        return if (single != null) {
            single.items.map { it as Row }
        } else {
            template.sectionedLists.flatMap { s -> s.itemList.items.map { it as Row } }
        }
    }

    private fun tabContent(screen: CarRootScreen): ListTemplate =
        (screen.onGetTemplate() as TabTemplate).tabContents.template as ListTemplate

    @Test
    fun beforeDartSentAModelTheCarWaitsAndShowsOnlyTheName() {
        val template = root().onGetTemplate()
        assertTrue(template is MessageTemplate)
        assertEquals("NeoPBX", (template as MessageTemplate).header!!.title.toString())
        assertFalse(store.isCallAllowed() && store.hasModelFromDart())
    }

    @Test
    fun tabsComeFromTheModelWithTheFirstTabsList() {
        store.updateModel(model())
        val screen = root()
        val template = screen.onGetTemplate() as TabTemplate
        assertEquals(listOf("Favourites", "Recent", "Voicemail", "More"), template.tabs.map { it.title.toString() })
        assertEquals("favourites", template.activeTabContentId)
        val rows = rows(template.tabContents.template as ListTemplate)
        assertEquals(listOf("Jonas Weber", "Lea Brandt"), rows.map { it.title.toString() })
        assertEquals("Free, 201", rows[0].texts.single().toString())
        assertTrue(rows[1].isBrowsable)
        assertEquals(Action.APP_ICON, template.headerAction)
    }

    @Test
    fun aColleaguesPictureShowsRoundInPlaceOfTheIcon() {
        val png = java.io.ByteArrayOutputStream().also {
            android.graphics.Bitmap.createBitmap(12, 8, android.graphics.Bitmap.Config.ARGB_8888)
                .compress(android.graphics.Bitmap.CompressFormat.PNG, 100, it)
        }.toByteArray()
        store.updateModel(
            model(
                favourites = listOf(
                    item("f:201", "Jonas Weber", action = "call|201|", picture = png),
                    item("f:202", "Lea Brandt", action = "call|202|", picture = byteArrayOf(1, 2, 3)),
                    item("f:203", "Mia Kraus", action = "call|203|"),
                ),
            ),
        )
        val rows = rows(tabContent(root()))
        assertEquals(Row.IMAGE_TYPE_SMALL, rows[0].rowImageType)
        assertNotNull(rows[0].image)
        // A picture that does not decode, and none: the icon as before.
        assertEquals(Row.IMAGE_TYPE_ICON, rows[1].rowImageType)
        assertEquals(Row.IMAGE_TYPE_ICON, rows[2].rowImageType)
        assertNotNull(CarPictures.round(png))
        assertNull(CarPictures.round(ByteArray(300 * 1024)))
    }

    @Test
    fun tappingARowWithAnActionSendsItsIdToDart() {
        store.updateModel(model())
        rows(tabContent(root()))[0].onClickDelegate!!.sendClick(done)
        assertEquals(listOf("call|201|Jonas%20Weber"), store.takePendingActions().map { it.actionId })
        assertEquals(WireCarOrigin.ANDROID_AUTO, store.takePendingActions().firstOrNull()?.origin ?: WireCarOrigin.ANDROID_AUTO)
    }

    @Test
    fun aRowThatOpensAScreenPushesItAndItsRowsAct() {
        store.updateModel(model())
        val screen = root()
        rows(tabContent(screen))[1].onClickDelegate!!.sendClick(done)
        val pushed = screen.screenManager.top as CarModelScreen
        assertEquals("person/f:202", pushed.screenId)
        val template = pushed.onGetTemplate() as ListTemplate
        assertEquals("Lea Brandt", template.header!!.title.toString())
        assertEquals(Action.BACK, template.header!!.startHeaderAction)
        rows(template)[1].onClickDelegate!!.sendClick(done)
        assertEquals("call|%2B49%2030%2023125%20417|Lea%20Brandt", store.takePendingActions().single().actionId)
        assertTrue(store.takePendingCallRequests().isEmpty())
    }

    @Test
    fun switchingTabsShowsSectionsWithTheirTitles() {
        store.updateModel(model())
        val screen = root()
        screen.selectTab("recent")
        val list = tabContent(screen)
        assertNull(list.singleList)
        assertEquals(listOf("Missed", "Other calls"), list.sectionedLists.map { it.header.toString() })
        assertEquals("recent", screen.activeTab)
    }

    @Test
    fun listsStayWithinTheCarsLimit() {
        val many = (1..20).map { item("f:$it", "Person $it", action = "call|3$it|") }
        store.updateModel(model(favourites = many))
        assertEquals(5, rows(tabContent(root(limit = 5))).size)
    }

    @Test
    fun anEmptyListShowsItsSentence() {
        store.updateModel(model())
        val screen = CarModelScreen(carContext, "team", store) { 12 }
        ScreenController(screen).moveToState(Lifecycle.State.RESUMED)
        val template = screen.onGetTemplate() as ListTemplate
        assertEquals("No colleagues", template.singleList!!.noItemsMessage.toString())
    }

    @Test
    fun anIncomingCallIsAPaneWithAnswerAndDecline() {
        store.updateModel(model(incoming = true))
        val screen = CarModelScreen(carContext, "incoming", store) { 12 }
        ScreenController(screen).moveToState(Lifecycle.State.RESUMED)
        val pane = (screen.onGetTemplate() as PaneTemplate).pane
        assertEquals("Jonas Weber, Called Support", pane.rows.single().let { (it as Row).title.toString() })
        assertEquals(listOf("Answer", "Decline"), pane.actions.map { it.title.toString() })
        assertEquals(Action.FLAG_PRIMARY, pane.actions[0].flags and Action.FLAG_PRIMARY)
        pane.actions[0].onClickDelegate!!.sendClick(done)
        assertEquals("call.answer", store.takePendingActions().single().actionId)
    }

    @Test
    fun lockingReplacesEverythingWithOneSentenceAndClosesOpenScreens() {
        store.updateModel(model())
        val screen = root()
        rows(tabContent(screen))[1].onClickDelegate!!.sendClick(done)
        assertTrue(screen.screenManager.top is CarModelScreen)
        ScreenController(screen.screenManager.top).moveToState(Lifecycle.State.RESUMED)

        store.updateModel(message("NeoPBX is locked", "Unlock NeoPBX when you are parked."))
        assertFalse(screen.screenManager.top is CarModelScreen)
        val template = screen.onGetTemplate() as MessageTemplate
        assertEquals("Unlock NeoPBX when you are parked.", template.message.toString())
        assertFalse(store.isCallAllowed())
    }

    @Test
    fun aScreenWhoseItemWentAwayClosesItself() {
        store.updateModel(model())
        val screen = root()
        screen.selectTab("voicemail")
        rows(tabContent(screen))[0].onClickDelegate!!.sendClick(done)
        assertEquals("vm/v1", (screen.screenManager.top as CarModelScreen).screenId)
        ScreenController(screen.screenManager.top).moveToState(Lifecycle.State.RESUMED)
        val without = model().let { m -> m.copy(screens = m.screens.filter { it.id != "vm/v1" }, revision = 3L) }
        store.updateModel(without)
        assertTrue(screen.screenManager.top is CarRootScreen)
    }

    @Test
    fun sessionReportsTheCarStartsTheEngineAndPassesVoiceCallsOn() {
        var started = 0
        CarRuntime.backgroundEngineStarter = { started++ }
        try {
            store.updateVoiceContacts(listOf(WireVoiceContact("202", "Lea Brandt", "202", "fernhill")))
            val session = NeoPbxCarSession(store)
            val intent = Intent(Intent.ACTION_VIEW, android.net.Uri.parse("neopbx://call?name=Lea"))
            val controller = SessionController(session, carContext, intent)
            controller.moveToState(Lifecycle.State.RESUMED)
            assertEquals(1, started)
            assertTrue(store.currentDrivingState().connected)
            assertEquals(WireCarPlatform.ANDROID_AUTO, store.currentDrivingState().platform)
            val call = store.takePendingCallRequests().single()
            assertEquals("202", call.number)
            assertEquals("Lea Brandt", call.personName)
            assertTrue("the car host vouches for its call intents", call.trusted)
            controller.moveToState(Lifecycle.State.DESTROYED)
            assertFalse(store.currentDrivingState().connected)
        } finally {
            CarRuntime.backgroundEngineStarter = null
        }
    }

    @Test
    fun aLockedModelRefusesVoiceCallsInTheCar() {
        store.updateModel(message("NeoPBX is locked", "Unlock NeoPBX when you are parked."))
        store.updateVoiceContacts(listOf(WireVoiceContact("202", "Lea Brandt", "202", "fernhill")))
        val session = NeoPbxCarSession(store)
        val controller = SessionController(session, carContext, Intent(Intent.ACTION_VIEW, android.net.Uri.parse("neopbx://call?name=Lea")))
        controller.moveToState(Lifecycle.State.RESUMED)
        assertTrue(store.takePendingCallRequests().isEmpty())
        assertNotNull(store.currentModel())
    }

    @Test
    fun theDebugTestHostTapsLikeTheCar() {
        store.updateModel(model(incoming = true))
        val host = CarTestHost(store)
        assertEquals("open:person/f:202", host.tap("favourites", "f:202"))
        assertEquals("action", host.tap("favourites", "f:201"))
        assertEquals("action", host.tap("incoming", "call.answer"))
        assertEquals("none", host.tap("favourites", "nothing"))
        assertEquals(listOf("call|201|Jonas%20Weber", "call.answer"), store.takePendingActions().map { it.actionId })
    }
}
