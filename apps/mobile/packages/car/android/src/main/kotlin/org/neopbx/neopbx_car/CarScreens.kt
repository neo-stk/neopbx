package org.neopbx.neopbx_car

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.BitmapShader
import android.graphics.Canvas
import android.graphics.Matrix
import android.graphics.Paint
import android.graphics.Shader
import androidx.car.app.CarContext
import androidx.car.app.Screen
import androidx.car.app.constraints.ConstraintManager
import androidx.car.app.model.Action
import androidx.car.app.model.CarIcon
import androidx.car.app.model.Header
import androidx.car.app.model.ItemList
import androidx.car.app.model.ListTemplate
import androidx.car.app.model.MessageTemplate
import androidx.car.app.model.Pane
import androidx.car.app.model.PaneTemplate
import androidx.car.app.model.Row
import androidx.car.app.model.SectionedItemList
import androidx.car.app.model.Tab
import androidx.car.app.model.TabContents
import androidx.car.app.model.TabTemplate
import androidx.car.app.model.Template
import androidx.core.graphics.drawable.IconCompat
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner

/**
 * Draws the model Dart built with the Car App Library's templates for calling apps: a
 * [TabTemplate] at the root, [ListTemplate] for lists, [PaneTemplate] for an incoming call and
 * [MessageTemplate] for a sentence such as "Sign in to NeoPBX when you are parked.". A row
 * either opens another screen of the model or sends its action id back to Dart. No text is made
 * here, and nothing is shown before the phone is unlocked once after it started.
 */
internal class CarTemplates(
    private val carContext: CarContext,
    private val store: CarDataStore,
    private val listLimit: () -> Int,
    private val open: (String) -> Unit,
) {
    fun build(screen: WireCarScreen?, header: Boolean): Template {
        if (!CarFormatting.isUserUnlocked(carContext) || screen == null) {
            return MessageTemplate.Builder("NeoPBX")
                .setHeader(Header.Builder().setTitle("NeoPBX").setStartHeaderAction(Action.APP_ICON).build())
                .setLoading(screen == null && CarFormatting.isUserUnlocked(carContext))
                .build()
        }
        return when (screen.kind) {
            WireCarScreenKind.MESSAGE -> message(screen)
            WireCarScreenKind.PANE -> pane(screen, header)
            WireCarScreenKind.LIST -> list(screen, header)
        }
    }

    private fun message(screen: WireCarScreen): Template =
        MessageTemplate.Builder(screen.message?.ifBlank { null } ?: screen.title)
            .setHeader(Header.Builder().setTitle(screen.title).setStartHeaderAction(Action.APP_ICON).build())
            .build()

    private fun pane(screen: WireCarScreen, header: Boolean): Template {
        val pane = Pane.Builder()
        pane.addRow(Row.Builder().setTitle(screen.message?.ifBlank { null } ?: screen.title).build())
        for (button in screen.buttons.take(CarFormatting.MAX_PANE_ACTIONS)) {
            val action = Action.Builder()
                .setTitle(button.title)
                .setOnClickListener { store.dispatchAction(button.actionId) }
            CarIcons.forIcon(carContext, button.icon)?.let { action.setIcon(it) }
            if (button.primary) action.setFlags(Action.FLAG_PRIMARY)
            pane.addAction(action.build())
        }
        val builder = PaneTemplate.Builder(pane.build())
        if (header) builder.setHeader(header(screen.title))
        return builder.build()
    }

    fun list(screen: WireCarScreen, header: Boolean): ListTemplate {
        val limit = listLimit()
        val sections = mutableListOf<Pair<String?, List<WireCarItem>>>()
        var left = limit
        for (section in screen.sections) {
            if (left <= 0) break
            val items = section.items.take(left)
            left -= items.size
            if (items.isNotEmpty()) sections.add(section.title to items)
        }
        val builder = ListTemplate.Builder()
        // A sectioned list needs a header on every section; otherwise the rows go in one list.
        if (sections.size > 1 && sections.all { !it.first.isNullOrBlank() }) {
            for ((title, items) in sections) {
                builder.addSectionedList(SectionedItemList.create(itemList(items, screen.emptyText), title!!))
            }
        } else {
            builder.setSingleList(itemList(sections.flatMap { it.second }, screen.emptyText))
        }
        if (header) builder.setHeader(header(screen.title))
        return builder.build()
    }

    private fun itemList(items: List<WireCarItem>, emptyText: String): ItemList {
        val list = ItemList.Builder()
        if (items.isEmpty()) list.setNoItemsMessage(emptyText.ifBlank { " " })
        for (item in items) list.addItem(row(item))
        return list.build()
    }

    private fun row(item: WireCarItem): Row {
        val row = Row.Builder().setTitle(item.title)
        for (text in item.texts.take(2)) {
            if (text.isNotBlank()) row.addText(text)
        }
        val picture = CarPictures.round(item.picture)
        if (picture != null) {
            row.setImage(picture, Row.IMAGE_TYPE_SMALL)
        } else {
            CarIcons.forIcon(carContext, item.icon)?.let { row.setImage(it, Row.IMAGE_TYPE_ICON) }
        }
        val target = item.screenId
        val action = item.actionId
        when {
            target != null -> {
                row.setBrowsable(true)
                row.setOnClickListener { open(target) }
            }
            action != null -> row.setOnClickListener { store.dispatchAction(action) }
        }
        return row.build()
    }

    private fun header(title: String): Header =
        Header.Builder().setTitle(title).setStartHeaderAction(Action.BACK).build()
}

