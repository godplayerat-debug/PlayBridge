package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

func localIPs() []string {
	var out []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || virtualAdapter(i.Name) {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			// 192.168.56.x is VirtualBox's host-only network, never reachable from a phone
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() && !(n.IP.To4()[0] == 192 && n.IP.To4()[1] == 168 && n.IP.To4()[2] == 56) {
				out = append(out, n.IP.String())
			}
		}
	}
	return out
}

func uiHandler(srv *Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/html; charset=utf-8")
		w.Write([]byte(pageHTML))
	})
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		name, _ := os.Hostname()
		json.NewEncoder(w).Encode(map[string]any{
			"name": name, "ips": localIPs(), "code": srv.store.Code(),
			"status": srv.status.Load(), "devices": srv.store.List(), "autostart": autostartOn(),
		})
	})
	mux.HandleFunc("/api/forget", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			srv.store.ForgetPrefix(r.URL.Query().Get("id"))
			srv.mu.Lock()
			if srv.cur != nil { // drop the live session too
				srv.cur.cancel()
				srv.cur.conn.Close()
			}
			srv.mu.Unlock()
		}
	})
	mux.HandleFunc("/api/engine", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			installEngine()
		}
		json.NewEncoder(w).Encode(engineState())
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(AppVersion)) })
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			apStop()
			go func() { time.Sleep(100 * time.Millisecond); os.Exit(0) }()
		}
	})
	mux.HandleFunc("/api/ap", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if r.URL.Query().Get("on") == "1" {
				apStart()
			} else {
				apStop()
			}
		}
		json.NewEncoder(w).Encode(apState())
	})
	mux.HandleFunc("/api/wifi", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			return
		}
		var req struct{ SSID, Pass string }
		json.NewDecoder(r.Body).Decode(&req)
		err := joinWifi(strings.TrimSpace(req.SSID), req.Pass)
		msg := "وصل شد. حالا در گوشی کامپیوتر را انتخاب کنید"
		if err != nil {
			msg = err.Error()
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": err == nil, "msg": msg})
	})
	mux.HandleFunc("/api/autostart", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			setAutostart(r.URL.Query().Get("on") == "1")
		}
	})
	// only accept requests addressed to the loopback UI (blocks DNS-rebinding pages)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, "127.0.0.1:") {
			http.Error(w, "forbidden", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

const pageHTML = `<!doctype html><html lang="fa" dir="rtl"><head><meta charset="utf-8"><title>PlayBridge</title>
<style>body{font-family:Tahoma,Segoe UI,sans-serif;background:#0f1115;color:#e8e8e8;margin:0;padding:24px}
.card{background:#1a1d24;border-radius:16px;padding:18px;margin-bottom:14px}
.code{font-size:56px;letter-spacing:12px;text-align:center;font-weight:bold;direction:ltr;color:#7ee787}
.muted{color:#9aa0a6;font-size:14px}.live{color:#7ee787}.row{display:flex;justify-content:space-between;align-items:center;padding:6px 0}
input{width:100%;box-sizing:border-box;margin:6px 0;padding:10px;border-radius:10px;border:1px solid #30363d;background:#0f1115;color:#fff;font-size:16px}
button{background:#30363d;color:#fff;border:0;border-radius:10px;padding:8px 14px;cursor:pointer}</style></head><body>
<h2 style="margin-top:0">PlayBridge <span class="muted" id="name"></span></h2>
<div class="card"><div class="muted">کد جفت‌سازی — در برنامه گوشی وارد کنید</div><div class="code" id="code">----</div>
<div class="muted" style="text-align:center">اتصال با وای‌فای مشترک (پیشنهادی): گوشی و کامپیوتر به یک وای‌فای وصل باشند · <span id="ips" dir="ltr"></span></div></div>
<div class="card"><div id="st" class="muted">منتظر اتصال گوشی…</div></div>
<div class="card"><div>🎮 بازی اندروید</div><div id="eng" class="muted">…</div>
<button id="engbtn" style="display:none;margin-top:8px" onclick="fetch('/api/engine',{method:'POST'}).then(engTick)">نصب موتور بازی اندروید (یک بار)</button>
<div class="muted" style="margin-top:6px">بازی‌ها را داخل موتور بازی نصب کنید؛ در گوشی «بازی اندروید» را بزنید. «کنترل کامپیوتر» هم برای دیدن و کنترل خود ویندوز است.</div></div>
<div class="card"><div class="muted">دستگاه‌های مورد اعتماد</div><div id="dev"></div></div>
<div class="card"><div class="muted">بدون مودم و وای‌فای؟ در گوشی «بدون وای‌فای» را بزنید و نام و رمزی که نشان می‌دهد را اینجا بنویسید:</div>
<input id="ssid" placeholder="نام شبکه گوشی" dir="ltr"><input id="wpass" placeholder="رمز" dir="ltr">
<button onclick="joinWifi()">اتصال به گوشی</button> <span id="wmsg" class="muted"></span>
<div class="muted" style="margin-top:12px">یا کامپیوتر خودش وای‌فای بسازد (اینترنت کامپیوتر معمولاً قطع نمی‌شود):</div>
<button id="apbtn" onclick="toggleAp()">ساخت وای‌فای کامپیوتر</button>
<div id="apinfo" class="muted"></div></div>
<div class="card row"><label><input type="checkbox" id="auto" onchange="fetch('/api/autostart?on='+(this.checked?1:0),{method:'POST'})"> اجرا هنگام روشن شدن ویندوز</label></div>
<script>
async function tick(){try{const s=await (await fetch('/api/state')).json();
document.getElementById('name').textContent=s.name;document.getElementById('code').textContent=s.code;
document.getElementById('ips').textContent=(s.ips||[]).join('  ');document.getElementById('auto').checked=s.autostart;
const t=s.status;document.getElementById('st').innerHTML=t&&t.device?'<span class="live">● در حال پخش برای «'+esc(t.device)+'»</span><br><span class="muted">'+t.res+' · '+t.fps+' fps · تأخیر شبکه '+t.rtt_ms+' ms · '+t.encoder+'</span>':'منتظر اتصال گوشی…';
const d=document.getElementById('dev');d.innerHTML='';for(const[k,v]of Object.entries(s.devices||{})){const r=document.createElement('div');r.className='row';
r.innerHTML='<span>'+esc(v.name)+'</span>';const b=document.createElement('button');b.textContent='حذف';b.onclick=()=>fetch('/api/forget?id='+k,{method:'POST'}).then(tick);r.appendChild(b);d.appendChild(r)}
if(!d.innerHTML)d.innerHTML='<span class="muted">هنوز هیچ</span>'}catch(e){}}
async function joinWifi(){const m=document.getElementById('wmsg');m.textContent='در حال اتصال…';
try{const r=await (await fetch('/api/wifi',{method:'POST',body:JSON.stringify({ssid:document.getElementById('ssid').value,pass:document.getElementById('wpass').value})})).json();m.textContent=r.msg}catch(e){m.textContent='خطا'}}
let apOn=false;
function showAp(s){apOn=s.on;document.getElementById('apbtn').textContent=s.on?'خاموش کردن وای‌فای کامپیوتر':'ساخت وای‌فای کامپیوتر';
document.getElementById('apinfo').innerHTML=(s.status?esc(s.status):'')+(s.on&&s.ssid?'<br>در گوشی «وصل به وای‌فای کامپیوتر» را بزنید:<br>نام: <b dir="ltr">'+esc(s.ssid)+'</b><br>رمز: <b dir="ltr">'+esc(s.pass)+'</b>':'')}
async function toggleAp(){showAp(await (await fetch('/api/ap?on='+(apOn?0:1),{method:'POST'})).json())}
setInterval(async()=>{try{showAp(await (await fetch('/api/ap')).json())}catch(e){}},2000);
async function engTick(){try{const e=await (await fetch('/api/engine')).json();document.getElementById('eng').textContent=e.installed?e.msg:(e.msg||'موتور بازی هنوز نصب نیست');
document.getElementById('engbtn').style.display=(e.installed||e.installing)?'none':'inline-block'}catch(x){}}
engTick();setInterval(engTick,2000);
function esc(x){return String(x).replace(/[&<>"]/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]))}
tick();setInterval(tick,1000)</script></body></html>`

// virtualAdapter hides VirtualBox/VMware/Hyper-V/VPN adapters, which a phone can never reach.
func virtualAdapter(name string) bool {
	n := strings.ToLower(name)
	for _, k := range []string{"virtualbox", "vmware", "vethernet", "hyper-v", "docker", "wsl", "loopback", "tap", "tun", "wireguard", "openvpn", "vpn", "zerotier", "tailscale", "radmin", "hamachi"} {
		if strings.Contains(n, k) {
			return true
		}
	}
	return false
}
