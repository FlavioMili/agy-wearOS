package dev.agywatch.mobile

import android.content.Context
import android.util.Log
import com.google.android.gms.wearable.MessageEvent
import com.google.android.gms.wearable.PutDataMapRequest
import com.google.android.gms.wearable.Wearable
import com.google.android.gms.wearable.WearableListenerService
import dev.agywatch.shared.AgentState
import dev.agywatch.shared.AgyJson
import dev.agywatch.shared.ApprovalDecision
import dev.agywatch.shared.PromptRequest
import dev.agywatch.shared.WearDataPaths
import kotlinx.coroutines.tasks.await
import kotlinx.serialization.encodeToString

/**
 * Bridges state updates from the phone relay to the watch via `DataClient` (`/agent_state`)
 * and receives `Allow`/`Deny` taps from the watch via `MessageClient` (`/decision`).
 */
class MobileWearBridgeService : WearableListenerService() {

    override fun onMessageReceived(messageEvent: MessageEvent) {
        val rawJson = messageEvent.data.toString(Charsets.UTF_8)
        when (messageEvent.path) {
            WearDataPaths.DECISION_PATH -> {
                runCatching {
                    val decision = AgyJson.decodeFromString<ApprovalDecision>(rawJson)
                    DaemonRelayService.forwardDecision(applicationContext, decision)
                }.onFailure { err ->
                    Log.e(TAG, "Failed decoding watch /decision message: $rawJson", err)
                }
            }

            WearDataPaths.PROMPT_PATH -> {
                runCatching {
                    val prompt = AgyJson.decodeFromString<PromptRequest>(rawJson)
                    DaemonRelayService.forwardPrompt(applicationContext, prompt)
                }.onFailure { err ->
                    Log.e(TAG, "Failed decoding watch /prompt message: $rawJson", err)
                }
            }

            else -> super.onMessageReceived(messageEvent)
        }
    }

    companion object {
        private const val TAG = "MobileWearBridge"

        /**
         * Syncs a compact watch-friendly projection of [AgentState] into the Wear OS Data Layer
         * at `/agent_state` (`setUrgent()`) so Bluetooth DataItems always stay well below 100 KB
         * while the phone keeps complete, uncut messages.
         */
        suspend fun syncStateToWatch(context: Context, state: AgentState) {
            runCatching {
                val watchState = state.copy(
                    sessions = state.sessions.take(5).map { s ->
                        s.copy(
                            recentMessages = s.recentMessages.takeLast(6).map { m ->
                                if (m.text.length > 500) {
                                    m.copy(text = m.text.take(499) + "…")
                                } else {
                                    m
                                }
                            },
                        )
                    },
                )
                val encoded = AgyJson.encodeToString(watchState)
                val putDataMapReq = PutDataMapRequest.create(WearDataPaths.AGENT_STATE_PATH).apply {
                    dataMap.putString(WearDataPaths.KEY_STATE_JSON, encoded)
                    // Monotonic timestamp guarantees DataClient delivers identical-count state transitions.
                    dataMap.putLong(WearDataPaths.KEY_UPDATED_AT, System.currentTimeMillis())
                }
                val putReq = putDataMapReq.asPutDataRequest().setUrgent()
                Wearable.getDataClient(context).putDataItem(putReq).await()
            }.onFailure { err ->
                Log.w(TAG, "Unable to sync /agent_state to watch", err)
            }
        }
    }
}
