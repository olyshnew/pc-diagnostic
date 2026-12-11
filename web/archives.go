package web

import (
	"fmt"
	"net/http"
	"path/filepath"

	"pc-diagnostic/archive"
	"pc-diagnostic/baseline"
)

func apiArchivesHandler(w http.ResponseWriter, r *http.Request) {
	dirs := archive.List()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	fmt.Fprint(w, `{"archives":[`)
	for i, d := range dirs {
		if i > 0 {
			fmt.Fprint(w, ",")
		}
		fmt.Fprintf(w, "%q", d)
	}
	fmt.Fprint(w, "]}")
}

func apiArchivesCompareHandler(w http.ResponseWriter, r *http.Request) {
	lookup := map[string]bool{}
	for _, d := range archive.List() {
		lookup[d] = true
	}

	a := r.URL.Query().Get("a")
	b := r.URL.Query().Get("b")
	if a == "" || b == "" || !lookup[a] || !lookup[b] {
		http.Error(w, "Некорректные имена архивов.", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	text := archive.CompareText(
		filepath.Join("logs", a),
		filepath.Join("logs", b),
	) + baseline.CompareDirs(
		filepath.Join("logs", a),
		filepath.Join("logs", b),
	)
	_, _ = w.Write([]byte(text))
}

func archivesPageHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	html := `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="UTF-8">
<title>Архивы — Диагностика ПК</title>
<style>
` + baseCSS + `
select {
  padding: 8px;
  border-radius: 5px;
  border: 1px solid #8a5a1e;
  background: #120b05;
  color: #f5ead6;
  font-size: 15px;
  font-family: Georgia, serif;
}
button {
  background: linear-gradient(180deg, #f4d78a, #b8860b);
  color: #2b1a08;
  border: 1px solid #8a5a1e;
  border-radius: 6px;
  cursor: pointer;
  padding: 9px 22px;
  font-size: 15px;
  font-family: Georgia, serif;
  font-weight: bold;
  transition: filter 0.2s;
}
button:hover { filter: brightness(1.15); }
button:disabled { opacity: 0.45; cursor: wait; filter: none; }
.row { display: flex; gap: 15px; align-items: center; flex-wrap: wrap; }
.row label { font-weight: bold; color: #e8c877; }
#diff {
  background: #120b05;
  color: #e9dcbb;
  border: 1px solid #3a2410;
  padding: 15px;
  border-radius: 5px;
  white-space: pre-wrap;
  word-wrap: break-word;
  font-family: Consolas, 'Courier New', monospace;
  font-size: 13px;
  max-height: 500px;
  overflow-y: auto;
  display: none;
}
.diff-line { display: block; }
.minus { color: #ff7675; }
.plus { color: #55efc4; }
.warn { color: #f39c12; }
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

var archives = [];

function loadArchives() {
    fetch('/api/archives')
        .then(function(r) { return r.json(); })
        .then(function(d) {
            archives = d.archives || [];
            var selA = document.getElementById('sel-a');
            var selB = document.getElementById('sel-b');
            selA.innerHTML = '';
            selB.innerHTML = '';
            if (archives.length === 0) {
                document.getElementById('hint').textContent =
                    'Архивов пока нет. Они создаются при каждом сохранении отчёта.';
                return;
            }
            document.getElementById('hint').textContent =
                'Найдено архивов: ' + archives.length + '. Выберите два для сравнения.';
            for (var i = 0; i < archives.length; i++) {
                selA.add(new Option(archives[i], archives[i]));
                selB.add(new Option(archives[i], archives[i]));
            }
            if (archives.length > 1) selB.selectedIndex = 1;
        })
        .catch(function(e) {
            document.getElementById('hint').textContent = 'Ошибка загрузки списка: ' + e;
        });
}

function compare() {
    var a = document.getElementById('sel-a').value;
    var b = document.getElementById('sel-b').value;
    if (!a || !b || a === b) {
        alert('Выберите два разных архива.');
        return;
    }
    var btn = document.getElementById('btn-compare');
    btn.disabled = true;
    btn.textContent = 'Сравнение...';
    fetch('/api/archives/compare?a=' + encodeURIComponent(a) + '&b=' + encodeURIComponent(b))
        .then(function(r) {
            if (!r.ok) throw new Error('HTTP ' + r.status);
            return r.text();
        })
        .then(function(text) {
            renderDiff(text);
        })
        .catch(function(e) {
            document.getElementById('diff').style.display = 'block';
            document.getElementById('diff').textContent = 'Ошибка сравнения: ' + e;
        })
        .then(function() {
            btn.disabled = false;
            btn.textContent = 'Сравнить';
        });
}

function renderDiff(text) {
    var el = document.getElementById('diff');
    el.style.display = 'block';
    el.innerHTML = '';
    var lines = text.split('\n');
    for (var i = 0; i < lines.length; i++) {
        var div = document.createElement('span');
        div.className = 'diff-line';
        var l = lines[i];
        if (l.indexOf('- ') === 0) div.className += ' minus';
        else if (l.indexOf('+ ') === 0) div.className += ' plus';
        else if (l.indexOf('[!]') === 0) div.className += ' minus';
        else if (l.indexOf('[+]') === 0) div.className += ' plus';
        else if (l.indexOf('[-]') === 0) div.className += ' warn';

        div.textContent = l;
        el.appendChild(div);
    }
}
</script>
</head>
<body>
<div class="top-bar">
<h1 class="plaque">&#9823; Архивы отчётов</h1>
<button class="btn-exit" onclick="doExit()">&#10006; Выход</button>
</div>
<div class="nav-links" style="margin-bottom:15px;">
<a href="/">&#8592; Главная</a>
<a href="/diagnostic">&#9818; Диагностика</a>
</div>

<div class="card">
<p id="hint" style="color:#9a8660;">Загрузка списка...</p>
<div class="row">
    <label>Старый архив:</label>
    <select id="sel-a" style="min-width:220px;"></select>
    <label>Новый архив:</label>
    <select id="sel-b" style="min-width:220px;"></select>
    <button id="btn-compare" onclick="compare()">Сравнить</button>
</div>
</div>

<pre id="diff"></pre>

<footer><hr><p>Диагностика ПК &copy; 2026</p></footer>
<script>
startHeartbeat();
loadArchives();
</script>
</body>
</html>`

	_, _ = w.Write([]byte(html))
}
