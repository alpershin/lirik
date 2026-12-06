package io.github.zcag.lirik

import android.content.Context

/** Where the lirik server is and how this phone talks to it: the owner token, and the report hook it posts to. */
class Prefs(c: Context) {
    private val p = c.getSharedPreferences("lirik", Context.MODE_PRIVATE)

    var server: String?
        get() = p.getString("server", null)
        set(v) = p.edit().putString("server", v?.trimEnd('/')).apply()

    var token: String?
        get() = p.getString("token", null)
        set(v) = p.edit().putString("token", v).apply()

    var hook: String?
        get() = p.getString("hook", null)
        set(v) = p.edit().putString("hook", v).apply()

    var secret: String?
        get() = p.getString("secret", null)
        set(v) = p.edit().putString("secret", v).apply()

    /** What the web app shows beside the lyrics ({"translation", "reading", "notes"}), for the stage and the car. */
    var extras: String?
        get() = p.getString("extras", null)
        set(v) = p.edit().putString("extras", v).apply()

    val ready get() = server != null && token != null
}
