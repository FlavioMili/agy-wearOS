package dev.agywatch.wear

import android.app.RemoteInput
import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.wear.compose.foundation.lazy.ScalingLazyColumn
import androidx.wear.compose.foundation.lazy.items
import androidx.wear.compose.foundation.lazy.rememberScalingLazyListState
import androidx.wear.compose.material.AppCard
import androidx.wear.compose.material.Button
import androidx.wear.compose.material.ButtonDefaults
import androidx.wear.compose.material.CardDefaults
import androidx.wear.compose.material.Chip
import androidx.wear.compose.material.ChipDefaults
import androidx.wear.compose.material.ListHeader
import androidx.wear.compose.material.MaterialTheme
import androidx.wear.compose.material.PositionIndicator
import androidx.wear.compose.material.Scaffold
import androidx.wear.compose.material.Text
import androidx.wear.compose.material.TimeText
import androidx.wear.compose.navigation.SwipeDismissableNavHost
import androidx.wear.compose.navigation.composable
import androidx.wear.compose.navigation.rememberSwipeDismissableNavController
import dev.agywatch.shared.AgentState
import dev.agywatch.shared.ApprovalDecision
import dev.agywatch.shared.ConversationMessage
import dev.agywatch.shared.PendingApproval
import dev.agywatch.shared.PromptRequest
import dev.agywatch.shared.SessionInfo
import dev.agywatch.shared.SessionStatus
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

class WearMainActivity : ComponentActivity() {

    private val requestedApprovalId = mutableStateOf<String?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        WearStateRepository.ensureLoaded(this)
        requestedApprovalId.value = intent?.getStringExtra(EXTRA_REQUEST_ID)

