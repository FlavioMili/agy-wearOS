package dev.agywatch.mobile

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Computer
import androidx.compose.material.icons.rounded.Menu
import androidx.compose.material.icons.rounded.NotificationsActive
import androidx.compose.material.icons.rounded.QrCodeScanner
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material.icons.rounded.Watch
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.DrawerValue
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalDrawerSheet
import androidx.compose.material3.ModalNavigationDrawer
import androidx.compose.material3.NavigationDrawerItem
import androidx.compose.material3.NavigationDrawerItemDefaults
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.material3.rememberDrawerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.google.android.gms.wearable.Wearable
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning
import dev.agywatch.shared.AgentState
import dev.agywatch.shared.AgyJson
import dev.agywatch.shared.ApprovalDecision
import dev.agywatch.shared.ConversationMessage
import dev.agywatch.shared.PairingPayload
import dev.agywatch.shared.PendingApproval
import dev.agywatch.shared.SessionInfo
import dev.agywatch.shared.SessionStatus
import kotlinx.coroutines.launch
import kotlinx.coroutines.tasks.await

private val GeminiLightScheme = lightColorScheme(
    primary = Color(0xFF0B57D0),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFD3E3FD),
    onPrimaryContainer = Color(0xFF041E49),
    secondary = Color(0xFF444746),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFE9EEF6),
    onSecondaryContainer = Color(0xFF1F1F1F),
    background = Color(0xFFFFFFFF),
    onBackground = Color(0xFF1F1F1F),
    surface = Color(0xFFFFFFFF),
    onSurface = Color(0xFF1F1F1F),
    surfaceVariant = Color(0xFFF0F4F9),
    onSurfaceVariant = Color(0xFF5F6368),
    surfaceContainerLowest = Color(0xFFFFFFFF),
    surfaceContainerLow = Color(0xFFF8FAFD),
    surfaceContainer = Color(0xFFF0F4F9),
    surfaceContainerHigh = Color(0xFFE9EEF6),
    surfaceContainerHighest = Color(0xFFDDE3EA),
    outline = Color(0xFFC4C7C5),
    outlineVariant = Color(0xFFE3E7EC),
)

private val GeminiDarkScheme = darkColorScheme(
    primary = Color(0xFFA8C7FA),
    onPrimary = Color(0xFF062E6F),
    primaryContainer = Color(0xFF0842A0),
    onPrimaryContainer = Color(0xFFD3E3FD),
    secondary = Color(0xFFC4C7C5),
    onSecondary = Color(0xFF2D2F31),
    secondaryContainer = Color(0xFF282A2C),
    onSecondaryContainer = Color(0xFFE3E3E3),
    background = Color(0xFF131314),
    onBackground = Color(0xFFE3E3E3),
    surface = Color(0xFF131314),
    onSurface = Color(0xFFE3E3E3),
    surfaceVariant = Color(0xFF1E1F20),
    onSurfaceVariant = Color(0xFF9AA0A6),
    surfaceContainerLowest = Color(0xFF0E0E0E),
    surfaceContainerLow = Color(0xFF1A1B1E),
    surfaceContainer = Color(0xFF1E1F20),
    surfaceContainerHigh = Color(0xFF282A2C),
    surfaceContainerHighest = Color(0xFF333537),
    outline = Color(0xFF444746),
    outlineVariant = Color(0xFF2C2E30),
)

