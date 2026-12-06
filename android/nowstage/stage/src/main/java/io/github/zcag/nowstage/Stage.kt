package io.github.zcag.nowstage

import android.graphics.Bitmap
import android.graphics.BlendMode
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.LinearGradient
import android.graphics.Paint
import android.graphics.RadialGradient
import android.graphics.Rect
import android.graphics.RectF
import android.graphics.Shader
import android.graphics.Typeface
import android.text.Layout
import android.text.StaticLayout
import android.text.TextPaint
import android.text.TextUtils
import android.util.LruCache
import androidx.core.graphics.ColorUtils
import androidx.palette.graphics.Palette
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.floor
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sin

/**
 * Draws the now playing stage (art, song, progress, up next and scrolling lyrics) on any Canvas: the car's surface
 * or a phone View. Call [update] with new state, [draw] every frame; [animating] says whether the next frame should
 * come soon (a scroll or fade in flight) or can wait.
 */
class Stage {
    enum class Hit { ART, LYRICS }

    private var w = 1
    private var h = 1
    private val area = Rect()
    private var state = NowState()
    private var shownKey: String? = null
    private var changedAt = 0L
    private var lastFrame = 0L
    private var scroll = -0.6f
    private var bg: Bitmap? = null
    private var oldBg: Bitmap? = null
    private var bgKey: Bitmap? = null
    private var artAccent = GOLD
    private val artRect = RectF()
    private val lyricRect = RectF()
    private val layouts = LruCache<String, StaticLayout>(240)
    private val p = Paint(Paint.ANTI_ALIAS_FLAG or Paint.FILTER_BITMAP_FLAG)
    private val fadePaint = Paint()

    var animating = true
        private set

    /** [StageMode.LYRICS] falls back to the song layout while there are no lyrics to show. */
    var mode = StageMode.LYRICS
        private set
    private var modeAt = 0L

    fun toggleMode(now: Long) { setMode(if (mode == StageMode.LYRICS) StageMode.SONG else StageMode.LYRICS, now) }

    fun setMode(m: StageMode, now: Long = 0L) { if (m != mode) { mode = m; modeAt = now } }

    /** Pixels per dp of the target (surface dpi / 160); text never goes below a readable size in dp. */
    var density = 1f

    fun resize(width: Int, height: Int) { w = max(1, width); h = max(1, height); if (area.isEmpty || area.right > w || area.bottom > h) area.set(0, 0, w, h) }

    fun visible(r: Rect) { if (!r.isEmpty) area.set(r) }

    fun update(s: NowState) {
        val key = s.track?.key
        if (key != shownKey) {
            shownKey = key
            changedAt = s.at
            scroll = -0.6f
        }
        if (s.track?.art !== bgKey) {
            bgKey = s.track?.art
            oldBg = bg
            bg = s.track?.art?.let(::blur)
            artAccent = s.track?.art?.let(::paletteAccent) ?: GOLD
        }
        state = s
    }

    private fun blur(b: Bitmap): Bitmap {
        val n = 48
        val src = Bitmap.createScaledBitmap(b.copy(Bitmap.Config.ARGB_8888, false), n, n, true)
        val px = IntArray(n * n)
        src.getPixels(px, 0, n, 0, 0, n, n)
        val tmp = IntArray(n * n)
        repeat(3) {
            boxPass(px, tmp, n, true)
            boxPass(tmp, px, n, false)
        }
        return Bitmap.createBitmap(px, n, n, Bitmap.Config.ARGB_8888)
    }

    private fun boxPass(from: IntArray, to: IntArray, n: Int, horizontal: Boolean) {
        val r = 5
        for (line in 0 until n) for (k in 0 until n) {
            var a = 0; var red = 0; var g = 0; var bl = 0
            for (o in -r..r) {
                val q = (k + o).coerceIn(0, n - 1)
                val c = if (horizontal) from[line * n + q] else from[q * n + line]
                a += c ushr 24; red += (c shr 16) and 255; g += (c shr 8) and 255; bl += c and 255
            }
            val w = 2 * r + 1
            val v = ((a / w) shl 24) or ((red / w) shl 16) or ((g / w) shl 8) or (bl / w)
            if (horizontal) to[line * n + k] = v else to[k * n + line] = v
        }
    }

