package org.neopbx.telecom

import android.content.Context
import org.json.JSONException
import org.json.JSONObject

/**
 * The texts the Android side shows itself: the screen over the lock screen, the call
 * notifications and their channels. The app sends them from its language files in the person's
 * language (`setLabels` on the channel org.neopbx.telecom/android); the English ones here are
 * only until the app has run for the first time.
 */
object TelecomLabels {
    @Volatile var answer: String = "Answer"
    @Volatile var decline: String = "Decline"
    @Volatile var incomingCall: String = "Incoming call"
    @Volatile var incomingVideoCall: String = "Incoming video call"
    @Volatile var inCall: String = "In a call"
    @Volatile var onHold: String = "On hold"
    @Volatile var muted: String = "Muted"
    @Volatile var onHoldMuted: String = "On hold, muted"
    @Volatile var channelIncoming: String = "Incoming calls"
    @Volatile var channelOngoing: String = "Ongoing calls"

    /** Keeps the labels the app sent for a push that starts the process before Dart runs. */
    fun save(context: Context, values: Map<*, *>) {
        prefs(context).edit().putString(KEY_LABELS, JSONObject(values).toString()).apply()
    }

    /** Applies the labels kept by [save]. */
    fun load(context: Context) {
        val raw = prefs(context).getString(KEY_LABELS, null) ?: return
        try {
            val kept = JSONObject(raw)
            apply(kept.keys().asSequence().associateWith { kept.optString(it) })
        } catch (_: JSONException) {
            // The app sends them again when it runs.
        }
    }

    private const val KEY_LABELS = "labels"

    private fun prefs(context: Context) =
        context.getSharedPreferences(SharedPreferencesConfigStore.PREFS, Context.MODE_PRIVATE)

    /** Applies the labels the app sent; unknown or empty values keep the current text. */
    fun apply(values: Map<*, *>) {
        fun pick(key: String, current: String): String =
            (values[key] as? String)?.trim()?.takeIf { it.isNotEmpty() } ?: current
        answer = pick("answer", answer)
        decline = pick("decline", decline)
        incomingCall = pick("incomingCall", incomingCall)
        incomingVideoCall = pick("incomingVideoCall", incomingVideoCall)
        inCall = pick("inCall", inCall)
        onHold = pick("onHold", onHold)
        muted = pick("muted", muted)
        onHoldMuted = pick("onHoldMuted", onHoldMuted)
        channelIncoming = pick("channelIncoming", channelIncoming)
        channelOngoing = pick("channelOngoing", channelOngoing)
    }
}
