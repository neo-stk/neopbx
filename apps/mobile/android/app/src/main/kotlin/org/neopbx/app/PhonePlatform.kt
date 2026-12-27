package org.neopbx.app

import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.telecom.TelecomManager
import android.telephony.TelephonyManager
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.EventChannel
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.util.Locale

/**
 * Channels `org.neopbx.app/phone` and `org.neopbx.app/connectivity`:
 * emergency dialer handoff, country ISO code, readable phone model, and
 * real-time network changes for SIP/ICE recovery.
 */
class PhonePlatform(context: Context) :
    MethodChannel.MethodCallHandler,
    EventChannel.StreamHandler {

    private val appContext: Context = context.applicationContext
    private val mainHandler = Handler(Looper.getMainLooper())
    private var methodChannel: MethodChannel? = null
    private var eventChannel: EventChannel? = null
    private var eventSink: EventChannel.EventSink? = null
    private var networkCallback: ConnectivityManager.NetworkCallback? = null

    fun attach(messenger: BinaryMessenger) {
        methodChannel = MethodChannel(messenger, "org.neopbx.app/phone").also {
            it.setMethodCallHandler(this)
        }
        eventChannel = EventChannel(messenger, "org.neopbx.app/connectivity").also {
            it.setStreamHandler(this)
        }
    }

    fun detach() {
        unregisterNetworkCallback()
        methodChannel?.setMethodCallHandler(null)
        methodChannel = null
        eventChannel?.setStreamHandler(null)
        eventChannel = null
        eventSink = null
    }

    override fun onMethodCall(call: MethodCall, result: MethodChannel.Result) {
        when (call.method) {
            "openDialer" -> {
                val number = call.argument<String>("number")?.trim().orEmpty()
                if (number.isEmpty()) {
                    result.success(false)
                    return
                }
                result.success(openSystemDialer(number))
            }
            "canDial" -> result.success(canDial())
            "telephonyCountry" -> result.success(telephonyCountry())
            "timeZone" -> result.success(java.util.TimeZone.getDefault().id)
            "region" -> result.success(Locale.getDefault().country.trim().uppercase(Locale.US).takeIf { it.length == 2 })
            "deviceModel" -> result.success(readableModel())
            "networkStatus" -> result.success(currentNetworkStatus())
            "setBadge" -> {
                // Missed calls, new voicemail and unread chat (#862): the
                // number the app's notifications carry for launchers that
                // show one.
                AppBadge.set(appContext, call.argument<Int>("count") ?: 0)
                result.success(null)
            }
            else -> result.notImplemented()
        }
    }

    override fun onListen(arguments: Any?, events: EventChannel.EventSink?) {
        eventSink = events
        registerNetworkCallback()
        emitNetworkStatus(currentNetworkStatus())
    }

    override fun onCancel(arguments: Any?) {
        unregisterNetworkCallback()
        eventSink = null
    }

    /**
     * Whether the device places phone calls itself: voice capable (a data
     * only LTE tablet has the telephony radio but is not) and with a default
     * dialer, the one app Android lets place emergency calls (P158d (1)).
     */
    private fun canDial(): Boolean {
        val tm = appContext.getSystemService(Context.TELEPHONY_SERVICE) as? TelephonyManager ?: return false
        val voice = if (Build.VERSION.SDK_INT >= 35) {
            tm.isDeviceVoiceCapable
        } else {
            @Suppress("DEPRECATION")
            tm.isVoiceCapable
        }
        return voice && defaultDialer() != null
    }

    private fun defaultDialer(): String? {
        val telecom = appContext.getSystemService(Context.TELECOM_SERVICE) as? TelecomManager ?: return null
        return telecom.defaultDialerPackage?.takeIf { it.isNotEmpty() }
    }

    private fun openSystemDialer(number: String): Boolean {
        // Only the default dialer: another app that takes ACTION_DIAL (a
        // VoIP app) cannot place an emergency call
        val dialer = defaultDialer() ?: return false
        return try {
            val intent = Intent(Intent.ACTION_DIAL, Uri.fromParts("tel", number, null)).apply {
                setPackage(dialer)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            appContext.startActivity(intent)
            true
        } catch (_: Throwable) {
            false
        }
    }

    /** The mobile network's country, else the SIM's; null without either (PhoneCountry.dart goes on). */
    private fun telephonyCountry(): String? {
        try {
            val tm = appContext.getSystemService(Context.TELEPHONY_SERVICE) as? TelephonyManager
            val network = tm?.networkCountryIso?.trim()?.uppercase(Locale.US)
            if (!network.isNullOrEmpty() && network.length == 2) return network
            val sim = tm?.simCountryIso?.trim()?.uppercase(Locale.US)
            if (!sim.isNullOrEmpty() && sim.length == 2) return sim
        } catch (_: Throwable) {
            // No telephony service: the time zone and the language decide.
        }
        return null
    }

    private fun readableModel(): String {
        val model = (Build.MODEL ?: "").trim()
        val manufacturer = (Build.MANUFACTURER ?: "").trim()
        if (model.isEmpty()) return if (manufacturer.isEmpty()) "Android" else manufacturer
        if (manufacturer.isEmpty() || model.startsWith(manufacturer, ignoreCase = true)) {
            return model
        }
        val cap = manufacturer.replaceFirstChar {
            if (it.isLowerCase()) it.titlecase(Locale.US) else it.toString()
        }
        return "$cap $model"
    }

    private fun currentNetworkStatus(): String {
        return try {
            val cm = appContext.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
                ?: return "unknown"
            val active = cm.activeNetwork ?: return "none"
            classifyCapabilities(cm.getNetworkCapabilities(active))
        } catch (_: Throwable) {
            "unknown"
        }
    }

    private fun classifyCapabilities(caps: NetworkCapabilities?): String {
        if (caps == null) return "none"
        val hasInternet = caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
        if (!hasInternet) return "none"
        return when {
            caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
            else -> "unknown"
        }
    }

    private fun registerNetworkCallback() {
        unregisterNetworkCallback()
        try {
            val cm = appContext.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
                ?: return
            val cb = object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) {
                    emitNetworkStatus(classifyCapabilities(cm.getNetworkCapabilities(network)))
                }

                override fun onCapabilitiesChanged(network: Network, networkCapabilities: NetworkCapabilities) {
                    emitNetworkStatus(classifyCapabilities(networkCapabilities))
                }

                override fun onLost(network: Network) {
                    // The default network went and none took over. Asked here, the
                    // system can still name the lost one
                    emitNetworkStatus("none")
                }
            }
            cm.registerDefaultNetworkCallback(cb)
            networkCallback = cb
        } catch (_: Throwable) {
            // Leave polling fallback if callback registration fails.
        }
    }

    private fun unregisterNetworkCallback() {
        val cb = networkCallback ?: return
        networkCallback = null
        try {
            val cm = appContext.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
            cm?.unregisterNetworkCallback(cb)
        } catch (_: Throwable) {
            // Already unregistered.
        }
    }

    private fun emitNetworkStatus(status: String) {
        mainHandler.post {
            eventSink?.success(status)
        }
    }
}