    fun hit(x: Float, y: Float): Hit? = when {
        artRect.contains(x, y) -> Hit.ART
        lyricRect.contains(x, y) -> Hit.LYRICS
        else -> null
    }

    private val accent get() = brighten(state.accent ?: artAccent)

    fun draw(c: Canvas, now: Long) {
        val dt = if (lastFrame == 0L) 0.016f else ((now - lastFrame) / 1000f).coerceIn(0f, 0.25f)
        lastFrame = now
        val fade = ((now - changedAt) / 650f).coerceIn(0f, 1f)
        val ease = 1 - (1 - fade) * (1 - fade)
        background(c, now, ease)

        val V = RectF(area)
        val wide = V.width() >= V.height() * 1.25f
        val t = state.track
        if (t == null) {
            idle(c, V)
            animating = false
            return
        }
        val pos = state.position(now)
        val switch = ((now - modeAt) / 320f).coerceIn(0f, 1f)
        val contentAlpha = (ease * (1 - (1 - switch) * (1 - switch)) * 255).toInt()
        val lyricsMoving = when {
            mode == StageMode.LYRICS && lyricsShown() -> lyricsLayout(c, V, t, pos, contentAlpha, dt)
            wide -> wideLayout(c, V, t, pos, contentAlpha, dt)
            else -> narrowLayout(c, V, t, pos, contentAlpha, dt)
        }
        animating = fade < 1f || switch < 1f || lyricsMoving
    }

    private fun background(c: Canvas, now: Long, ease: Float) {
        c.drawColor(Color.rgb(9, 9, 12))
        val dst = RectF(-w * 0.1f, -h * 0.1f, w * 1.1f, h * 1.1f)
        oldBg?.takeIf { ease < 1f }?.let { p.alpha = ((1 - ease) * 150).toInt(); c.drawBitmap(it, null, dst, p) }
        bg?.let { p.alpha = (ease * 150).toInt(); c.drawBitmap(it, null, dst, p) }
        p.alpha = 255
        p.color = Color.argb(70, 0, 0, 0)
        c.drawRect(0f, 0f, w.toFloat(), h.toFloat(), p)
        val tt = now / 1000f
        val a = accent
        p.shader = RadialGradient(w * (0.22f + 0.12f * sin(tt * 0.21f)), h * (0.28f + 0.14f * cos(tt * 0.17f)), max(w, h) * 0.7f,
            ColorUtils.setAlphaComponent(a, 70), Color.TRANSPARENT, Shader.TileMode.CLAMP)
        c.drawRect(0f, 0f, w.toFloat(), h.toFloat(), p)
        p.shader = RadialGradient(w * (0.85f + 0.08f * cos(tt * 0.13f)), h * (0.9f + 0.1f * sin(tt * 0.19f)), max(w, h) * 0.6f,
            ColorUtils.setAlphaComponent(ColorUtils.blendARGB(a, Color.BLUE, 0.35f), 40), Color.TRANSPARENT, Shader.TileMode.CLAMP)
        c.drawRect(0f, 0f, w.toFloat(), h.toFloat(), p)
        p.shader = LinearGradient(0f, 0f, 0f, h.toFloat(), Color.argb(90, 0, 0, 0), Color.argb(170, 0, 0, 0), Shader.TileMode.CLAMP)
        c.drawRect(0f, 0f, w.toFloat(), h.toFloat(), p)
        p.shader = null
    }

    private fun idle(c: Canvas, V: RectF) {
        val l = lay("Nothing playing", V.width() * 0.8f, V.height() * 0.07f, BOLD, 1, Layout.Alignment.ALIGN_CENTER)
        l.paint.color = Color.argb(200, 255, 255, 255)
        put(c, l, V.centerX() - l.width / 2f, V.centerY() - l.height / 2f)
    }

