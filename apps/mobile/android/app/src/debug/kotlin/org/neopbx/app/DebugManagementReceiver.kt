package org.neopbx.app

import android.app.admin.DeviceAdminReceiver
import android.app.admin.DevicePolicyManager
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.util.Base64

/** The administrator of the emulator in CI, as a device management is one. */
class DebugDeviceOwner : DeviceAdminReceiver()

/**
 * What the device owner does, for test_driver/managed_authorities_test.dart:
 *
 *   adb shell am broadcast -n org.neopbx.app/.DebugManagementReceiver --es do <what> [--es pem <base64>]
 *
 * enter: the app's managed configuration gets the text; install: the
 * certificate goes into Android's store of added authorities; end: both go,
 * and the app is no device owner any more.
 */
class DebugManagementReceiver : BroadcastReceiver() {
    @Suppress("DEPRECATION") // clearDeviceOwnerApp: the only way back without a reset
    override fun onReceive(context: Context, intent: Intent) {
        val policy = context.getSystemService(Context.DEVICE_POLICY_SERVICE) as DevicePolicyManager
        // "end" comes a second time when the test cleans up
        if (!policy.isDeviceOwnerApp(context.packageName)) return
        val owner = ComponentName(context, DebugDeviceOwner::class.java)
        val text = Base64.decode(intent.getStringExtra("pem").orEmpty(), Base64.DEFAULT)
        when (intent.getStringExtra("do")) {
            "enter" -> policy.setApplicationRestrictions(
                owner,
                context.packageName,
                Bundle().apply { putString(ManagedAuthorities.KEY, String(text)) },
            )
            "install" -> resultCode = if (policy.installCaCert(owner, text)) 1 else 2
            "end" -> {
                policy.setApplicationRestrictions(owner, context.packageName, null)
                policy.uninstallAllUserCaCerts(owner)
                policy.clearDeviceOwnerApp(context.packageName)
            }
        }
    }
}
