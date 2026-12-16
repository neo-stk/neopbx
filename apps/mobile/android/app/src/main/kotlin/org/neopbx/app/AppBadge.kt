package org.neopbx.app

import android.content.Context

/**
 * The count on the app's icon: missed calls, new voicemail and unread chat,
 * as the app's tabs know them (#862). Android has no badge of its own;
 * launchers that show a number read it from the app's notifications.
 */
object AppBadge {
    private const val PREFS = "neopbx_app_badge"
    private const val KEY = "count"

    fun set(context: Context, count: Int) {
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
            .edit()
            .putInt(KEY, count.coerceAtLeast(0))
            .apply()
    }

    fun count(context: Context): Int =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getInt(KEY, 0)
}