        setContent {
            MaterialTheme {
                WearCompanionApp(
                    deepLinkRequestId = requestedApprovalId.value,
                    onConsumeDeepLink = { requestedApprovalId.value = null },
                )
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        requestedApprovalId.value = intent.getStringExtra(EXTRA_REQUEST_ID)
    }

    companion object {
        const val EXTRA_REQUEST_ID = "extra_request_id"
    }
}

private val WatchBlack = Color(0xFF000000)
private val GoogleBlue = Color(0xFF8AB4F8)
private val GoogleGreen = Color(0xFF34A853)
private val GoogleGreenText = Color(0xFF81C995)
private val GoogleAmber = Color(0xFFFDD663)
private val GoogleRed = Color(0xFFEA4335)
private val WatchSurface = Color(0xFF1F242D)
private val WatchUserBubble = Color(0xFF173B66)
private val WatchBlockedSurface = Color(0xFF3A2408)
private val WatchMuted = Color(0xFF9AA0A6)

@Composable
private fun WearCompanionApp(
    deepLinkRequestId: String?,
    onConsumeDeepLink: () -> Unit,
) {
    val context = LocalContext.current
    val navController = rememberSwipeDismissableNavController()
    val state by WearStateRepository.agentState.collectAsStateWithLifecycle()

    LaunchedEffect(Unit) {
        WearStateRepository.refreshFromDataLayer(context)
    }

    LaunchedEffect(deepLinkRequestId, state.pendingApprovals) {
        val reqId = deepLinkRequestId ?: return@LaunchedEffect
        if (state.pendingApprovals.any { it.requestId == reqId }) {
            onConsumeDeepLink()
            navController.navigate("triage/$reqId")
        }
    }

    SwipeDismissableNavHost(
        navController = navController,
        startDestination = "inbox",
        modifier = Modifier.background(WatchBlack),
    ) {
        composable("inbox") {
            InboxScreen(
                state = state,
                onSelectSession = { session ->
                    val reqId = session.pendingApproval?.requestId
                        ?: state.pendingApprovals.firstOrNull { it.conversationId == session.conversationId }?.requestId
                    if (reqId != null) {
                        navController.navigate("triage/$reqId")
                    } else {
                        navController.navigate("chat/${session.conversationId}")
                    }
                },
                onSelectApproval = { approval ->
                    navController.navigate("triage/${approval.requestId}")
                },
            )
        }

        composable("chat/{conversationId}") { backStackEntry ->
            val convId = backStackEntry.arguments?.getString("conversationId").orEmpty()
            val session = state.sessions.firstOrNull { it.conversationId == convId }
            if (session == null) {
                LaunchedEffect(convId) { navController.popBackStack() }
            } else {
                WearConversationScreen(
                    session = session,
                    onReviewApproval = { reqId -> navController.navigate("triage/$reqId") },
                )
            }
        }

        composable("triage/{requestId}") { backStackEntry ->
            val requestId = backStackEntry.arguments?.getString("requestId").orEmpty()
            val approval = state.pendingApprovals.firstOrNull { it.requestId == requestId }
                ?: state.sessions.firstNotNullOfOrNull { s ->
                    s.pendingApproval?.takeIf { it.requestId == requestId }
                }

            if (approval == null) {
                LaunchedEffect(requestId) {
                    navController.popBackStack()
                }
            } else {
                TriageScreen(
                    approval = approval,
                    onResolved = { navController.popBackStack() },
                )
            }
        }
    }
}

/**
 * Builds a native Wear OS RemoteInput intent (Voice dictation + Wear OS Gboard keyboard).
 */
private fun buildWearPromptInputIntent(label: String): Intent {
    val remoteInput = RemoteInput.Builder("watch_prompt_text")
        .setLabel(label)
        .setAllowFreeFormInput(true)
        .build()
    return Intent("android.support.wearable.input.action.REMOTE_INPUT").apply {
        putExtra("android.support.wearable.input.extra.REMOTE_INPUTS", arrayOf(remoteInput))
    }
}

/**
 * Wear OS ScalingLazyColumn inbox listing active, blocked, and recent conversations with message previews.
 */
@Composable
private fun InboxScreen(
    state: AgentState,
    onSelectSession: (SessionInfo) -> Unit,
    onSelectApproval: (PendingApproval) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val listState = rememberScalingLazyListState()
    var sentToast by remember { mutableStateOf<String?>(null) }

    val voicePromptLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        val spoken = result.data
            ?.let { RemoteInput.getResultsFromIntent(it)?.getCharSequence("watch_prompt_text")?.toString() }
            ?.trim()
            .orEmpty()
        if (spoken.isNotEmpty()) {
            WearHaptics.vibrateDecisionTap(context, allowed = true)
            scope.launch {
                val ok = WearStateRepository.sendPrompt(
                    context,
                    PromptRequest(text = spoken),
                )
                sentToast = if (ok) "Sent to Antigravity" else "Phone unreachable"
                delay(2_500L)
                sentToast = null
            }
        }
    }