    /** Lyrics first: a slim header (art, song, time) and a hairline of progress, then the lyrics as large as the area allows. */
    private fun lyricsLayout(c: Canvas, V: RectF, t: Track, pos: Long, alpha: Int, dt: Float): Boolean {
        val pad = min(V.width(), V.height()) * 0.05f
        val hh = max(min(V.height() * 0.12f, V.width() * 0.13f), density * 44f)
        artRect.set(V.left + pad, V.top + pad * 0.8f, V.left + pad + hh, V.top + pad * 0.8f + hh)
        drawArt(c, t, artRect, alpha)
        val tx = artRect.right + pad * 0.6f
        val timeW = if (t.durationMs > 0) hh * 1.9f else 0f
        val tw = V.right - pad - tx - timeW
        val titleSize = hh * 0.36f
        val sub = listOf(t.artist, t.source).filter(String::isNotEmpty).joinToString("  ·  ")
        val subSize = hh * 0.24f
        val blockH = titleSize * 1.25f + if (sub.isEmpty()) 0f else subSize * 1.3f
        var y = artRect.centerY() - blockH / 2
        y = text(c, t.title, tx, y, tw, titleSize, BOLD, 1, Color.WHITE, alpha)
        if (sub.isNotEmpty()) text(c, sub, tx, y, tw, subSize, REGULAR, 1, 0xC8FFFFFF.toInt(), alpha)
        if (t.durationMs > 0) {
            text(c, clock(pos) + " / " + clock(t.durationMs), V.right - pad - timeW, artRect.centerY() - subSize * 0.65f, timeW, subSize, MEDIUM, 1,
                0xA0FFFFFF.toInt(), alpha, align = Layout.Alignment.ALIGN_OPPOSITE)
            bar(c, V.left + pad, artRect.bottom + pad * 0.6f, V.width() - 2 * pad, max(3f, density * 2.5f), pos, t.durationMs, alpha)
        }
        lyricRect.set(V.left + pad, artRect.bottom + pad * 1.1f, V.right - pad, V.bottom)
        return lyricsOrSchedule(c, lyricRect, t, pos, min(lyricRect.height() * 0.2f, lyricRect.width() * if (V.height() > V.width()) 0.125f else 0.1f), alpha, dt)
    }

    private fun wideLayout(c: Canvas, V: RectF, t: Track, pos: Long, alpha: Int, dt: Float): Boolean {
        val pad = V.height() * 0.06f
        val leftW = min(V.height() * 0.64f, V.width() * 0.4f)
        val art = min(leftW, V.height() * 0.44f)
        artRect.set(V.left + pad, V.top + pad, V.left + pad + art, V.top + pad + art)
        drawArt(c, t, artRect, alpha)
        var y = artRect.bottom + pad * 0.55f
        val tw = leftW
        y = text(c, t.title, artRect.left, y, tw, V.height() * 0.052f, BOLD, 2, Color.WHITE, alpha)
        if (t.artist.isNotEmpty()) y = text(c, t.artist, artRect.left, y + V.height() * 0.006f, tw, V.height() * 0.034f, REGULAR, 1, 0xD0FFFFFF.toInt(), alpha)
        val src = listOfNotNull(t.source.ifEmpty { null }, t.label.takeIf { lyricsShown() }).joinToString("  ·  ").uppercase()
        if (src.isNotEmpty()) y = text(c, src, artRect.left, y + V.height() * 0.012f, tw, V.height() * 0.022f, MEDIUM, 1, accent, alpha, 0.14f)
        if (t.durationMs > 0) progress(c, artRect.left, y + V.height() * 0.03f, tw, V.height(), pos, t.durationMs, alpha)
        if (lyricsShown()) state.upNext.firstOrNull()?.let { upNext(c, it, artRect.left, V.bottom - pad - V.height() * 0.07f, tw, V.height(), alpha) }

        lyricRect.set(V.left + pad * 2 + leftW, V.top, V.right - pad, V.bottom)
        return lyricsOrSchedule(c, lyricRect, t, pos, min(V.height() * 0.1f, lyricRect.width() * 0.11f), alpha, dt)
    }

