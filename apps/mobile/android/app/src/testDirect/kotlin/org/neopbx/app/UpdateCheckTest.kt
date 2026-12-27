package org.neopbx.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class UpdateCheckTest {
    private val ours = "5c".repeat(32)
    private val other = "ab".repeat(32)
    private val installed = AppIdentity("org.neopbx.app", listOf(ours), 10300001)

    private fun problem(apk: AppIdentity?, over: AppIdentity = installed, code: Long = 10300900) =
        UpdateCheck.problem(over, apk, ours, code)

    @Test
    fun `only a newer version of this app with our certificate alone is an update`() {
        val next = AppIdentity("org.neopbx.app", listOf(ours), 10300900)
        assertNull(problem(next))
        assertEquals("package", problem(null))
        assertEquals("package", problem(next.copy(packageName = "org.neopbx.other")))
        assertEquals("certificate", problem(next.copy(certificates = listOf(other))))
        assertEquals("certificate", problem(next.copy(certificates = emptyList())))
        assertEquals("certificate", problem(next.copy(certificates = listOf(ours, other))))
        // An app somebody else built and signed does not take ours
        assertEquals("certificate", problem(next, over = installed.copy(certificates = listOf(other))))
        assertEquals("version", problem(next.copy(versionCode = 10300001), code = 10300001))
        assertEquals("version", problem(next.copy(versionCode = 10200900), code = 10200900))
        // The signed list names another number than the APK has
        assertEquals("version", problem(next, code = 10301900))
    }

    @Test
    fun `an app a store or a device management installed is left to them`() {
        val own = "org.neopbx.app"
        for (store in listOf("com.android.vending", "org.fdroid.fdroid", "com.azure.authenticator")) {
            assertTrue(store, UpdateCheck.fromAnotherApp(store, own))
        }
        for (nobody in listOf(null, "", own, "com.google.android.packageinstaller", "com.android.packageinstaller", "com.android.shell")) {
            assertFalse("$nobody", UpdateCheck.fromAnotherApp(nobody, own))
        }
    }

    @Test
    fun `a refusal for want of a verified developer is told from the person's own`() {
        assertEquals("cancelled", UpdateCheck.failure(3, null))
        assertEquals("developer_verification", UpdateCheck.failure(3, 2))
        assertEquals("verification_network", UpdateCheck.failure(3, 1))
        assertEquals("blocked", UpdateCheck.failure(2, null))
    }
}