    Scaffold(
        timeText = { TimeText() },
        positionIndicator = { PositionIndicator(scalingLazyListState = listState) },
    ) {
        ScalingLazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .background(WatchBlack),
            state = listState,
            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 26.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            item {
                ListHeader {
                    Text(
                        text = sentToast ?: "${state.runningCount} running · ${state.blockedCount} blocked",
                        color = if (sentToast != null) GoogleBlue else if (state.blockedCount > 0) GoogleAmber else GoogleGreenText,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Medium,
                        textAlign = TextAlign.Center,
                    )
                }
            }

            item {
                Chip(
                    modifier = Modifier.fillMaxWidth(),
                    onClick = {
                        voicePromptLauncher.launch(buildWearPromptInputIntent("Ask Antigravity"))
                    },
                    colors = ChipDefaults.chipColors(backgroundColor = WatchUserBubble),
                    label = {
                        Text(
                            text = "Voice / Type Prompt",
                            color = GoogleBlue,
                            fontWeight = FontWeight.SemiBold,
                            fontSize = 12.sp,
                            maxLines = 1,
                        )
                    },
                )
            }

            if (state.sessions.isEmpty() && state.pendingApprovals.isEmpty()) {
                item {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(vertical = 10.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Image(
                            painter = painterResource(id = R.drawable.antigravity_logo),
                            contentDescription = "Antigravity",
                            modifier = Modifier.size(34.dp),
                        )
                        Text(
                            text = "No active Antigravity sessions",
                            color = WatchMuted,
                            fontSize = 12.sp,
                            textAlign = TextAlign.Center,
                        )
                    }
                }
            } else if (state.sessions.isNotEmpty()) {
                items(
                    items = state.sessions,
                    key = { it.conversationId },
                ) { session ->
                    val isBlocked = session.status == SessionStatus.BLOCKED
                    val isRunning = session.status == SessionStatus.RUNNING
                    val dotColor = when {
                        isBlocked -> GoogleAmber
                        isRunning -> GoogleGreenText
                        else -> WatchMuted
                    }
                    val previewText = when {
                        isBlocked && session.pendingApproval != null ->
                            "${session.pendingApproval!!.toolName}: ${session.pendingApproval!!.summary}"
                        session.recentMessages.isNotEmpty() ->
                            session.recentMessages.last().text
                        !session.title.isNullOrBlank() -> session.title!!
                        else -> "Tap to open"
                    }

                    AppCard(
                        onClick = { onSelectSession(session) },
                        appImage = {
                            Image(
                                painter = painterResource(id = R.drawable.antigravity_logo),
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                        appName = {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                Box(
                                    modifier = Modifier
                                        .size(6.dp)
                                        .clip(CircleShape)
                                        .background(dotColor),
                                )
                                Text(
                                    text = when {
                                        isBlocked -> "Approval"
                                        isRunning && !session.lastToolName.isNullOrBlank() -> session.lastToolName!!
                                        isRunning -> "Active"
                                        else -> "Recent"
                                    },
                                    color = dotColor,
                                    fontSize = 10.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        },
                        time = {},
                        title = {
                            Text(
                                text = session.workspaceName,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                fontWeight = FontWeight.SemiBold,
                                fontSize = 13.sp,
                            )
                        },
                        backgroundPainter = CardDefaults.cardBackgroundPainter(
                            startBackgroundColor = if (isBlocked) WatchBlockedSurface else WatchSurface,
                            endBackgroundColor = if (isBlocked) WatchBlockedSurface else WatchSurface,
                        ),
                    ) {
                        Text(
                            text = previewText,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                            color = Color(0xFFDADCE0),
                            fontSize = 11.sp,
                        )
                    }
                }
            } else {
                items(
                    items = state.pendingApprovals,
                    key = { it.requestId },
                ) { approval ->
                    Chip(
                        modifier = Modifier.fillMaxWidth(),
                        onClick = { onSelectApproval(approval) },
                        colors = ChipDefaults.chipColors(backgroundColor = WatchBlockedSurface),
                        label = {
                            Text(
                                text = approval.workspaceName,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                fontWeight = FontWeight.Bold,
                            )
                        },
                        secondaryLabel = {
                            Text(
                                text = "BLOCKED · ${approval.toolName}",
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                color = GoogleAmber,
                            )
                        },
                    )
                }
            }
        }
    }
}

/**
 * Scrollable conversation reader for Pixel Watch 4 (supports rotary crown scrolling).
 */
@Composable
private fun WearConversationScreen(
    session: SessionInfo,
    onReviewApproval: (String) -> Unit,
) {
    val listState = rememberScalingLazyListState()

    LaunchedEffect(session.recentMessages.size) {
        if (session.recentMessages.isNotEmpty()) {
            listState.scrollToItem(session.recentMessages.size)
        }
    }

    Scaffold(
        timeText = { TimeText() },
        positionIndicator = { PositionIndicator(scalingLazyListState = listState) },
    ) {
        ScalingLazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .background(WatchBlack),
            state = listState,
            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 26.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            item {
                ListHeader {
                    Text(
                        text = session.workspaceName,
                        color = GoogleBlue,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            if (session.recentMessages.isEmpty()) {
                item {
                    Text(
                        text = "No messages synced yet",
                        color = WatchMuted,
                        fontSize = 12.sp,
                        textAlign = TextAlign.Center,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            } else {
                items(session.recentMessages) { msg ->
                    WearChatBubble(message = msg)
                }
            }

            session.pendingApproval?.let { approval ->
                item {
                    Chip(
                        modifier = Modifier.fillMaxWidth(),
                        onClick = { onReviewApproval(approval.requestId) },
                        colors = ChipDefaults.chipColors(backgroundColor = WatchBlockedSurface),
                        label = {
                            Text(
                                text = "Review ${approval.toolName}",
                                color = GoogleAmber,
                                fontWeight = FontWeight.Bold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun WearChatBubble(message: ConversationMessage) {
    val isUser = message.role == "user"
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(16.dp))
            .background(if (isUser) WatchUserBubble else WatchSurface)
            .padding(horizontal = 11.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Text(
            text = if (isUser) "You" else "Antigravity",
            color = if (isUser) GoogleBlue else GoogleGreenText,
            fontSize = 10.sp,
            fontWeight = FontWeight.SemiBold,
        )
        Text(
            text = message.text,
            color = Color.White,
            fontSize = 11.sp,
            lineHeight = 14.sp,
        )
    }
}

/**
 * 2-line triage screen displaying:
 * - Line 1: `toolCall.name` (`approval.toolName`)
 * - Line 2: compact command/file summary (`approval.summary`)
 * - Large tactile Google Material `Deny` and `Allow` buttons.
 */
@Composable
private fun TriageScreen(
    approval: PendingApproval,
    onResolved: () -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var submitting by remember { mutableStateOf(false) }
    var nowMs by remember { mutableLongStateOf(System.currentTimeMillis()) }

    LaunchedEffect(approval.requestId) {
        while (true) {
            nowMs = System.currentTimeMillis()
            delay(1_000L)
        }
    }

    val remainingSec = if (approval.expiresAtUnixMs > nowMs) {
        ((approval.expiresAtUnixMs - nowMs) / 1000L).coerceAtLeast(0L)
    } else {
        null
    }

    Scaffold(timeText = { TimeText() }) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .background(WatchBlack)
                .padding(horizontal = 14.dp, vertical = 22.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = if (remainingSec != null) {
                    "${approval.workspaceName} · ${remainingSec}s"
                } else {
                    approval.workspaceName
                },
                color = WatchMuted,
                fontSize = 11.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )

            Column(
                modifier = Modifier.fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = approval.toolName,
                    color = GoogleAmber,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    textAlign = TextAlign.Center,
                )
                Text(
                    text = approval.summary,
                    color = Color.White,
                    fontSize = 12.sp,
                    fontFamily = FontFamily.Monospace,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    textAlign = TextAlign.Center,
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Button(
                    onClick = {
                        if (submitting) return@Button
                        submitting = true
                        WearHaptics.vibrateDecisionTap(context, allowed = false)
                        scope.launch {
                            WearStateRepository.sendDecision(
                                context,
                                ApprovalDecision(
                                    requestId = approval.requestId,
                                    conversationId = approval.conversationId,
                                    decision = "deny",
                                    reason = "Denied from Pixel Watch",
                                ),
                            )
                            onResolved()
                        }
                    },
                    enabled = !submitting,
                    colors = ButtonDefaults.buttonColors(backgroundColor = GoogleRed),
                    modifier = Modifier
                        .weight(1f)
                        .height(48.dp),
                ) {
                    Text(
                        text = "Deny",
                        fontWeight = FontWeight.SemiBold,
                        fontSize = 13.sp,
                        color = Color.White,
                    )
                }

                Button(
                    onClick = {
                        if (submitting) return@Button
                        submitting = true
                        WearHaptics.vibrateDecisionTap(context, allowed = true)
                        scope.launch {
                            WearStateRepository.sendDecision(
                                context,
                                ApprovalDecision(
                                    requestId = approval.requestId,
                                    conversationId = approval.conversationId,
                                    decision = "allow",
                                ),
                            )
                            onResolved()
                        }
                    },
                    enabled = !submitting,
                    colors = ButtonDefaults.buttonColors(backgroundColor = GoogleGreen),
                    modifier = Modifier
                        .weight(1f)
                        .height(48.dp),
                ) {
                    Text(
                        text = "Allow",
                        fontWeight = FontWeight.SemiBold,
                        fontSize = 13.sp,
                        color = Color.White,
                    )
                }
            }
        }
    }
}
