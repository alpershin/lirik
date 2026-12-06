package io.github.zcag.lirik

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import android.util.LruCache
import io.github.zcag.nowstage.Command
import io.github.zcag.nowstage.LyricLine
import io.github.zcag.nowstage.Lyrics
import io.github.zcag.nowstage.NowSource
import io.github.zcag.nowstage.NowState
import io.github.zcag.nowstage.Track
import org.json.JSONArray
import org.json.JSONObject
import java.net.HttpURLConnection
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors

/** One line's extras from lirik: the line translated, and how to say it. */
data class LineExtra(val translation: String, val ipa: String, val respell: String)

/** One player session from lirik's player view (hub.Playing), its position taken at [heardAt] (elapsedRealtime). */
class Session(
    val key: String, val title: String, val artists: List<String>, val album: String, val kind: String, val durationMs: Long,
    val player: String, val device: String, val playing: Boolean, val positionMs: Long, val heardAt: Long,
    val can: Set<String>, val art: String, val lyrics: Lyrics?, val instrumental: Boolean, val lyricsState: String,
    val extrasState: String = "", val lineExtras: List<LineExtra> = emptyList(),
) {
    fun position(now: Long = SystemClock.elapsedRealtime()) = if (playing) positionMs + (now - heardAt) else positionMs

    companion object {
        /** The view's sessions, positions carried from their report time to [heardAt] by the server's own clock. */
        fun parseView(json: String, heardAt: Long = SystemClock.elapsedRealtime()): List<Session> {
            val v = JSONObject(json)
            val now = epochMillis(v.optString("now"))
            val list = v.optJSONArray("sessions") ?: JSONArray()
            return List(list.length()) { parse(list.getJSONObject(it), now, heardAt) }
        }

        private fun parse(o: JSONObject, serverNow: Long, heardAt: Long): Session {
            val t = o.optJSONObject("track") ?: JSONObject()
            val playing = o.optBoolean("playing")
            val at = epochMillis(o.optString("at"))
            val pos = o.optLong("positionMs") + if (playing && at > 0 && serverNow > at) serverNow - at else 0
            val l = o.optJSONObject("lyrics")
            val lines = l?.optJSONArray("lines")?.let { a -> List(a.length()) { a.getJSONObject(it) } }.orEmpty()
            val synced = l?.optBoolean("synced") == true
            val kind = t.optString("kind", "track")
            return Session(
                o.optString("key"), t.optString("title"), t.optJSONArray("artists").strings(), t.optString("album"), kind,
                t.optLong("durationMs"), o.optString("player"), o.optString("device"), playing, pos, heardAt,
                o.optJSONArray("can").strings().toSet(), o.optString("art"),
                lines.takeIf { it.isNotEmpty() }?.let { ls ->
                    Lyrics(ls.map { LyricLine(if (synced) it.optLong("at") else null, it.optString("text")) }, synced,
                        l?.optString("source")?.ifEmpty { null }, kind == "episode" || kind == "talk")
                },
                l?.optBoolean("instrumental") == true,
                o.optString("lyricsState"),
                l?.optJSONObject("extras")?.optString("state").orEmpty(),
                lines.map { LineExtra(it.optString("translation"), it.optString("ipa"), it.optString("respell")) },
            )
        }

        private fun JSONArray?.strings() = this?.let { a -> List(a.length()) { a.optString(it) } }.orEmpty()
    }
}

/**
 * What plays on the user's devices as lirik sees it, followed while anything observes it: the view streamed from
 * /api/v1/player/live, with the covers loaded once. Listeners run on the main thread.
 */
object Playing {
    private const val TAG = "lirik.playing"
    private val main = Handler(Looper.getMainLooper())
    private val worker = Executors.newSingleThreadExecutor()
    private val listeners = CopyOnWriteArrayList<() -> Unit>()
    private val covers = LruCache<String, Bitmap>(8)
    private val loading = mutableSetOf<String>()
    private var follower: Thread? = null
    private var stream: HttpURLConnection? = null
    private lateinit var app: Context

    @Volatile var sessions: List<Session> = emptyList()
        private set

    val current get() = sessions.firstOrNull()

    fun cover(s: Session): Bitmap? = s.art.takeIf { it.isNotEmpty() }?.let { covers.get(it) ?: run { loadCover(it); null } }

    fun listen(c: Context, f: () -> Unit): AutoCloseable {
        app = c.applicationContext
        listeners += f
        if (follower == null) follow()
        return AutoCloseable {
            listeners -= f
            if (listeners.isEmpty()) stop()
        }
    }

    private fun changed() = main.post { listeners.forEach { it() } }

    private fun follow() {
        val t = Thread {
            var wait = 1_000L
            while (follower === Thread.currentThread()) {
                if (!Prefs(app).ready) { Thread.sleep(10_000); continue }
                runCatching {
                    val conn = Net.open(app, "/api/v1/player/live").apply { readTimeout = 60_000 }
                    stream = conn
                    if (conn.responseCode != 200) throw HttpError(conn.responseCode, "")
                    wait = 1_000
                    conn.inputStream.bufferedReader().useLines { lines ->
                        for (line in lines) {
                            if (follower !== Thread.currentThread()) break
                            if (line.startsWith("data: ")) {
                                sessions = Session.parseView(line.removePrefix("data: "))
                                changed()
                            }
                        }
                    }
                }.onFailure { if (follower === Thread.currentThread()) Log.w(TAG, "follow: ${it.message}") }
                stream?.disconnect()
                stream = null
                if (follower !== Thread.currentThread()) break
                runCatching { Thread.sleep(wait) }
                wait = (wait * 2).coerceAtMost(30_000)
            }
        }
        follower = t
        t.isDaemon = true
        t.start()
    }

