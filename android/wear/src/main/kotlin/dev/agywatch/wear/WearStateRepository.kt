package dev.agywatch.wear

import android.content.Context
import android.util.Log
import com.google.android.gms.wearable.DataMapItem
import com.google.android.gms.wearable.Wearable
import dev.agywatch.shared.AgentState
import dev.agywatch.shared.AgyJson
import dev.agywatch.shared.ApprovalDecision
import dev.agywatch.shared.PromptRequest
import dev.agywatch.shared.WearDataPaths
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.tasks.await
import kotlinx.serialization.encodeToString

/**
 * Watch-side state store backed by SharedPreferences so both Compose screens and `AgyTileService`
 * can read the latest [AgentState] immediately without blocking.
 */
object WearStateRepository {
    private const val TAG = "WearStateRepo"
    private const val PREFS_NAME = "agy_watch_wear_cache"
    private const val KEY_CACHED_STATE = "cached_state_json"
    private const val KEY_LAST_ALERTED_REQ = "last_alerted_request_id"

    private val _agentState = MutableStateFlow(AgentState())
    val agentState: StateFlow<AgentState> = _agentState.asStateFlow()

    @Volatile
    private var initialized = false

    fun ensureLoaded(context: Context): AgentState {
        if (!initialized) {
            val cached = readCachedState(context)
            _agentState.value = cached
            initialized = true
        }
        return _agentState.value
    }

    fun readCachedState(context: Context): AgentState {
        val raw = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            .getString(KEY_CACHED_STATE, null)
            ?: return AgentState()
        return runCatching { AgyJson.decodeFromString<AgentState>(raw) }
            .getOrDefault(AgentState())
    }

    /**
     * Persists a newly received [AgentState] and returns `true` if it contains a brand-new
     * `BLOCKED` approval request that has not triggered wrist haptics yet.
     */
    fun updateStateAndCheckNewBlock(context: Context, state: AgentState): Boolean {
        initialized = true
        _agentState.value = state

        val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        val lastAlerted = prefs.getString(KEY_LAST_ALERTED_REQ, null)
        val newestBlockedId = state.pendingApprovals.lastOrNull()?.requestId

        val isNewBlockedRequest = state.lastEvent == "BLOCKED" &&
            !newestBlockedId.isNullOrBlank() &&
            newestBlockedId != lastAlerted

        prefs.edit().apply {
            putString(KEY_CACHED_STATE, AgyJson.encodeToString(state))
            if (isNewBlockedRequest) {
                putString(KEY_LAST_ALERTED_REQ, newestBlockedId)
            }
        }.apply()

        return isNewBlockedRequest
    }

    /**
     * Refreshes state directly from the Wear `DataClient` `/agent_state` item on app launch.
     */
    suspend fun refreshFromDataLayer(context: Context) {
        runCatching {
            val buffer = Wearable.getDataClient(context).dataItems.await()
            buffer.use { items ->
                for (item in items) {
                    if (item.uri.path == WearDataPaths.AGENT_STATE_PATH) {
                        val raw = DataMapItem.fromDataItem(item)
                            .dataMap
                            .getString(WearDataPaths.KEY_STATE_JSON)
                        if (!raw.isNullOrBlank()) {
                            val decoded = AgyJson.decodeFromString<AgentState>(raw)
                            updateStateAndCheckNewBlock(context, decoded)
                        }
                    }
                }
            }
        }.onFailure { err ->
            Log.w(TAG, "Failed reading /agent_state from DataClient", err)
        }
    }

    /**
     * Sends an Allow/Deny [ApprovalDecision] to all connected phone nodes via `MessageClient` (`/decision`)
     * and optimistically removes the resolved request from local UI state for snappy feedback.
     */
    suspend fun sendDecision(context: Context, decision: ApprovalDecision): Boolean {
        val current = _agentState.value
        val remaining = current.pendingApprovals.filterNot { it.requestId == decision.requestId }
        _agentState.value = current.copy(
            blockedCount = remaining.size,
            pendingApprovals = remaining,
        )

        return runCatching {
            val payloadBytes = AgyJson.encodeToString(decision).toByteArray(Charsets.UTF_8)
            val nodes = Wearable.getNodeClient(context).connectedNodes.await()
            if (nodes.isEmpty()) {
                return false
            }
            val msgClient = Wearable.getMessageClient(context)
            for (node in nodes) {
                msgClient.sendMessage(node.id, WearDataPaths.DECISION_PATH, payloadBytes).await()
            }
            true
        }.getOrElse { err ->
            Log.e(TAG, "Failed sending /decision over MessageClient", err)
            false
        }
    }

    /**
     * Sends a voice or keyboard [PromptRequest] to the paired phone via `MessageClient` (`/prompt`).
     */
    suspend fun sendPrompt(context: Context, prompt: PromptRequest): Boolean {
        return runCatching {
            val payloadBytes = AgyJson.encodeToString(prompt).toByteArray(Charsets.UTF_8)
            val nodes = Wearable.getNodeClient(context).connectedNodes.await()
            if (nodes.isEmpty()) return false
            val msgClient = Wearable.getMessageClient(context)
            for (node in nodes) {
                msgClient.sendMessage(node.id, WearDataPaths.PROMPT_PATH, payloadBytes).await()
            }
            true
        }.getOrElse { err ->
            Log.e(TAG, "Failed sending /prompt over MessageClient", err)
            false
        }
    }
}
