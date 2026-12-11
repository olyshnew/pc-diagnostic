package web

import (
	"fmt"
	"net/http"
	"strings"

	"pc-diagnostic/hardware"
)

func apiSummaryHandler(w http.ResponseWriter, r *http.Request) {
	hwResults := hardware.RunDiagnostics()

	var b strings.Builder
	for _, res := range hwResults {
		if res.Error != nil {
			fmt.Fprintf(&b, "- %s: ошибка (%v)\n", res.Name, res.Error)
			continue
		}
		lines := strings.Split(strings.TrimSpace(res.Value), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line != "" && !strings.HasSuffix(line, ":") {
				fmt.Fprintf(&b, "- %s: %s\n", res.Name, line)
				break
			}
		}
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func summaryPageHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	html := `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="UTF-8">
<title>Краткая сводка — Диагностика ПК</title>
<style>
` + baseCSS + `
.sum-row {
  display: flex;
  align-items: baseline;
  gap: 10px;
  padding: 8px 0;
  border-bottom: 1px solid #2a1c0e;
}
.sum-row:last-child { border-bottom: none; }
.sum-name { font-weight: bold; color: #e8c877; min-width: 180px; }
.sum-val { color: #d8c9a4; font-family: Consolas, 'Courier New', monospace; }
.sum-err { color: #ff6b5e; }
.spinner {
  width: 40px; height: 40px;
  border: 4px solid #3a2410;
  border-top: 4px solid #d9a94a;
  border-radius: 50%;
  animation: spin 1s linear infinite;
  margin: 20px auto;
}
@keyframes spin { 0% { transform: rotate(0deg); } 100% { transform: rotate(360deg); } }
#loading { text-align: center; padding: 30px; }
#loading p { color: #9a8660; margin-top: 10px; }
.elapsed { color: #9a8660; font-size: 13px; margin-top: 10px; font-family: Consolas, 'Courier New', monospace; }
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

function doExit() {
    document.body.innerHTML = '<div style="text-align:center; padding-top:100px; color:#f5ead6;"><h2>Сервер останавливается...</h2><p>Можно закрыть вкладку.</p></div>';
    fetch('/shutdown');
}

var startedAt = Date.now();

function loadSummary() {
    fetch('/api/summary')
        .then(function(r) {
            if (!r.ok) throw new Error('HTTP ' + r.status);
            return r.text();
        })
        .then(function(text) {
            document.getElementById('loading').style.display = 'none';
            render(text);
        })
        .catch(function(err) {
            document.getElementById('loading').innerHTML =
                '<h2 style="color:#ff6b5e;">Ошибка</h2><p>Не удалось получить данные: ' + err + '</p>';
        });
}

function render(text) {
    var box = document.getElementById('results');
    box.innerHTML = '';
    var lines = text.split('\n');
    var count = 0;
    for (var i = 0; i < lines.length; i++) {
        var l = lines[i].trim();
        if (l === '') continue;
        count++;
        var body = l;
        if (body.indexOf('- ') === 0) body = body.substring(2);

        var row = document.createElement('div');
        row.className = 'sum-row';

        var sep = body.indexOf(':');
        var nameEl = document.createElement('span');
        nameEl.className = 'sum-name';
        var valEl = document.createElement('span');
        if (sep > 0) {
            nameEl.textContent = body.substring(0, sep);
            valEl.textContent = body.substring(sep + 1).trim();
        } else {
            nameEl.textContent = '';
            valEl.textContent = body;
        }
        if (body.indexOf('ошибка') >= 0) valEl.className = 'sum-err';
        else valEl.className = 'sum-val';

        row.appendChild(nameEl);
        row.appendChild(valEl);
        box.appendChild(row);
    }
    if (count === 0) {
        box.innerHTML = '<p style="color:#9a8660;">Данные не получены.</p>';
        return;
    }
    var elapsed = ((Date.now() - startedAt) / 1000).toFixed(0);
    document.getElementById('elapsed').textContent =
        'Модулей: ' + count + '. Время выполнения: ' + elapsed + ' сек.';
}
</script>
</head>
<body>
<div class="top-bar">
<h1 class="plaque">&#9821; Краткая сводка</h1>
<button class="btn-exit" onclick="doExit()">&#10006; Выход</button>
</div>
<div class="nav-links" style="margin-bottom:15px;">
<a href="/">&#8592; Главная</a>
<a href="/diagnostic">&#9818; Полная диагностика</a>
</div>

<div id="loading">
    <div class="card">
        <div class="spinner"></div>
        <p>Сбор данных об оборудовании...</p>
    </div>
</div>

<div class="card">
    <div id="results"></div>
    <div class="elapsed" id="elapsed"></div>
</div>

<footer><hr><p>Диагностика ПК &copy; 2026</p></footer>
<script>
startHeartbeat();
loadSummary();
</script>
</body>
</html>`

	_, _ = w.Write([]byte(html))
}