    private fun stop() {
        follower = null
        val s = stream
        worker.execute { s?.disconnect() }
    }

    private fun fetch() {
        sessions = Session.parseView(Net.get(app, "/api/v1/player"))
        changed()
    }

    private fun loadCover(path: String) {
        if (!loading.add(path)) return
        worker.execute {
            val bmp = runCatching { Net.bytes(app, "$path?size=640").let { BitmapFactory.decodeByteArray(it, 0, it.size) } }
                .onFailure { Log.w(TAG, "cover: ${it.message}") }.getOrNull()
            main.post {
                loading.remove(path)
                if (bmp != null) { covers.put(path, bmp); listeners.forEach { it() } }
            }
        }
    }

    private val askedExtras = mutableSetOf<String>()

    /** Asks lirik once per song to make the extras of what [s] shows; lirik keeps them for good. */
    fun makeExtras(s: Session) {
        if (!askedExtras.add("${s.key}|${s.title}|${s.lyrics?.lines?.size}")) return
        worker.execute {
            runCatching { Net.send(app, "/api/v1/lyrics/extras", JSONObject().put("session", s.key)) }.onFailure { Log.w(TAG, "extras: ${it.message}") }
        }
    }

    /** A command the way the web client's buttons send it; previous goes back to the start once 3 s are in. */
    fun command(c: Context, cmd: Command) {
        val s = current ?: return
        val body = JSONObject().put("session", s.key)
        when (cmd) {
            Command.PLAY_PAUSE -> body.put("op", if (s.playing) "pause" else "play")
            Command.NEXT -> body.put("op", "next")
            Command.PREVIOUS -> if (s.position() > 3_000 && "seek" in s.can) body.put("op", "seek").put("positionMs", 0) else body.put("op", "previous")
            else -> return
        }
        if (cmd == Command.PLAY_PAUSE) {
            val now = SystemClock.elapsedRealtime()
            sessions = listOf(Session(s.key, s.title, s.artists, s.album, s.kind, s.durationMs, s.player, s.device, !s.playing,
                s.position(now), now, s.can, s.art, s.lyrics, s.instrumental, s.lyricsState, s.extrasState, s.lineExtras)) + sessions.drop(1)
            changed()
        }
        val ctx = c.applicationContext
        worker.execute {
            runCatching { Net.send(ctx, "/api/v1/player/control", body) }.onFailure {
                Log.w(TAG, "control: ${it.message}")
                runCatching { fetch() }
            }
        }
    }
}

/** lirik's now playing as the stage sees it: the first session (the server puts the one playing first). */
class LirikStage(private val c: Context) : NowSource {
    override val state: NowState get() = build()

    override fun observe(listener: (NowState) -> Unit) = Playing.listen(c) { listener(build()) }

    override fun command(c: Command) = Playing.command(this.c, c)

    private fun build(): NowState {
        val s = Playing.current ?: return NowState()
        val label = when {
            s.kind == "ad" -> "Ad"
            s.instrumental -> "Instrumental"
            s.lyrics != null || s.kind != "track" -> null
            s.lyricsState == "looking" -> "Looking for the lyrics"
            else -> "No lyrics for this one"
        }
        val track = Track(
            key = "${s.key}|${s.title}",
            title = s.title,
            artist = s.artists.joinToString(", "),
            source = listOf(s.album, s.device.ifEmpty { s.player }).filter(String::isNotEmpty).joinToString(" · "),
            label = label,
            art = Playing.cover(s),
            durationMs = s.durationMs,
        )
        return NowState(track, withExtras(s), emptyList(), s.playing, s.positionMs, s.heardAt)
    }

    /** The lyrics with one extra under each line, as picked in the web app: the translation, else how to say it. */
    private fun withExtras(s: Session): Lyrics? {
        val l = s.lyrics ?: return null
        val p = runCatching { JSONObject(Prefs(c).extras ?: "{}") }.getOrDefault(JSONObject())
        val translation = p.optBoolean("translation")
        val reading = p.optString("reading", "off")
        if (!translation && reading == "off" && !p.optBoolean("notes")) return l
        if (s.extrasState.isEmpty() || s.extrasState == "failed") Playing.makeExtras(s)
        if (s.extrasState != "ready" || (!translation && reading == "off")) return l
        return l.copy(lines = l.lines.mapIndexed { i, line ->
            val x = s.lineExtras.getOrNull(i) ?: return@mapIndexed line
            val read = when (reading) { "ipa" -> x.ipa; "respell" -> x.respell; else -> "" }
            line.copy(sub = x.translation.takeIf { translation && it.isNotBlank() } ?: read.ifBlank { null })
        })
    }
}
