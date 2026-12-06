package io.github.zcag.lirik

import android.content.Context
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL

class HttpError(val code: Int, said: String) : Exception(said.ifEmpty { "HTTP $code" })

/** lirik's API with the owner token, and the report hook with its secret. */
object Net {
    fun open(c: Context, path: String, bearer: String? = Prefs(c).token): HttpURLConnection {
        val url = if (path.startsWith("http")) path else Prefs(c).server + path
        return (URL(url).openConnection() as HttpURLConnection).apply {
            connectTimeout = 10_000
            readTimeout = 30_000
            if (bearer != null) setRequestProperty("Authorization", "Bearer $bearer")
        }
    }

    fun get(c: Context, path: String) = call(open(c, path)) { it.inputStream.bufferedReader().readText() }

    fun bytes(c: Context, path: String) = call(open(c, path)) { it.inputStream.readBytes() }

    fun send(c: Context, path: String, body: JSONObject?, method: String = "POST", bearer: String? = Prefs(c).token, readTimeout: Int = 30_000): String {
        val conn = open(c, path, bearer)
        conn.readTimeout = readTimeout
        try {
            conn.requestMethod = method
            if (body != null) {
                conn.doOutput = true
                conn.setRequestProperty("Content-Type", "application/json")
                conn.outputStream.use { it.write(body.toString().toByteArray()) }
            }
            val code = conn.responseCode
            val said = runCatching { (if (code in 200..299) conn.inputStream else conn.errorStream)?.bufferedReader()?.readText() }.getOrNull().orEmpty()
            if (code !in 200..299) throw HttpError(code, runCatching { JSONObject(said).optString("error") }.getOrNull() ?: "")
            return said
        } finally {
            conn.disconnect()
        }
    }

    private fun <T> call(conn: HttpURLConnection, read: (HttpURLConnection) -> T): T {
        try {
            if (conn.responseCode !in 200..299) throw HttpError(conn.responseCode, "")
            return read(conn)
        } finally {
            conn.disconnect()
        }
    }

    /** Connects this phone: checks the token, then makes its report hook source once and keeps its secret. */
    fun connect(c: Context, server: String, token: String, device: String) {
        val p = Prefs(c)
        p.server = server
        p.token = token
        get(c, "/api/v1/sources")
        if (p.hook == null || p.secret == null) {
            val id = JSONObject(send(c, "/api/v1/sources", JSONObject().put("kind", "player").put("label", device))).getLong("id")
            Thread.sleep(300)
            val h = JSONObject(get(c, "/api/v1/sources/$id/hook"))
            p.hook = h.getString("path")
            p.secret = h.getString("secret")
        }
    }
}