internal fun CarContext.hostListLimit(): Int {
    val raw = if (carAppApiLevel >= 2) {
        runCatching {
            getCarService(ConstraintManager::class.java).getContentLimit(ConstraintManager.CONTENT_LIMIT_TYPE_LIST)
        }.getOrDefault(CarDataStore.DEFAULT_MAX_LIST_ITEMS)
    } else {
        CarDataStore.DEFAULT_MAX_LIST_ITEMS
    }
    return CarFormatting.clampListLimit(raw)
}

/**
 * Redraws when Dart sends a new model, from the moment the screen exists (a screen just pushed
 * must hear that its row went away) until it is destroyed.
 */
private fun Screen.followStore(store: CarDataStore, onChange: () -> Unit) {
    store.addListener(onChange)
    lifecycle.addObserver(
        object : DefaultLifecycleObserver {
            override fun onDestroy(owner: LifecycleOwner) = store.removeListener(onChange)
        },
    )
}

/**
 * The car's first screen: the tabs of the model, or its one screen (a sentence while signed out
 * or locked).
 */
class CarRootScreen(
    carContext: CarContext,
    private val store: CarDataStore = CarDataStore.shared,
    private val listLimitProvider: (() -> Int)? = null,
) : Screen(carContext) {

    /** The screen id of the tab on show. */
    var activeTab: String? = null
        private set

    private val templates = CarTemplates(
        carContext = carContext,
        store = store,
        listLimit = { listLimitProvider?.invoke() ?: carContext.hostListLimit() },
        open = { id -> screenManager.push(CarModelScreen(carContext, id, store, listLimitProvider)) },
    )

    init {
        followStore(store) { invalidate() }
    }

    fun selectTab(screenId: String) {
        if (store.currentModel().tabs.any { it.screenId == screenId } && activeTab != screenId) {
            activeTab = screenId
            invalidate()
        }
    }

    override fun onGetTemplate(): Template {
        val model = store.currentModel()
        if (model.tabs.isEmpty() || !CarFormatting.isUserUnlocked(carContext)) {
            return templates.build(model.screens.firstOrNull { it.id == model.rootScreenId }, header = false)
        }
        val active = model.tabs.firstOrNull { it.screenId == activeTab } ?: model.tabs.first()
        activeTab = active.screenId
        val content = model.screens.firstOrNull { it.id == active.screenId }
        val contentTemplate = when (content?.kind) {
            WireCarScreenKind.LIST -> templates.list(content, header = false)
            else -> templates.build(content, header = false)
        }
        val tabs = TabTemplate.Builder(
            object : TabTemplate.TabCallback {
                override fun onTabSelected(tabContentId: String) = selectTab(tabContentId)
            },
        ).setHeaderAction(Action.APP_ICON)
        for (tab in model.tabs.take(4)) {
            tabs.addTab(
                Tab.Builder()
                    .setTitle(tab.title)
                    .setIcon(CarIcons.forIcon(carContext, tab.icon) ?: CarIcons.fallback(carContext))
                    .setContentId(tab.screenId)
                    .build(),
            )
        }
        return tabs.setActiveTabContentId(active.screenId)
            .setTabContents(TabContents.Builder(contentTemplate).build())
            .build()
    }
}

/**
 * A screen a row opened. When the model no longer has it (the voicemail was deleted, the call
 * ended), it closes itself.
 */
