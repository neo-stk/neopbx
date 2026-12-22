package org.neopbx.telecom

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

/**
 * Receives the Decline and Hang up actions of the call notifications, and carries out the
 * incoming call screen's Answer and Decline ([perform]).
 */
class CallActionReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        val callId = intent.getStringExtra(EXTRA_CALL_ID) ?: return
        val action = intent.action ?: return
        CallDiagnostics.record("call_action", "action=${action.substringAfterLast('_').lowercase()}")
        perform(TelecomRuntime.getCoordinator(context.applicationContext), action, callId)
    }

    companion object {
        const val ACTION_ANSWER = "org.neopbx.telecom.ACTION_ANSWER"
        const val ACTION_DECLINE = "org.neopbx.telecom.ACTION_DECLINE"
        const val ACTION_HANGUP = "org.neopbx.telecom.ACTION_HANGUP"
        const val EXTRA_CALL_ID = "org.neopbx.telecom.EXTRA_CALL_ID"

        /**
         * Carries out an action. The incoming call screen calls this itself instead of sending a
         * broadcast, which Android delivers when it sees fit: a tap on Answer answers at once.
         */
        internal fun perform(coordinator: TelecomCoordinator, action: String, callId: String) {
            val connection = ConnectionRegistry.get(callId)
            when (action) {
                ACTION_ANSWER -> connection?.onAnswer() ?: coordinator.onSystemAnswer(callId)
                ACTION_DECLINE -> connection?.onReject() ?: coordinator.onSystemDecline(callId)
                ACTION_HANGUP -> connection?.onDisconnect()
                    ?: coordinator.onSystemDisconnect(callId, WireEndReason.LOCAL_ENDED)
            }
        }
    }
}
