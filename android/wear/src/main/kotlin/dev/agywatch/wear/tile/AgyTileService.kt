package dev.agywatch.wear.tile

import androidx.concurrent.futures.CallbackToFutureAdapter
import androidx.wear.protolayout.ActionBuilders
import androidx.wear.protolayout.ColorBuilders.argb
import androidx.wear.protolayout.DimensionBuilders.dp
import androidx.wear.protolayout.DimensionBuilders.expand
import androidx.wear.protolayout.DimensionBuilders.sp
import androidx.wear.protolayout.LayoutElementBuilders
import androidx.wear.protolayout.ModifiersBuilders
import androidx.wear.protolayout.ResourceBuilders
import androidx.wear.protolayout.TimelineBuilders
import androidx.wear.tiles.RequestBuilders
import androidx.wear.tiles.TileBuilders
import androidx.wear.tiles.TileService
import com.google.common.util.concurrent.ListenableFuture
import dev.agywatch.shared.AgentState
import dev.agywatch.wear.WearMainActivity
import dev.agywatch.wear.WearStateRepository

/**
 * Wear OS TileService built on ProtoLayout 1.4.2 displaying live session counts
 * (`X running · Y blocked`) with a full-tile tap action opening the Wear inbox.
 */
class AgyTileService : TileService() {

    override fun onTileRequest(
        requestParams: RequestBuilders.TileRequest,
    ): ListenableFuture<TileBuilders.Tile> {
        return CallbackToFutureAdapter.getFuture { completer ->
            val state = WearStateRepository.readCachedState(applicationContext)
            val rootLayout = buildTileLayout(state)
            val tile = TileBuilders.Tile.Builder()
                .setResourcesVersion(RESOURCES_VERSION)
                .setTileTimeline(TimelineBuilders.Timeline.fromLayoutElement(rootLayout))
                .build()
            completer.set(tile)
            "AgyTileService.onTileRequest"
        }
    }

    override fun onTileResourcesRequest(
        requestParams: RequestBuilders.ResourcesRequest,
    ): ListenableFuture<ResourceBuilders.Resources> {
        return CallbackToFutureAdapter.getFuture { completer ->
            completer.set(
                ResourceBuilders.Resources.Builder()
                    .setVersion(RESOURCES_VERSION)
                    .build(),
            )
            "AgyTileService.onTileResourcesRequest"
        }
    }

    private fun buildTileLayout(state: AgentState): LayoutElementBuilders.LayoutElement {
        val openInboxClickable = ModifiersBuilders.Clickable.Builder()
            .setId("open_inbox")
            .setOnClick(
                ActionBuilders.LaunchAction.Builder()
                    .setAndroidActivity(
                        ActionBuilders.AndroidActivity.Builder()
                            .setPackageName(packageName)
                            .setClassName(WearMainActivity::class.java.name)
                            .build(),
                    )
                    .build(),
            )
            .build()

        val countsLabel = "${state.runningCount} running · ${state.blockedCount} blocked"
        val hasBlocked = state.blockedCount > 0
        val countsColor = if (hasBlocked) COLOR_AMBER else COLOR_MINT
        val pillBgColor = if (hasBlocked) COLOR_PILL_BLOCKED else COLOR_PILL_CLEAR
        val subtitleText = if (hasBlocked) {
            state.pendingApprovals.firstOrNull()?.let { "${it.workspaceName}: ${it.toolName}" }
                ?: "Tap to review blocked tool"
        } else {
            "Tap to open inbox"
        }

        val pillModifiers = ModifiersBuilders.Modifiers.Builder()
            .setClickable(openInboxClickable)
            .setBackground(
                ModifiersBuilders.Background.Builder()
                    .setColor(argb(pillBgColor))
                    .setCorner(
                        ModifiersBuilders.Corner.Builder()
                            .setRadius(dp(20f))
                            .build(),
                    )
                    .build(),
            )
            .setPadding(
                ModifiersBuilders.Padding.Builder()
                    .setStart(dp(14f))
                    .setEnd(dp(14f))
                    .setTop(dp(10f))
                    .setBottom(dp(10f))
                    .build(),
            )
            .setSemantics(
                ModifiersBuilders.Semantics.Builder()
                    .setContentDescription("Antigravity status: $countsLabel. $subtitleText")
                    .build(),
            )
            .build()

        val statusPill = LayoutElementBuilders.Box.Builder()
            .setModifiers(pillModifiers)
            .addContent(
                LayoutElementBuilders.Text.Builder()
                    .setText(countsLabel)
                    .setFontStyle(
                        LayoutElementBuilders.FontStyle.Builder()
                            .setSize(sp(15f))
                            .setWeight(LayoutElementBuilders.FONT_WEIGHT_BOLD)
                            .setColor(argb(countsColor))
                            .build(),
                    )
                    .build(),
            )
            .build()

        val column = LayoutElementBuilders.Column.Builder()
            .setHorizontalAlignment(LayoutElementBuilders.HORIZONTAL_ALIGN_CENTER)
            .addContent(
                LayoutElementBuilders.Text.Builder()
                    .setText("agy-watch")
                    .setFontStyle(
                        LayoutElementBuilders.FontStyle.Builder()
                            .setSize(sp(12f))
                            .setColor(argb(COLOR_MUTED))
                            .build(),
                    )
                    .build(),
            )
            .addContent(
                LayoutElementBuilders.Spacer.Builder()
                    .setHeight(dp(8f))
                    .build(),
            )
            .addContent(statusPill)
            .addContent(
                LayoutElementBuilders.Spacer.Builder()
                    .setHeight(dp(8f))
                    .build(),
            )
            .addContent(
                LayoutElementBuilders.Text.Builder()
                    .setText(subtitleText)
                    .setMaxLines(1)
                    .setFontStyle(
                        LayoutElementBuilders.FontStyle.Builder()
                            .setSize(sp(11f))
                            .setColor(argb(COLOR_SUBTITLE))
                            .build(),
                    )
                    .build(),
            )
            .build()

        val rootModifiers = ModifiersBuilders.Modifiers.Builder()
            .setClickable(openInboxClickable)
            .setPadding(
                ModifiersBuilders.Padding.Builder()
                    .setAll(dp(12f))
                    .build(),
            )
            .build()

        return LayoutElementBuilders.Box.Builder()
            .setWidth(expand())
            .setHeight(expand())
            .setHorizontalAlignment(LayoutElementBuilders.HORIZONTAL_ALIGN_CENTER)
            .setVerticalAlignment(LayoutElementBuilders.VERTICAL_ALIGN_CENTER)
            .setModifiers(rootModifiers)
            .addContent(column)
            .build()
    }

    companion object {
        private const val RESOURCES_VERSION = "1"
        private const val COLOR_AMBER = 0xFFFFB74D.toInt()
        private const val COLOR_MINT = 0xFF81C784.toInt()
        private const val COLOR_MUTED = 0xFF9E9E9E.toInt()
        private const val COLOR_SUBTITLE = 0xFFE0E0E0.toInt()
        private const val COLOR_PILL_BLOCKED = 0xFF3E2208.toInt()
        private const val COLOR_PILL_CLEAR = 0xFF16262B.toInt()
    }
}
