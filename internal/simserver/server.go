package simserver

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kindle-inkos/internal/app"
	"kindle-inkos/internal/hal"
)

type Server struct {
	addr string
	app  *app.App
	disp *hal.SimDisplay
	in   *hal.SimInput
}

func New(addr string, application *app.App, disp *hal.SimDisplay, in *hal.SimInput) *Server {
	return &Server{
		addr: addr,
		app:  application,
		disp: disp,
		in:   in,
	}
}

func (s *Server) Start(ctx context.Context) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/frame.png", s.handleFrame)
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/input", s.handleInput)
	// Mount built-in Kindle Web Config Portal directly at /config in simulator!
	// If bound to 0.0.0.0 / :port, expose PC's LAN IPv4 so scanning the QR code from a phone works!
	portalAddr := s.addr
	if host, port, err := net.SplitHostPort(s.addr); err == nil {
		if host == "" || host == "0.0.0.0" || host == "::" {
			if lanIP := detectLANIPv4(); lanIP != "" {
				portalAddr = net.JoinHostPort(lanIP, port)
			} else {
				portalAddr = net.JoinHostPort("127.0.0.1", port)
			}
		}
	}
	s.app.SetPortalURLHint("http://" + portalAddr + "/config")
	s.app.Portal().Mount(mux, "/config")

	srv := &http.Server{
		Addr:    s.addr,
		Handler: mux,
	}
	go func() {
		<-ctx.Done()
		shCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}()

	log.Printf("[Sim] White Kindle Paperwhite 3 simulator running at http://%s", s.addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func (s *Server) handleFrame(w http.ResponseWriter, r *http.Request) {
	pngBytes, mode, cnt, full := s.disp.LatestPNG()
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Ink-Mode", mode.String())
	w.Header().Set("X-Ink-Refresh-Count", strconv.Itoa(cnt))
	w.Header().Set("X-Ink-Full-Count", strconv.Itoa(full))
	_, _ = w.Write(pngBytes)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	_, mode, cnt, full := s.disp.LatestPNG()
	st := s.app.StatusSummary()
	st["last_mode"] = mode.String()
	st["refresh_count"] = cnt
	st["full_count"] = full
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(st)
}

func (s *Server) handleInput(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Type string `json:"type"` // tap | swipe_left | swipe_right | swipe_up | swipe_down | power | lid_close | lid_open
		X    int    `json:"x"`
		Y    int    `json:"y"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ev := hal.InputEvent{X: req.X, Y: req.Y, Time: time.Now()}
	switch req.Type {
	case "power":
		ev.Type = hal.EventPowerKey
	case "swipe_left":
		ev.Type = hal.EventSwipeLeft
	case "swipe_right":
		ev.Type = hal.EventSwipeRight
	case "swipe_up":
		ev.Type = hal.EventSwipeUp
	case "swipe_down":
		ev.Type = hal.EventSwipeDown
	case "lid_close":
		ev.Type = hal.EventLidClose
	case "lid_open":
		ev.Type = hal.EventLidOpen
	default:
		ev.Type = hal.EventTap
	}
	s.in.Inject(ev)
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprint(w, `{"ok":true}`)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprint(w, simulatorHTML)
}

func detectLANIPv4() string {
	conn, err := net.DialTimeout("udp4", "114.114.114.114:53", 500*time.Millisecond)
	if err == nil {
		defer conn.Close()
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil {
			if ip4 := addr.IP.To4(); ip4 != nil && !ip4.IsLoopback() {
				return ip4.String()
			}
		}
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(iface.Name)
		if strings.Contains(name, "vethernet") || strings.Contains(name, "vmware") || strings.Contains(name, "virtual") || strings.Contains(name, "wsl") {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			if ipNet, ok := a.(*net.IPNet); ok {
				if ip4 := ipNet.IP.To4(); ip4 != nil && !ip4.IsLoopback() && !ip4.IsLinkLocalUnicast() {
					return ip4.String()
				}
			}
		}
	}
	return ""
}

const simulatorHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>KindleInkOS · Paperwhite 3 (1072×1448) 模拟器</title>
<style>
  :root { --bg:#16181c; --panel:#20232a; --ink:#eceff4; --muted:#9aa3b2; --border:#303540; }
  * { box-sizing:border-box; }
  body { margin:0; font-family:"Segoe UI","Microsoft YaHei",sans-serif; background:var(--bg); color:var(--ink); display:flex; min-height:100vh; justify-content:center; align-items:center; gap:36px; padding:24px; }
  /* Realistic White Kindle Paperwhite 3 (G090KB) bezel */
  .bezel {
    background: linear-gradient(145deg, #f7f7f5, #e7e6e1);
    border-radius: 34px;
    padding: 46px 40px 84px 40px;
    box-shadow: 0 28px 70px rgba(0,0,0,.55), inset 0 2px 3px rgba(255,255,255,.9), inset 0 -3px 6px rgba(0,0,0,.12);
    position: relative;
    user-select: none;
  }
  .screen-well {
    border: 3px solid #cfcec8;
    border-radius: 4px;
    overflow: hidden;
    background: #eef0ea;
    position: relative;
    box-shadow: inset 0 2px 8px rgba(0,0,0,.18);
  }
  #screen {
    display: block;
    width: 482px;
    height: 651px;
    cursor: pointer;
    filter: contrast(1.02) sepia(0.05);
    transition: filter 0.12s ease;
  }
  #screen.flash { filter: invert(1) contrast(1.2); }
  .brand {
    position: absolute;
    bottom: 24px;
    left: 0; right: 0;
    text-align: center;
    font-size: 24px;
    font-weight: 600;
    letter-spacing: 3px;
    color: #9e9d97;
    font-family: Georgia, serif;
  }
  .side {
    width: 340px;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: 16px;
    padding: 20px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  h1 { margin:0; font-size:18px; }
  .sub { font-size:12px; color:var(--muted); margin-top:-8px; }
  .btn-grid { display:grid; grid-template-columns:1fr 1fr; gap:8px; }
  button {
    background:#2c313c; color:var(--ink); border:1px solid #3f4654; border-radius:10px;
    padding:10px 12px; font-size:13px; cursor:pointer; transition:.15s;
  }
  button:hover { background:#3a4150; border-color:#687387; }
  button.primary { background:#f0f2f5; color:#111; font-weight:600; border-color:#f0f2f5; }
  .kv { font-size:12px; display:flex; justify-content:space-between; padding:6px 0; border-bottom:1px solid #2b303a; }
  .kv span:first-child { color:var(--muted); }
  .mono { font-family:Consolas, monospace; }
  .hint { font-size:12px; color:var(--muted); line-height:1.6; background:#181b20; padding:10px 12px; border-radius:10px; }
</style>
</head>
<body>
  <div class="bezel">
    <div class="screen-well">
      <img id="screen" src="/frame.png" alt="KindleInkOS 1072x1448" draggable="false" />
    </div>
    <div class="brand">kindle</div>
  </div>

  <div class="side">
    <h1>KindleInkOS 实机模拟器</h1>
    <div class="sub">KPW3 White (G090KB) · 1072×1448 · 300 PPI</div>

    <div class="btn-grid">
      <button class="primary" onclick="sendInput('power')">电源键 (封面/唤醒)</button>
      <a href="/config" target="_blank" style="text-decoration:none;"><button class="primary" style="width:100%;background:#dbeafe;color:#111;border-color:#93c5fd;">配置服务器/额度/日程</button></a>
      <button class="primary" style="background:#e5e7eb;color:#111;border-color:#cbd5e1;" onclick="sendInput('swipe_down')">▼ 下拉控制中心</button>
      <button onclick="sendInput('swipe_up')">▲ 收起控制中心</button>
      <button onclick="sendInput('swipe_left')">左滑切页 / 翻页</button>
      <button onclick="sendInput('swipe_right')">右滑切页 / 翻页</button>
    </div>

    <div>
      <div class="kv"><span>刷新模式</span><span class="mono" id="st-mode">--</span></div>
      <div class="kv"><span>累计/全刷次数</span><span class="mono" id="st-cnt">--</span></div>
      <div class="kv"><span>前光亮度</span><span class="mono" id="st-fl">--</span></div>
      <div class="kv"><span>Wi-Fi 同步</span><span class="mono" id="st-sync">--</span></div>
      <div class="kv"><span>封面角标</span><span class="mono" id="st-ov">--</span></div>
      <div class="kv"><span>点击坐标</span><span class="mono" id="st-xy">--</span></div>
    </div>

    <div class="hint">
      <b>KindleInkOS 2.0 交互说明：</b><br/>
      • 顶部状态栏点击或从上向下拖动：呼出全局下拉控制中心<br/>
      • 点击底栏「微读」：进入原生微信读书书架与 300 PPI 阅读器<br/>
      • 阅读时点击右侧/左滑翻页，点击中央呼出工具栏 / 目录 / Aa 排版<br/>
      • 封面模式下点左右边缘切封面，点中间唤醒
    </div>
  </div>

<script>
const img = document.getElementById('screen');
let lastCount = -1;
let downPt = null;

async function refreshScreen(force) {
  try {
    const stRes = await fetch('/api/status');
    const st = await stRes.json();
    document.getElementById('st-mode').textContent = st.last_mode || '--';
    document.getElementById('st-cnt').textContent = (st.refresh_count || 0) + ' / ' + (st.full_count || 0);
    document.getElementById('st-fl').textContent = (st.frontlight ?? 0) + ' / 24';
    document.getElementById('st-sync').textContent = st.synced_at || '--';
    document.getElementById('st-ov').textContent = st.overlay_mode || '--';
    // Subtle frontlight glow simulation
    const br = 0.94 + (st.frontlight || 0) * 0.008;
    img.style.filter = 'contrast(1.02) sepia(0.05) brightness(' + br.toFixed(3) + ')';

    if (force || st.refresh_count !== lastCount) {
      const isFull = lastCount !== -1 && (st.last_mode || '').startsWith('FULL');
      lastCount = st.refresh_count;
      if (isFull) {
        img.classList.add('flash');
        setTimeout(() => img.classList.remove('flash'), 140);
      }
      img.src = '/frame.png?t=' + Date.now();
    }
  } catch (e) {}
}

async function sendInput(type, x=0, y=0) {
  await fetch('/api/input', {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify({type, x, y})
  });
  setTimeout(() => refreshScreen(true), 80);
}

img.addEventListener('mousedown', (e) => {
  const r = img.getBoundingClientRect();
  downPt = { x: e.clientX - r.left, y: e.clientY - r.top };
});

img.addEventListener('mouseup', (e) => {
  if (!downPt) return;
  const r = img.getBoundingClientRect();
  const upX = e.clientX - r.left;
  const upY = e.clientY - r.top;
  const dx = upX - downPt.x;
  const dy = upY - downPt.y;
  downPt = null;

  if (Math.abs(dy) > 45 && Math.abs(dy) > Math.abs(dx)) {
    sendInput(dy > 0 ? 'swipe_down' : 'swipe_up');
    return;
  }
  if (Math.abs(dx) > 45 && Math.abs(dx) > Math.abs(dy)) {
    sendInput(dx < 0 ? 'swipe_left' : 'swipe_right');
    return;
  }
  const kx = Math.round(upX / r.width * 1072);
  const ky = Math.round(upY / r.height * 1448);
  document.getElementById('st-xy').textContent = kx + ', ' + ky;
  sendInput('tap', kx, ky);
});

setInterval(() => refreshScreen(false), 700);
refreshScreen(true);
</script>
</body>
</html>`
