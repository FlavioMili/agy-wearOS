package dev.agywatch.mobile

import android.content.Context
import dev.agywatch.shared.AgentState
import dev.agywatch.shared.PairingPayload
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

enum class RelayConnectionState {
    UNPAIRED,
    CONNECTING,
    CONNECTED,
    RECONNECTING,
    DISCONNECTED,
}

/**
 * Stores pairing credentials and exposes live WebSocket relay state to the companion UI.
 */
object PairingStore {
    private const val PREFS_NAME = "agy_watch_pairing"
    private const val KEY_URL = "ws_url"
    private const val KEY_TOKEN = "bearer_token"

    private val _connectionState = MutableStateFlow(RelayConnectionState.DISCONNECTED)
    val connectionState: StateFlow<RelayConnectionState> = _connectionState.asStateFlow()

    private val _latestAgentState = MutableStateFlow(AgentState())
    val latestAgentState: StateFlow<AgentState> = _latestAgentState.asStateFlow()

    private val _statusDetail = MutableStateFlow("Not connected")
    val statusDetail: StateFlow<String> = _statusDetail.asStateFlow()

    fun loadPairing(context: Context): PairingPayload? {
        val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        val url = prefs.getString(KEY_URL, null)?.trim().orEmpty()
        val token = prefs.getString(KEY_TOKEN, null)?.trim().orEmpty()
        if (url.isEmpty() || token.isEmpty()) {
            return null
        }
        return PairingPayload(url = url, token = token)
    }

    fun savePairing(context: Context, payload: PairingPayload) {
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            .edit()
            .putString(KEY_URL, payload.url.trim())
            .putString(KEY_TOKEN, payload.token.trim())
            .apply()
    }

    fun clearPairing(context: Context) {
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            .edit()
            .clear()
            .apply()
        updateConnection(RelayConnectionState.UNPAIRED, "Unpaired")
    }

    fun updateConnection(state: RelayConnectionState, detail: String) {
        _connectionState.value = state
        _statusDetail.value = detail
    }

    fun updateAgentState(state: AgentState) {
        _latestAgentState.value = state
    }

    /**
     * Immediately removes a resolved approval (especially local `demo_` test pings) from phone state
     * and returns the updated [AgentState] so it can be synced back to the watch.
     */
    fun resolveLocalApproval(requestId: String): AgentState {
        val current = _latestAgentState.value
        val remainingApprovals = current.pendingApprovals.filterNot { it.requestId == requestId }
        val updatedSessions = current.sessions.mapNotNull { session ->
            if (requestId.startsWith("demo_") && session.conversationId == "demo-session") {
                null
            } else if (session.pendingApproval?.requestId == requestId) {
                session.copy(
                    status = dev.agywatch.shared.SessionStatus.RUNNING,
                    pendingApproval = null,
                )
            } else {
                session
            }
        }
        val next = current.copy(
            blockedCount = remainingApprovals.size,
            sessions = updatedSessions,
            pendingApprovals = remainingApprovals,
            lastEvent = "RESOLVED",
            updatedAtUnixMs = System.currentTimeMillis(),
        )
        _latestAgentState.value = next
        return next
    }
}
