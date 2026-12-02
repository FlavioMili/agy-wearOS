package dev.agywatch.mobile

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import android.os.IBinder
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import dev.agywatch.shared.AgyJson
import dev.agywatch.shared.ApprovalDecision
import dev.agywatch.shared.PromptRequest
import dev.agywatch.shared.WsEnvelope
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.encodeToString
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.util.concurrent.TimeUnit
import kotlin.math.min

/**
 * Persistent Foreground Service maintaining an authenticated OkHttp WebSocket connection
 * to `agy-watch serve` with automatic exponential backoff reconnect.
 */
class DaemonRelayService : Service() {

    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    private val okHttpClient: OkHttpClient by lazy {
        OkHttpClient.Builder()
            .pingInterval(15, TimeUnit.SECONDS)
            .connectTimeout(10, TimeUnit.SECONDS)
            .readTimeout(0, TimeUnit.MILLISECONDS)
            .build()
    }

    @Volatile
    private var activeSocket: WebSocket? = null

    @Volatile
    private var connectedUrl: String? = null

    @Volatile
    private var connectedToken: String? = null

    @Volatile
    private var shouldStayConnected: Boolean = false

    private var reconnectJob: Job? = null
    private var backoffAttempt: Int = 0
    private var connectivityManager: ConnectivityManager? = null

