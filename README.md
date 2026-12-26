# PlayBridge 🎮📱

**[فارسی](#فارسی) · [English](#english)**

PlayBridge turns your Windows PC into a game console for your Android phone.
Android games run on the PC (inside the free LDPlayer 9 engine) and only the game's
screen is streamed to the phone, full screen, while your fingers control the game with
real multi-touch. A second mode lets you see and control the whole Windows desktop.

---

## فارسی

### این برنامه چه می‌کند؟
- **🎮 بازی اندروید:** بازی روی کامپیوتر اجرا می‌شود (پردازنده و گرافیک کامپیوتر)، فقط تصویر بازی تمام‌صفحه روی گوشی می‌آید و لمس چندانگشتی گوشی مستقیم به خود بازی می‌رسد (نه ماوس).
- **🖥 کنترل کامپیوتر:** دیدن و کنترل خود ویندوز از روی گوشی (یک انگشت = کلیک چپ، ضربه دو انگشتی = کلیک راست، کشیدن دو انگشتی = اسکرول، کیبورد گوشی).
- اتصال بدون اینترنت: **وای‌فای مشترک (پیشنهادی)**، هات‌اسپات معمولی گوشی، یا وای‌فایی که خود کامپیوتر می‌سازد.
- جفت‌سازی امن با کد ۴ رقمی؛ بعد از آن گوشی خودکار شناخته می‌شود.
- تأخیر کم: انکودر سخت‌افزاری (NVIDIA / AMD / Intel)، ارسال هر فریم بلافاصله، حالت کم‌تأخیر وای‌فای گوشی.

### دانلود
از بخش **[Releases](../../releases/latest)**:
- `PlayBridge-<نسخه>-Full-Windows.zip` برای کامپیوتر (ویندوز ۱۰/۱۱، ۶۴ بیتی)
- `PlayBridge-<نسخه>.apk` برای گوشی (اندروید ۷ به بالا)

### راه‌اندازی (یک بار)
1. فایل zip را باز کنید و `PlayBridge.exe` را اجرا کنید. بار اول ویندوز برای فایروال اجازه می‌خواهد: **Yes**.
2. در پنجره PlayBridge دکمه **«نصب موتور بازی اندروید (یک بار)»** را بزنید، در پنجره ویندوز **Yes** و در نصب‌کننده **Install** را بزنید. (LDPlayer 9 رایگان است.)
3. بازی‌هایتان را یک بار داخل LDPlayer نصب کنید (Play Store داخلش یا کشیدن فایل APK روی پنجره‌اش).
4. APK را روی گوشی نصب کنید.

### بازی کردن
1. گوشی و کامپیوتر را به **یک وای‌فای** وصل کنید (پیشنهادی).
2. برنامه را روی گوشی باز کنید؛ کامپیوتر خودکار پیدا می‌شود. رویش بزنید و **«🎮 بازی اندروید»** را انتخاب کنید.
3. بار اول کد ۴ رقمی که پنجره کامپیوتر نشان می‌دهد را وارد کنید.
4. PlayBridge خودش LDPlayer را روشن می‌کند، صفحه‌اش را هم‌شکل گوشی می‌کند و اتصال لمسی را برقرار می‌کند (بار اول تا ۲ دقیقه).
5. **خروج:** دکمه بازگشت یا خانه گوشی.

### راه‌های اتصال
| روش | کی؟ |
|---|---|
| وای‌فای مشترک (پیشنهادی) | بهترین کیفیت و کمترین تأخیر؛ مودم ۵ گیگاهرتز بهتر است |
| هات‌اسپات معمولی گوشی | وقتی مودم نیست؛ لپ‌تاپ را به هات‌اسپات گوشی وصل کنید و «هات‌اسپات معمولی» را بزنید |
| وای‌فای ساخت کامپیوتر | بدون مودم و بدون اینترنت؛ نام و رمز را از پنجره کامپیوتر در گوشی بزنید |
| آدرس دستی | اگر کامپیوتر پیدا نشد، IP نمایش داده‌شده در پنجره کامپیوتر را بزنید |

### نکته‌ها و رفع مشکل
- اگر LDPlayer پرسید *Changes take effect after restart*، **Restart now** را بزنید؛ لمس خودش دوباره وصل می‌شود.
- پنجره *Game settings* در LDPlayer را با تیک **No more prompt** و ضربدر ببندید (Modify نزنید).
- اگر بازی روی خود کامپیوتر هم کرش می‌کند، در تنظیمات LDPlayer → **Advanced** مقدار CPU را ۴ و RAM را 4096 بگذارید و حالت گرافیک را عوض کنید.
- پنجره LDPlayer را هنگام بازی کوچک (Minimize) نکنید.
- گزارش مشکل: فایل `%APPDATA%\PlayBridge\host.log` را در یک Issue بفرستید.

---

## English

### Features
- **🎮 Android game mode** – games run on the PC inside LDPlayer 9; only the game screen is captured (no PC cursor), encoded in hardware and shown full screen on the phone. Phone fingers are injected into Android as real multi-touch through `scrcpy-server`'s control channel. Back/Home on the phone exits.
- **🖥 Desktop mode** – stream and control the whole Windows desktop (tap = left click, two-finger tap = right click, two-finger drag = scroll, soft keyboard, gamepad/keyboard keys).
- **Connections** – shared Wi-Fi (recommended), the phone's own hotspot, or a Wi-Fi network created by the PC (Wi-Fi Direct legacy AP). UDP discovery + unicast sweep, manual IP fallback.
- **Pairing** – 4-digit code, then a stored token (hashed on disk), 5 tries per minute.
- **Low latency** – NVENC / AMF / QSV / x264 with zero-latency settings, DXGI desktop duplication, FLV framing so every frame is sent the moment it is encoded, small socket buffers with frame dropping, MediaCodec low-latency decoding, Wi-Fi low-latency lock on the phone.
- **Self-setup** – firewall rules, LDPlayer download/install, ADB debugging, resolution matched to the phone, automatic reconnection of touch when LDPlayer restarts its ADB server.

### Quick start
1. Download the latest Windows zip and APK from **[Releases](../../releases/latest)**.
2. Run `PlayBridge.exe` (allow the firewall prompt), press **Install Android game engine** once, then install your games inside LDPlayer.
3. Install the APK, put both devices on the same Wi-Fi, open the app, tap your PC, choose **Android game**, enter the 4-digit code.

### Ports
TCP 47800 (video + input), UDP 47801 (discovery), 127.0.0.1:47802 (PC control window).

### Build from source
**PC host (Go 1.22+)**
```bash
cd host
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w" -o PlayBridge.exe .
```
Put `ffmpeg.exe` (a full Windows build, e.g. from gyan.dev) next to `PlayBridge.exe`.
`go test ./...` runs the protocol, FLV, game-mode and end-to-end tests (needs `ffmpeg`/`ffprobe` on PATH).

**Android app (Gradle 8.7, Android SDK 34)**
```bash
cd android
gradle assembleDebug   # app/build/outputs/apk/debug/app-debug.apk
```

### Project layout
```
host/      Windows host: capture, encoder, server, pairing, Wi-Fi, game mode (LDPlayer + scrcpy-server), UI
android/   Android client: discovery, pairing, hardware decoding, multi-touch, hotspot helpers
```

### Status
Early version (0.5.x). Tested by the author on Windows 11 + LDPlayer 9 + Android 14 phone. Bug reports with `host.log` are welcome.

### Credits & licenses
- PlayBridge code: MIT (see `LICENSE`).
- [scrcpy-server](https://github.com/Genymobile/scrcpy) (Apache 2.0) is embedded for touch injection.
- [FFmpeg](https://ffmpeg.org) (GPL build) ships in the Windows release zip.
- LDPlayer is a third-party free emulator, downloaded from its official site on request; it is not part of this project.
