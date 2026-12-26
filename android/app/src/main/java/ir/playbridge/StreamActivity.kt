package ir.playbridge

import android.app.Activity
import android.app.AlertDialog
import android.graphics.Color
import android.media.MediaCodec
import android.media.MediaFormat
import android.os.Build
import android.os.Bundle
import android.text.Editable
import android.text.InputType
import android.text.TextWatcher
import android.view.*
import android.view.inputmethod.InputMethodManager
import android.widget.*
import org.json.JSONObject
import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.DataInputStream
import java.io.OutputStream
import java.net.InetSocketAddress
import java.net.Socket
import kotlin.concurrent.thread
import kotlin.math.abs

// Full-screen stream: decodes the PC's H.264 with MediaCodec and sends touch/keys back.
class StreamActivity : Activity(), SurfaceHolder.Callback {
    private lateinit var surface: SurfaceView
    private lateinit var frame: FrameLayout
    private lateinit var stats: TextView
    private lateinit var keyboard: EditText
    @Volatile private var running = true
    @Volatile private var out: OutputStream? = null
    private var sock: Socket? = null
    private var codec: MediaCodec? = null
    private var vw = 1280; private var vh = 720
    private var surfaceReady = false
    private val lock = Object()
    private val sender = java.util.concurrent.Executors.newSingleThreadExecutor()
    private var wifiLock: android.net.wifi.WifiManager.WifiLock? = null
    @Volatile private var frames = 0; @Volatile private var rtt = 0L

