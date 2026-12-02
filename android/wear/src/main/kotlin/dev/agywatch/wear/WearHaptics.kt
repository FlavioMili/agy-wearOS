package dev.agywatch.wear

import android.content.Context
import android.os.Build
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager

/**
 * Distinct Pixel Watch haptic profiles:
 * - Zero wrist buzzes on silent `ACTIVITY` updates while at desk.
 * - Distinct urgent double-pulse waveform when a `BLOCKED` triage card arrives.
 * - Crisp tactile confirmation click on Allow/Deny tap.
 * - Lightweight subtle tick when an away-from-desk session finishes (`TASK_FINISHED`).
 */
object WearHaptics {

    private fun vibrator(context: Context): Vibrator? {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            context.getSystemService(VibratorManager::class.java)?.defaultVibrator
        } else {
            @Suppress("DEPRECATION")
            context.getSystemService(Vibrator::class.java)
        }
    }

    /**
     * Urgent two-beat escalating waveform signaling a blocked `PreToolUse` awaiting triage.
     */
    fun vibrateBlockedAlert(context: Context) {
        val vib = vibrator(context) ?: return
        if (!vib.hasVibrator()) return
        val timings = longArrayOf(0L, 140L, 90L, 240L, 80L, 140L)
        val amplitudes = intArrayOf(0, 200, 0, 255, 0, 220)
        vib.vibrate(VibrationEffect.createWaveform(timings, amplitudes, -1))
    }

    /**
     * Crisp tactile tap feedback when tapping Allow or Deny.
     */
    fun vibrateDecisionTap(context: Context, allowed: Boolean) {
        val vib = vibrator(context) ?: return
        if (!vib.hasVibrator()) return
        val effect = if (allowed) {
            VibrationEffect.createPredefined(VibrationEffect.EFFECT_CLICK)
        } else {
            VibrationEffect.createPredefined(VibrationEffect.EFFECT_DOUBLE_CLICK)
        }
        vib.vibrate(effect)
    }

    /**
     * Gentle lightweight tick when `hook stop` fires while the user is away from the desk.
     */
    fun vibrateTaskFinished(context: Context) {
        val vib = vibrator(context) ?: return
        if (!vib.hasVibrator()) return
        vib.vibrate(VibrationEffect.createPredefined(VibrationEffect.EFFECT_TICK))
    }
}
