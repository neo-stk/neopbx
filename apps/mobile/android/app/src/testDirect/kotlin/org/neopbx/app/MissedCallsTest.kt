package org.neopbx.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class MissedCallsTest {
    private val hour = 3_600_000L
    private val now = 1_800_000_000_000L

    private fun since(wanted: Boolean = true, serviceRan: Boolean = false, lastRan: Long = now - hour, upFor: Long = 24 * hour) =
        MissedCalls.since(wanted, serviceRan, lastRan, now, upFor)

    @Test
    fun `an app that was stopped says since when nothing rang`() {
        assertEquals(now - hour, since())
        // Signed out or switched off, or brought back by an alarm, a restart or an update
        assertNull(since(wanted = false))
        assertNull(since(serviceRan = true))
        assertNull(since(lastRan = 0))
        // Between two looks, a clock set back, and a phone that has just been switched on
        assertNull(since(lastRan = now - 5 * 60_000))
        assertNull(since(lastRan = now + hour))
        assertNull(since(upFor = 60_000))
    }

    @Test
    fun `only the Stop button keeps the app stopped`() {
        // As Android 13 says it, and as later ones do
        assertTrue(MissedCalls.stopped(true, "fully stop org.neopbx.app/0 by user request"))
        assertTrue(MissedCalls.stopped(true, "[STOP APP] fully stop org.neopbx.app/0 by user request"))
        assertFalse(MissedCalls.stopped(true, "[REMOVE TASK] remove task"))
        assertFalse(MissedCalls.stopped(true, null))
        assertFalse(MissedCalls.stopped(false, "fully stop org.neopbx.app/0 by user request"))
    }
}
