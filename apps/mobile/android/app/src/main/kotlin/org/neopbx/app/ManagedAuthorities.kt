package org.neopbx.app

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.RestrictionsManager
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel
import io.flutter.plugin.common.StandardMethodCodec
import java.io.ByteArrayInputStream
import java.security.cert.CertificateFactory
import java.security.cert.X509Certificate
import java.text.SimpleDateFormat
import java.util.Base64
import java.util.Date
import java.util.Locale
import java.util.TimeZone

/**
 * The channel org.neopbx.app/managed_authorities: the certificate authorities
 * an administrator entered for this app in the device management (its managed
 * configuration, res/xml/app_restrictions.xml; docs/mobile.md, Certificates).
 * Only the management of a device or work profile can write them: a tablet's
 * settings offer a person the restrictions of an app only when it has a receiver
 * for ACTION_GET_RESTRICTION_ENTRIES, which this one must not get. Android's
 * store of authorities a person or an app may add to does not count: an app
 * cannot find out who added one (#2807).
 */
class ManagedAuthorities(context: Context) {
    private val appContext: Context = context.applicationContext
    private var receiver: BroadcastReceiver? = null

    fun attach(messenger: BinaryMessenger) {
        // Reading the restrictions may read a file
        val channel = MethodChannel(
            messenger,
            "org.neopbx.app/managed_authorities",
            StandardMethodCodec.INSTANCE,
            messenger.makeBackgroundTaskQueue(),
        )
        channel.setMethodCallHandler { call, result ->
            when (call.method) {
                "read" -> {
                    val read = AuthorityCertificates.read(entered())
                    result.success(mapOf("pem" to read.pem, "notes" to read.notes))
                }
                else -> result.notImplemented()
            }
        }
        receiver?.let { appContext.unregisterReceiver(it) }
        receiver = object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                channel.invokeMethod("changed", null)
            }
        }.also { appContext.registerReceiver(it, IntentFilter(Intent.ACTION_APPLICATION_RESTRICTIONS_CHANGED)) }
    }

    private fun entered(): String {
        val restrictions = appContext.getSystemService(Context.RESTRICTIONS_SERVICE) as RestrictionsManager
        return restrictions.applicationRestrictions?.getString(KEY).orEmpty()
    }

    companion object {
        const val KEY = "certificate_authorities"
    }
}

/** Reads the PEM text an administrator entered. */
object AuthorityCertificates {
    /** [pem] are the authorities, [notes] what became of each certificate, for the diagnostics. */
    class Read(val pem: List<String>, val notes: List<String>)

    private const val MAX = 20
    private val block = Regex("-----BEGIN CERTIFICATE-----(.*?)-----END CERTIFICATE-----", RegexOption.DOT_MATCHES_ALL)

    fun read(text: String, now: Date = Date()): Read {
        if (text.isBlank()) return Read(emptyList(), emptyList())
        // A form of the device management may drop the line breaks or write them as \n
        val found = block.findAll(text.replace("\\r", "").replace("\\n", "\n")).toList()
        if (found.isEmpty()) return Read(emptyList(), listOf("ignored: no PEM certificate in the text"))
        val pem = mutableListOf<String>()
        val notes = mutableListOf<String>()
        found.forEachIndexed { i, m ->
            val name = "certificate ${i + 1}"
            if (i >= MAX) {
                if (i == MAX) notes += "$name and the ones after it ignored: more than $MAX"
                return@forEachIndexed
            }
            val certificate = try {
                val der = Base64.getMimeDecoder().decode(m.groupValues[1])
                CertificateFactory.getInstance("X.509").generateCertificate(ByteArrayInputStream(der)) as X509Certificate
            } catch (_: Exception) {
                notes += "$name ignored: not readable"
                return@forEachIndexed
            }
            if (!signs(certificate)) {
                notes += "$name ignored: not the certificate of an authority"
                return@forEachIndexed
            }
            val body = Base64.getMimeEncoder(64, "\n".toByteArray()).encodeToString(certificate.encoded)
            pem += "-----BEGIN CERTIFICATE-----\n$body\n-----END CERTIFICATE-----\n"
            // The TLS library refuses it on the wrong day; the note says why
            val day = SimpleDateFormat("yyyy-MM-dd", Locale.ROOT).apply { timeZone = TimeZone.getTimeZone("UTC") }
            notes += when {
                now.after(certificate.notAfter) -> "$name not trusted: expired on ${day.format(certificate.notAfter)}"
                now.before(certificate.notBefore) -> "$name not trusted yet: valid from ${day.format(certificate.notBefore)}"
                else -> "$name trusted, valid until ${day.format(certificate.notAfter)}"
            }
        }
        return Read(pem, notes)
    }

    /** An authority's certificate: basicConstraints says so, and its key may sign certificates. */
    private fun signs(c: X509Certificate): Boolean = c.basicConstraints >= 0 && (c.keyUsage?.getOrNull(5) ?: true)
}