class CarModelScreen(
    carContext: CarContext,
    val screenId: String,
    private val store: CarDataStore = CarDataStore.shared,
    private val listLimitProvider: (() -> Int)? = null,
) : Screen(carContext) {

    private val templates = CarTemplates(
        carContext = carContext,
        store = store,
        listLimit = { listLimitProvider?.invoke() ?: carContext.hostListLimit() },
        open = { id -> screenManager.push(CarModelScreen(carContext, id, store, listLimitProvider)) },
    )

    init {
        followStore(store) {
            val model = store.currentModel()
            if (model.blocked || model.screens.none { it.id == screenId }) finish() else invalidate()
        }
    }

    override fun onGetTemplate(): Template = templates.build(store.screen(screenId), header = true)
}

/** A colleague's picture on a row, cut round like the phone app's. */
internal object CarPictures {
    /** A picture larger than this is no 96 px avatar: it is left out. */
    private const val MAX_BYTES = 256 * 1024

    fun round(picture: ByteArray?): CarIcon? {
        if (picture == null || picture.isEmpty() || picture.size > MAX_BYTES) return null
        val source = runCatching { BitmapFactory.decodeByteArray(picture, 0, picture.size) }.getOrNull() ?: return null
        val size = minOf(source.width, source.height)
        if (size <= 0) return null
        val out = Bitmap.createBitmap(size, size, Bitmap.Config.ARGB_8888)
        val shader = BitmapShader(source, Shader.TileMode.CLAMP, Shader.TileMode.CLAMP)
        shader.setLocalMatrix(Matrix().apply { setTranslate(-(source.width - size) / 2f, -(source.height - size) / 2f) })
        val paint = Paint(Paint.ANTI_ALIAS_FLAG).apply { this.shader = shader }
        Canvas(out).drawCircle(size / 2f, size / 2f, size / 2f, paint)
        return CarIcon.Builder(IconCompat.createWithBitmap(out)).build()
    }
}

internal object CarIcons {
    fun forIcon(context: CarContext, icon: WireCarIcon): CarIcon? {
        val res = when (icon) {
            WireCarIcon.NONE -> return null
            WireCarIcon.CALL, WireCarIcon.CALL_INCOMING, WireCarIcon.CALL_OUTGOING, WireCarIcon.ANSWER,
            WireCarIcon.ON_CALL -> R.drawable.ic_neopbx_car_call
            WireCarIcon.CALL_MISSED -> R.drawable.ic_neopbx_car_call_missed
            WireCarIcon.HANG_UP, WireCarIcon.DECLINE -> R.drawable.ic_neopbx_car_hang_up
            WireCarIcon.FAVOURITE -> R.drawable.ic_neopbx_car_favourites
            WireCarIcon.PERSON, WireCarIcon.TEAM, WireCarIcon.CONTACTS -> R.drawable.ic_neopbx_car_person
            WireCarIcon.RECENT -> R.drawable.ic_neopbx_car_recent
            WireCarIcon.VOICEMAIL -> R.drawable.ic_neopbx_car_voicemail
            WireCarIcon.PLAY, WireCarIcon.RESUME -> R.drawable.ic_neopbx_car_play
            WireCarIcon.STOP -> R.drawable.ic_neopbx_car_stop
            WireCarIcon.CONFERENCE, WireCarIcon.MEETING -> R.drawable.ic_neopbx_car_meeting
            WireCarIcon.STATUS, WireCarIcon.AVAILABLE -> R.drawable.ic_neopbx_car_available
            WireCarIcon.AWAY -> R.drawable.ic_neopbx_car_away
            WireCarIcon.DO_NOT_DISTURB -> R.drawable.ic_neopbx_car_dnd
            WireCarIcon.OFFLINE -> R.drawable.ic_neopbx_car_offline
            WireCarIcon.QUEUE, WireCarIcon.PHONE_SYSTEM -> R.drawable.ic_neopbx_car_list
            WireCarIcon.MORE -> R.drawable.ic_neopbx_car_more
            WireCarIcon.MUTE, WireCarIcon.UNMUTE -> R.drawable.ic_neopbx_car_mic
            WireCarIcon.HOLD -> R.drawable.ic_neopbx_car_pause
            WireCarIcon.SWAP -> R.drawable.ic_neopbx_car_swap
            WireCarIcon.TRANSFER -> R.drawable.ic_neopbx_car_forward
            WireCarIcon.ADD_PERSON -> R.drawable.ic_neopbx_car_add
            WireCarIcon.DELETE -> R.drawable.ic_neopbx_car_delete
            WireCarIcon.HEARD, WireCarIcon.SELECTED -> R.drawable.ic_neopbx_car_check
        }
        return CarIcon.Builder(IconCompat.createWithResource(context, res)).build()
    }

    fun fallback(context: CarContext): CarIcon =
        CarIcon.Builder(IconCompat.createWithResource(context, R.drawable.ic_neopbx_car_more)).build()
}