private val GoogleBlue = Color(0xFF1A73E8)
private val GoogleGreen = Color(0xFF1E8E3E)
private val GoogleAmber = Color(0xFFF9AB00)
private val GoogleRed = Color(0xFFD93025)

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()

        applyIntentPairingIfPresent(intent)
        if (PairingStore.loadPairing(this) != null) {
            DaemonRelayService.start(this)
        } else {
            PairingStore.updateConnection(
                RelayConnectionState.UNPAIRED,
                "Scan the QR code from `agy-watch pair`",
            )
        }

        setContent {
            val colors = if (isSystemInDarkTheme()) GeminiDarkScheme else GeminiLightScheme
            MaterialTheme(colorScheme = colors) {
                GeminiAntigravityApp()
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        if (applyIntentPairingIfPresent(intent)) {
            DaemonRelayService.start(this)
        }
    }

    private fun applyIntentPairingIfPresent(intent: Intent?): Boolean {
        val url = intent?.getStringExtra("pair_url")?.trim().orEmpty()
        val token = intent?.getStringExtra("pair_token")?.trim().orEmpty()
        if (url.isNotEmpty() && token.isNotEmpty()) {
            PairingStore.savePairing(this, PairingPayload(url = url, token = token))
            return true
        }
        return false
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun GeminiAntigravityApp() {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val drawerState = rememberDrawerState(initialValue = DrawerValue.Closed)
    val snackbarHostState = remember { SnackbarHostState() }

    val connectionState by PairingStore.connectionState.collectAsStateWithLifecycle()
    val statusDetail by PairingStore.statusDetail.collectAsStateWithLifecycle()
    val agentState by PairingStore.latestAgentState.collectAsStateWithLifecycle()

    var selectedSessionId by remember { mutableStateOf<String?>(null) }
    var showManualDialog by remember { mutableStateOf(false) }
    var watchNodes by remember { mutableStateOf<List<String>>(emptyList()) }

    val notificationPermissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
        onResult = {},
    )

    suspend fun refreshWatchNodes() {
        watchNodes = runCatching {
            Wearable.getNodeClient(context).connectedNodes.await().map { it.displayName }
        }.getOrDefault(emptyList())
    }

    LaunchedEffect(Unit) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            if (ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED
            ) {
                notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            }
        }
        refreshWatchNodes()
    }

    val activeSession: SessionInfo? = remember(agentState.sessions, selectedSessionId) {
        agentState.sessions.firstOrNull { it.conversationId == selectedSessionId }
            ?: agentState.sessions.firstOrNull()
    }

    fun launchQrScanner() {
        val options = GmsBarcodeScannerOptions.Builder()
            .setBarcodeFormats(Barcode.FORMAT_QR_CODE)
            .enableAutoZoom()
            .build()
        GmsBarcodeScanning.getClient(context, options)
            .startScan()
            .addOnSuccessListener { barcode ->
                val raw = barcode.rawValue?.trim().orEmpty()
                val parsed = runCatching { AgyJson.decodeFromString<PairingPayload>(raw) }.getOrNull()
                if (parsed != null && parsed.url.startsWith("ws") && parsed.token.isNotBlank()) {
                    PairingStore.savePairing(context, parsed)
                    DaemonRelayService.start(context)
                    scope.launch { snackbarHostState.showSnackbar("Connected to ${parsed.url}") }
                } else {
                    scope.launch { snackbarHostState.showSnackbar("Not a valid agy-watch QR code") }
                }
            }
            .addOnFailureListener { err ->
                scope.launch {
                    snackbarHostState.showSnackbar(err.localizedMessage ?: "QR scan cancelled")
                }
            }
    }

    fun sendDecision(approval: PendingApproval, allow: Boolean) {
        DaemonRelayService.forwardDecision(
            context,
            ApprovalDecision(
                requestId = approval.requestId,
                conversationId = approval.conversationId,
                decision = if (allow) "allow" else "deny",
                reason = if (allow) null else "Denied from Pixel phone",
            ),
        )
    }

    fun sendWatchPing() {
        scope.launch {
            val now = System.currentTimeMillis()
            val demoApproval = PendingApproval(
                requestId = "demo_$now",
                conversationId = "demo-session",
                workspaceName = "agy-wearOS",
                toolName = "run_command",
                summary = "echo 'Hello Pixel Watch 4!'",
                createdAtUnixMs = now,
                expiresAtUnixMs = now + 290_000L,
            )
            val demoState = AgentState(
                runningCount = agentState.runningCount,
                blockedCount = 1,
                watchAlways = agentState.watchAlways,
                sessions = listOf(
                    SessionInfo(
                        conversationId = "demo-session",
                        workspaceName = "agy-wearOS",
                        title = "Watch Triage Test",
                        source = "Antigravity App",
                        status = SessionStatus.BLOCKED,
                        lastToolName = "run_command",
                        updatedAtUnixMs = now,
                        pendingApproval = demoApproval,
                        recentMessages = listOf(
                            ConversationMessage("user", "Verify watch approval flow.", now - 4_000L),
                            ConversationMessage("assistant", "Waiting for your **Allow** or **Deny** tap on Pixel Watch 4.", now),
                        ),
                    ),
                ) + agentState.sessions.filterNot { it.conversationId == "demo-session" },
                pendingApprovals = listOf(demoApproval),
                lastEvent = "BLOCKED",
                updatedAtUnixMs = now,
            )
            PairingStore.updateAgentState(demoState)
            MobileWearBridgeService.syncStateToWatch(context, demoState)
            snackbarHostState.showSnackbar("Sent test approval to ${watchNodes.firstOrNull() ?: "Watch"}")
        }
    }

    ModalNavigationDrawer(
        drawerState = drawerState,
        drawerContent = {
            GeminiDrawerContent(
                agentState = agentState,
                selectedSessionId = activeSession?.conversationId,
                connectionState = connectionState,
                statusDetail = statusDetail,
                watchName = watchNodes.firstOrNull(),
                showManual = showManualDialog,
                onToggleManual = { showManualDialog = !showManualDialog },
                onSelectSession = { session ->
                    selectedSessionId = session.conversationId
                    scope.launch { drawerState.close() }
                },
                onScanQr = {
                    scope.launch { drawerState.close() }
                    launchQrScanner()
                },
                onPingWatch = {
                    scope.launch { drawerState.close() }
                    sendWatchPing()
                },
                onRefreshWatch = { scope.launch { refreshWatchNodes() } },
            )
        },
    ) {
        Scaffold(
            containerColor = MaterialTheme.colorScheme.background,
            snackbarHost = { SnackbarHost(snackbarHostState) },
            topBar = {
                CenterAlignedTopAppBar(
                    colors = TopAppBarDefaults.centerAlignedTopAppBarColors(
                        containerColor = MaterialTheme.colorScheme.background,
                    ),
                    navigationIcon = {
                        IconButton(onClick = { scope.launch { drawerState.open() } }) {
                            Icon(
                                imageVector = Icons.Rounded.Menu,
                                contentDescription = "Agents & devices",
                                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    },
                    title = {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Text(
                                text = "Antigravity",
                                fontSize = 20.sp,
                                fontWeight = FontWeight.Normal,
                                letterSpacing = (-0.2).sp,
                                color = MaterialTheme.colorScheme.onSurface,
                            )
                            Surface(
                                shape = CircleShape,
                                color = MaterialTheme.colorScheme.surfaceContainer,
                            ) {
                                Row(
                                    modifier = Modifier.padding(horizontal = 9.dp, vertical = 3.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .size(6.dp)
                                            .clip(CircleShape)
                                            .background(
                                                when (connectionState) {
                                                    RelayConnectionState.CONNECTED -> GoogleGreen
                                                    RelayConnectionState.CONNECTING,
                                                    RelayConnectionState.RECONNECTING -> GoogleAmber
                                                    else -> GoogleRed
                                                },
                                            ),
                                    )
                                    Text(
                                        text = if (agentState.watchAlways) "Watch" else "Auto",
                                        fontSize = 11.sp,
                                        fontWeight = FontWeight.Medium,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                            }
                        }
                    },
                    actions = {
                        IconButton(onClick = { scope.launch { drawerState.open() } }) {
                            Image(
                                painter = painterResource(id = R.drawable.antigravity_logo),
                                contentDescription = "Antigravity",
                                modifier = Modifier.size(26.dp),
                            )
                        }
                    },
                )
            },
        ) { innerPadding ->
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(innerPadding),
            ) {
                Column(modifier = Modifier.fillMaxSize()) {
                    if (agentState.sessions.size > 1) {
                        LazyRow(
                            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 6.dp),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            items(agentState.sessions, key = { it.conversationId }) { session ->
                                val isSelected = session.conversationId == activeSession?.conversationId
                                val isBlocked = session.status == SessionStatus.BLOCKED
                                val isRunning = session.status == SessionStatus.RUNNING
                                val dotColor = when {
                                    isBlocked -> GoogleAmber
                                    isRunning -> GoogleGreen
                                    else -> MaterialTheme.colorScheme.outline
                                }

                                Surface(
                                    shape = CircleShape,
                                    color = if (isSelected) {
                                        MaterialTheme.colorScheme.surfaceContainerHigh
                                    } else {
                                        Color.Transparent
                                    },
                                    border = BorderStroke(
                                        1.dp,
                                        if (isBlocked) GoogleAmber else MaterialTheme.colorScheme.outlineVariant,
                                    ),
                                    modifier = Modifier
                                        .clip(CircleShape)
                                        .clickable { selectedSessionId = session.conversationId },
                                ) {
                                    Row(
                                        modifier = Modifier.padding(horizontal = 13.dp, vertical = 7.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(7.dp),
                                    ) {
                                        Box(
                                            modifier = Modifier
                                                .size(6.dp)
                                                .clip(CircleShape)
                                                .background(dotColor),
                                        )
                                        Text(
                                            text = session.workspaceName,
                                            fontSize = 13.sp,
                                            fontWeight = if (isSelected) FontWeight.Medium else FontWeight.Normal,
                                            color = MaterialTheme.colorScheme.onSurface,
                                            maxLines = 1,
                                        )
                                    }
                                }
                            }
                        }
                    }

                    if (activeSession == null || activeSession.recentMessages.isEmpty()) {
                        GeminiEmptyGreeting(
                            connectionState = connectionState,
                            watchName = watchNodes.firstOrNull(),
                            onScanQr = { launchQrScanner() },
                        )
                    } else {
                        GeminiConversationStream(
                            session = activeSession,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }

                // Gemini-style floating bottom overlay with smooth gradient scrim
                val urgentApproval = activeSession?.pendingApproval
                    ?: agentState.pendingApprovals.firstOrNull()

                if (urgentApproval != null || activeSession != null) {
                    Box(
                        modifier = Modifier
                            .align(Alignment.BottomCenter)
                            .fillMaxWidth()
                            .background(
                                Brush.verticalGradient(
                                    colors = listOf(
                                        Color.Transparent,
                                        MaterialTheme.colorScheme.background.copy(alpha = 0.92f),
                                        MaterialTheme.colorScheme.background,
                                    ),
                                ),
                            )
                            .navigationBarsPadding()
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                    ) {
                        if (urgentApproval != null) {
                            GeminiPermissionCard(
                                approval = urgentApproval,
                                onAllow = { sendDecision(urgentApproval, true) },
                                onDeny = { sendDecision(urgentApproval, false) },
                            )
                        } else if (activeSession != null) {
                            GeminiFloatingStatusPill(
                                session = activeSession,
                                watchName = watchNodes.firstOrNull(),
                                watchAlways = agentState.watchAlways,
                                onToggleWatchAlways = {
                                    DaemonRelayService.setWatchAlwaysMode(context, !agentState.watchAlways)
                                },
                                onOpenDrawer = { scope.launch { drawerState.open() } },
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun GeminiConversationStream(
    session: SessionInfo,
    modifier: Modifier = Modifier,
) {
    val listState = rememberLazyListState()
    val codeBg = MaterialTheme.colorScheme.surfaceContainerHigh
    val primaryColor = MaterialTheme.colorScheme.primary

    LaunchedEffect(session.conversationId, session.recentMessages.size) {
        if (session.recentMessages.isNotEmpty()) {
            listState.animateScrollToItem(session.recentMessages.lastIndex)
        }
    }

    LazyColumn(
        state = listState,
        modifier = modifier.fillMaxWidth(),
        contentPadding = PaddingValues(start = 20.dp, end = 20.dp, top = 12.dp, bottom = 104.dp),
        verticalArrangement = Arrangement.spacedBy(24.dp),
    ) {
        items(session.recentMessages) { msg ->
            if (msg.role == "user") {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.End,
                ) {
                    Surface(
                        shape = RoundedCornerShape(24.dp, 24.dp, 6.dp, 24.dp),
                        color = MaterialTheme.colorScheme.surfaceContainer,
                        modifier = Modifier.widthIn(max = 296.dp),
                    ) {
                        Text(
                            text = msg.text,
                            fontSize = 15.sp,
                            lineHeight = 23.sp,
                            color = MaterialTheme.colorScheme.onSurface,
                            modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
                        )
                    }
                }
            } else {
                val formatted = remember(msg.text, codeBg) {
                    formatGeminiMarkdown(msg.text, codeBg, primaryColor)
                }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.Top,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Image(
                        painter = painterResource(id = R.drawable.antigravity_logo),
                        contentDescription = "Antigravity",
                        modifier = Modifier
                            .padding(top = 3.dp)
                            .size(20.dp),
                    )
                    Text(
                        text = formatted,
                        fontSize = 15.sp,
                        lineHeight = 24.sp,
                        color = MaterialTheme.colorScheme.onSurface,
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }
    }
}

/**
 * Lightweight Gemini-style Markdown formatter rendering headings, **bold**, `inline code`, and clean bullets.
 */
private fun formatGeminiMarkdown(
    raw: String,
    codeBackground: Color,
    accentColor: Color,
): AnnotatedString = buildAnnotatedString {
    val lines = raw.lines()
    lines.forEachIndexed { idx, originalLine ->
        val trimmed = originalLine.trimStart()
        when {
            trimmed.startsWith("### ") -> {
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, fontSize = 16.sp)) {
                    appendInlineMarkdown(trimmed.removePrefix("### "), codeBackground)
                }
            }
            trimmed.startsWith("## ") -> {
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, fontSize = 17.sp)) {
                    appendInlineMarkdown(trimmed.removePrefix("## "), codeBackground)
                }
            }
            trimmed.startsWith("- ") || trimmed.startsWith("* ") -> {
                withStyle(SpanStyle(color = accentColor, fontWeight = FontWeight.Bold)) {
                    append("•  ")
                }
                appendInlineMarkdown(trimmed.substring(2), codeBackground)
            }
            else -> {
                appendInlineMarkdown(originalLine, codeBackground)
            }
        }
        if (idx < lines.lastIndex) {
            append("\n")
        }
    }
}

private fun AnnotatedString.Builder.appendInlineMarkdown(text: String, codeBackground: Color) {
    var i = 0
    while (i < text.length) {
        if (i + 1 < text.length && text[i] == '*' && text[i + 1] == '*') {
            val end = text.indexOf("**", i + 2)
            if (end != -1) {
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) {
                    append(text.substring(i + 2, end))
                }
                i = end + 2
                continue
            }
        }
        if (text[i] == '`') {
            val end = text.indexOf('`', i + 1)
            if (end != -1) {
                withStyle(
                    SpanStyle(
                        fontFamily = FontFamily.Monospace,
                        fontSize = 13.sp,
                        background = codeBackground,
                    ),
                ) {
                    append(" ${text.substring(i + 1, end)} ")
                }
                i = end + 1
                continue
            }
        }
        append(text[i])
        i++
    }
}

@Composable
private fun GeminiFloatingStatusPill(
    session: SessionInfo,
    watchName: String?,
    watchAlways: Boolean,
    onToggleWatchAlways: () -> Unit,
    onOpenDrawer: () -> Unit,
) {
    val isRunning = session.status == SessionStatus.RUNNING
    Surface(
        shape = RoundedCornerShape(28.dp),
        color = MaterialTheme.colorScheme.surfaceContainer,
        shadowElevation = 3.dp,
        modifier = Modifier.fillMaxWidth(),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clickable(onClick = onOpenDrawer)
                .padding(start = 18.dp, end = 10.dp, top = 10.dp, bottom = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                modifier = Modifier.weight(1f),
            ) {
                Box(
                    modifier = Modifier
                        .size(8.dp)
                        .clip(CircleShape)
                        .background(if (isRunning) GoogleGreen else MaterialTheme.colorScheme.outline),
                )
                Column {
                    Text(
                        text = session.lastToolName?.let { "${session.workspaceName} · $it" }
                            ?: session.workspaceName,
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Medium,
                        color = MaterialTheme.colorScheme.onSurface,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = watchName?.let { "Mirrored to $it" } ?: (session.source ?: "Antigravity"),
                        fontSize = 11.sp,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            Surface(
                shape = CircleShape,
                color = if (watchAlways) {
                    MaterialTheme.colorScheme.primaryContainer
                } else {
                    MaterialTheme.colorScheme.surfaceContainerHigh
                },
                modifier = Modifier
                    .clip(CircleShape)
                    .clickable(onClick = onToggleWatchAlways),
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Icon(
                        imageVector = Icons.Rounded.Watch,
                        contentDescription = "Toggle Always Watch",
                        tint = if (watchAlways) {
                            MaterialTheme.colorScheme.onPrimaryContainer
                        } else {
                            MaterialTheme.colorScheme.onSurfaceVariant
                        },
                        modifier = Modifier.size(15.dp),
                    )
                    Text(
                        text = if (watchAlways) "Watch On" else "Auto",
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Medium,
                        color = if (watchAlways) {
                            MaterialTheme.colorScheme.onPrimaryContainer
                        } else {
                            MaterialTheme.colorScheme.onSurfaceVariant
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun GeminiPermissionCard(
    approval: PendingApproval,
    onAllow: () -> Unit,
    onDeny: () -> Unit,
) {
    Surface(
        shape = RoundedCornerShape(28.dp),
        color = MaterialTheme.colorScheme.surfaceContainerLow,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
        shadowElevation = 6.dp,
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier.padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Surface(
                    shape = CircleShape,
                    color = GoogleAmber.copy(alpha = 0.16f),
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Terminal,
                            contentDescription = null,
                            tint = GoogleAmber,
                            modifier = Modifier.size(14.dp),
                        )
                        Text(
                            text = approval.toolName,
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = MaterialTheme.colorScheme.onSurface,
                        )
                    }
                }
                Text(
                    text = approval.workspaceName,
                    fontSize = 13.sp,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            Surface(
                shape = RoundedCornerShape(14.dp),
                color = MaterialTheme.colorScheme.surfaceContainer,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text(
                    text = approval.summary,
                    fontSize = 13.sp,
                    fontFamily = FontFamily.Monospace,
                    color = MaterialTheme.colorScheme.onSurface,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                OutlinedButton(
                    onClick = onDeny,
                    modifier = Modifier
                        .weight(1f)
                        .height(46.dp),
                    shape = CircleShape,
                ) {
                    Icon(Icons.Rounded.Close, contentDescription = null, modifier = Modifier.size(17.dp))
                    Spacer(Modifier.width(6.dp))
                    Text("Deny", fontWeight = FontWeight.Medium)
                }
                Button(
                    onClick = onAllow,
                    modifier = Modifier
                        .weight(1f)
                        .height(46.dp),
                    shape = CircleShape,
                    colors = ButtonDefaults.buttonColors(containerColor = GoogleBlue),
                ) {
                    Icon(Icons.Rounded.Check, contentDescription = null, modifier = Modifier.size(17.dp), tint = Color.White)
                    Spacer(Modifier.width(6.dp))
                    Text("Allow", color = Color.White, fontWeight = FontWeight.Medium)
                }
            }
        }
    }
}

@Composable
private fun GeminiEmptyGreeting(
    connectionState: RelayConnectionState,
    watchName: String?,
    onScanQr: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 28.dp),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.Start,
    ) {
        Image(
            painter = painterResource(id = R.drawable.antigravity_logo),
            contentDescription = "Antigravity",
            modifier = Modifier.size(40.dp),
        )
        Spacer(Modifier.height(16.dp))
        Text(
            text = "Hello",
            fontSize = 34.sp,
            fontWeight = FontWeight.Medium,
            letterSpacing = (-0.5).sp,
            style = MaterialTheme.typography.headlineLarge.copy(
                brush = Brush.linearGradient(
                    colors = listOf(Color(0xFF4285F4), Color(0xFF9B72CB), Color(0xFFD96570)),
                ),
            ),
        )
        Spacer(Modifier.height(6.dp))
        Text(
            text = if (connectionState == RelayConnectionState.CONNECTED) {
                "Waiting for an active Antigravity conversation."
            } else {
                "Pair your workstation to mirror agents and approve tools from ${watchName ?: "your Pixel Watch"}."
            },
            fontSize = 18.sp,
            lineHeight = 26.sp,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (connectionState != RelayConnectionState.CONNECTED) {
            Spacer(Modifier.height(22.dp))
            Button(
                onClick = onScanQr,
                shape = CircleShape,
                colors = ButtonDefaults.buttonColors(containerColor = GoogleBlue),
            ) {
                Icon(Icons.Rounded.QrCodeScanner, contentDescription = null, modifier = Modifier.size(18.dp), tint = Color.White)
                Spacer(Modifier.width(8.dp))
                Text("Scan Pairing QR", color = Color.White)
            }
        }
    }
}

@Composable
private fun GeminiDrawerContent(
    agentState: AgentState,
    selectedSessionId: String?,
    connectionState: RelayConnectionState,
    statusDetail: String,
    watchName: String?,
    showManual: Boolean,
    onToggleManual: () -> Unit,
    onSelectSession: (SessionInfo) -> Unit,
    onScanQr: () -> Unit,
    onPingWatch: () -> Unit,
    onRefreshWatch: () -> Unit,
) {
    val context = LocalContext.current
    val existing = remember { PairingStore.loadPairing(context) }
    var manualUrl by remember { mutableStateOf(existing?.url ?: "ws://100.64.0.1:8766/ws") }
    var manualToken by remember { mutableStateOf(existing?.token ?: "") }

    ModalDrawerSheet(
        drawerContainerColor = MaterialTheme.colorScheme.surfaceContainerLow,
        modifier = Modifier.width(310.dp),
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = 12.dp, vertical = 12.dp),
        ) {
            Row(
                modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Image(
                    painter = painterResource(id = R.drawable.antigravity_logo),
                    contentDescription = null,
                    modifier = Modifier.size(24.dp),
                )
                Text(
                    text = "Recent agents",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Medium,
                )
            }

            LazyColumn(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                items(agentState.sessions, key = { it.conversationId }) { session ->
                    val isSelected = session.conversationId == selectedSessionId
                    val isBlocked = session.status == SessionStatus.BLOCKED
                    val isRunning = session.status == SessionStatus.RUNNING
                    val dotColor = when {
                        isBlocked -> GoogleAmber
                        isRunning -> GoogleGreen
                        else -> MaterialTheme.colorScheme.outline
                    }

                    NavigationDrawerItem(
                        selected = isSelected,
                        onClick = { onSelectSession(session) },
                        colors = NavigationDrawerItemDefaults.colors(
                            selectedContainerColor = MaterialTheme.colorScheme.primaryContainer,
                            unselectedContainerColor = Color.Transparent,
                        ),
                        icon = {
                            Box(
                                modifier = Modifier
                                    .size(8.dp)
                                    .clip(CircleShape)
                                    .background(dotColor),
                            )
                        },
                        label = {
                            Column {
                                Text(
                                    text = session.workspaceName,
                                    fontSize = 14.sp,
                                    fontWeight = FontWeight.Medium,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Text(
                                    text = session.lastToolName?.let { "${session.source ?: "Agent"} · $it" }
                                        ?: (session.source ?: "Antigravity"),
                                    fontSize = 11.sp,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        },
                    )
                }
            }

            HorizontalDivider(modifier = Modifier.padding(vertical = 8.dp))

            Column(
                modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Icon(
                        Icons.Rounded.Computer,
                        contentDescription = null,
                        tint = if (connectionState == RelayConnectionState.CONNECTED) GoogleGreen else GoogleRed,
                        modifier = Modifier.size(18.dp),
                    )
                    Text(
                        text = statusDetail,
                        fontSize = 12.sp,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                }

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Icon(
                        Icons.Rounded.Watch,
                        contentDescription = null,
                        tint = if (watchName != null) GoogleBlue else MaterialTheme.colorScheme.outline,
                        modifier = Modifier.size(18.dp),
                    )
                    Text(
                        text = watchName?.let { "$it · Connected" } ?: "No watch connected",
                        fontSize = 12.sp,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.weight(1f),
                    )
                    IconButton(onClick = onRefreshWatch, modifier = Modifier.size(28.dp)) {
                        Icon(Icons.Rounded.Refresh, contentDescription = "Refresh watch", modifier = Modifier.size(16.dp))
                    }
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = "Always route to Watch",
                            fontSize = 13.sp,
                            fontWeight = FontWeight.Medium,
                            color = MaterialTheme.colorScheme.onSurface,
                        )
                        Text(
                            text = if (agentState.watchAlways) {
                                "Approvals buzz watch even at desk"
                            } else {
                                "Auto: watch only when idle >= 15s"
                            },
                            fontSize = 11.sp,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Switch(
                        checked = agentState.watchAlways,
                        onCheckedChange = { enabled ->
                            DaemonRelayService.setWatchAlwaysMode(context, enabled)
                        },
                    )
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    FilledTonalButton(
                        onClick = onPingWatch,
                        modifier = Modifier.weight(1f),
                        shape = CircleShape,
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                    ) {
                        Icon(Icons.Rounded.NotificationsActive, contentDescription = null, modifier = Modifier.size(15.dp))
                        Spacer(Modifier.width(5.dp))
                        Text("Test Watch", fontSize = 12.sp)
                    }
                    OutlinedButton(
                        onClick = onToggleManual,
                        shape = CircleShape,
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                    ) {
                        Text(if (showManual) "Done" else "Edit", fontSize = 12.sp)
                    }
                }

                if (showManual) {
                    OutlinedTextField(
                        value = manualUrl,
                        onValueChange = { manualUrl = it },
                        label = { Text("WebSocket URL", fontSize = 11.sp) },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = manualToken,
                        onValueChange = { manualToken = it },
                        label = { Text("Token", fontSize = 11.sp) },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Button(
                        onClick = {
                            if (manualUrl.isNotBlank() && manualToken.isNotBlank()) {
                                PairingStore.savePairing(context, PairingPayload(manualUrl.trim(), manualToken.trim()))
                                DaemonRelayService.start(context)
                                onToggleManual()
                            }
                        },
                        modifier = Modifier.fillMaxWidth(),
                        shape = CircleShape,
                    ) {
                        Text("Save & Reconnect")
                    }
                }

                Button(
                    onClick = onScanQr,
                    modifier = Modifier.fillMaxWidth(),
                    shape = CircleShape,
                    colors = ButtonDefaults.buttonColors(containerColor = GoogleBlue),
                ) {
                    Icon(Icons.Rounded.QrCodeScanner, contentDescription = null, modifier = Modifier.size(16.dp), tint = Color.White)
                    Spacer(Modifier.width(6.dp))
                    Text("Scan Pairing QR", color = Color.White, fontSize = 13.sp)
                }
            }
        }
    }
}
