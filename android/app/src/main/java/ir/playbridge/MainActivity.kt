package ir.playbridge

import android.app.Activity
import android.app.AlertDialog
import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.graphics.Typeface
import android.net.wifi.WifiManager
import android.os.Bundle
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.widget.*
import org.json.JSONObject
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import kotlin.concurrent.thread

// Home: PCs found on the Wi-Fi, a manual address field, and quality.
class MainActivity : Activity() {
    private lateinit var list: LinearLayout
    private lateinit var info: TextView
    private lateinit var hotspotBtn: Button
    private lateinit var pcWifiBtn: Button
    private var longScan = false
    private val prefs by lazy { getSharedPreferences("pb", MODE_PRIVATE) }
    private val found = LinkedHashMap<String, String>() // ip -> name

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL; setPadding(48, 64, 48, 48); setBackgroundColor(Color.rgb(15, 17, 21))
            layoutDirection = View.LAYOUT_DIRECTION_RTL
        }
        fun tv(s: String, size: Float, color: Int = Color.WHITE) = TextView(this).apply { text = s; textSize = size; setTextColor(color) }
        root.addView(tv("PlayBridge", 28f).apply { setTypeface(typeface, Typeface.BOLD) })
        root.addView(tv("بازی و برنامه‌ها روی کامپیوتر اجرا می‌شوند و تصویرش روی گوشی می‌آید", 14f, Color.LTGRAY))
        root.addView(tv("📶 وای‌فای مشترک (پیشنهادی): گوشی و کامپیوتر به یک وای‌فای وصل باشند", 15f, Color.WHITE).apply { setPadding(0, 32, 0, 0); setTypeface(typeface, Typeface.BOLD) })
        info = tv("در حال جستجوی کامپیوتر در وای‌فای…", 15f, Color.rgb(126, 231, 135)).apply { setPadding(0, 16, 0, 16) }
        root.addView(info)
        list = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        root.addView(list)

        val ip = EditText(this).apply {
            hint = "یا آدرس کامپیوتر: 192.168.1.5"; setText(prefs.getString("manual", "")); setTextColor(Color.WHITE)
            setHintTextColor(Color.GRAY); inputType = InputType.TYPE_CLASS_TEXT; textDirection = View.TEXT_DIRECTION_LTR
        }
        root.addView(ip)
        root.addView(Button(this).apply { text = "اتصال با آدرس"; setOnClickListener {
            val a = ip.text.toString().trim(); if (a.isEmpty()) return@setOnClickListener
            prefs.edit().putString("manual", a).apply(); connect(a, a) } })

        val q = Spinner(this)
        val opts = arrayOf("720p · 60fps (پیشنهادی)", "1080p · 60fps", "720p · 30fps (وای‌فای ضعیف)", "1080p · 30fps")
        q.adapter = ArrayAdapter(this, android.R.layout.simple_spinner_dropdown_item, opts)
        q.setSelection(prefs.getInt("q", 0))
        q.onItemSelectedListener = object : AdapterView.OnItemSelectedListener {
            override fun onItemSelected(p: AdapterView<*>?, v: View?, i: Int, id: Long) { prefs.edit().putInt("q", i).apply() }
            override fun onNothingSelected(p: AdapterView<*>?) {}
        }
        root.addView(tv("کیفیت", 14f, Color.LTGRAY).apply { setPadding(0, 32, 0, 0) }); root.addView(q)
        root.addView(Button(this).apply { text = "جستجوی دوباره"; setOnClickListener { discover() } })
        hotspotBtn = Button(this).apply { text = "بدون وای‌فای و مودم (هات‌اسپات مستقیم)"; setOnClickListener { toggleHotspot() } }
        root.addView(hotspotBtn)
        root.addView(Button(this).apply { text = "هات‌اسپات معمولی گوشی (اینترنت لپ‌تاپ وصل می‌ماند)"; setOnClickListener { normalHotspot() } })
        pcWifiBtn = Button(this).apply { text = "وصل به وای‌فای کامپیوتر"; setOnClickListener { joinPcWifi() } }
        root.addView(pcWifiBtn)
        setContentView(ScrollView(this).apply { addView(root); setBackgroundColor(Color.rgb(15, 17, 21)) })
        discover()
    }

    private fun render() {
        list.removeAllViews()
        for ((addr, name) in found) {
            list.addView(Button(this).apply {
                text = "🖥  $name\n$addr"; textSize = 18f; isAllCaps = false
                setOnClickListener { connect(addr, name) }
            })
        }
        info.text = if (found.isEmpty()) "کامپیوتری پیدا نشد. برنامه PlayBridge روی کامپیوتر باز است و هر دو به یک وای‌فای وصل‌اند؟"
                    else "کامپیوتر خود را انتخاب کنید"
    }

    // UDP broadcast "PBZ?" → hosts answer {"pbz":1,"name":..,"port":..}
    private fun discover() {
        found.clear(); info.text = "در حال جستجو…"
        thread {
            val wifi = applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
            val lock = wifi.createMulticastLock("pb").apply { setReferenceCounted(false); acquire() }
            try {
                val listen = try { DatagramSocket(null).apply { reuseAddress = true; soTimeout = 300; bind(java.net.InetSocketAddress(Proto.UDP_PORT)) } } catch (_: Exception) { null }
                DatagramSocket().use { s ->
                    s.broadcast = true; s.soTimeout = 400
                    val ask = "PBZ?".toByteArray()
                    val end = System.currentTimeMillis() + (if (Hotspot.on || longScan || PcWifi.on) 20000 else 4000)
                    var next = 0L
                    var nextSweep = 0L
                    val buf = ByteArray(512)
                    while (System.currentTimeMillis() < end) {
                        if (System.currentTimeMillis() >= next) {
                            for (t in listOf("255.255.255.255", broadcastAddr(wifi))) try {
                                s.send(DatagramPacket(ask, ask.size, InetAddress.getByName(t), Proto.UDP_PORT))
                            } catch (_: Exception) {}
                            next = System.currentTimeMillis() + 800
                        }
                        // phone's own hotspot: broadcasts often never reach the laptop, so ask every
                        // address on each local network directly (unicast always gets through)
                        if (System.currentTimeMillis() >= nextSweep) {
                            for (t in sweepTargets()) try {
                                s.send(DatagramPacket(ask, ask.size, t, Proto.UDP_PORT))
                            } catch (_: Exception) {}
                            nextSweep = System.currentTimeMillis() + 2500
                        }
                        try {
                            val p = DatagramPacket(buf, buf.size); s.receive(p)
                            val j = JSONObject(String(p.data, 0, p.length))
                            if (j.optInt("pbz") == Proto.VERSION) {
                                val a = p.address.hostAddress ?: continue
                                if (!found.containsKey(a)) { found[a] = j.optString("name", a); runOnUiThread { render() } }
                            }
                        } catch (_: java.net.SocketTimeoutException) {}
                        // hosts also announce themselves every 2 s (works on the phone's own hotspot)
                        if (listen != null) try {
                            val p = DatagramPacket(buf, buf.size); listen.receive(p)
                            val j = JSONObject(String(p.data, 0, p.length))
                            val a = p.address.hostAddress
                            if (j.optInt("pbz") == Proto.VERSION && a != null && !found.containsKey(a)) {
                                found[a] = j.optString("name", a); runOnUiThread { render() } }
                        } catch (_: Exception) {}
                    }
                }
                listen?.close()
            } catch (_: Exception) {
            } finally { lock.release(); runOnUiThread { render() } }
        }
    }

    // every other address of each small IPv4 network this phone is on, mobile data excluded
    private fun sweepTargets(): List<InetAddress> {
        val out = ArrayList<InetAddress>()
        try {
            for (ni in java.net.NetworkInterface.getNetworkInterfaces()) {
                if (!ni.isUp || ni.isLoopback) continue
                val n = ni.name.lowercase()
                if (n.startsWith("rmnet") || n.startsWith("ccmni") || n.startsWith("dummy") || n.startsWith("tun") || n.startsWith("p2p-dev")) continue
                for (ia in ni.interfaceAddresses) {
                    val a = ia.address as? java.net.Inet4Address ?: continue
                    val pre = ia.networkPrefixLength.toInt()
                    if (pre < 24 || pre > 30) continue
                    val b = a.address
                    val base = ((b[0].toInt() and 255) shl 24) or ((b[1].toInt() and 255) shl 16) or ((b[2].toInt() and 255) shl 8) or (b[3].toInt() and 255)
                    val mask = -1 shl (32 - pre)
                    val net = base and mask; val size = 1 shl (32 - pre)
                    for (h in 1 until size - 1) {
                        val v = net or h; if (v == base) continue
                        out.add(InetAddress.getByAddress(byteArrayOf((v ushr 24).toByte(), (v ushr 16).toByte(), (v ushr 8).toByte(), v.toByte())))
                    }
                }
            }
        } catch (_: Exception) {}
        return out
    }

    @Suppress("DEPRECATION")
    private fun broadcastAddr(w: WifiManager): String {
        val d = w.dhcpInfo ?: return "255.255.255.255"
        val b = (d.ipAddress and d.netmask) or d.netmask.inv()
        return "${b and 255}.${b shr 8 and 255}.${b shr 16 and 255}.${b shr 24 and 255}"
    }

    private fun toggleHotspot() {
        if (Hotspot.on) { Hotspot.stop(); hotspotBtn.text = "بدون وای‌فای و مودم (هات‌اسپات مستقیم)"; return }
        val perm = if (android.os.Build.VERSION.SDK_INT >= 33) android.Manifest.permission.NEARBY_WIFI_DEVICES else android.Manifest.permission.ACCESS_FINE_LOCATION
        if (checkSelfPermission(perm) != android.content.pm.PackageManager.PERMISSION_GRANTED) { requestPermissions(arrayOf(perm), 7); return }
        Hotspot.start(this, { ssid, pass ->
            hotspotBtn.text = "خاموش کردن هات‌اسپات"
            AlertDialog.Builder(this).setTitle("در پنجره PlayBridge کامپیوتر بنویسید")
                .setMessage("نام شبکه:\n$ssid\n\nرمز:\n$pass\n\nبعد از وصل شدن کامپیوتر، این صفحه خودش آن را پیدا می‌کند.")
                .setPositiveButton("باشه") { _, _ -> discover() }.show()
            discover()
        }, { err -> Toast.makeText(this, err, Toast.LENGTH_LONG).show() })
    }

    // Manual mode: user's own phone hotspot stays on, so the laptop keeps its internet.
    private fun normalHotspot() {
        AlertDialog.Builder(this).setTitle("هات‌اسپات معمولی")
            .setMessage("۱) هات‌اسپات گوشی را روشن کنید.\n۲) لپ‌تاپ را به آن وصل کنید.\n۳) به اینجا برگردید؛ کامپیوتر خودکار پیدا می‌شود.\n\nاینترنت لپ‌تاپ از طریق گوشی وصل می‌ماند.")
            .setPositiveButton("باز کردن تنظیمات هات‌اسپات") { _, _ ->
                longScan = true
                val tether = Intent().setClassName("com.android.settings", "com.android.settings.TetherSettings")
                try { startActivity(tether) } catch (_: Exception) {
                    try { startActivity(Intent(android.provider.Settings.ACTION_WIRELESS_SETTINGS)) } catch (_: Exception) {}
                }
            }
            .setNeutralButton("روشن است، جستجو کن") { _, _ -> longScan = true; discover() }
            .setNegativeButton("بستن", null).show()
    }

    private fun joinPcWifi() {
        if (PcWifi.on) { PcWifi.stop(this); pcWifiBtn.text = "وصل به وای‌فای کامپیوتر"; return }
        val ssid = EditText(this).apply { hint = "نام (مثل PlayBridge-1234)"; setText("PlayBridge-"); textDirection = View.TEXT_DIRECTION_LTR }
        val pass = EditText(this).apply { hint = "رمز"; textDirection = View.TEXT_DIRECTION_LTR }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(48, 16, 48, 0); addView(ssid); addView(pass) }
        AlertDialog.Builder(this).setTitle("نام و رمزی که پنجره کامپیوتر نشان می‌دهد").setView(box)
            .setPositiveButton("اتصال") { _, _ ->
                info.text = "در حال اتصال به وای‌فای کامپیوتر…"
                PcWifi.join(this, ssid.text.toString().trim(), pass.text.toString(), {
                    pcWifiBtn.text = "قطع وای‌فای کامپیوتر"; discover()
                }, { err -> info.text = err })
            }.setNegativeButton("لغو", null).show()
    }

    override fun onRequestPermissionsResult(rc: Int, p: Array<out String>, r: IntArray) {
        if (rc == 7 && r.isNotEmpty() && r[0] == android.content.pm.PackageManager.PERMISSION_GRANTED) toggleHotspot()
        else if (rc == 7) Toast.makeText(this, "برای ساخت هات‌اسپات این اجازه لازم است", Toast.LENGTH_LONG).show()
    }

    private fun connect(addr: String, name: String) {
        AlertDialog.Builder(this).setTitle(name)
            .setItems(arrayOf("🎮  بازی اندروید (اجرا روی کامپیوتر، کنترل با لمس گوشی)", "🖥  کنترل کامپیوتر (دیدن و کنترل خود ویندوز)")) { _, which ->
                pair(addr, name, if (which == 0) "game" else "desktop")
            }.show()
    }

    private fun pair(addr: String, name: String, mode: String) {
        if (prefs.getString("tok_$addr", null) != null) { start(addr, null, mode); return }
        val code = EditText(this).apply { inputType = InputType.TYPE_CLASS_NUMBER; hint = "۴ رقم"; gravity = Gravity.CENTER; textSize = 28f }
        AlertDialog.Builder(this).setTitle("کد روی صفحه «$name» را وارد کنید").setView(code)
            .setPositiveButton("اتصال") { _, _ -> start(addr, code.text.toString().trim(), mode) }
            .setNegativeButton("لغو", null).show()
    }

    private fun start(addr: String, code: String?, mode: String) {
        startActivity(Intent(this, StreamActivity::class.java).putExtra("addr", addr).putExtra("code", code)
            .putExtra("q", prefs.getInt("q", 0)).putExtra("mode", mode))
    }
}
