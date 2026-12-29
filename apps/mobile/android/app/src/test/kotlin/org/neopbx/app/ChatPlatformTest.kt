package org.neopbx.app

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatPlatformTest {
    @Test
    fun theStoredFileEndsAsTheNameOfTheAttachmentDoes() {
        assertTrue(ChatPlatform.isSafeToOpen("Offer.PDF", "application/pdf", "7_Offer.PDF"))
        assertTrue(ChatPlatform.isSafeToOpen("offer.gr\u00f6\u00dfe", "application/pdf", "7_offer.gr__e"))
        assertFalse(ChatPlatform.isSafeToOpen("offer.pdf", "application/pdf", "7_offer.doc"))
        assertFalse(ChatPlatform.isSafeToOpen("offer.pdf.", "application/pdf", "7_offer.pdf."))
        assertFalse(ChatPlatform.isSafeToOpen("offer.apk", "application/pdf", "7_offer.apk"))
    }
}
