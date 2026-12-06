package io.github.zcag.nowstage

import android.content.Context
import android.graphics.Canvas
import android.graphics.Rect
import android.os.SystemClock
import android.util.AttributeSet
import android.view.GestureDetector
import android.view.MotionEvent
import android.view.View

/** The same stage as a phone View: set [source] and it follows it, redrawing fast only while something moves. */
class StageView @JvmOverloads constructor(ctx: Context, attrs: AttributeSet? = null) : View(ctx, attrs) {
    private val stage = Stage().apply { density = resources.displayMetrics.density; setMode(StageMode.saved(ctx)) }
    private var observing: AutoCloseable? = null

    var source: NowSource? = null
        set(v) { field = v; if (isAttachedToWindow) follow() }

    private val taps = GestureDetector(ctx, object : GestureDetector.SimpleOnGestureListener() {
        override fun onDown(e: MotionEvent) = true
        override fun onSingleTapUp(e: MotionEvent): Boolean {
            when (stage.hit(e.x, e.y)) {
                Stage.Hit.ART -> source?.command(Command.PLAY_PAUSE)
                Stage.Hit.LYRICS -> switchMode()
                null -> return false
            }
            return true
        }
    })

    private fun switchMode() {
        stage.toggleMode(SystemClock.elapsedRealtime())
        StageMode.save(context, stage.mode)
        invalidate()
    }

    private fun follow() {
        observing?.close()
        val s = source ?: return
        stage.update(s.state)
        observing = s.observe { stage.update(it); postInvalidateOnAnimation() }
        invalidate()
    }

    override fun onAttachedToWindow() { super.onAttachedToWindow(); follow() }

    override fun onDetachedFromWindow() { observing?.close(); observing = null; super.onDetachedFromWindow() }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        stage.resize(w, h)
        visibleArea()
    }

    override fun setPadding(left: Int, top: Int, right: Int, bottom: Int) {
        super.setPadding(left, top, right, bottom)
        if (width > 0) { visibleArea(); invalidate() }
    }

    private fun visibleArea() = stage.visible(Rect(paddingLeft, paddingTop, width - paddingRight, height - paddingBottom))

    override fun onDraw(canvas: Canvas) {
        stage.draw(canvas, SystemClock.elapsedRealtime())
        if (stage.animating) postInvalidateOnAnimation() else postInvalidateDelayed(90)
    }

    override fun onTouchEvent(event: MotionEvent) = taps.onTouchEvent(event) || super.onTouchEvent(event)
}