    private fun narrowLayout(c: Canvas, V: RectF, t: Track, pos: Long, alpha: Int, dt: Float): Boolean {
        val pad = min(V.width(), V.height()) * 0.05f
        val art = min(V.height() * 0.2f, V.width() * 0.26f)
        artRect.set(V.left + pad, V.top + pad, V.left + pad + art, V.top + pad + art)
        drawArt(c, t, artRect, alpha)
        val tx = artRect.right + pad * 0.8f
        val tw = V.right - pad - tx
        var y = artRect.top + art * 0.06f
        y = text(c, t.title, tx, y, tw, art * 0.24f, BOLD, 2, Color.WHITE, alpha)
        if (t.artist.isNotEmpty()) y = text(c, t.artist, tx, y + art * 0.02f, tw, art * 0.16f, REGULAR, 1, 0xD0FFFFFF.toInt(), alpha)
        val src = listOfNotNull(t.source.ifEmpty { null }, t.label.takeIf { lyricsShown() }).joinToString("  ·  ").uppercase()
        if (src.isNotEmpty()) text(c, src, tx, y + art * 0.04f, tw, art * 0.11f, MEDIUM, 1, accent, alpha, 0.14f)
        var top = artRect.bottom + pad * 0.8f
        if (t.durationMs > 0) {
            progress(c, V.left + pad, top, V.width() - 2 * pad, V.height(), pos, t.durationMs, alpha)
            top += V.height() * 0.045f + pad * 0.6f
        }
        var bottom = V.bottom - pad * 0.5f
        val next = state.upNext.firstOrNull()
        if (next != null && lyricsShown()) {
            val nh = max(V.height() * 0.06f, density * 40f)
            p.color = Color.argb((alpha * 0.12f).toInt(), 255, 255, 255)
            c.drawRect(V.left + pad, bottom - nh - pad * 0.3f, V.right - pad, bottom - nh - pad * 0.3f + max(1f, density), p)
            upNext(c, next, V.left + pad, bottom - nh, V.width() - 2 * pad, V.height(), alpha)
            bottom -= nh + pad * 0.5f
        }
        lyricRect.set(V.left + pad, top, V.right - pad, bottom)
        return lyricsOrSchedule(c, lyricRect, t, pos, min(V.height() * 0.085f, V.width() * 0.11f), alpha, dt)
    }

    private fun drawArt(c: Canvas, t: Track, r: RectF, alpha: Int) {
        val radius = r.width() * 0.06f
        p.alpha = alpha
        p.color = ColorUtils.setAlphaComponent(accent, (alpha * 0.45f).toInt())
        p.setShadowLayer(r.width() * 0.12f, 0f, r.width() * 0.03f, ColorUtils.setAlphaComponent(accent, (alpha * 0.5f).toInt()))
        c.drawRoundRect(r, radius, radius, p)
        p.clearShadowLayer()
        val art = t.art
        if (art != null) {
            c.save()
            val path = android.graphics.Path().apply { addRoundRect(r, radius, radius, android.graphics.Path.Direction.CW) }
            c.clipPath(path)
            p.color = Color.rgb(16, 16, 20); p.alpha = alpha
            c.drawRect(r, p)
            p.alpha = alpha
            c.drawBitmap(art, null, fit(art, r), p)
            c.restore()
        } else {
            p.color = ColorUtils.blendARGB(accent, Color.BLACK, 0.6f); p.alpha = alpha
            c.drawRoundRect(r, radius, radius, p)
            text(c, "♪", r.left, r.centerY() - r.height() * 0.25f, r.width(), r.height() * 0.4f, BOLD, 1, Color.WHITE, alpha, align = Layout.Alignment.ALIGN_CENTER)
        }
        if (!state.playing) {
            p.color = Color.argb((alpha * 0.55f).toInt(), 0, 0, 0)
            c.drawRoundRect(r, radius, radius, p)
            val s = r.width() * 0.09f
            p.color = Color.argb(alpha, 255, 255, 255)
            c.drawRoundRect(r.centerX() - s * 1.1f, r.centerY() - s * 1.4f, r.centerX() - s * 0.3f, r.centerY() + s * 1.4f, s * 0.2f, s * 0.2f, p)
            c.drawRoundRect(r.centerX() + s * 0.3f, r.centerY() - s * 1.4f, r.centerX() + s * 1.1f, r.centerY() + s * 1.4f, s * 0.2f, s * 0.2f, p)
        }
        p.alpha = 255
    }

