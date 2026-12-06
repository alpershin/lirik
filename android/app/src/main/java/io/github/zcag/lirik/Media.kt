package io.github.zcag.lirik

import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.media.AudioManager
import android.media.MediaMetadata
import android.media.session.MediaController
import android.media.session.MediaSession
import android.media.session.MediaSessionManager
import android.media.session.PlaybackState
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Base64
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.time.Instant

/**
 * What every app plays on the phone (its media sessions, which notification access lets the listener read), as the
 * report hook takes them. A change in any session asks the reporter to post; a command runs on one through its
 * transport controls.
 */
object Media {
    private val main = Handler(Looper.getMainLooper())
    private var mgr: MediaSessionManager? = null
    private var listener: MediaSessionManager.OnActiveSessionsChangedListener? = null
    private val watched = LinkedHashMap<MediaSession.Token, Pair<MediaController, MediaController.Callback>>()
    private val covers = HashMap<String, String>()

    fun start(l: Listener) {
        if (mgr != null) return
        val c = l.applicationContext
        val m = c.getSystemService(MediaSessionManager::class.java)
        val cn = ComponentName(c, Listener::class.java)
        val changed = MediaSessionManager.OnActiveSessionsChangedListener { watch(c, it.orEmpty()) }
        runCatching {
            m.addOnActiveSessionsChangedListener(changed, cn, main)
            mgr = m
            listener = changed
            watch(c, m.getActiveSessions(cn))
        }
        Reporter.start(c)
    }

    fun stop() {
        listener?.let { l -> runCatching { mgr?.removeOnActiveSessionsChangedListener(l) } }
        mgr = null
        listener = null
        synchronized(watched) {
            watched.values.forEach { (ctl, cb) -> ctl.unregisterCallback(cb) }
            watched.clear()
        }
        Reporter.soon()
    }

    private fun watch(c: Context, list: List<MediaController>) {
        synchronized(watched) {
            val now = list.associateBy { it.sessionToken }
            watched.keys.filter { it !in now }.forEach { t -> watched.remove(t)?.let { (ctl, cb) -> ctl.unregisterCallback(cb) } }
            for ((t, ctl) in now) if (t !in watched) {
                val cb = object : MediaController.Callback() {
                    override fun onPlaybackStateChanged(state: PlaybackState?) = Reporter.soon()
                    override fun onMetadataChanged(metadata: MediaMetadata?) = Reporter.soon()
                    override fun onSessionDestroyed() = Reporter.soon()
                }
                ctl.registerCallback(cb, main)
                watched[t] = ctl to cb
            }
        }
        Reporter.soon()
    }

    private fun controllers() = synchronized(watched) { watched.values.map { it.first } }

    private fun id(ctl: MediaController) = "${ctl.packageName}/${ctl.sessionToken.hashCode()}"

    private fun label(c: Context, pkg: String) = runCatching {
        c.packageManager.getApplicationLabel(c.packageManager.getApplicationInfo(pkg, PackageManager.ApplicationInfoFlags.of(0))).toString()
    }.getOrDefault(pkg)

