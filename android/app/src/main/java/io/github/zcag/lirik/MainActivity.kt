package io.github.zcag.lirik

import android.annotation.SuppressLint
import android.app.Activity
import android.app.AlertDialog
import android.content.ComponentName
import android.content.Intent
import android.graphics.Color
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.text.InputType
import android.view.Gravity
import android.view.WindowManager
import android.webkit.CookieManager
import android.webkit.JavascriptInterface
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import java.util.concurrent.Executors

/** The lirik web app in a WebView, signed in with the token; first it asks for the server and connects this phone. */
class MainActivity : Activity() {
    private var web: WebView? = null
    private val io = Executors.newSingleThreadExecutor()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (Prefs(this).ready) open() else setup()
    }

    private fun setup(error: String? = null) {
        val dp = resources.displayMetrics.density
        val p = Prefs(this)
        fun field(hint: String, value: String?, secret: Boolean = false) = EditText(this).apply {
            this.hint = hint
            setText(value.orEmpty())
            setSingleLine()
            inputType = if (secret) InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD else InputType.TYPE_TEXT_VARIATION_URI
        }
        val server = field("https://lirik.example.com", p.server)
        val token = field("Token (lirik token NAME on the server)", p.token, secret = true)
        val connect = Button(this).apply { text = "Connect" }
        val box = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER_VERTICAL
            val pad = (24 * dp).toInt()
            setPadding(pad, pad, pad, pad)
            addView(TextView(context).apply { text = "lirik"; textSize = 32f })
            addView(TextView(context).apply { text = "Your lirik server's address and a token from it."; setPadding(0, 0, 0, pad / 2) })
            addView(server)
            addView(token)
            if (error != null) addView(TextView(context).apply { text = error; setTextColor(Color.rgb(200, 60, 60)) })
            addView(connect)
        }
        setContentView(box)
        connect.setOnClickListener {
            connect.isEnabled = false
            val s = server.text.toString().trim().trimEnd('/')
            val t = token.text.toString().trim()
            io.execute {
                val err = runCatching { Net.connect(this, s, t, Build.MODEL) }.exceptionOrNull()
                runOnUiThread { if (err == null) open() else setup("Could not connect: ${err.message}") }
            }
        }
    }

    @SuppressLint("SetJavaScriptEnabled")
    private fun open() {
        val p = Prefs(this)
        CookieManager.getInstance().setCookie(p.server, "lirik=${p.token}; path=/")
        val w = WebView(this).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.mediaPlaybackRequiresUserGesture = false
            webViewClient = WebViewClient()
            addJavascriptInterface(Native(), "lirikNative")
            setBackgroundColor(Color.BLACK)
        }
        web = w
        setContentView(w)
        w.loadUrl(p.server + "/")
        if (!listening()) askAccess()
    }

    private fun listening() = Settings.Secure.getString(contentResolver, "enabled_notification_listeners")
        ?.contains(ComponentName(this, Listener::class.java).flattenToString()) == true

    private fun askAccess() {
        AlertDialog.Builder(this)
            .setTitle("Show what this phone plays")
            .setMessage("lirik reads the players on this phone (Spotify, YouTube, podcasts) through notification access. It reads no notifications.")
            .setPositiveButton("Allow") { _, _ -> startActivity(Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS)) }
            .setNegativeButton("Not now", null)
            .show()
    }

    inner class Native {
        @JavascriptInterface
        fun keepAwake(on: Boolean) = runOnUiThread {
            if (on) window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON) else window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        }

        @JavascriptInterface
        fun setExtras(json: String) { Prefs(this@MainActivity).extras = json }

        @JavascriptInterface
        fun openStage() = runOnUiThread { startActivity(Intent(this@MainActivity, StageActivity::class.java)) }

        @JavascriptInterface
        fun signOut() = runOnUiThread {
            Prefs(this@MainActivity).token = null
            Toast.makeText(this@MainActivity, "Signed out", Toast.LENGTH_SHORT).show()
            setup()
        }
    }

    @Deprecated("Deprecated in Java")
    override fun onBackPressed() {
        val w = web
        if (w != null && w.canGoBack()) w.goBack() else super.onBackPressed()
    }
}
