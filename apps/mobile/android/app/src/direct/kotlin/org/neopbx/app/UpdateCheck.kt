package org.neopbx.app

/** What an APK or an installed app is, for [UpdateCheck]. */
data class AppIdentity(val packageName: String, val certificates: List<String>, val versionCode: Long)

/**
 * Whether an APK is an update of this app: Android asks for the same package and certificate too, but
 * the app says no before it hands the APK over (docs/mobile.md, "Updates of the APK from GitHub").
 */
object UpdateCheck {
    /** Null when [apk] may be installed over [installed]; else why not. */
    fun problem(installed: AppIdentity, apk: AppIdentity?, certificate: String, versionCode: Long): String? = when {
        apk == null || apk.packageName != installed.packageName -> "package"
        // One signer, ours: neither another key nor a second one beside it
        apk.certificates != listOf(certificate) || installed.certificates != listOf(certificate) -> "certificate"
        apk.versionCode != versionCode || apk.versionCode <= installed.versionCode -> "version"
        else -> null
    }

    /**
     * Whether another app looks after this one's updates: a store or a device management. A file from
     * a browser or a file manager goes through Android's own installer, which names itself or nobody;
     * after its first own update the app is its own installer.
     */
    fun fromAnotherApp(installer: String?, own: String): Boolean =
        !installer.isNullOrEmpty() && installer != own && installer != "com.android.shell" &&
            !installer.endsWith(".packageinstaller")

    /**
     * What a failed install means for the person. [verification] is the reason of Android's developer
     * verification (PackageInstaller.EXTRA_DEVELOPER_VERIFICATION_FAILURE_REASON), null without one.
     */
    fun failure(status: Int, verification: Int?): String = when {
        verification == VERIFICATION_NO_NETWORK -> "verification_network"
        verification != null -> "developer_verification"
        status == 3 -> "cancelled" // STATUS_FAILURE_ABORTED
        status == 2 -> "blocked" // STATUS_FAILURE_BLOCKED
        status == 6 -> "no_space" // STATUS_FAILURE_STORAGE
        else -> "failed"
    }

    private const val VERIFICATION_NO_NETWORK = 1
}
