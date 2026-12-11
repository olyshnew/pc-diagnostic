package web

import (
	"net/http"

	"pc-diagnostic/history"
)

func apiHistoryHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(history.SummaryText()))
}

func historyPageHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	html := `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="UTF-8">
<title>История мониторинга — Диагностика ПК</title>
<style>
` + baseCSS + `
#summary {
  background: #120b05;
  color: #e9dcbb;
  border: 1px solid #3a2410;
  padding: 15px;
  border-radius: 5px;
  white-space: pre-wrap;
  word-wrap: break-word;
  font-family: Consolas, 'Courier New', monospace;
  font-size: 13px;
}
.warn-line { color: #f39c12; }
.crit-line { color: #ff7675; }
.ok-line { color: #55efc4; }
.hint { color: #9a8660; font-size: 13px; }
.nav-links a { color: #d9a94a; text-decoration: none; margin-right: 15px; }
.nav-links a:hover { text-decoration: underline; }
code {
  background: #120b05;
  border: 1px solid #3a2410;
  border-radius: 3px;
  padding: 2px 6px;
  color: #e8c877;
  font-family: Consolas, 'Courier New', monospace;
  font-size: 12px;
}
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

function renderSummary(text) {
    var el = document.getElementById('summary');
    el.innerHTML = '';
    var lines = text.split('\n');
    for (var i = 0; i < lines.length; i++) {
        var span = document.createElement('span');
        var l = lines[i];
        if (l.indexOf('[!]') === 0) span.className = 'crit-line';
        else if (l.indexOf('[i]') === 0) span.className = 'warn-line';
        else if (l.indexOf('[✓]') === 0) span.className = 'ok-line';
        span.textContent = l;
        el.appendChild(span);
        el.appendChild(document.createTextNode('\n'));
    }
}

function loadHistory() {
    fetch('/api/history')
        .then(function(r) { return r.text(); })
        .then(renderSummary)
        .catch(function(e) {
            document.getElementById('summary').textContent = 'Ошибка загрузки: ' + e;
        });
}
</script>
</head>
<body>
<div class="top-bar">
<h1 class="plaque">&#9822; История мониторинга</h1>
<button class="btn-exit" onclick="doExit()">&#10006; Выход</button>
</div>
<div class="nav-links" style="margin-bottom:15px;">
<a href="/">&#8592; Главная</a>
<a href="/monitor">&#9822; Мониторинг</a>
</div>

<div class="card">
<p class="hint">Сводка по журналу schedule_log.csv: средние и пиковые значения за весь период сбора метрик.</p>
<div id="summary">Загрузка...</div>
<p class="hint" style="margin-top:12px;">Журнал наполняется при запуске: <code>pc-diagnostic.exe --schedule=60</code></p>
</div>

<footer><hr><p>Диагностика ПК &copy; 2026</p></footer>
<script>
startHeartbeat();
loadHistory();
</script>
</body>
</html>`

	_, _ = w.Write([]byte(html))
}
