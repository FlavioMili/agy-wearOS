package dev.agywatch.wear

import android.app.NotificationManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import dev.agywatch.shared.ApprovalDecision
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch

/**
 * Handles direct `Allow` / `Deny` taps from the Pixel Watch notification action buttons
 * without even needing to open the Wear app.
 */
class WearDecisionReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        val requestId = intent.getStringExtra(EXTRA_REQUEST_ID) ?: return
        val conversationId = intent.getStringExtra(EXTRA_CONVERSATION_ID)
        val decision = intent.getStringExtra(EXTRA_DECISION) ?: return

        val allowed = decision == "allow"
        WearHaptics.vibrateDecisionTap(context, allowed = allowed)
        context.getSystemService(NotificationManager::class.java)?.cancel(WearStateListenerService.NOTIF_ID_TRIAGE)

        val pendingResult = goAsync()
        CoroutineScope(Dispatchers.IO).launch {
            try {
                WearStateRepository.sendDecision(
                    context.applicationContext,
                    ApprovalDecision(
                        requestId = requestId,
                        conversationId = conversationId,
                        decision = decision,
                        reason = if (allowed) null else "Denied from Pixel Watch notification",
                    ),
                )
            } finally {
                pendingResult.finish()
            }
        }
    }

    companion object {
        const val EXTRA_REQUEST_ID = "extra_request_id"
        const val EXTRA_CONVERSATION_ID = "extra_conversation_id"
        const val EXTRA_DECISION = "extra_decision"
    }
}