    private val networkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            if (shouldStayConnected && activeSocket == null) {
                backoffAttempt = 0
                scheduleConnect(immediate = true)
            }
        }
    }

    override fun onCreate() {
        super.onCreate()
        ensureNotificationChannel()
        connectivityManager = getSystemService(ConnectivityManager::class.java)
        runCatching {
            connectivityManager?.registerDefaultNetworkCallback(networkCallback)
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                shouldStayConnected = false
                reconnectJob?.cancel()
                activeSocket?.close(1000, "User stopped companion relay")
                activeSocket = null
                PairingStore.updateConnection(RelayConnectionState.DISCONNECTED, "Relay stopped")
                stopForeground(STOP_FOREGROUND_REMOVE)
                stopSelf()
                return START_NOT_STICKY
            }

            ACTION_SEND_DECISION -> {
                val rawDecision = intent.getStringExtra(EXTRA_DECISION_JSON)
                if (!rawDecision.isNullOrBlank()) {
                    sendDecisionOverSocket(rawDecision)
                }
            }

            ACTION_SET_MODE -> {
                val always = intent.getBooleanExtra(EXTRA_WATCH_ALWAYS, false)
                sendModeOverSocket(always)
            }

            ACTION_SEND_PROMPT -> {
                val rawPrompt = intent.getStringExtra(EXTRA_PROMPT_JSON)
                if (!rawPrompt.isNullOrBlank()) {
                    sendPromptOverSocket(rawPrompt)
                }
            }

            else -> {
                startForegroundWithStatus("Connecting to agy-watch daemon…")
                shouldStayConnected = true
                val pairing = PairingStore.loadPairing(applicationContext)
                if (activeSocket != null && pairing != null && pairing.url == connectedUrl && pairing.token == connectedToken) {
                    return START_STICKY
                }
                backoffAttempt = 0
                scheduleConnect(immediate = true)
            }
        }
        return START_STICKY
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        shouldStayConnected = false
        reconnectJob?.cancel()
        runCatching { connectivityManager?.unregisterNetworkCallback(networkCallback) }
        activeSocket?.close(1000, "Service destroyed")
        activeSocket = null
        okHttpClient.dispatcher.executorService.shutdown()
        serviceScope.cancel()
        super.onDestroy()
    }

    private fun scheduleConnect(immediate: Boolean) {
        reconnectJob?.cancel()
        reconnectJob = serviceScope.launch {
            val pairing = PairingStore.loadPairing(applicationContext)
            if (pairing == null) {
                PairingStore.updateConnection(RelayConnectionState.UNPAIRED, "Scan QR code from `agy-watch pair`")
                updateForegroundNotification("Unpaired — open app to scan QR")
                return@launch
            }

            if (!immediate) {
                val delayMs = min(30_000L, 1_000L shl min(backoffAttempt, 5))
                PairingStore.updateConnection(
                    RelayConnectionState.RECONNECTING,
                    "Reconnecting in ${delayMs / 1000}s…",
                )
                updateForegroundNotification("Reconnecting to ${pairing.url}…")
                delay(delayMs)
            } else {
                PairingStore.updateConnection(RelayConnectionState.CONNECTING, "Connecting to ${pairing.url}…")
            }

            openWebSocket(pairing.url, pairing.token)
        }
    }

    private fun openWebSocket(url: String, token: String) {
        val previous = activeSocket
        activeSocket = null
        previous?.cancel()
        connectedUrl = url
        connectedToken = token
        val request = try {
            Request.Builder()
                .url(url)
                .header("Authorization", "Bearer $token")
                .build()
        } catch (e: IllegalArgumentException) {
            PairingStore.updateConnection(RelayConnectionState.DISCONNECTED, "Invalid URL: ${e.message}")
            return
        }

        activeSocket = okHttpClient.newWebSocket(
            request,
            object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    backoffAttempt = 0
                    PairingStore.updateConnection(RelayConnectionState.CONNECTED, "Connected · $url")
                    updateForegroundNotification("Connected to workstation")
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    handleDaemonMessage(text)
                }

                override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                    webSocket.close(code, reason)
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    if (activeSocket !== webSocket) {
                        return
                    }
                    activeSocket = null
                    if (shouldStayConnected) {
                        backoffAttempt++
                        scheduleConnect(immediate = false)
                    }
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    if (activeSocket !== webSocket) {
                        return
                    }
                    Log.w(TAG, "WebSocket failure (http=${response?.code}): ${t.message}")
                    activeSocket = null
                    if (response?.code == 401) {
                        shouldStayConnected = false
                        PairingStore.updateConnection(
                            RelayConnectionState.DISCONNECTED,
                            "Authentication rejected (401) — re-pair with `agy-watch pair`",
                        )
                        updateForegroundNotification("Token rejected — re-scan QR")
                        return
                    }
                    if (shouldStayConnected) {
                        backoffAttempt++
                        scheduleConnect(immediate = false)
                    }
                }
            },
        )
    }

    private fun handleDaemonMessage(rawText: String) {
        serviceScope.launch {
            runCatching {
                val env = AgyJson.decodeFromString<WsEnvelope>(rawText)
                if (env.type == "agent_state" && env.state != null) {
                    val state = env.state!!
                    PairingStore.updateAgentState(state)
                    updateForegroundNotification(
                        "${state.runningCount} running · ${state.blockedCount} blocked",
                    )
                    MobileWearBridgeService.syncStateToWatch(applicationContext, state)
                }
            }.onFailure { err ->
                Log.w(TAG, "Failed parsing daemon WebSocket message", err)
            }
        }
    }

    private fun sendDecisionOverSocket(rawDecisionJson: String) {
        serviceScope.launch {
            runCatching {
                val decision = AgyJson.decodeFromString<ApprovalDecision>(rawDecisionJson)
                // Always clear local/demo approval immediately so neither phone nor watch stays stuck.
                val updated = PairingStore.resolveLocalApproval(decision.requestId)
                if (decision.requestId.startsWith("demo_")) {
                    MobileWearBridgeService.syncStateToWatch(applicationContext, updated)
                    return@launch
                }
                val envelope = WsEnvelope(type = "decision", decision = decision)
                val payload = AgyJson.encodeToString(envelope)
                val sent = activeSocket?.send(payload) ?: false
                if (!sent) {
                    Log.w(TAG, "WebSocket disconnected while sending watch decision ${decision.requestId}")
                }
            }.onFailure { err ->
                Log.e(TAG, "Failed encoding decision for daemon WebSocket", err)
            }
        }
    }

    private fun sendModeOverSocket(watchAlways: Boolean) {
        serviceScope.launch {
            runCatching {
                val envelope = WsEnvelope(type = "set_mode", watchAlways = watchAlways)
                val payload = AgyJson.encodeToString(envelope)
                activeSocket?.send(payload)
            }.onFailure { err ->
                Log.e(TAG, "Failed sending set_mode over WebSocket", err)
            }
        }
    }

    private fun sendPromptOverSocket(rawPromptJson: String) {
        serviceScope.launch {
            runCatching {
                val prompt = AgyJson.decodeFromString<PromptRequest>(rawPromptJson)
                val envelope = WsEnvelope(type = "prompt", prompt = prompt)
                val payload = AgyJson.encodeToString(envelope)
                activeSocket?.send(payload)
            }.onFailure { err ->
                Log.e(TAG, "Failed sending watch prompt over WebSocket", err)
            }
        }
    }

    private fun startForegroundWithStatus(status: String) {
        val notification = buildNotification(status)
        val serviceType = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
        } else {
            0
        }
        ServiceCompat.startForeground(this, NOTIFICATION_ID, notification, serviceType)
    }

    private fun updateForegroundNotification(status: String) {
        val mgr = getSystemService(NotificationManager::class.java) ?: return
        mgr.notify(NOTIFICATION_ID, buildNotification(status))
    }

    private fun buildNotification(statusText: String): Notification {
        val openIntent = Intent(this, MainActivity::class.java)
        val pendingOpen = PendingIntent.getActivity(
            this,
            0,
            openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(android.R.drawable.stat_notify_sync)
            .setContentTitle("agy-watch Relay")
            .setContentText(statusText)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(pendingOpen)
            .build()
    }

    private fun ensureNotificationChannel() {
        val mgr = getSystemService(NotificationManager::class.java) ?: return
        val channel = NotificationChannel(
            CHANNEL_ID,
            "agy-watch Workstation Relay",
            NotificationManager.IMPORTANCE_LOW,
        ).apply {
            description = "Maintains WebSocket connection to your Antigravity workstation"
        }
        mgr.createNotificationChannel(channel)
    }

    companion object {
        private const val TAG = "DaemonRelayService"
        private const val CHANNEL_ID = "agy_watch_relay_channel"
        private const val NOTIFICATION_ID = 8765

        const val ACTION_START = "dev.agywatch.mobile.ACTION_START"
        const val ACTION_STOP = "dev.agywatch.mobile.ACTION_STOP"
        const val ACTION_SEND_DECISION = "dev.agywatch.mobile.ACTION_SEND_DECISION"
        const val ACTION_SET_MODE = "dev.agywatch.mobile.ACTION_SET_MODE"
        const val ACTION_SEND_PROMPT = "dev.agywatch.mobile.ACTION_SEND_PROMPT"
        private const val EXTRA_DECISION_JSON = "extra_decision_json"
        private const val EXTRA_WATCH_ALWAYS = "extra_watch_always"
        private const val EXTRA_PROMPT_JSON = "extra_prompt_json"

        fun forwardPrompt(context: Context, prompt: PromptRequest) {
            val intent = Intent(context, DaemonRelayService::class.java).apply {
                action = ACTION_SEND_PROMPT
                putExtra(EXTRA_PROMPT_JSON, AgyJson.encodeToString(prompt))
            }
            ContextCompat.startForegroundService(context, intent)
        }

        fun setWatchAlwaysMode(context: Context, enabled: Boolean) {
            val intent = Intent(context, DaemonRelayService::class.java).apply {
                action = ACTION_SET_MODE
                putExtra(EXTRA_WATCH_ALWAYS, enabled)
            }
            ContextCompat.startForegroundService(context, intent)
        }

        fun start(context: Context) {
            val intent = Intent(context, DaemonRelayService::class.java).apply {
                action = ACTION_START
            }
            ContextCompat.startForegroundService(context, intent)
        }

        fun stop(context: Context) {
            val intent = Intent(context, DaemonRelayService::class.java).apply {
                action = ACTION_STOP
            }
            context.startService(intent)
        }

        fun forwardDecision(context: Context, decision: ApprovalDecision) {
            val intent = Intent(context, DaemonRelayService::class.java).apply {
                action = ACTION_SEND_DECISION
                putExtra(EXTRA_DECISION_JSON, AgyJson.encodeToString(decision))
            }
            ContextCompat.startForegroundService(context, intent)
        }
    }
}
