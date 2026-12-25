package org.neopbx.telecom

import android.app.Activity
import android.app.KeyguardManager
import android.content.Context
import android.content.Intent
import android.content.res.Configuration
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.util.TypedValue
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import java.util.UUID

/**
 * Full-screen incoming call activity shown over the lock screen when a call rings.
 *
 * Styled with the NeoPBX Quiet (round two) tokens in light and dark themes, as the app's own
 * ringing screen: the caller's name (32 sp) and number (16 sp, tabular figures) in the upper
 * part, and 72 dp round Decline (red) and Answer (lime) at the foot, where the thumb is. A
 * line above the name appears only for a video call; every ringing screen is an incoming call.
 *
 * Observes [TelecomCoordinator] so delayed caller names update live on the lock screen and the
 * activity dismisses itself as soon as the call ends or is answered elsewhere.
 */
class IncomingCallActivity : Activity() {

    private var callId: String? = null
    private var listenerId: UUID? = null
    private var nameView: TextView? = null
    private var handleView: TextView? = null
    private var isActivityStarted: Boolean = false
    private var answeredIntent: Boolean = false
    private var waitingForKeyguardDismiss: Boolean = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setShowWhenLocked(true)
        setTurnScreenOn(true)

        val coordinator = TelecomRuntime.getCoordinator(applicationContext)
        listenerId = coordinator.addCallStateListener { changedId, snapshot ->
            if (changedId != callId) return@addCallStateListener
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                if (snapshot == null) {
                    finish()
                } else if (snapshot.isConnected) {
                    if (!waitingForKeyguardDismiss) {
                        finish()
                    }
                } else {
                    val fallback = coordinator.currentConfig().provisionalCallerName
                    val updatedName = snapshot.resolvedDisplayName(fallback)
                    nameView?.text = updatedName
                    updateHandleVisibility(snapshot.handle, updatedName)
                }
            }
        }

        renderFromIntent(intent)
    }

    override fun onStart() {
        super.onStart()
        isActivityStarted = true
        // Run auto-answer from the notification only after super.onStart(), when
        // AppVisibility.isVisible is true and CallForegroundService can promote to microphone.
        answerIfAsked(intent)
    }

    override fun onStop() {
        isActivityStarted = false
        super.onStop()
    }

    override fun onNewIntent(intent: Intent?) {
        super.onNewIntent(intent)
        if (intent != null) {
            answeredIntent = false
            setIntent(intent)
            renderFromIntent(intent)
            if (isActivityStarted) {
                answerIfAsked(intent)
            }
        }
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent?): Boolean {
        if (keyCode == KeyEvent.KEYCODE_VOLUME_DOWN ||
            keyCode == KeyEvent.KEYCODE_VOLUME_UP ||
            keyCode == KeyEvent.KEYCODE_VOLUME_MUTE
        ) {
            TelecomRuntime.getCoordinator(applicationContext).silenceRingingCalls()
            return true
        }
        return super.onKeyDown(keyCode, event)
    }

    override fun onDestroy() {
        listenerId?.let { id ->
            TelecomRuntime.getCoordinator(applicationContext).removeCallStateListener(id)
        }
        listenerId = null
        super.onDestroy()
    }

    private fun answerIfAsked(intent: Intent) {
        if (!answeredIntent && !isFinishing && callId != null && intent.getBooleanExtra(EXTRA_ANSWER, false)) {
            answeredIntent = true
            answerNow()
        }
    }

    private fun renderFromIntent(intent: Intent) {
        val incomingCallId = intent.getStringExtra(EXTRA_CALL_ID)
        if (incomingCallId.isNullOrEmpty()) {
            finish()
            return
        }
        callId = incomingCallId

        val coordinator = TelecomRuntime.getCoordinator(applicationContext)
        val liveCall = coordinator.getCall(incomingCallId)
        if (liveCall != null && liveCall.isConnected) {
            finish()
            return
        }

        val fallback = coordinator.currentConfig().provisionalCallerName
        val callerName = liveCall?.resolvedDisplayName(fallback)
            ?: intent.getStringExtra(EXTRA_CALLER_NAME)
            ?: fallback
        val handle = liveCall?.shownHandle ?: intent.getStringExtra(EXTRA_HANDLE) ?: ""
        val hasVideo = liveCall?.hasVideo ?: intent.getBooleanExtra(EXTRA_HAS_VIDEO, false)

        val isDark = (resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK) ==
            Configuration.UI_MODE_NIGHT_YES
        val bgColor = Color.parseColor(if (isDark) "#141616" else "#FFFFFF")
        val inkColor = Color.parseColor(if (isDark) "#E4E7E7" else "#1B1E1F")
        val ink2Color = Color.parseColor(if (isDark) "#A3ABAA" else "#59615D")
        val limeColor = Color.parseColor(if (isDark) "#A3E635" else "#4D8F06")
        val onLimeColor = Color.parseColor("#141616")
        val redColor = Color.parseColor(if (isDark) "#D93036" else "#C0272D")
        val onRedColor = Color.parseColor("#FFFFFF")

        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER_HORIZONTAL
            setBackgroundColor(bgColor)
            setPadding(dp(24), dp(48), dp(24), dp(48))
            // The screen reader still hears what this screen is.
            contentDescription = if (hasVideo) TelecomLabels.incomingVideoCall else TelecomLabels.incomingCall
        }

        val labelView = TextView(this).apply {
            text = TelecomLabels.incomingVideoCall
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 14f)
            setTextColor(ink2Color)
            gravity = Gravity.CENTER
            visibility = if (hasVideo) View.VISIBLE else View.GONE
        }

        val callerNameView = TextView(this).apply {
            text = callerName
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 32f)
            setTextColor(inkColor)
            gravity = Gravity.CENTER
            setPadding(0, dp(12), 0, dp(8))
        }
        nameView = callerNameView

        val callerHandleView = TextView(this).apply {
            text = handle
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 16f)
            fontFeatureSettings = "tnum"
            setTextColor(ink2Color)
            gravity = Gravity.CENTER
        }
        handleView = callerHandleView
        updateHandleVisibility(handle, callerName)

        val buttonRow = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER
        }

        val declineControl = buildRoundCallControl(
            label = TelecomLabels.decline,
            fillColor = redColor,
            glyphColor = onRedColor,
            labelColor = ink2Color,
            rotateGlyphDegrees = 135f,
        ) {
            performAction(CallActionReceiver.ACTION_DECLINE)
            finish()
        }

        val answerControl = buildRoundCallControl(
            label = TelecomLabels.answer,
            fillColor = limeColor,
            glyphColor = onLimeColor,
            labelColor = ink2Color,
            rotateGlyphDegrees = 0f,
        ) {
            answerNow()
        }

        val declineParams = LinearLayout.LayoutParams(
            LinearLayout.LayoutParams.WRAP_CONTENT,
            LinearLayout.LayoutParams.WRAP_CONTENT,
        ).apply { marginEnd = dp(48) }

        buttonRow.addView(declineControl, declineParams)
        buttonRow.addView(answerControl)

        fun spacer(weight: Float) = View(this).apply {
            layoutParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, weight)
        }
        root.addView(spacer(1f))
        root.addView(labelView)
        root.addView(callerNameView)
        root.addView(callerHandleView)
        root.addView(spacer(2f))
        root.addView(buttonRow)
        setContentView(root)
    }

    private fun updateHandleVisibility(handle: String, callerName: String) {
        val view = handleView ?: return
        view.text = handle
        view.visibility = if (handle.isNotBlank() && handle != callerName) {
            View.VISIBLE
        } else {
            View.INVISIBLE
        }
    }

    private fun buildRoundCallControl(
        label: String,
        fillColor: Int,
        glyphColor: Int,
        labelColor: Int,
        rotateGlyphDegrees: Float,
        onClick: () -> Unit,
    ): View {
        val column = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER_HORIZONTAL
            contentDescription = label
            isClickable = true
            isFocusable = true
            setOnClickListener { onClick() }
        }

        val circleSize = dp(72)
        val circle = FrameLayout(this).apply {
            background = GradientDrawable().apply {
                shape = GradientDrawable.OVAL
                setColor(fillColor)
            }
        }
        val icon = ImageView(this).apply {
            setImageResource(android.R.drawable.sym_action_call)
            setColorFilter(glyphColor)
            rotation = rotateGlyphDegrees
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
        }
        val iconSize = dp(28)
        val iconParams = FrameLayout.LayoutParams(iconSize, iconSize, Gravity.CENTER)
        circle.addView(icon, iconParams)

        val caption = TextView(this).apply {
            text = label
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 12f)
            setTextColor(labelColor)
            gravity = Gravity.CENTER
            setPadding(0, dp(8), 0, 0)
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
        }

        column.addView(circle, LinearLayout.LayoutParams(circleSize, circleSize))
        column.addView(
            caption,
            LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ),
        )
        return column
    }

    private fun dp(value: Int): Int {
        return TypedValue.applyDimension(
            TypedValue.COMPLEX_UNIT_DIP,
            value.toFloat(),
            resources.displayMetrics,
        ).toInt()
    }

    /**
     * Answers while this screen is visible, so the call's foreground service may add the
     * microphone, then opens the app's call screen. The notification's Answer comes here too.
     */
    private fun answerNow() {
        CallDiagnostics.record("incoming_screen_answer")
        // Ensure CallForegroundService adds FOREGROUND_SERVICE_TYPE_MICROPHONE while this
        // showWhenLocked activity is started and visible, before finishing or dismissing keyguard.
        CallForegroundService.onAppVisible()
        val keyguard = getSystemService(Context.KEYGUARD_SERVICE) as? KeyguardManager
        // Set before the answer: the answered call closes this screen at once otherwise, and the
        // keyguard is not dismissed.
        waitingForKeyguardDismiss = keyguard?.isKeyguardLocked == true
        performAction(CallActionReceiver.ACTION_ANSWER)
        if (callId?.let { TelecomRuntime.getCoordinator(applicationContext).getCall(it) } == null) {
            // The caller hung up in the same moment: no unlock prompt for a call that is over
            finishAfterKeyguard()
            return
        }
        if (keyguard != null && waitingForKeyguardDismiss) {
            keyguard.requestDismissKeyguard(
                this@IncomingCallActivity,
                object : KeyguardManager.KeyguardDismissCallback() {
                    override fun onDismissSucceeded() = openMainAndFinish()
                    override fun onDismissCancelled() = finishAfterKeyguard()
                    override fun onDismissError() = openMainAndFinish()
                },
            )
            return
        }
        openMainAndFinish()
    }

    private fun openMainAndFinish() {
        waitingForKeyguardDismiss = false
        packageManager.getLaunchIntentForPackage(packageName)?.let { launchIntent ->
            launchIntent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
            startActivity(launchIntent)
        }
        if (!isFinishing && !isDestroyed) {
            finish()
        }
    }

    private fun finishAfterKeyguard() {
        waitingForKeyguardDismiss = false
        if (!isFinishing && !isDestroyed) {
            finish()
        }
    }

    private fun performAction(action: String) {
        val activeCallId = callId ?: return
        CallActionReceiver.perform(TelecomRuntime.getCoordinator(applicationContext), action, activeCallId)
    }

    companion object {
        const val EXTRA_CALL_ID = "org.neopbx.telecom.EXTRA_CALL_ID"
        const val EXTRA_CALLER_NAME = "org.neopbx.telecom.EXTRA_CALLER_NAME"
        const val EXTRA_HANDLE = "org.neopbx.telecom.EXTRA_HANDLE"
        const val EXTRA_HAS_VIDEO = "org.neopbx.telecom.EXTRA_HAS_VIDEO"
        const val EXTRA_ANSWER = "org.neopbx.telecom.EXTRA_ANSWER"
    }
}