    private fun progress(c: Canvas, x: Float, y: Float, width: Float, vh: Float, pos: Long, dur: Long, alpha: Int) {
        bar(c, x, y, width, max(4f, vh * 0.008f), pos, dur, alpha)
        val sz = vh * 0.022f
        text(c, clock(pos), x, y + vh * 0.018f, width / 2, sz, MEDIUM, 1, 0xA0FFFFFF.toInt(), alpha)
        text(c, "-" + clock(max(0, dur - pos)), x + width / 2, y + vh * 0.018f, width / 2, sz, MEDIUM, 1, 0xA0FFFFFF.toInt(), alpha, align = Layout.Alignment.ALIGN_OPPOSITE)
    }

    private fun bar(c: Canvas, x: Float, y: Float, width: Float, hgt: Float, pos: Long, dur: Long, alpha: Int) {
        val f = (pos.toFloat() / dur).coerceIn(0f, 1f)
        p.color = Color.argb((alpha * 0.22f).toInt(), 255, 255, 255)
        c.drawRoundRect(x, y, x + width, y + hgt, hgt / 2, hgt / 2, p)
        p.color = ColorUtils.setAlphaComponent(accent, alpha)
        c.drawRoundRect(x, y, x + max(hgt, width * f), y + hgt, hgt / 2, hgt / 2, p)
    }

    private fun upNext(c: Canvas, n: Track, x: Float, y: Float, width: Float, vh: Float, alpha: Int) {
        val head = "UP NEXT" + n.timing().ifEmpty { null }?.let { "  ·  $it" }.orEmpty()
        val yy = text(c, head, x, y, width, vh * 0.021f, MEDIUM, 1, accent, alpha, 0.16f)
        text(c, n.line(), x, yy + vh * 0.006f, width, vh * 0.03f, REGULAR, 1, 0xE0FFFFFF.toInt(), alpha)
    }

    private fun lyricsShown() = state.showLyrics && state.lyrics?.lines?.isNotEmpty() == true

    private fun lyricsOrSchedule(c: Canvas, r: RectF, t: Track, pos: Long, base: Float, alpha: Int, dt: Float): Boolean {
        val l = state.lyrics
        if (lyricsShown() && l != null) return lyrics(c, r, l, t, pos, base, alpha, dt)
        schedule(c, r, t, base, alpha)
        return false
    }