    private val game by lazy { intent.getStringExtra("mode") == "game" }

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        if (game) requestedOrientation = android.content.pm.ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
        if (Build.VERSION.SDK_INT >= 28) window.attributes.layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        // Wi-Fi power saving adds 50-200 ms bursts of delay; keep the radio awake while streaming
        try {
            val wm = applicationContext.getSystemService(WIFI_SERVICE) as android.net.wifi.WifiManager
            @Suppress("DEPRECATION")
            val mode = if (Build.VERSION.SDK_INT >= 29) android.net.wifi.WifiManager.WIFI_MODE_FULL_LOW_LATENCY else android.net.wifi.WifiManager.WIFI_MODE_FULL_HIGH_PERF
            wifiLock = wm.createWifiLock(mode, "pb-stream").apply { setReferenceCounted(false); acquire() }
        } catch (_: Exception) {}
        frame = FrameLayout(this).apply { setBackgroundColor(Color.BLACK) }
        surface = SurfaceView(this)
        surface.holder.addCallback(this)
        frame.addView(surface, FrameLayout.LayoutParams(-1, -1, Gravity.CENTER))
        stats = TextView(this).apply { setTextColor(Color.argb(200, 126, 231, 135)); textSize = 11f; setPadding(16, 8, 16, 8); text = "در حال اتصال…" }
        frame.addView(stats, FrameLayout.LayoutParams(-2, -2, Gravity.TOP or Gravity.START))
        // hidden field that receives the soft keyboard
        keyboard = EditText(this).apply {
            alpha = 0f; inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
            addTextChangedListener(object : TextWatcher {
                override fun beforeTextChanged(s: CharSequence?, a: Int, c: Int, d: Int) {}
                override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {
                    if (s == null) return
                    if (count > 0) send(Proto.INPUT, Proto.text(s.subSequence(start, start + count).toString()))
                    for (i in 0 until before - count) tapKey(0x08)
                }
                override fun afterTextChanged(s: Editable?) { if ((s?.length ?: 0) > 200) s?.clear() }
            })
            setOnKeyListener { _, code, e -> if (e.action == KeyEvent.ACTION_DOWN && code == KeyEvent.KEYCODE_DEL && text.isEmpty()) { tapKey(0x08); true }
                else if (e.action == KeyEvent.ACTION_DOWN && code == KeyEvent.KEYCODE_ENTER) { tapKey(0x0D); true } else false }
        }
        frame.addView(keyboard, FrameLayout.LayoutParams(1, 1))
        if (game) {
            stats.text = "آماده‌سازی بازی روی کامپیوتر… (بار اول تا یک دقیقه)"
        } else {
            val kb = Button(this).apply { text = "⌨"; alpha = 0.55f; setOnClickListener { toggleKeyboard() } }
            frame.addView(kb, FrameLayout.LayoutParams(-2, -2, Gravity.BOTTOM or Gravity.END))
        }
        setContentView(frame)
        frame.addOnLayoutChangeListener { _, l, t, r, b, ol, ot, orr, ob -> if (r - l != orr - ol || b - t != ob - ot) frame.post { fitSurface() } }
        immersive()
        surface.setOnTouchListener { _, e -> onTouch(e); true }
        thread(name = "net") { runSession() }
        thread(name = "stats") { while (running) { Thread.sleep(1000); val f = frames; frames = 0
            // game mode: nothing on top of the game once the picture is there
            runOnUiThread { if (game) { if (f > 0) stats.visibility = View.GONE } else stats.text = "$f fps · ${rtt} ms · ${vw}×$vh" } } }
    }

    private fun immersive() {
        if (Build.VERSION.SDK_INT >= 30) window.insetsController?.let {
            it.hide(WindowInsets.Type.systemBars())
            it.systemBarsBehavior = WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        }
        @Suppress("DEPRECATION")
        window.decorView.systemUiVisibility = (View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY or View.SYSTEM_UI_FLAG_FULLSCREEN
            or View.SYSTEM_UI_FLAG_HIDE_NAVIGATION or View.SYSTEM_UI_FLAG_LAYOUT_STABLE
            or View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN)
    }

    override fun onWindowFocusChanged(f: Boolean) { super.onWindowFocusChanged(f); if (f) immersive() }

    private fun quality(): IntArray = when (intent.getIntExtra("q", 0)) {
        1 -> intArrayOf(1080, 60, 20000); 2 -> intArrayOf(720, 30, 5000); 3 -> intArrayOf(1080, 30, 12000)
        else -> intArrayOf(720, 60, 10000)
    }

    private fun runSession() {
        val addr = intent.getStringExtra("addr")!!
        val prefs = getSharedPreferences("pb", MODE_PRIVATE)
        try {
            val s = Socket(); sock = s
            s.tcpNoDelay = true; s.receiveBufferSize = 1 shl 20
            s.connect(InetSocketAddress(addr, Proto.TCP_PORT), 5000)
            val inp = DataInputStream(BufferedInputStream(s.getInputStream(), 1 shl 16))
            val o = BufferedOutputStream(s.getOutputStream(), 4096)
            val dm = android.util.DisplayMetrics().also { @Suppress("DEPRECATION") windowManager.defaultDisplay.getRealMetrics(it) }
            val q = quality()
            val ph = minOf(q[0], minOf(dm.widthPixels, dm.heightPixels))
            val pw = ph * maxOf(dm.widthPixels, dm.heightPixels) / minOf(dm.widthPixels, dm.heightPixels)
            val hello = JSONObject().put("v", Proto.VERSION).put("name", Build.MODEL)
                .put("token", prefs.getString("tok_$addr", "")).put("code", intent.getStringExtra("code") ?: "")
                .put("w", pw).put("h", ph).put("fps", q[1]).put("kbps", q[2])
                .put("mode", if (game) "game" else "desktop")
            o.write((hello.toString() + "\n").toByteArray()); o.flush()
            val r = JSONObject(Proto.readLine(inp))
            if (r.optString("token").isNotEmpty()) prefs.edit().putString("tok_$addr", r.getString("token")).apply()
            if (!r.optBoolean("ok")) {
                val why = r.optString("err")
                if (why == "unpaired") prefs.edit().remove("tok_$addr").apply()
                fail(when (why) { "bad code" -> "کد اشتباه است"; "unpaired" -> "این گوشی از کامپیوتر حذف شده؛ دوباره جفت کنید"
                    "too many tries" -> "تلاش زیاد؛ یک دقیقه صبر کنید"
                    "needs_engine" -> "موتور بازی روی کامپیوتر نصب نیست. در پنجره PlayBridge کامپیوتر «نصب موتور بازی اندروید» را بزنید."
                    "game mode needs Windows" -> "حالت بازی فقط روی ویندوز است"; else -> "خطا: $why" }); return
            }
            if (r.optString("token").isNotEmpty()) prefs.edit().putString("tok_$addr", r.getString("token")).apply()
            vw = r.getInt("w"); vh = r.getInt("h")
            out = o
            runOnUiThread { fitSurface() }
            synchronized(lock) { while (!surfaceReady && running) lock.wait(200) }
            startCodec()
            thread(name = "render") { renderLoop() }
            while (running) {
                val t = inp.readUnsignedByte(); val n = inp.readInt()
                if (n < 0 || n > 8 shl 20) throw java.io.IOException("bad frame")
                val p = ByteArray(n); inp.readFully(p)
                when (t) {
                    Proto.VIDEO -> feed(p)
                    Proto.PING -> { send(Proto.PONG, p) }
                }
            }
        } catch (e: Exception) {
            if (running) fail("اتصال قطع شد")
        }
    }

    private fun fail(msg: String) = runOnUiThread {
        if (!isFinishing) { Toast.makeText(this, msg, Toast.LENGTH_LONG).show(); finish() }
    }

    private fun send(type: Int, p: ByteArray) {
        val o = out ?: return
        // one sender thread keeps input in order and off the UI thread
        try { sender.execute { try { Proto.write(o, type, p) } catch (_: Exception) {} } } catch (_: Exception) {}
    }

    // keep the picture's aspect ratio, centered, so touch maps 1:1 to the PC screen
    private fun fitSurface() {
        // fill the whole phone in both modes (touch maps by fraction, so it stays exact)
        surface.layoutParams = FrameLayout.LayoutParams(-1, -1, Gravity.CENTER)
    }

    private fun startCodec() {
        val f = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, vw, vh)
        if (Build.VERSION.SDK_INT >= 30) f.setInteger(MediaFormat.KEY_LOW_LATENCY, 1)
        if (Build.VERSION.SDK_INT >= 23) { f.setInteger(MediaFormat.KEY_PRIORITY, 0); f.setInteger(MediaFormat.KEY_OPERATING_RATE, Short.MAX_VALUE.toInt()) }
        f.setInteger("vendor.qti-ext-dec-low-latency.enable", 1)   // Qualcomm
        f.setInteger("vendor.low-latency.enable", 1)                // Exynos/MediaTek on some builds
        val c = MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_VIDEO_AVC)
        c.configure(f, surface.holder.surface, null, 0)
        c.start(); codec = c
    }

    private fun feed(au: ByteArray) {
        val c = codec ?: return
        try {
            val i = c.dequeueInputBuffer(20000)
            if (i < 0) return // decoder busy: the stream continues, next frame will be fed
            val buf = c.getInputBuffer(i) ?: return
            buf.clear(); buf.put(au)
            c.queueInputBuffer(i, 0, au.size, System.nanoTime() / 1000, 0)
        } catch (e: Exception) { resetCodec() }
    }

    private fun renderLoop() {
        val info = MediaCodec.BufferInfo()
        while (running) {
            val c = codec ?: break
            try {
                val o = c.dequeueOutputBuffer(info, 20000)
                if (o >= 0) { c.releaseOutputBuffer(o, true); frames++ }
            } catch (e: IllegalStateException) { if (running) resetCodec(); Thread.sleep(50) }
        }
    }

    @Synchronized private fun resetCodec() {
        try { codec?.stop(); codec?.release() } catch (_: Exception) {}
        codec = null
        if (!running) return
        try { startCodec(); send(Proto.KEYFRAME, ByteArray(0)) } catch (_: Exception) { fail("رمزگشای ویدیو گوشی خطا داد") }
    }

    // ---- touch: one finger = left mouse, two-finger tap = right click, two-finger drag = scroll
    private var multi = false; private var downAt = 0L; private var lastY2 = 0f; private var moved2 = false
    private fun nx(x: Float) = (x / surface.width * 65535).toInt().coerceIn(0, 65535)
    private fun ny(y: Float) = (y / surface.height * 65535).toInt().coerceIn(0, 65535)

    // game mode: every finger goes to Android as a real touch (multi-touch, no mouse)
    private fun gameTouch(e: MotionEvent) {
        val w = surface.width.toFloat(); val h = surface.height.toFloat()
        fun nx(i: Int) = (e.getX(i) / w * 65535).toInt().coerceIn(0, 65535)
        fun ny(i: Int) = (e.getY(i) / h * 65535).toInt().coerceIn(0, 65535)
        fun id(i: Int) = e.getPointerId(i) and 0xff
        when (e.actionMasked) {
            MotionEvent.ACTION_DOWN, MotionEvent.ACTION_POINTER_DOWN -> { val i = e.actionIndex; send(Proto.INPUT, Proto.touch(0, id(i), nx(i), ny(i))) }
            MotionEvent.ACTION_MOVE -> for (i in 0 until e.pointerCount) send(Proto.INPUT, Proto.touch(2, id(i), nx(i), ny(i)))
            MotionEvent.ACTION_UP, MotionEvent.ACTION_POINTER_UP -> { val i = e.actionIndex; send(Proto.INPUT, Proto.touch(1, id(i), nx(i), ny(i))) }
            MotionEvent.ACTION_CANCEL -> for (i in 0 until e.pointerCount) send(Proto.INPUT, Proto.touch(1, id(i), nx(i), ny(i)))
        }
    }

    private fun onTouch(e: MotionEvent) {
        if (game) { gameTouch(e); return }
        when (e.actionMasked) {
            MotionEvent.ACTION_DOWN -> { multi = false; send(Proto.INPUT, Proto.button(0, true, nx(e.x), ny(e.y))) }
            MotionEvent.ACTION_POINTER_DOWN -> if (e.pointerCount == 2) {
                // second finger: cancel the left press and switch to right-click / scroll
                send(Proto.INPUT, Proto.button(0, false, nx(e.getX(0)), ny(e.getY(0))))
                multi = true; downAt = System.currentTimeMillis(); lastY2 = (e.getY(0) + e.getY(1)) / 2; moved2 = false
            }
            MotionEvent.ACTION_MOVE -> if (!multi) send(Proto.INPUT, Proto.abs(nx(e.x), ny(e.y)))
                else if (e.pointerCount >= 2) {
                    val y = (e.getY(0) + e.getY(1)) / 2; val d = y - lastY2
                    if (abs(d) > 24) { send(Proto.INPUT, Proto.scroll(if (d > 0) 120 else -120, 0)); lastY2 = y; moved2 = true }
                }
            MotionEvent.ACTION_POINTER_UP -> if (multi && e.pointerCount == 2 && !moved2 && System.currentTimeMillis() - downAt < 300) {
                send(Proto.INPUT, Proto.button(1, true, nx(e.getX(0)), ny(e.getY(0))))
                send(Proto.INPUT, Proto.button(1, false, nx(e.getX(0)), ny(e.getY(0))))
            }
            MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> if (!multi) send(Proto.INPUT, Proto.button(0, false, nx(e.x), ny(e.y)))
        }
    }

    // ---- keys: hardware keyboards / gamepads map to Windows virtual keys
    private fun tapKey(vk: Int) { send(Proto.INPUT, Proto.key(vk, true)); send(Proto.INPUT, Proto.key(vk, false)) }

    private fun vk(code: Int): Int = when (code) {
        in KeyEvent.KEYCODE_A..KeyEvent.KEYCODE_Z -> 0x41 + code - KeyEvent.KEYCODE_A
        in KeyEvent.KEYCODE_0..KeyEvent.KEYCODE_9 -> 0x30 + code - KeyEvent.KEYCODE_0
        KeyEvent.KEYCODE_DPAD_LEFT -> 0x25; KeyEvent.KEYCODE_DPAD_UP -> 0x26
        KeyEvent.KEYCODE_DPAD_RIGHT -> 0x27; KeyEvent.KEYCODE_DPAD_DOWN -> 0x28
        KeyEvent.KEYCODE_SPACE, KeyEvent.KEYCODE_BUTTON_A -> 0x20
        KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_BUTTON_START -> 0x0D
        KeyEvent.KEYCODE_ESCAPE, KeyEvent.KEYCODE_BUTTON_SELECT -> 0x1B
        KeyEvent.KEYCODE_DEL -> 0x08; KeyEvent.KEYCODE_TAB -> 0x09
        KeyEvent.KEYCODE_SHIFT_LEFT, KeyEvent.KEYCODE_SHIFT_RIGHT, KeyEvent.KEYCODE_BUTTON_X -> 0x10
        KeyEvent.KEYCODE_CTRL_LEFT, KeyEvent.KEYCODE_CTRL_RIGHT, KeyEvent.KEYCODE_BUTTON_B -> 0x11
        KeyEvent.KEYCODE_ALT_LEFT, KeyEvent.KEYCODE_ALT_RIGHT -> 0x12
        KeyEvent.KEYCODE_BUTTON_Y -> 0x45 // E
        KeyEvent.KEYCODE_BUTTON_L1 -> 0x51; KeyEvent.KEYCODE_BUTTON_R1 -> 0x52 // Q / R
        in KeyEvent.KEYCODE_F1..KeyEvent.KEYCODE_F12 -> 0x70 + code - KeyEvent.KEYCODE_F1
        else -> 0
    }

    override fun dispatchKeyEvent(e: KeyEvent): Boolean {
        if (game) {
            // phone's Back button leaves the game (Home leaves too, see onStop)
            if (e.keyCode == KeyEvent.KEYCODE_BACK) { if (e.action == KeyEvent.ACTION_UP) finish(); return true }
            return super.dispatchKeyEvent(e)
        }
        if (e.keyCode == KeyEvent.KEYCODE_BACK) return super.dispatchKeyEvent(e)
        if (keyboard.hasFocus() && e.device?.isVirtual != false && (e.isPrintingKey || e.keyCode == KeyEvent.KEYCODE_DEL || e.keyCode == KeyEvent.KEYCODE_ENTER))
            return super.dispatchKeyEvent(e)
        val v = vk(e.keyCode)
        if (v != 0 && (e.action == KeyEvent.ACTION_DOWN || e.action == KeyEvent.ACTION_UP)) {
            if (e.repeatCount == 0 || e.action == KeyEvent.ACTION_UP) send(Proto.INPUT, Proto.key(v, e.action == KeyEvent.ACTION_DOWN))
            return true
        }
        return super.dispatchKeyEvent(e)
    }

    private fun toggleKeyboard() {
        val imm = getSystemService(InputMethodManager::class.java)
        if (keyboard.hasFocus()) { imm.hideSoftInputFromWindow(keyboard.windowToken, 0); keyboard.clearFocus(); immersive() }
        else { keyboard.requestFocus(); imm.showSoftInput(keyboard, InputMethodManager.SHOW_FORCED) }
    }

    @Deprecated("Deprecated in Java")
    override fun onBackPressed() {
        AlertDialog.Builder(this).setTitle("قطع اتصال؟").setPositiveButton("بله") { _, _ -> finish() }.setNegativeButton("نه", null).show()
    }

    override fun surfaceCreated(h: SurfaceHolder) { synchronized(lock) { surfaceReady = true; lock.notifyAll() } }
    override fun surfaceChanged(h: SurfaceHolder, f: Int, w: Int, hh: Int) {}
    override fun surfaceDestroyed(h: SurfaceHolder) { surfaceReady = false; finish() }

    override fun onStop() { super.onStop(); if (game && !isChangingConfigurations) finish() }

    override fun onDestroy() {
        running = false
        try { wifiLock?.release() } catch (_: Exception) {}
        sender.shutdownNow()
        try { sock?.close() } catch (_: Exception) {}
        try { codec?.stop(); codec?.release() } catch (_: Exception) {}
        super.onDestroy()
    }
}
