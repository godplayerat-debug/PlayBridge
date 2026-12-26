package ir.playbridge

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.wifi.WifiConfiguration
import android.net.wifi.WifiManager
import android.net.wifi.WifiNetworkSpecifier
import android.os.Build
import android.os.Handler
import android.os.Looper

/** Joins the Wi-Fi the PC creates. On Android 10+ this is a local-only link: mobile data stays
 *  the phone's internet, and only this app is bound to the PC's network. */
object PcWifi {
    private var cb: ConnectivityManager.NetworkCallback? = null
    @Volatile var on = false; private set

    fun join(ctx: Context, ssid: String, pass: String, ok: () -> Unit, fail: (String) -> Unit) {
        if (ssid.length < 2 || pass.length < 8) { fail("نام و رمز (حداقل ۸ حرف) را درست وارد کنید"); return }
        val cm = ctx.getSystemService(ConnectivityManager::class.java)
        val main = Handler(Looper.getMainLooper())
        if (Build.VERSION.SDK_INT >= 29) {
            val spec = WifiNetworkSpecifier.Builder().setSsid(ssid).setWpa2Passphrase(pass).build()
            val req = NetworkRequest.Builder().addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
                .removeCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET).setNetworkSpecifier(spec).build()
            val c = object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(n: Network) { cm.bindProcessToNetwork(n); on = true; main.post(ok) }
                override fun onUnavailable() { on = false; main.post { fail("به وای‌فای کامپیوتر وصل نشد؛ نام و رمز را بررسی کنید") } }
                override fun onLost(n: Network) { cm.bindProcessToNetwork(null); on = false }
            }
            stop(ctx); cb = c
            cm.requestNetwork(req, c, 30000)
        } else {
            @Suppress("DEPRECATION")
            try {
                val wm = ctx.applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
                if (!wm.isWifiEnabled) wm.isWifiEnabled = true
                val conf = WifiConfiguration().apply { SSID = "\"$ssid\""; preSharedKey = "\"$pass\"" }
                val id = wm.addNetwork(conf)
                if (id < 0 || !wm.enableNetwork(id, true)) { fail("اتصال نشد؛ از تنظیمات وای‌فای گوشی دستی وصل شوید"); return }
                on = true
                main.postDelayed(ok, 6000) // give it time to get an address
            } catch (e: Exception) { fail("اتصال نشد: ${e.javaClass.simpleName}") }
        }
    }

    fun stop(ctx: Context) {
        val cm = ctx.getSystemService(ConnectivityManager::class.java)
        cb?.let { try { cm.unregisterNetworkCallback(it) } catch (_: Exception) {} }
        cb = null; on = false
        try { cm.bindProcessToNetwork(null) } catch (_: Exception) {}
    }
}
