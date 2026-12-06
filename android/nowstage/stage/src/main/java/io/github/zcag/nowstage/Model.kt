package io.github.zcag.nowstage

import android.graphics.Bitmap
import android.os.SystemClock

/** One thing that plays or will play. [key] identifies it (a new key = a new item on stage). */
data class Track(
    val key: String,
    val title: String,
    val artist: String = "",
    val source: String = "",
    val label: String? = null,
    val art: Bitmap? = null,
    val durationMs: Long = 0,
    val startsInMs: Long? = null,
)

/** "Title · Artist", or the label for items without either (ads, station IDs). */
fun Track.line(): String = listOf(title, artist).filter(String::isNotEmpty).distinct().joinToString(" · ").ifEmpty { label ?: "" }

/** "Commercial break · in 2 min": the label unless the line already says it, then when it starts. */
fun Track.timing(): String = listOfNotNull(label?.takeIf { it !in line() }, startsInMs?.let(::soonText)).joinToString(" · ")

fun soonText(ms: Long): String = (ms / 60_000).let { if (it < 1) "under a minute" else "in $it min" }

/** One line; [sub] is a smaller line shown under it while it is sung (a translation, how to say it). */
data class LyricLine(val atMs: Long?, val text: String, val speaker: String? = null, val sub: String? = null)

data class Lyrics(val lines: List<LyricLine>, val timed: Boolean, val source: String? = null, val transcript: Boolean = false) {
    fun index(ms: Long): Int = if (!timed) -1 else lines.indexOfLast { it.atMs != null && it.atMs <= ms }

    /** For untimed lyrics: an estimated line from how far into the track we are. */
    fun estimate(ms: Long, durationMs: Long): Float =
        if (lines.isEmpty() || durationMs <= 0) 0f else (ms.toFloat() / durationMs * lines.size).coerceIn(0f, lines.size - 1f)
}

/**
 * What the stage shows. Position is [positionMs] at [at] (elapsedRealtime) and runs on while [playing], so the
 * renderer can animate between updates without the host pushing every frame.
 */
data class NowState(
    val track: Track? = null,
    val lyrics: Lyrics? = null,
    val upNext: List<Track> = emptyList(),
    val playing: Boolean = false,
    val positionMs: Long = 0,
    val at: Long = SystemClock.elapsedRealtime(),
    val accent: Int? = null,
    val showLyrics: Boolean = true,
) {
    fun position(now: Long = SystemClock.elapsedRealtime()) = if (playing) positionMs + (now - at) else positionMs
}

enum class Command { PLAY_PAUSE, NEXT, PREVIOUS, TOGGLE_LYRICS }

/** How the stage lays out: the lyrics over the whole area under a slim song header, or the song and lyrics side by side. */
enum class StageMode {
    LYRICS, SONG;

    companion object {
        /** The mode last picked in this app, kept across stages and restarts. */
        fun saved(c: android.content.Context) = runCatching { valueOf(prefs(c).getString("mode", null)!!) }.getOrDefault(LYRICS)

        fun save(c: android.content.Context, m: StageMode) = prefs(c).edit().putString("mode", m.name).apply()

        private fun prefs(c: android.content.Context) = c.getSharedPreferences("nowstage", android.content.Context.MODE_PRIVATE)
    }
}

/** The host app's side: its current state, updates, and what the stage's buttons do. */
interface NowSource {
    val state: NowState
    fun observe(listener: (NowState) -> Unit): AutoCloseable
    fun command(c: Command)
}
