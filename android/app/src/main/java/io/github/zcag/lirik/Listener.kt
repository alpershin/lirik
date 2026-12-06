package io.github.zcag.lirik

import android.service.notification.NotificationListenerService

/** Notification access is what lets the app read other apps' media sessions; it reads no notifications. */
class Listener : NotificationListenerService() {
    override fun onListenerConnected() = Media.start(this)
    override fun onListenerDisconnected() = Media.stop()
}
