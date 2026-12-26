package ir.playbridge

import android.content.Context
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Handler
import android.os.Looper

/** Phone-made Wi-Fi network (LocalOnlyHotspot): works without a router and without mobile data. */
object Hotspot {
    private var res: WifiManager.LocalOnlyHotspotReservation? = null
    val on get() = res != null

    @Suppress("DEPRECATION")
    fun start(ctx: Context, ok: (String, String) -> Unit, fail: (String) -> Unit) {
        val wm = ctx.applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
        try {
            wm.startLocalOnlyHotspot(object : WifiManager.LocalOnlyHotspotCallback() {
                override fun onStarted(r: WifiManager.LocalOnlyHotspotReservation) {
                    res = r
                    val (ssid, pass) = if (Build.VERSION.SDK_INT >= 30) {
                        val c = r.softApConfiguration
                        val name = if (Build.VERSION.SDK_INT >= 33) c.wifiSsid?.toString()?.trim('"') else c.ssid
                        Pair(name ?: "", c.passphrase ?: "")
                    } else Pair(r.wifiConfiguration?.SSID ?: "", r.wifiConfiguration?.preSharedKey ?: "")
                    ok(ssid, pass)
                }
                override fun onStopped() { res = null }
                override fun onFailed(reason: Int) {
                    fail(if (reason == ERROR_TETHERING_DISALLOWED) "این گوشی اجازه هات‌اسپات نمی‌دهد"
                         else "هات‌اسپات روشن نشد؛ «موقعیت مکانی» را روشن و هات‌اسپات معمولی گوشی را خاموش کنید")
                }
            }, Handler(Looper.getMainLooper()))
        } catch (e: Exception) { fail("هات‌اسپات روشن نشد: ${e.javaClass.simpleName}") }
    }

    fun stop() { try { res?.close() } catch (_: Exception) {}; res = null }
}