    private fun lyrics(c: Canvas, r: RectF, l: Lyrics, t: Track, pos: Long, base: Float, alpha: Int, dt: Float): Boolean {
        @Suppress("NAME_SHADOWING") val base = max(base, density * 28f)
        val target = if (l.timed) l.index(pos).let { if (it < 0) -0.7f else it.toFloat() } else l.estimate(pos, t.durationMs)
        if (abs(target - scroll) > 6) scroll = target
        scroll += (target - scroll) * (1 - exp(-dt / 0.2f))
        val moving = abs(target - scroll) > 0.002f
        if (!moving) scroll = target
        val f = scroll

        val width = r.width()
        val gap = base * 0.38f
        fun scaleOf(i: Int) = if (!l.timed) 0.8f else 1f - (1f - SMALL) * min(abs(i - f), 1f)
        fun layOf(i: Int, sc: Float): StaticLayout = lay(l.lines[i].text.ifBlank { "♪" }, when { !l.timed -> width / 0.8f; sc > 0.86f -> width; else -> width / 0.86f }, base, BOLD, 4)
        val lays = l.lines.indices.map { layOf(it, scaleOf(it)) }
        fun subOf(i: Int) = l.lines[i].sub?.takeIf { it.isNotBlank() }?.let { lay(it, width, base * 0.5f, REGULAR, 3) }
        fun subShown(i: Int) = if (!l.timed) 1f else (1f - abs(i - f) * 2f).coerceIn(0f, 1f)
        val subs = l.lines.indices.map(::subOf)
        val tops = FloatArray(l.lines.size)
        val hs = FloatArray(l.lines.size)
        var acc = 0f
        for (i in l.lines.indices) {
            val sc = scaleOf(i)
            val extra = if (speakerShown(l, i) != null) base * 0.46f else 0f
            tops[i] = acc + extra
            hs[i] = lays[i].height * sc + (subs[i]?.let { (it.height + base * 0.12f) * subShown(i) } ?: 0f)
            acc += extra + hs[i] + gap * (0.6f + 0.4f * sc)
        }
        fun center(i: Int) = tops[i] + hs[i] / 2
        val cy = when {
            f <= 0f -> center(0) + f * (hs[0] + gap)
            f >= l.lines.size - 1 -> center(l.lines.size - 1)
            else -> { val i = floor(f).toInt(); center(i) + (center(i + 1) - center(i)) * (f - i) }
        }
        val dy = r.top + r.height() * 0.4f - cy

        val saved = c.saveLayer(r.left - base, r.top, r.right + base, r.bottom, null)
        for (i in l.lines.indices) {
            val top = tops[i] + dy
            if (top > r.bottom || top + hs[i] < r.top) continue
            val d = abs(i - f)
            val past = i < f
            var a = if (!l.timed) 0.86f else if (d < 1) 1f - 0.5f * d else max(0.14f, 0.5f - (d - 1) * 0.13f)
            if (past && l.timed && d >= 0.5f) a *= 0.75f
            val sc = scaleOf(i)
            speakerShown(l, i)?.let { sp ->
                text(c, sp.uppercase(), r.left, top - base * 0.44f, width, base * 0.3f, MEDIUM, 1, accent, (alpha * max(a, 0.45f)).toInt(), 0.14f)
            }
            val lay = lays[i]
            lay.paint.color = Color.WHITE
            lay.paint.alpha = (alpha * a).toInt()
            val lit = if (l.timed) (1 - d * 1.6f).coerceIn(0f, 1f) else 0f
            if (lit > 0f) lay.paint.setShadowLayer(base * 0.55f, 0f, 0f, ColorUtils.setAlphaComponent(accent, (alpha * 0.7f * lit).toInt()))
            else lay.paint.setShadowLayer(base * 0.12f, 0f, base * 0.04f, Color.argb((alpha * 0.5f * a).toInt(), 0, 0, 0))
            c.save()
            c.translate(r.left, top)
            c.scale(sc, sc, 0f, 0f)
            lay.draw(c)
            c.restore()
            lay.paint.clearShadowLayer()
            val sub = subs[i]
            val k = subShown(i)
            if (sub != null && k > 0f) {
                sub.paint.color = Color.WHITE
                sub.paint.alpha = (alpha * 0.78f * k * a).toInt()
                put(c, sub, r.left, top + lay.height * sc + base * 0.12f)
            }
        }
        val fadeH = r.height() * 0.2f
        fadePaint.blendMode = BlendMode.DST_IN
        fadePaint.shader = LinearGradient(0f, r.top, 0f, r.top + fadeH, Color.TRANSPARENT, Color.BLACK, Shader.TileMode.CLAMP)
        c.drawRect(r.left - base, r.top, r.right + base, r.top + fadeH, fadePaint)
        fadePaint.shader = LinearGradient(0f, r.bottom - fadeH, 0f, r.bottom, Color.BLACK, Color.TRANSPARENT, Shader.TileMode.CLAMP)
        c.drawRect(r.left - base, r.bottom - fadeH, r.right + base, r.bottom, fadePaint)
        c.restoreToCount(saved)

        val note = if (l.timed) null else "Lyrics not timed to this cut"
        note?.let { text(c, it, r.left, r.bottom - base * 0.55f, width, base * 0.3f, REGULAR, 1, 0x80FFFFFF.toInt(), alpha) }
        return moving
    }

    private fun speakerShown(l: Lyrics, i: Int): String? {
        val sp = l.lines[i].speaker ?: return null
        return if (i > 0 && l.lines[i - 1].speaker == sp) null else sp
    }

