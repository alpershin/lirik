package io.github.zcag.lirik

import android.content.Context
import android.util.Log
import org.json.JSONObject
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Posts the phone's sessions to lirik's report hook: soon after any change, and as a long poll (waitS) while
 * something plays, whose answer brings the commands lirik has for this phone.
 */
object Reporter {
    private const val TAG = "lirik.reporter"
    private const val WAIT_S = 25
    private val pool = Executors.newSingleThreadScheduledExecutor()
    private val poller = Executors.newSingleThreadExecutor()
    private val polling = AtomicBoolean(false)
    private val pending = AtomicBoolean(false)
    private lateinit var app: Context

    fun start(c: Context) {
        app = c.applicationContext
        soon()
    }

    fun soon() {
        if (!::app.isInitialized || !pending.compareAndSet(false, true)) return
        pool.schedule({ pending.set(false); post(0) }, 250, TimeUnit.MILLISECONDS)
    }

    private fun report(wait: Int): JSONObject {
        val sessions = Media.sessions(app)
        return JSONObject().put("reporter", "phone").put("ttlS", 120).put("waitS", wait).put("sessions", sessions)
    }

    private fun post(wait: Int): JSONObject? {
        val p = Prefs(app)
        val hook = p.hook ?: return null
        val secret = p.secret ?: return null
        val body = report(wait)
        return runCatching {
            JSONObject(Net.send(app, hook, body, bearer = secret, readTimeout = (wait + 15) * 1000).ifEmpty { "{}" })
        }.onFailure { Log.w(TAG, "post: ${it.message}") }.getOrNull()?.also { run(it) }.also {
            if (body.getJSONArray("sessions").length() > 0) poll()
        }
    }

    private fun run(answer: JSONObject) {
        val cmds = answer.optJSONArray("commands") ?: return
        for (i in 0 until cmds.length()) {
            val c = cmds.getJSONObject(i)
            Media.control(app, c.optString("session"), c)
        }
    }

    private fun poll() {
        if (!polling.compareAndSet(false, true)) return
        poller.execute {
            try {
                while (Media.sessions(app).length() > 0) {
                    if (post(WAIT_S) == null) Thread.sleep(5_000)
                }
            } finally {
                polling.set(false)
            }
        }
    }
}
