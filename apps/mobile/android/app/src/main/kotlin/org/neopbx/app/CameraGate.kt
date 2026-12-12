package org.neopbx.app

/**
 * What a photo needs from the camera permission before the phone's camera
 * app opens (ChatPlatform.takePhoto, for chat photos and fax scans).
 *
 * The app declares CAMERA for the QR scan, and Android then refuses
 * ACTION_IMAGE_CAPTURE with a SecurityException until the person allowed
 * it. So the permission is checked first and asked for when it is missing;
 * a refusal is told apart from a phone without a camera. After a refusal
 * Android says whether it would ask again (shouldShowRequestPermissionRationale):
 * if not, the person turned it off for good and only the phone's settings
 * can turn it on.
 *
 * Kept free of Android types so the decisions run in plain unit tests.
 */
internal class CameraGate(
    private val granted: () -> Boolean,
    private val request: () -> Unit,
    private val wouldAskAgain: () -> Boolean,
) {
    enum class Step {
        /** Allowed: open the camera app */
        CAPTURE,

        /** Android's question is on screen; the answer comes to [answered] */
        ASKING,

        /** Refused this time; the next photo asks again */
        REFUSED,

        /** Refused for good: only the phone's settings turn it on */
        REFUSED_FOR_GOOD,
    }

    fun before(): Step {
        if (granted()) return Step.CAPTURE
        request()
        return Step.ASKING
    }

    fun answered(allowed: Boolean): Step = when {
        allowed || granted() -> Step.CAPTURE
        wouldAskAgain() -> Step.REFUSED
        else -> Step.REFUSED_FOR_GOOD
    }
}
