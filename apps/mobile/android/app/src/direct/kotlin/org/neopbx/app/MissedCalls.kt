package org.neopbx.app

/** What the app says and does about a time in which it was stopped (docs/mobile.md, "Without push"). */
object MissedCalls {
    /** Longer than between two looks at the connection, also without exact alarms. */
    private const val AWAY_MS = 11 * 60_000L

    /** After a restart of the phone the service comes by itself within this time. */
    private const val STARTING_MS = 3 * 60_000L

    /** See StayConnected.missedSince. [lastRan] is when the service last ran, 0 for never. */
    fun since(wanted: Boolean, serviceRan: Boolean, lastRan: Long, now: Long, upFor: Long): Long? = when {
        !wanted || serviceRan || lastRan <= 0 -> null
        now - lastRan <= AWAY_MS -> null
        // The phone was off, and the person was faster than Android's word that it has started
        upFor < STARTING_MS -> null
        else -> lastRan
    }

    /**
     * Whether the person stopped the app itself, with the Stop button of Android's list of running apps
     * (Android 13 and later). Some makers give the same reason, [userRequested], to an app that was only
     * wiped off the list of recent ones: that is no wish to miss calls.
     */
    fun stopped(userRequested: Boolean, description: String?): Boolean =
        userRequested && description?.contains("fully stop") == true
}
