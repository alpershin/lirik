package io.github.zcag.lirik

import android.app.Activity
import android.graphics.Color
import android.os.Bundle
import android.view.Gravity
import android.view.View
import android.view.WindowManager
import android.widget.FrameLayout
import android.widget.ImageButton
import android.widget.LinearLayout
import io.github.zcag.nowstage.Command
import io.github.zcag.nowstage.StageView
import io.github.zcag.nowstage.R as StageR

/** The now playing stage on the phone: the stage over the whole screen, previous, play or pause and next under it. */
class StageActivity : Activity() {
    private lateinit var stage: StageView
    private lateinit var playPause: ImageButton
    private var watching: AutoCloseable? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        val source = LirikStage(this)
        val dp = resources.displayMetrics.density
        fun button(icon: Int, cmd: Command) = ImageButton(this).apply {
            setImageResource(icon)
            setColorFilter(Color.WHITE)
            background = null
            scaleType = android.widget.ImageView.ScaleType.FIT_CENTER
            val pad = (14 * dp).toInt()
            setPadding(pad, pad, pad, pad)
            layoutParams = LinearLayout.LayoutParams((72 * dp).toInt(), (72 * dp).toInt()).apply { marginStart = (12 * dp).toInt(); marginEnd = (12 * dp).toInt() }
            setOnClickListener { source.command(cmd) }
        }
        playPause = button(StageR.drawable.ns_play, Command.PLAY_PAUSE)
        val bar = LinearLayout(this).apply {
            gravity = Gravity.CENTER
            addView(button(StageR.drawable.ns_prev, Command.PREVIOUS))
            addView(playPause)
            addView(button(StageR.drawable.ns_next, Command.NEXT))
        }
        stage = StageView(this).apply { setBackgroundColor(Color.BLACK) }
        val root = FrameLayout(this)
        root.addView(stage, FrameLayout.LayoutParams(-1, -1))
        root.addView(bar, FrameLayout.LayoutParams(-1, -2, Gravity.BOTTOM))
        root.setOnApplyWindowInsetsListener { _, insets ->
            val sys = insets.getInsets(android.view.WindowInsets.Type.systemBars() or android.view.WindowInsets.Type.displayCutout())
            bar.setPadding(sys.left, 0, sys.right, sys.bottom + (8 * dp).toInt())
            stage.setPadding(sys.left, sys.top, sys.right, sys.bottom + (96 * dp).toInt())
            insets
        }
        setContentView(root)
        stage.source = source
    }

    override fun onStart() {
        super.onStart()
        watching = Playing.listen(this) { playPause.setImageResource(if (Playing.current?.playing == true) StageR.drawable.ns_pause else StageR.drawable.ns_play) }
    }

    override fun onStop() {
        watching?.close()
        watching = null
        super.onStop()
    }
}
