package org.neopbx.app

import android.app.Activity
import android.os.CancellationSignal
import android.os.Handler
import android.os.Looper
import androidx.credentials.CreateCredentialResponse
import androidx.credentials.CreatePublicKeyCredentialRequest
import androidx.credentials.CreatePublicKeyCredentialResponse
import androidx.credentials.CredentialManager
import androidx.credentials.CredentialManagerCallback
import androidx.credentials.GetCredentialRequest
import androidx.credentials.GetCredentialResponse
import androidx.credentials.GetPublicKeyCredentialOption
import androidx.credentials.PublicKeyCredential
import androidx.credentials.exceptions.CreateCredentialCancellationException
import androidx.credentials.exceptions.CreateCredentialException
import androidx.credentials.exceptions.CreateCredentialUnsupportedException
import androidx.credentials.exceptions.GetCredentialCancellationException
import androidx.credentials.exceptions.GetCredentialException
import androidx.credentials.exceptions.GetCredentialUnsupportedException
import androidx.credentials.exceptions.NoCredentialException
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel
import java.util.concurrent.Executors

/**
 * The channel org.neopbx.app/passkey: asserts a passkey (getAssertion) or
 * makes one (createCredential, for an invited person's first sign-in)
 * through Android's Credential Manager API and returns the W3C WebAuthn
 * JSON string, or null when the person cancelled.
 */
class PasskeySignIn(private val activity: Activity) {
    private val mainHandler = Handler(Looper.getMainLooper())
    private val executor = Executors.newSingleThreadExecutor()
    private var channel: MethodChannel? = null
    private var activeCancellation: CancellationSignal? = null

    // The request Dart waits for; the engine outlives the activity, so [detach] answers it.
    private var waiting: MethodChannel.Result? = null

    fun attach(messenger: BinaryMessenger) {
        val ch = MethodChannel(messenger, "org.neopbx.app/passkey")
        channel = ch
        ch.setMethodCallHandler { call, result ->
            if (call.method != "getAssertion" && call.method != "createCredential") {
                result.notImplemented()
                return@setMethodCallHandler
            }
            val requestJson = call.argument<String>("requestJson")
            if (requestJson.isNullOrBlank()) {
                result.error("bad_arguments", "requestJson is required", null)
                return@setMethodCallHandler
            }
            if (call.method == "createCredential") {
                create(requestJson, result)
                return@setMethodCallHandler
            }
            activeCancellation?.cancel()
            waiting?.success(null)
            waiting = null
            val cancellation = CancellationSignal()
            activeCancellation = cancellation

            val option = try {
                GetPublicKeyCredentialOption(requestJson)
            } catch (e: Exception) {
                activeCancellation = null
                result.error("passkey_failed", e.message, null)
                return@setMethodCallHandler
            }
            val request = GetCredentialRequest.Builder()
                .addCredentialOption(option)
                .build()

            waiting = result
            val manager = CredentialManager.create(activity)
            manager.getCredentialAsync(
                context = activity,
                request = request,
                cancellationSignal = cancellation,
                executor = executor,
                callback = object : CredentialManagerCallback<GetCredentialResponse, GetCredentialException> {
                    override fun onResult(response: GetCredentialResponse) {
                        mainHandler.post {
                            if (!stillWaits(result)) return@post
                            if (activeCancellation === cancellation) {
                                activeCancellation = null
                            }
                            val credential = response.credential
                            if (credential is PublicKeyCredential) {
                                result.success(credential.authenticationResponseJson)
                            } else {
                                result.error("passkey_failed", "Unexpected credential type.", null)
                            }
                        }
                    }

                    override fun onError(e: GetCredentialException) {
                        mainHandler.post {
                            if (!stillWaits(result)) return@post
                            if (activeCancellation === cancellation) {
                                activeCancellation = null
                            }
                            when (e) {
                                is GetCredentialCancellationException -> result.success(null)
                                is NoCredentialException -> result.error("no_credential", null, null)
                                is GetCredentialUnsupportedException -> result.error("unsupported", null, null)
                                else -> result.error("passkey_failed", e.message, null)
                            }
                        }
                    }
                },
            )
        }
    }

    private fun create(requestJson: String, result: MethodChannel.Result) {
        activeCancellation?.cancel()
        waiting?.success(null)
        waiting = null
        val cancellation = CancellationSignal()
        activeCancellation = cancellation
        val request = try {
            CreatePublicKeyCredentialRequest(requestJson)
        } catch (e: Exception) {
            activeCancellation = null
            result.error("passkey_failed", e.message, null)
            return
        }
        waiting = result
        CredentialManager.create(activity).createCredentialAsync(
            context = activity,
            request = request,
            cancellationSignal = cancellation,
            executor = executor,
            callback = object : CredentialManagerCallback<CreateCredentialResponse, CreateCredentialException> {
                override fun onResult(response: CreateCredentialResponse) {
                    mainHandler.post {
                        if (!stillWaits(result)) return@post
                        if (activeCancellation === cancellation) {
                            activeCancellation = null
                        }
                        if (response is CreatePublicKeyCredentialResponse) {
                            result.success(response.registrationResponseJson)
                        } else {
                            result.error("passkey_failed", "Unexpected credential type.", null)
                        }
                    }
                }

                override fun onError(e: CreateCredentialException) {
                    mainHandler.post {
                        if (!stillWaits(result)) return@post
                        if (activeCancellation === cancellation) {
                            activeCancellation = null
                        }
                        when (e) {
                            is CreateCredentialCancellationException -> result.success(null)
                            is CreateCredentialUnsupportedException -> result.error("unsupported", null, null)
                            else -> result.error("passkey_failed", e.message, null)
                        }
                    }
                }
            },
        )
    }

    /** True once for a request whose answer Dart still waits for. */
    private fun stillWaits(result: MethodChannel.Result): Boolean {
        if (waiting !== result) return false
        waiting = null
        return true
    }

    fun detach() {
        channel?.setMethodCallHandler(null)
        channel = null
        activeCancellation?.cancel()
        waiting?.success(null)
        waiting = null
        activeCancellation = null
        mainHandler.removeCallbacksAndMessages(null)
        executor.shutdown()
    }
}
