package web

import (
	"encoding/json"
	"net/http"
	"runtime"
	"strings"

	"github.com/shirou/gopsutil/v3/disk"
)

type diskInfo struct {
	Mount   string  `json:"mount"`
	Fs      string  `json:"fs"`
	TotalGB float64 `json:"total_gb"`
	UsedGB  float64 `json:"used_gb"`
	FreeGB  float64 `json:"free_gb"`
	UsedPct float64 `json:"used_pct"`
}

type diskPayload struct {
	OS    string     `json:"os"`
	Disks []diskInfo `json:"disks"`
}

func apiDiskHandler(w http.ResponseWriter, r *http.Request) {
	payload := diskPayload{OS: runtime.GOOS}

	parts, err := disk.Partitions(false)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(payload)
		return
	}

	seen := map[string]bool{}
	for _, p := range parts {
		if seen[p.Mountpoint] {
			continue
		}
		u, err := disk.Usage(p.Mountpoint)
		if err != nil || u.Total <= 0 {
			continue
		}
		seen[p.Mountpoint] = true

		payload.Disks = append(payload.Disks, diskInfo{
			Mount:   strings.TrimSuffix(p.Mountpoint, `\`) + `\`,
			Fs:      p.Fstype,
			TotalGB: float64(u.Total) / (1024 * 1024 * 1024),
			UsedGB:  float64(u.Used) / (1024 * 1024 * 1024),
			FreeGB:  float64(u.Free) / (1024 * 1024 * 1024),
			UsedPct: u.UsedPercent,
		})
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(payload)
}

func disksPageHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	html := `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="UTF-8">
<title>Диски — Диагностика ПК</title>
<style>
` + baseCSS + `
.disks-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
  gap: 20px;
}
.disk-card {
  background:
    linear-gradient(45deg, #1c1105 25%, transparent 25%, transparent 75%, #1c1105 75%),
    linear-gradient(45deg, #1c1105 25%, transparent 25%, transparent 75%, #1c1105 75%),
    #120b05;
  background-size: 48px 48px;
  background-position: 0 0, 24px 24px;
  border: 1px solid #5a3a1a;
  border-radius: 8px;
  padding: 20px;
  text-align: center;
  box-shadow: 0 2px 8px rgba(0,0,0,0.45);
}
.disk-card:hover { border-color: #b8860b; }
.donut {
  width: 160px; height: 160px;
  border-radius: 50%;
  margin: 0 auto;
  position: relative;
  display: flex; align-items: center; justify-content: center;
  border: 2px solid #b8860b;
  box-shadow: 0 0 14px rgba(217,169,74,0.25);
}
.donut::before {
  content: '';
  position: absolute;
  width: 100px; height: 100px;
  background: #120b05;
  border-radius: 50%;
}
.donut-label {
  position: relative;
  font-size: 22px;
  font-weight: bold;
  color: #f5ead6;
  font-family: Consolas, 'Courier New', monospace;
}
.disk-mount { font-size: 18px; font-weight: bold; color: #e8c877; margin-top: 12px; }
.disk-detail { color: #9a8660; font-size: 13px; margin-top: 4px; font-family: Consolas, 'Courier New', monospace; }
.note { color: #7a6848; font-size: 12px; margin-top: 6px; font-family: Consolas, 'Courier New', monospace; }
.nav-links a { color: #d9a94a; text-decoration: none; margin-right: 15px; }
.nav-links a:hover { text-decoration: underline; }
</style>
<script>
var heartbeatTimer = null;
var alive = true;

function startHeartbeat() {
    if (heartbeatTimer) clearInterval(heartbeatTimer);
    heartbeatTimer = setInterval(function() {
        if (!alive) return;
        fetch('/heartbeat').catch(function() {
            if (!alive) return;
            alive = false;
            if (heartbeatTimer) clearInterval(heartbeatTimer);
            document.body.innerHTML = '<div style="text-align:center; padding-top:100px; color:#f5ead6;">' +
                '<h2>Сервер остановлен</h2>' +
                '<p>Вернитесь в консоль и запустите веб-режим снова.</p></div>';
        });
    }, 3000);
}

document.addEventListener('visibilitychange', function() {
    if (!document.hidden && alive) {
        fetch('/heartbeat').then(function() { loadDisks(); }).catch(function() {});
    }
});

function doExit() {
    document.body.innerHTML = '<div style="text-align:center; padding-top:100px; color:#f5ead6;"><h2>Сервер останавливается...</h2><p>Можно закрыть вкладку.</p></div>';
    fetch('/shutdown');
}

function diskColor(pct) {
    if (pct < 80) return '#2ecc71';
    if (pct < 92) return '#f39c12';
    return '#e74c3c';
}

function renderDisks(d) {
    var grid = document.getElementById('disks');
    if (!d.disks || d.disks.length === 0) {
        grid.innerHTML = '<p style="color:#9a8660;">Данные о дисках недоступны.</p>';
        return;
    }
    var html = '';
    for (var i = 0; i < d.disks.length; i++) {
        var dk = d.disks[i];
        var deg = Math.min(dk.used_pct, 100) * 3.6;
        var color = diskColor(dk.used_pct);
        html += '<div class="disk-card">' +
            '<div class="donut" style="background: conic-gradient(' + color + ' 0deg ' + deg + 'deg, #2a1c0e ' + deg + 'deg 360deg);">' +
            '<span class="donut-label">' + dk.used_pct.toFixed(1) + '%</span></div>' +
            '<div class="disk-mount">&#9820; ' + dk.mount.replace(/\\\\/g, '') + '</div>' +
            '<div class="disk-detail">' + dk.fs.toUpperCase() + ' &middot; занято ' + dk.used_gb.toFixed(1) +
            ' ГБ из ' + dk.total_gb.toFixed(1) + ' ГБ</div>' +
            '<div class="note">свободно: ' + dk.free_gb.toFixed(1) + ' ГБ</div>' +
            '</div>';
    }
    grid.innerHTML = html;
    var stamp = document.getElementById('updated');
    if (stamp) stamp.textContent = 'Обновлено: ' + new Date().toLocaleTimeString();
}

function loadDisks() {
    fetch('/api/disk')
        .then(function(r) { return r.json(); })
        .then(renderDisks)
        .catch(function(e) {
            var grid = document.getElementById('disks');
            if (grid) grid.innerHTML = '<p style="color:#ff6b5e;">Не удалось получить данные: ' + e + '</p>';
        });
}
</script>
</head>
<body>
<div class="top-bar">
<h1 class="plaque">&#9820; Диски — занятое место</h1>
<button class="btn-exit" onclick="doExit()">&#10006; Выход</button>
</div>
<div class="nav-links" style="margin-bottom:15px;">
<a href="/">&#8592; Главная</a>
<a href="/monitor">&#9822; Мониторинг</a>
</div>

<div class="card">
<p style="color:#9a8660; margin-top:0;" id="updated">Загрузка...</p>
<div class="disks-grid" id="disks">Загрузка данных...</div>
</div>

<footer><hr><p>Диагностика ПК &copy; 2026</p></footer>
<script>
startHeartbeat();
loadDisks();
setInterval(loadDisks, 30000);
</script>
</body>
</html>`

	_, _ = w.Write([]byte(html))
}
