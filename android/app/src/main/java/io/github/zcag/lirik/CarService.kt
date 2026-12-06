package io.github.zcag.lirik

import android.content.Intent
import androidx.car.app.CarAppService
import androidx.car.app.Screen
import androidx.car.app.Session as CarSession
import androidx.car.app.SessionInfo
import androidx.car.app.validation.HostValidator
import io.github.zcag.nowstage.StageScreen

/** Android Auto: what plays, with big live lyrics over the whole app area. */
class CarService : CarAppService() {
    override fun createHostValidator() = HostValidator.ALLOW_ALL_HOSTS_VALIDATOR

    override fun onCreateSession(sessionInfo: SessionInfo): CarSession = object : CarSession() {
        override fun onCreateScreen(intent: Intent): Screen = StageScreen(carContext, LirikStage(carContext))
    }
}
