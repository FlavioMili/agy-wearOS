package dev.agywatch.wear

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.wear.tiles.TileService
import com.google.android.gms.wearable.DataEvent
import com.google.android.gms.wearable.DataEventBuffer
import com.google.android.gms.wearable.DataMapItem
import com.google.android.gms.wearable.WearableListenerService
import dev.agywatch.shared.AgentState
import dev.agywatch.shared.AgyJson
import dev.agywatch.shared.PendingApproval
import dev.agywatch.shared.WearDataPaths
import dev.agywatch.wear.tile.AgyTileService

/**
 * Receives `/agent_state` updates from the paired phone:
 * - Silently updates [AgyTileService] when the user is active at their desk (`ACTIVITY` -> zero buzzes).
 * - Triggers urgent haptics + triage notification when a `BLOCKED` approval card arrives.
 * - Triggers a lightweight "Task finished" notification when `TASK_FINISHED` arrives.
 */
class WearStateListenerService : WearableListenerService() {

    override fun onDataChanged(dataEvents: DataEventBuffer) {
        var latestState: AgentState? = null

        dataEvents.use { events ->
            for (event in events) {
                if (event.type == DataEvent.TYPE_CHANGED &&
                    event.dataItem.uri.path == WearDataPaths.AGENT_STATE_PATH
                ) {
                    val json = DataMapItem.fromDataItem(event.dataItem)
                        .dataMap
                        .getString(WearDataPaths.KEY_STATE_JSON)
                    if (!json.isNullOrBlank()) {
                        runCatching {
                            latestState = AgyJson.decodeFromString<AgentState>(json)
                        }.onFailure { err ->
                            Log.e(TAG, "Malformed AgentState JSON on /agent_state", err)
                        }
                    }
                }
            }
        }

        val state = latestState ?: return
        val isNewBlocked = WearStateRepository.updateStateAndCheckNewBlock(applicationContext, state)

        // Always refresh the Wear OS Tile (`X running · Y blocked`).
        TileService.getUpdater(applicationContext).requestUpdate(AgyTileService::class.java)

        if (isNewBlocked) {
            WearHaptics.vibrateBlockedAlert(applicationContext)
            state.pendingApprovals.lastOrNull()?.let { approval ->
                postBlockedTriageNotification(approval)
            }
        } else if (state.lastEvent == "TASK_FINISHED" && !state.lastNotification.isNullOrBlank()) {
            WearHaptics.vibrateTaskFinished(applicationContext)
            postTaskFinishedNotification(state.lastNotification!!)
        } else if (state.blockedCount == 0) {
            dismissBlockedNotification()
        }
    }

    private fun postBlockedTriageNotification(approval: PendingApproval) {
        val mgr = getSystemService(NotificationManager::class.java) ?: return
        ensureChannels(mgr)

        val launchIntent = Intent(this, WearMainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP
            putExtra(WearMainActivity.EXTRA_REQUEST_ID, approval.requestId)
        }
        val pendingIntent = PendingIntent.getActivity(
            this,
            approval.requestId.hashCode(),
            launchIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )

        val allowIntent = Intent(this, WearDecisionReceiver::class.java).apply {
            action = "dev.agywatch.wear.ALLOW_${approval.requestId}"
            putExtra(WearDecisionReceiver.EXTRA_REQUEST_ID, approval.requestId)
            putExtra(WearDecisionReceiver.EXTRA_CONVERSATION_ID, approval.conversationId)
            putExtra(WearDecisionReceiver.EXTRA_DECISION, "allow")
        }
        val denyIntent = Intent(this, WearDecisionReceiver::class.java).apply {
            action = "dev.agywatch.wear.DENY_${approval.requestId}"
            putExtra(WearDecisionReceiver.EXTRA_REQUEST_ID, approval.requestId)
            putExtra(WearDecisionReceiver.EXTRA_CONVERSATION_ID, approval.conversationId)
            putExtra(WearDecisionReceiver.EXTRA_DECISION, "deny")
        }

        val allowPending = PendingIntent.getBroadcast(
            this,
            (approval.requestId + "_allow").hashCode(),
            allowIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val denyPending = PendingIntent.getBroadcast(
            this,
            (approval.requestId + "_deny").hashCode(),
            denyIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )

        val notification = NotificationCompat.Builder(this, CHANNEL_TRIAGE)
            .setSmallIcon(android.R.drawable.ic_dialog_alert)
            .setContentTitle("${approval.workspaceName} · ${approval.toolName}")
            .setContentText(approval.summary)
            .setStyle(NotificationCompat.BigTextStyle().bigText(approval.summary))
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setAutoCancel(true)
            .setContentIntent(pendingIntent)
            .setFullScreenIntent(pendingIntent, true)
            .addAction(android.R.drawable.ic_menu_send, "Allow", allowPending)
            .addAction(android.R.drawable.ic_menu_close_clear_cancel, "Deny", denyPending)
            .build()

        mgr.notify(NOTIF_ID_TRIAGE, notification)
    }

    private fun postTaskFinishedNotification(message: String) {
        val mgr = getSystemService(NotificationManager::class.java) ?: return
        ensureChannels(mgr)

        val launchIntent = Intent(this, WearMainActivity::class.java)
        val pendingIntent = PendingIntent.getActivity(
            this,
            0,
            launchIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )

        val notification = NotificationCompat.Builder(this, CHANNEL_INFO)
            .setSmallIcon(android.R.drawable.stat_notify_chat)
            .setContentTitle("Antigravity")
            .setContentText(message)
            .setPriority(NotificationCompat.PRIORITY_DEFAULT)
            .setAutoCancel(true)
            .setContentIntent(pendingIntent)
            .build()

        mgr.notify(NOTIF_ID_FINISHED, notification)
    }

    private fun dismissBlockedNotification() {
        getSystemService(NotificationManager::class.java)?.cancel(NOTIF_ID_TRIAGE)
    }

    private fun ensureChannels(mgr: NotificationManager) {
        mgr.createNotificationChannel(
            NotificationChannel(
                CHANNEL_TRIAGE,
                "Blocked Tool Approvals",
                NotificationManager.IMPORTANCE_HIGH,
            ).apply {
                description = "Alerts when an Antigravity tool call requires watch approval"
            },
        )
        mgr.createNotificationChannel(
            NotificationChannel(
                CHANNEL_INFO,
                "Session Completion",
                NotificationManager.IMPORTANCE_DEFAULT,
            ).apply {
                description = "Lightweight notification when an Antigravity task finishes while away"
            },
        )
    }

    companion object {
        private const val TAG = "WearStateListener"
        private const val CHANNEL_TRIAGE = "agy_watch_triage"
        private const val CHANNEL_INFO = "agy_watch_info"
        const val NOTIF_ID_TRIAGE = 9001
        private const val NOTIF_ID_FINISHED = 9002
    }
}