    /** No lyrics on screen: the song is already in the header, so this is what kind of item it is and what follows. */
    private fun schedule(c: Canvas, r: RectF, t: Track, base0: Float, alpha: Int) {
        val base = max(base0, density * 26f)
        var y = r.top + r.height() * 0.08f
        val label = when {
            !state.showLyrics -> "Lyrics hidden"
            t.label != null -> t.label
            state.lyrics?.lines?.isEmpty() == true -> "No lyrics for this one"
            else -> "On air"
        }
        y = text(c, label, r.left, y, r.width(), base * 0.95f, BOLD, 2, ColorUtils.setAlphaComponent(accent, 235), alpha) + base * 0.9f
        val next = state.upNext.take(4)
        if (next.isEmpty()) return
        y = text(c, "COMING UP", r.left, y, r.width(), base * 0.34f, MEDIUM, 1, 0x90FFFFFF.toInt(), alpha, 0.18f) + base * 0.35f
        for ((i, n) in next.withIndex()) {
            if (y > r.bottom - base * 1.4f) break
            val big = i == 0
            val size = if (big) base * 0.72f else base * 0.5f
            p.color = ColorUtils.setAlphaComponent(accent, if (big) alpha else alpha / 2)
            c.drawCircle(r.left + base * 0.14f, y + size * 0.62f, base * (if (big) 0.11f else 0.08f), p)
            val yy = text(c, n.line(), r.left + base * 0.5f, y, r.width() - base * 0.5f, size, if (big) BOLD else REGULAR, 2,
                if (big) Color.WHITE else 0xD8FFFFFF.toInt(), alpha)
            y = text(c, n.timing(), r.left + base * 0.5f, yy + base * 0.04f, r.width(), base * 0.32f, REGULAR, 1, 0x90FFFFFF.toInt(), alpha) + base * 0.42f
        }
    }

    private fun text(c: Canvas, s: String, x: Float, y: Float, width: Float, size: Float, face: Typeface, lines: Int, color: Int, alpha: Int,
                     spacing: Float = 0f, align: Layout.Alignment = Layout.Alignment.ALIGN_NORMAL): Float {
        if (s.isEmpty() || width <= 4) return y
        val l = lay(s, width, max(size, minText(face, spacing)), face, lines, align, spacing)
        l.paint.color = color
        l.paint.alpha = Color.alpha(color) * alpha / 255
        put(c, l, x, y)
        return y + l.height
    }

    private fun minText(face: Typeface, spacing: Float) = density * when {
        spacing > 0f -> 11f
        face === BOLD -> 18f
        else -> 14f
    }

    private fun put(c: Canvas, l: StaticLayout, x: Float, y: Float) { c.save(); c.translate(x, y); l.draw(c); c.restore() }

    private fun lay(s: String, width: Float, size: Float, face: Typeface, lines: Int, align: Layout.Alignment = Layout.Alignment.ALIGN_NORMAL, spacing: Float = 0f): StaticLayout {
        val k = "$s|${width.toInt()}|${size.toInt()}|${System.identityHashCode(face)}|$lines|$align|$spacing"
        layouts.get(k)?.let { return it }
        val tp = TextPaint(Paint.ANTI_ALIAS_FLAG).apply { textSize = size; typeface = face; letterSpacing = spacing }
        return StaticLayout.Builder.obtain(s, 0, s.length, tp, width.toInt())
            .setAlignment(align).setMaxLines(lines).setEllipsize(TextUtils.TruncateAt.END)
            .setLineSpacing(0f, 1.04f).setBreakStrategy(Layout.BREAK_STRATEGY_BALANCED).build()
            .also { layouts.put(k, it) }
    }

    private fun fit(b: Bitmap, box: RectF): RectF {
        val s = max(box.width() / b.width, box.height() / b.height)
        val bw = b.width * s
        val bh = b.height * s
        return RectF(box.centerX() - bw / 2, box.centerY() - bh / 2, box.centerX() + bw / 2, box.centerY() + bh / 2)
    }

    private fun clock(ms: Long): String { val s = ms / 1000; return "%d:%02d".format(s / 60, s % 60) }


    companion object {
        private val BOLD = Typeface.create("sans-serif-condensed", Typeface.BOLD)
        private val MEDIUM = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        private val REGULAR = Typeface.create("sans-serif", Typeface.NORMAL)
        private const val GOLD = 0xFFE8B04B.toInt()
        private const val SMALL = 0.66f

        fun paletteAccent(b: Bitmap): Int {
            val pal = Palette.from(b).maximumColorCount(16).generate()
            return (pal.vibrantSwatch ?: pal.lightVibrantSwatch ?: pal.dominantSwatch)?.rgb ?: GOLD
        }

        fun brighten(color: Int): Int {
            val hsl = FloatArray(3)
            ColorUtils.colorToHSL(color, hsl)
            hsl[2] = hsl[2].coerceIn(0.58f, 0.74f)
            hsl[1] = max(hsl[1], 0.55f)
            return ColorUtils.HSLToColor(hsl)
        }
    }
}
