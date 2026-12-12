package org.neopbx.app

import org.junit.Assert.assertEquals
import org.junit.Test

class CameraGateTest {
    private class Phone(var granted: Boolean, var wouldAskAgain: Boolean = true) {
        var asked = 0
        val gate = CameraGate({ granted }, { asked++ }, { wouldAskAgain })
    }

    @Test
    fun allowedOpensTheCameraWithoutAsking() {
        val p = Phone(granted = true)
        assertEquals(CameraGate.Step.CAPTURE, p.gate.before())
        assertEquals(0, p.asked)
    }

    @Test
    fun neverAskedAsksFirstAndOpensTheCameraOnceAllowed() {
        val p = Phone(granted = false)
        assertEquals(CameraGate.Step.ASKING, p.gate.before())
        assertEquals(1, p.asked)
        p.granted = true
        assertEquals(CameraGate.Step.CAPTURE, p.gate.answered(allowed = true))
    }

    @Test
    fun refusedOnceSaysSoAndTheNextPhotoAsksAgain() {
        val p = Phone(granted = false, wouldAskAgain = true)
        p.gate.before()
        assertEquals(CameraGate.Step.REFUSED, p.gate.answered(allowed = false))
        assertEquals(CameraGate.Step.ASKING, p.gate.before())
        assertEquals(2, p.asked)
    }

    @Test
    fun refusedForGoodLeavesOnlyTheSettings() {
        val p = Phone(granted = false, wouldAskAgain = false)
        p.gate.before()
        assertEquals(CameraGate.Step.REFUSED_FOR_GOOD, p.gate.answered(allowed = false))
    }
}