    /** Every session that has something to show, in the report hook's form. */
    fun sessions(c: Context): JSONArray {
        val out = JSONArray()
        val audio = c.getSystemService(AudioManager::class.java)
        for (ctl in controllers()) {
            val m = ctl.metadata ?: continue
            val title = m.getString(MediaMetadata.METADATA_KEY_TITLE) ?: m.getString(MediaMetadata.METADATA_KEY_DISPLAY_TITLE) ?: continue
            val st = ctl.playbackState ?: continue
            if (st.state == PlaybackState.STATE_NONE || st.state == PlaybackState.STATE_STOPPED || st.state == PlaybackState.STATE_ERROR) continue
            val playing = st.state in setOf(PlaybackState.STATE_PLAYING, PlaybackState.STATE_BUFFERING, PlaybackState.STATE_FAST_FORWARDING, PlaybackState.STATE_REWINDING)
            val at = if (st.lastPositionUpdateTime > 0) System.currentTimeMillis() - (SystemClock.elapsedRealtime() - st.lastPositionUpdateTime) else System.currentTimeMillis()
            val artist = m.getString(MediaMetadata.METADATA_KEY_ARTIST) ?: m.getString(MediaMetadata.METADATA_KEY_ALBUM_ARTIST).orEmpty()
            val track = JSONObject()
                .put("title", title)
                .put("artists", JSONArray(listOf(artist).filter { it.isNotEmpty() }))
                .put("album", m.getString(MediaMetadata.METADATA_KEY_ALBUM).orEmpty())
                .put("durationMs", m.getLong(MediaMetadata.METADATA_KEY_DURATION).coerceAtLeast(0))
            cover(ctl.packageName, title, artist, m)?.let { track.put("art", it) }
            val o = JSONObject()
                .put("id", id(ctl))
                .put("player", label(c, ctl.packageName))
                .put("app", ctl.packageName)
                .put("device", Build.MODEL)
                .put("deviceKind", "phone")
                .put("playing", playing)
                .put("positionMs", st.position.coerceAtLeast(0))
                .put("at", Instant.ofEpochMilli(at).toString())
                .put("track", track)
                .put("can", JSONArray(can(st.actions)))
            ctl.playbackInfo?.takeIf { it.playbackType == MediaController.PlaybackInfo.PLAYBACK_TYPE_LOCAL }?.let {
                val max = audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC).coerceAtLeast(1)
                o.put("volume", audio.getStreamVolume(AudioManager.STREAM_MUSIC) * 100 / max)
            } ?: ctl.playbackInfo?.let { if (it.maxVolume > 0) o.put("volume", it.currentVolume * 100 / it.maxVolume) }
            out.put(o)
        }
        return out
    }

    private fun can(actions: Long) = buildList {
        fun has(a: Long) = actions and a != 0L
        if (has(PlaybackState.ACTION_PLAY) || has(PlaybackState.ACTION_PLAY_PAUSE)) add("play")
        if (has(PlaybackState.ACTION_PAUSE) || has(PlaybackState.ACTION_PLAY_PAUSE)) add("pause")
        if (has(PlaybackState.ACTION_SKIP_TO_NEXT)) add("next")
        if (has(PlaybackState.ACTION_SKIP_TO_PREVIOUS)) add("previous")
        if (has(PlaybackState.ACTION_SEEK_TO)) add("seek")
        add("volume")
    }

    /** The cover as a small JPEG data: address, made once per song. */
    private fun cover(pkg: String, title: String, artist: String, m: MediaMetadata): String? {
        val key = "$pkg\u001f$title\u001f$artist"
        synchronized(covers) { covers[key] }?.let { return it }
        val b: Bitmap = m.getBitmap(MediaMetadata.METADATA_KEY_ART) ?: m.getBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART)
            ?: m.getBitmap(MediaMetadata.METADATA_KEY_DISPLAY_ICON) ?: return null
        val scale = 320f / maxOf(b.width, b.height)
        val small = if (scale < 1) Bitmap.createScaledBitmap(b, (b.width * scale).toInt(), (b.height * scale).toInt(), true) else b
        val bytes = ByteArrayOutputStream().also { small.compress(Bitmap.CompressFormat.JPEG, 82, it) }.toByteArray()
        val url = "data:image/jpeg;base64," + Base64.encodeToString(bytes, Base64.NO_WRAP)
        synchronized(covers) { if (covers.size > 20) covers.clear(); covers[key] = url }
        return url
    }

    /** Runs a command lirik sent on the session it names. */
    fun control(c: Context, session: String, cmd: JSONObject) {
        val ctl = controllers().firstOrNull { id(it) == session } ?: return
        val t = ctl.transportControls
        when (cmd.optString("op")) {
            "play" -> t.play()
            "pause" -> t.pause()
            "next" -> t.skipToNext()
            "previous" -> t.skipToPrevious()
            "seek" -> t.seekTo(cmd.optLong("positionMs"))
            "volume" -> {
                val v = cmd.optInt("volume").coerceIn(0, 100)
                val info = ctl.playbackInfo
                if (info != null && info.playbackType == MediaController.PlaybackInfo.PLAYBACK_TYPE_REMOTE) ctl.setVolumeTo(v * info.maxVolume / 100, 0)
                else c.getSystemService(AudioManager::class.java).let { a -> a.setStreamVolume(AudioManager.STREAM_MUSIC, v * a.getStreamMaxVolume(AudioManager.STREAM_MUSIC) / 100, 0) }
            }
        }
        main.postDelayed({ Reporter.soon() }, 400)
    }
}
