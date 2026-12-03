package io.github.zcag.nowstage

import android.graphics.Rect
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import android.view.Choreographer
import android.view.Surface
import androidx.car.app.AppManager
import androidx.car.app.CarContext
import androidx.car.app.Screen
import androidx.car.app.SurfaceCallback
import androidx.car.app.SurfaceContainer
import androidx.car.app.model.Action
import androidx.car.app.model.ActionStrip
import androidx.car.app.model.CarIcon
import androidx.car.app.model.ItemList
import androidx.car.app.model.ListTemplate
import androidx.car.app.model.Row
import androidx.car.app.model.Template
import androidx.car.app.navigation.model.MapWithContentTemplate
import androidx.car.app.navigation.model.NavigationTemplate
import androidx.core.graphics.drawable.IconCompat
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner

/**
 * The car's now playing stage: [Stage] drawn straight onto the head unit's surface, with play/pause, previous and next
 * in the action strip and the first of [extra] after them. [fullWidth] (a NavigationTemplate) gives the stage the whole
 * app area; otherwise a MapWithContentTemplate shows [panel] beside it (default: up next, with fixed row titles so
 * each update is a refresh).
 */
open class StageScreen(
    ctx: CarContext,
    private val source: NowSource,
    private val extra: List<Action> = emptyList(),
    private val panel: ((NowState) -> Template)? = null,
    private val fullWidth: Boolean = true,
) : Screen(ctx), SurfaceCallback, DefaultLifecycleObserver {
    private val stage = Stage()
    private val main = Handler(Looper.getMainLooper())
    private var surface: Surface? = null
    private var observing: AutoCloseable? = null
    private var running = false
    private var queued = false
    private var lastTemplateKey = ""

    init { lifecycle.addObserver(this) }

    override fun onCreate(owner: LifecycleOwner) {
        stage.setMode(StageMode.saved(carContext))
        carContext.getCarService(AppManager::class.java).setSurfaceCallback(this)
    }

    override fun onStart(owner: LifecycleOwner) {
        stage.update(source.state)
        observing = source.observe { s ->
            stage.update(s)
            val k = templateKey(s)
            if (k != lastTemplateKey) { lastTemplateKey = k; invalidate() }
            frameSoon()
        }
        running = true
        frameSoon()
    }

    override fun onStop(owner: LifecycleOwner) {
        running = false
        observing?.close()
        observing = null
    }

    override fun onDestroy(owner: LifecycleOwner) {
        carContext.getCarService(AppManager::class.java).setSurfaceCallback(null)
    }

    override fun onSurfaceAvailable(container: SurfaceContainer) {
        surface = container.surface
        if (container.dpi > 0) stage.density = container.dpi / 160f
        stage.resize(container.width, container.height)
        frameSoon()
    }

    override fun onVisibleAreaChanged(visibleArea: Rect) { stage.visible(visibleArea); frameSoon() }

    override fun onSurfaceDestroyed(container: SurfaceContainer) { surface = null }

    override fun onClick(x: Float, y: Float) {
        when (stage.hit(x, y)) {
            Stage.Hit.ART -> source.command(Command.PLAY_PAUSE)
            Stage.Hit.LYRICS -> switchMode()
            null -> {}
        }
    }

    private val frame = Choreographer.FrameCallback {
        queued = false
        render()
        if (!running) return@FrameCallback
        if (stage.animating) frameSoon() else main.postDelayed(::frameSoon, IDLE_MS)
    }

    private fun switchMode() {
        stage.toggleMode(SystemClock.elapsedRealtime())
        StageMode.save(carContext, stage.mode)
        frameSoon()
    }

    private fun frameSoon() {
        if (queued || !running) return
        queued = true
        main.removeCallbacksAndMessages(null)
        Choreographer.getInstance().postFrameCallback(frame)
    }

    private fun render() {
        val s = surface ?: return
        if (!s.isValid) return
        val c = runCatching { s.lockHardwareCanvas() }.getOrElse { Log.w(TAG, "lock: ${it.message}"); return }
        try { stage.draw(c, SystemClock.elapsedRealtime()) } finally { s.unlockCanvasAndPost(c) }
    }

    private fun templateKey(s: NowState) = "${s.playing}|${s.showLyrics}|${s.upNext.take(3).joinToString { it.key }}|${s.track?.key}"

    private fun icon(res: Int) = CarIcon.Builder(IconCompat.createWithResource(carContext, res)).build()

    override fun onGetTemplate(): Template {
        val s = source.state
        lastTemplateKey = templateKey(s)
        val strip = ActionStrip.Builder()
            .addAction(Action.Builder().setIcon(icon(if (s.playing) R.drawable.ns_pause else R.drawable.ns_play)).setOnClickListener { source.command(Command.PLAY_PAUSE) }.build())
            .addAction(Action.Builder().setIcon(icon(R.drawable.ns_prev)).setOnClickListener { source.command(Command.PREVIOUS) }.build())
            .addAction(Action.Builder().setIcon(icon(R.drawable.ns_next)).setOnClickListener { source.command(Command.NEXT) }.build())
        extra.take(1).forEach(strip::addAction)
        if (fullWidth) return NavigationTemplate.Builder().setActionStrip(strip.build()).build()
        return MapWithContentTemplate.Builder()
            .setContentTemplate(panel?.invoke(s) ?: upNextPanel(s))
            .setActionStrip(strip.build())
            .build()
    }

    private fun upNextPanel(s: NowState): Template {
        val list = ItemList.Builder()
        val names = listOf("Next", "Then", "Later")
        for ((i, name) in names.withIndex()) {
            val n = s.upNext.getOrNull(i)
            list.addItem(Row.Builder().setTitle(name)
                .addText(n?.line() ?: "…")
                .apply { n?.timing()?.ifEmpty { null }?.let(::addText) }
                .build())
        }
        return ListTemplate.Builder().setSingleList(list.build())
            .setHeader(androidx.car.app.model.Header.Builder().setTitle(s.track?.source?.ifEmpty { null } ?: "Up next").setStartHeaderAction(Action.BACK).build())
            .build()
    }

    companion object {
        const val TAG = "nowstage"
        private const val IDLE_MS = 90L
    }
}
