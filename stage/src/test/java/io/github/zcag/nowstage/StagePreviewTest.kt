package io.github.zcag.nowstage

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.LinearGradient
import android.graphics.Paint
import android.graphics.Rect
import android.graphics.Shader
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.io.File

/**
 * Draws the stage at car and phone sizes in both modes into build/previews, to look at a layout without a head unit.
 * Run with -Pnowstage.previews to keep it out of ordinary test runs.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [35])
class StagePreviewTest {
    private class Size(val name: String, val w: Int, val h: Int, val density: Float, val visible: Rect? = null)

    private val sizes = listOf(
        Size("car480", 800, 480, 1f, Rect(0, 0, 800, 400)),
        Size("car720", 770, 700, 1f),
        Size("car720wide", 1180, 700, 1f),
        Size("car1080", 1190, 1056, 1.5f),
        Size("phone", 720, 1600, 2f, Rect(0, 64, 720, 1340)),
    )

    private fun art(): Bitmap {
        val b = Bitmap.createBitmap(300, 300, Bitmap.Config.ARGB_8888)
        val p = Paint().apply { shader = LinearGradient(0f, 0f, 300f, 300f, Color.rgb(230, 80, 60), Color.rgb(250, 200, 60), Shader.TileMode.CLAMP) }
        Canvas(b).drawRect(0f, 0f, 300f, 300f, p)
        return b
    }

    private fun state(): NowState {
        val lines = listOf(
            "Walking down the old road home", "Every streetlight knows my name", "I keep the radio on low",
            "So I can hear you call again", "", "And if the night won't let me go", "I'll sing it louder than the rain",
            "Every word I never said", "Comes back around the bend",
        ).mapIndexed { i, s -> LyricLine(i * 4000L, s) }
        val t = Track("k", "Streetlight Song", "The Example Band", "Night Drive · Kitchen speaker", art = art(), durationMs = 214_000)
        return NowState(t, Lyrics(lines, timed = true), emptyList(), playing = true, positionMs = 10_000, at = 0)
    }

    @Test fun previews() {
        if (System.getProperty("nowstage.previews") == null) return
        val out = File("build/previews").apply { mkdirs() }
        for (s in sizes) for (m in StageMode.entries) {
            val stage = Stage().apply {
                density = s.density
                setMode(m)
                resize(s.w, s.h)
                s.visible?.let(::visible)
                update(state())
            }
            val b = Bitmap.createBitmap(s.w, s.h, Bitmap.Config.ARGB_8888)
            val c = Canvas(b)
            for (f in 0..120) stage.draw(c, 2_000L + f * 16L)
            File(out, "${s.name}-${m.name.lowercase()}.png").outputStream().use { b.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
    }
}
