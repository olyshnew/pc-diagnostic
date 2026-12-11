package web

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"pc-diagnostic/hardware"
	"pc-diagnostic/monitor"
	"pc-diagnostic/report"
	"pc-diagnostic/system"
	"pc-diagnostic/utils"
	"pc-diagnostic/thresholds"
	"pc-diagnostic/baseline"
)

const baseCSS = `
body {
  font-family: Georgia, 'Times New Roman', serif;
  background-color: #1a120b;
  background-image:
    linear-gradient(45deg, #221709 25%, transparent 25%, transparent 75%, #221709 75%),
    linear-gradient(45deg, #221709 25%, transparent 25%, transparent 75%, #221709 75%);
  background-size: 96px 96px;
  background-position: 0 0, 48px 48px;
  color: #f5ead6;
  padding: 20px;
  max-width: 1100px;
  margin: 0 auto;
}
a { color: #d9a94a; }
a:hover { color: #f0c96a; }
.top-bar { display: flex; justify-content: space-between; align-items: center; margin-bottom: 10px; }
h1.plaque {
  display: inline-block;
  background: linear-gradient(180deg, #f4d78a, #b8860b);
  color: #2b1a08;
  border: 1px solid #8a5a1e;
  border-radius: 6px;
  padding: 8px 22px;
  font-size: 26px;
  margin: 10px 0;
  box-shadow: 0 2px 6px rgba(0,0,0,0.5);
}
.card {
  background: rgba(20, 13, 7, 0.92);
  border: 1px solid #5a3a1a;
  border-radius: 8px;
  padding: 20px;
  margin-bottom: 20px;
  box-shadow: 0 2px 8px rgba(0,0,0,0.45);
}
h2 { color: #d9a94a; border-left: 4px solid #b8860b; padding-left: 10px; margin-top: 0; }
h3 { color: #e8c877; }
pre {
  background: #120b05;
  border: 1px solid #3a2410;
  border-radius: 5px;
  padding: 12px;
  color: #e9dcbb;
  font-family: Consolas, 'Courier New', monospace;
  font-size: 14px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-wrap: break-word;
}
.error { color: #ff6b5e; }
.btn-exit {
  background: linear-gradient(180deg, #8f2f22, #6b1f15);
  color: #f5ead6;
  border: 1px solid #a4442f;
  padding: 8px 20px;
  border-radius: 5px;
  cursor: pointer;
  font-size: 14px;
  font-family: Georgia, serif;
  transition: background 0.2s;
}
.btn-exit:hover { background: linear-gradient(180deg, #a83a2a, #7d2a1c); }
.btn-exit { color: #f5e2d0; }
footer { margin-top: 40px; color: #9a8660; text-align: center; }
footer hr { border: none; border-top: 1px solid #3a2410; }
`

type PageData struct {
	Title      string
	Date       string
	Hardware   []hardware.DiagnosticResult
	SystemInfo map[string]string
}

var (
	lastHeartbeat   time.Time
	mu              sync.Mutex
	server          *http.Server
	serverDone      chan struct{}
	lastReport      report.Report
	lastReportReady bool
)

func openBrowser(url string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		_ = exec.Command("open", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}

func StartServer() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", landingHandler)
	mux.HandleFunc("/diagnostic", renderHandler)
	mux.HandleFunc("/api/diagnostic", apiDiagnosticHandler)
	mux.HandleFunc("/monitor", monitorHandler)
	mux.HandleFunc("/api/stats", statsHandler)
	mux.HandleFunc("/api/disk", apiDiskHandler)
	mux.HandleFunc("/disks", disksPageHandler)
	mux.HandleFunc("/api/archives", apiArchivesHandler)
	mux.HandleFunc("/api/archives/compare", apiArchivesCompareHandler)
	mux.HandleFunc("/archives", archivesPageHandler)
	mux.HandleFunc("/api/history", apiHistoryHandler)
	mux.HandleFunc("/history", historyPageHandler)
	mux.HandleFunc("/api/summary", apiSummaryHandler)
	mux.HandleFunc("/summary", summaryPageHandler)

	mux.HandleFunc("/api/baseline", apiBaselineHandler)
	mux.HandleFunc("/baseline", baselinePageHandler)
	mux.HandleFunc("/about", aboutPageHandler)

	mux.HandleFunc("/stress", stressPageHandler)
	mux.HandleFunc("/api/stress/start", stressStartHandler)
	mux.HandleFunc("/api/stress/status", stressStatusHandler)
	mux.HandleFunc("/api/stress/gpu/start", stressGPUStartHandler)
	mux.HandleFunc("/api/stress/gpu/progress", stressGPUProgressHandler)
	mux.HandleFunc("/api/stress/gpu/finish", stressGPUFinishHandler)
	mux.HandleFunc("/api/report", apiReportHandler)
	mux.HandleFunc("/heartbeat", heartbeatHandler)
	mux.HandleFunc("/shutdown", shutdownHandler)

	const port = ":9090"

	mu.Lock()
	lastHeartbeat = time.Now()
	mu.Unlock()

	ln, err := net.Listen("tcp", port)
	if err != nil {
		fmt.Printf("Не удалось запустить сервер: %v\n", err)
		return
	}

	server = &http.Server{
		Handler:      withBasicAuth(mux),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Minute,
		IdleTimeout:  120 * time.Second,
	}
	serverDone = make(chan struct{})

	go func() {
		err := server.Serve(ln)
		if err != nil && err != http.ErrServerClosed {
			fmt.Printf("\nСервер остановлен: %v\n", err)
		}
		close(serverDone)
	}()

	go func() {
		for {
			select {
			case <-serverDone:
				return
			case <-time.After(10 * time.Second):
				mu.Lock()
				idle := time.Since(lastHeartbeat)
				mu.Unlock()
				if idle > 60*time.Second {
					fmt.Println("\nВкладка браузера закрыта. Остановка сервера...")
					if server != nil {
						_ = server.Close()
					}
					return
				}
			}
		}
	}()

	fmt.Println("Веб-сервер запущен на http://localhost:9090")

	time.Sleep(500 * time.Millisecond)

	fmt.Println("Открываем браузер...")
	mu.Lock()
	target := startPath
	startPath = "/"
	mu.Unlock()
	openBrowser("http://localhost:9090" + target)

	<-serverDone
	fmt.Println("\nВозврат в меню...")
	time.Sleep(500 * time.Millisecond)
}

func heartbeatHandler(w http.ResponseWriter, r *http.Request) {
	mu.Lock()
	lastHeartbeat = time.Now()
	mu.Unlock()
	w.WriteHeader(http.StatusOK)
}

func shutdownHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	go func() {
		time.Sleep(300 * time.Millisecond)
		if server != nil {
			_ = server.Close()
		}
	}()
}

func apiBaselineHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")

	newSnap := baseline.Take()
	if old, ok := baseline.LoadLast(); ok {
		_, _ = w.Write([]byte(baseline.CompareText(old, newSnap)))
		return
	}
	_, _ = w.Write([]byte("Baseline-снимка ещё нет. Скачайте отчёт (кнопки экспорта на странице «Диагностика») — снимок создастся автоматически.\n"))
}

func statsHandler(w http.ResponseWriter, r *http.Request) {
	stats := monitor.GetStats()

	data, _ := json.Marshal(stats)
	var m map[string]interface{}
	_ = json.Unmarshal(data, &m)

	getF := func(k string) float64 {
		v, _ := m[k].(float64)
		return v
	}

	stCPU := thresholds.ForCPU(getF("cpu_total"))
	stRAM := thresholds.ForRAM(getF("ram_used_pct"))
	stTemp := thresholds.ForTemp(getF("cpu_temp"))

	m["status_cpu"] = string(stCPU)
	m["status_ram"] = string(stRAM)
	m["status_temp"] = string(stTemp)
	m["status_overall"] = string(thresholds.Worst(stCPU, stRAM, stTemp))

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(m)
}

func stripFirstLine(text string) string {
	lines := strings.SplitN(text, "\n", 2)
	if len(lines) > 1 {
		first := strings.TrimSpace(lines[0])
		if strings.HasSuffix(first, ":") ||
			(strings.HasPrefix(first, "===") && strings.HasSuffix(first, "===")) {
			return strings.TrimSpace(lines[1])
		}
	}
	return strings.TrimSpace(text)
}

func landingHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	html := `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="UTF-8">
<title>Диагностика ПК</title>
<style>
` + baseCSS + `
h1.plaque { font-size: 30px; }
.nav-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  grid-auto-rows: 1fr;
  gap: 3px;
  background: #0d0906;
  border: 2px solid #3a2410;
  margin: 20px 0;
}
.nav-cell a {
  display: block;
  text-decoration: none;
  color: #d9a94a;
  padding: 26px 12px;
  text-align: center;
  background: #241708;
  border: 1px solid #4a2f14;
  transition: background 0.2s, color 0.2s;
  height: 100%;
  box-sizing: border-box;
}

.nav-cell:nth-child(even) a { background: #1a1005; }
.nav-cell a:hover { background: #3a2410; color: #f0c96a; }
.nav-cell .piece { font-size: 34px; display: block; margin-bottom: 8px; color: #d9a94a; }
.nav-cell h2 { color: #e8c877; border: none; padding: 0; margin: 0 0 6px 0; font-size: 18px; }
.nav-cell p { color: #9a8660; margin: 0; font-size: 13px; font-family: Arial, sans-serif; }
.slogan {
  text-align: center;
  font-size: 26px;
  letter-spacing: 2px;
  color: #d9a94a;
  text-shadow: 0 2px 4px rgba(0,0,0,0.6);
  margin: 30px 0 10px 0;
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

document.addEventListener('visibilitychange', function() {
    if (!document.hidden && alive) {
        fetch('/heartbeat').then(function() {}).catch(function() {});
    }
});

function doExit() {
    document.body.innerHTML = '<div style="text-align:center; padding-top:100px; color:#f5ead6;"><h2>Сервер останавливается...</h2><p>Можно закрыть вкладку.</p></div>';
    fetch('/shutdown');
}
</script>
</head>
<body>
<div class="top-bar">
<h1 class="plaque">&#9818; Диагностика ПК</h1>
<button class="btn-exit" onclick="doExit()">&#10006; Выход</button>
</div>
<p style="color:#9a8660;">Выберите режим:</p>
<div class="nav-grid">
<div class="nav-cell"><a href="/diagnostic"><span class="piece">&#9819;</span><h2>Диагностика ПК</h2><p>Полный отчёт об оборудовании и системе</p></a></div>
<div class="nav-cell"><a href="/summary"><span class="piece">&#9821;</span><h2>Краткая сводка</h2><p>Одна строка на модуль диагностики</p></a></div>
<div class="nav-cell"><a href="/monitor"><span class="piece">&#9822;</span><h2>Мониторинг</h2><p>Показатели в реальном времени</p></a></div>
<div class="nav-cell"><a href="/stress"><span class="piece">&#9819;</span><h2>Стресс-тесты</h2><p>Нагрузочные тесты CPU, RAM и диска</p></a></div>
<div class="nav-cell"><a href="/disks"><span class="piece">&#9820;</span><h2>Диски</h2><p>Круговые диаграммы занятого места</p></a></div>
<div class="nav-cell"><a href="/archives"><span class="piece">&#9823;</span><h2>Архивы</h2><p>Сравнение отчётов между прогонами</p></a></div>
<div class="nav-cell"><a href="/history"><span class="piece">&#9822;</span><h2>История мониторинга</h2><p>Сводка по журналу наблюдения</p></a></div>
<div class="nav-cell"><a href="/baseline"><span class="piece">&#9812;</span><h2>Baseline</h2><p>Отклонение от эталонного снимка</p></a></div>
</div>
<p style="text-align:center; margin:10px 0;"><a href="/about" style="color:#9a8660; font-size:14px;">&#9817;&#xFE0E; Справка / О программе</a></p>

<div class="slogan">Диагностика и мониторинг оборудования организации</div>
<footer><hr><p>Диагностика ПК &copy; 2026</p></footer>
<script>
startHeartbeat();
</script>
</body>
</html>`

	_, _ = w.Write([]byte(html))
}

func renderHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/diagnostic" {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	html := `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="UTF-8">
<title>Диагностика ПК</title>
<style>
` + baseCSS + `
.nav-links a { color: #d9a94a; text-decoration: none; margin-right: 15px; }
.nav-links a:hover { text-decoration: underline; }
.spinner {
  width: 50px; height: 50px;
  border: 5px solid #3a2410;
  border-top: 5px solid #d9a94a;
  border-radius: 50%;
  animation: spin 1s linear infinite;
  margin: 30px auto;
}
@keyframes spin { 0% { transform: rotate(0deg); } 100% { transform: rotate(360deg); } }
#loading { text-align: center; padding: 40px; }
#loading p { color: #9a8660; margin-top: 15px; }
.progress-msg { color: #e8c877; font-size: 16px; margin-top: 10px; min-height: 24px; }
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
        fetch('/heartbeat').then(function() {}).catch(function() {});
    }
});

function doExit() {
    document.body.innerHTML = '<div style="text-align:center; padding-top:100px; color:#f5ead6;"><h2>Сервер останавливается...</h2><p>Можно закрыть вкладку.</p></div>';
    fetch('/shutdown');
}

var progressMessages = [
    "Сбор данных об оборудовании...",
    "Проверка драйверов, автозагрузки, USB...",
    "Проверка целостности системы (sfc /scannow)... ок. 5-15 мин",
    "Тест скорости интернета...",
    "Проверка дисков (SMART)...",
    "Тест скорости диска...",
    "Формирование отчёта..."
];
var msgIndex = 0;
var progressInterval;

function startProgress() {
    var el = document.getElementById('progress-text');
    var start = Date.now();
    var i = 0;
    progressInterval = setInterval(function() {
        var secs = Math.floor((Date.now() - start) / 1000);
        var mm = Math.floor(secs / 60);
        var ss = secs % 60;
        var t = (mm < 10 ? '0' : '') + mm + ':' + (ss < 10 ? '0' : '') + ss;
        if (i < progressMessages.length) {
            el.textContent = progressMessages[i];
            i++;
        } else {
            el.textContent = 'Сбор данных продолжается... прошло ' + t + ' (обычно 5–15 минут)';
        }
    }, 1000);
}


function stopProgress() {
    clearInterval(progressInterval);
}

function loadDiagnostics() {
    fetch('/api/diagnostic')
        .then(function(r) { return r.text(); })
        .then(function(html) {
            stopProgress();
            document.getElementById('loading').style.display = 'none';
            document.getElementById('results').innerHTML = html;
        })
        .catch(function(err) {
            stopProgress();
            document.getElementById('loading').innerHTML =
                '<h2 style="color:#ff6b5e;">Ошибка</h2><p>Не удалось получить данные: ' + err + '</p>';
        });
}
</script>
</head>
<body>
<div class="top-bar">
<h1 class="plaque">&#9818; Отчёт диагностики ПК</h1>
<button class="btn-exit" onclick="doExit()">&#10006; Выход</button>
</div>
<div class="nav-links" style="margin-bottom:15px;">
<a href="/">&#8592; Главная</a>
<a href="/monitor">&#9822; Мониторинг</a>

<span style="color:#9a8660;">Экспорт:</span>
<a href="/api/report?format=txt">TXT</a>
<a href="/api/report?format=json">JSON</a>
<a href="/api/report?format=csv">CSV</a>
<a href="/api/report?format=html">HTML</a>
</div>

<div id="loading">
    <div class="card">
        <h2>&#8987; Сбор данных диагностики</h2>
        <div class="spinner"></div>
        <div class="progress-msg" id="progress-text">Подготовка...</div>
        <p>Это может занять 5–15 минут (особенно проверка целостности системы).</p>
    </div>
</div>

<div id="results"></div>

<footer><hr><p>Диагностика ПК &copy; 2026</p></footer>

<script>
startHeartbeat();
startProgress();
loadDiagnostics();
</script>
</body>
</html>`

	_, _ = w.Write([]byte(html))
}

func apiDiagnosticHandler(w http.ResponseWriter, r *http.Request) {
	stopKeeper := make(chan struct{})
	go func() {
		for {
			select {
			case <-stopKeeper:
				return
			case <-time.After(5 * time.Second):
				mu.Lock()
				lastHeartbeat = time.Now()
				mu.Unlock()
			}
		}
	}()

	utils.Println(utils.Info("[•] [Веб] Сбор данных об оборудовании..."))
	hwResults := hardware.RunDiagnostics()
	utils.Println(utils.Success("[✓] [Веб] Оборудование проверено."))

	utils.Println(utils.Info("[•] [Веб] Сбор системной информации..."))
	sysInfo := map[string]string{
		"Вентиляторы и напряжения": hardware.GetSensorsInfo(),
		"Диски":                    system.GetDiskInfo(),
		"Материнская плата":        system.GetMainboardInfo(),
		"Драйверы":                 system.GetDriversInfo(),
		"USB-устройства":           system.GetUSBInfo(),
		"Автозагрузка":             system.GetAutostartInfo(),
		"Процессы":                 system.GetProcessesInfo(),
		"Службы":                   system.GetServicesInfo(),
		"Обновления и пакеты":      system.GetUpdatesInfo(),
		"Целостность системы":      system.CheckSystemIntegrity(),
		"Скорость интернета":       system.TestInternetSpeed(),
		"Звуковые устройства":      system.GetAudioInfo(),

		"Проверка файловой системы": hardware.CheckFileSystemInfo(),
		"Износ SSD (TBW)":           hardware.GetSSDWearInfo(),
		"Фрагментация":              hardware.AnalyzeFragmentation(),
		"Случайный доступ 4K":       hardware.BenchmarkDiskRandom(),

		"Traceroute":          system.GetTracerouteInfo(),
		"Открытые порты":      system.ScanOpenPorts(),
		"Активные соединения": system.GetActiveConnectionsInfo(),
		"DNS-диагностика":     system.GetDNSInfo(),
	}
	utils.Println(utils.Success("[✓] [Веб] Системная информация собрана."))

	var smartResults []hardware.DiagnosticResult
	var diskBenchmark string
	smartPath, _ := exec.LookPath("smartctl")

	utils.Println(utils.Info("[•] [Веб] Проверка дисков (SMART)..."))
	if smartPath != "" {
		smartResults = hardware.RunSMARTDiagnostics()
		wSpd, rSpd, benchErr := hardware.BenchmarkDisk(100)
		if benchErr == nil {
			diskBenchmark = fmt.Sprintf("Запись: %.2f МБ/с | Чтение: %.2f МБ/с", wSpd, rSpd)
		}
	}
	utils.Println(utils.Success("[✓] [Веб] Отчёт сформирован."))

	structured := report.BuildFromHardware(hwResults)

	sysOrder := []string{
		"Вентиляторы и напряжения",
		"Диски",
		"Материнская плата",
		"Драйверы",
		"USB-устройства",
		"Автозагрузка",
		"Процессы",
		"Службы",
		"Обновления и пакеты",
		"Целостность системы",
		"Скорость интернета",
		"Звуковые устройства",
		"Проверка файловой системы",
		"Износ SSD (TBW)",
		"Фрагментация",
		"Случайный доступ 4K",
		"Traceroute",
		"Открытые порты",
		"Активные соединения",
		"DNS-диагностика",
	}
	for _, key := range sysOrder {
		structured.AddText(key, sysInfo[key])
	}

	for _, res := range smartResults {
		if res.Error != nil {
			structured.AddText("S.M.A.R.T. — "+res.Name, "ОШИБКА: "+res.Error.Error())
		} else {
			structured.AddText("S.M.A.R.T. — "+res.Name, strings.TrimSpace(res.Value))
		}
	}
	if diskBenchmark != "" {
		structured.AddText("Тест скорости диска", diskBenchmark)
	}

	mu.Lock()
	lastReport = structured
	lastReportReady = true
	mu.Unlock()

	close(stopKeeper)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	var html strings.Builder

	if len(hwResults) > 0 {
		html.WriteString(`<div class="card"><h2>Оборудование</h2>`)
		for _, res := range hwResults {
			html.WriteString(fmt.Sprintf("<h3>%s</h3>\n", template.HTMLEscapeString(res.Name)))
			if res.Error != nil {
				html.WriteString(fmt.Sprintf("<p class='error'>Ошибка: %s</p>", template.HTMLEscapeString(res.Error.Error())))
			} else {
				safeVal := template.HTMLEscapeString(res.Value)
				safeVal = strings.ReplaceAll(safeVal, "\n", "<br>")
				html.WriteString("<pre>" + safeVal + "</pre>\n")
			}
		}
		html.WriteString("</div>\n")
	}

	if len(sysInfo) > 0 {
		html.WriteString(`<div class="card"><h2>Системная информация</h2>`)
		for _, key := range sysOrder {
			val := sysInfo[key]
			if strings.TrimSpace(val) == "" {
				continue
			}
			safeKey := template.HTMLEscapeString(key)
			cleanVal := stripFirstLine(val)
			safeVal := template.HTMLEscapeString(cleanVal)
			safeVal = strings.ReplaceAll(safeVal, "\n", "<br>")
			html.WriteString(fmt.Sprintf("<h3>%s</h3><pre>%s</pre>\n", safeKey, safeVal))
		}
		html.WriteString("</div>\n")
	}

	if len(smartResults) > 0 {
		html.WriteString(`<div class="card"><h2>S.M.A.R.T. диагностика дисков</h2>`)
		for _, res := range smartResults {
			html.WriteString(fmt.Sprintf("<h3>%s</h3>\n", template.HTMLEscapeString(res.Name)))
			if res.Error != nil {
				html.WriteString(fmt.Sprintf("<p class='error'>Ошибка: %s</p>", template.HTMLEscapeString(res.Error.Error())))
			} else {
				safeVal := template.HTMLEscapeString(res.Value)
				safeVal = strings.ReplaceAll(safeVal, "\n", "<br>")
				html.WriteString("<pre>" + safeVal + "</pre>\n")
			}
		}
		if diskBenchmark != "" {
			html.WriteString(fmt.Sprintf("<h3>Тест скорости диска</h3><pre>%s</pre>\n", template.HTMLEscapeString(diskBenchmark)))
		}
		html.WriteString("</div>\n")
	} else if smartPath == "" {
		html.WriteString(`<div class="card"><h2>S.M.A.R.T.</h2><p>Утилита 'smartctl' не найдена. Скачайте <a href="https://www.smartmontools.org/" target="_blank">Smartmontools</a>.</p></div>`)
	}

	_, _ = w.Write([]byte(html.String()))
}

func apiReportHandler(w http.ResponseWriter, r *http.Request) {
	mu.Lock()
	ready := lastReportReady
	rep := lastReport
	mu.Unlock()

	if !ready {
		http.Error(w, "Отчёт ещё не сформирован. Сначала откройте страницу «Диагностика ПК».", http.StatusServiceUnavailable)
		return
	}

	var rep2 report.Reporter
	var mime string
	switch r.URL.Query().Get("format") {
	case "csv":
		rep2 = report.CSVReporter{}
		mime = "text/csv; charset=utf-8"
	case "html":
		rep2 = report.HTMLReporter{}
		mime = "text/html; charset=utf-8"
	case "txt":
		rep2 = report.TXTReporter{}
		mime = "text/plain; charset=utf-8"
	default:
		rep2 = report.JSONReporter{}
		mime = "application/json; charset=utf-8"
	}

	data, err := rep2.Write(rep)
	if err != nil {
		http.Error(w, "Ошибка формирования отчёта: "+err.Error(), http.StatusInternalServerError)
		return
	}
	baseline.Run("")

	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", `attachment; filename="diagnostic_report.`+rep2.Ext()+`"`)
	_, _ = w.Write(data)
}

func monitorHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	html := `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="UTF-8">
<title>Мониторинг — Диагностика ПК</title>
<style>
` + baseCSS + `
.stats-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 15px; }
.stat-card {
  background: #120b05;
  border: 1px solid #4a2f14;
  border-radius: 8px;
  padding: 15px;
  text-align: center;
}
.stat-value {
  font-size: 28px;
  font-weight: bold;
  margin: 5px 0;
  transition: color 0.5s;
  font-family: Consolas, 'Courier New', monospace;
}
.stat-label { color: #9a8660; font-size: 12px; text-transform: uppercase; letter-spacing: 1px; }
.stat-sub { color: #7a6848; font-size: 12px; margin-top: 4px; font-family: Consolas, 'Courier New', monospace; }
.progress-bar { background: #2a1c0e; border-radius: 4px; overflow: hidden; height: 20px; margin-top: 8px; border: 1px solid #3a2410; }
.progress-fill { height: 100%; border-radius: 4px; transition: width 0.5s ease, background 0.5s ease; }
.cores-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 10px; }
.core-item { display: flex; align-items: center; gap: 10px; }
.core-label { font-size: 13px; font-weight: bold; min-width: 55px; color: #e8c877; }
.core-bar { flex: 1; height: 16px; background: #2a1c0e; border-radius: 4px; overflow: hidden; border: 1px solid #3a2410; }
.core-fill { height: 100%; border-radius: 4px; transition: width 0.5s ease, background 0.5s ease; }
.core-val { font-size: 12px; min-width: 45px; text-align: right; font-family: Consolas, 'Courier New', monospace; }
.nav-links a { color: #d9a94a; text-decoration: none; margin-right: 15px; }
.nav-links a:hover { text-decoration: underline; }
#chart { width: 100%; height: 200px; display: block; }
.legend { display: flex; gap: 20px; margin-top: 10px; }
.legend-item { display: flex; align-items: center; gap: 5px; font-size: 13px; color: #cbb98e; }
.legend-color { width: 14px; height: 14px; border-radius: 2px; }
.clock { color: #9a8660; font-size: 14px; font-family: Consolas, 'Courier New', monospace; }
.status-line { font-size: 18px; font-weight: bold; margin: 10px 0; }
</style>
<script>
var heartbeatTimer = null;
var alive = true;
var cpuHistory = [];
var ramHistory = [];
var tempHistory = [];

var MAX_HISTORY = 60;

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
        fetch('/heartbeat').then(function() {
            if (typeof fetchStats === 'function') fetchStats();
        }).catch(function() {});
    }
});

function doExit() {
    document.body.innerHTML = '<div style="text-align:center; padding-top:100px; color:#f5ead6;"><h2>Сервер останавливается...</h2><p>Можно закрыть вкладку.</p></div>';
    fetch('/shutdown');
}

function getColor(pct) {
    if (pct < 50) return '#2ecc71';
    if (pct < 80) return '#f39c12';
    return '#e74c3c';
}

async function fetchStats() {
    try {
        var res = await fetch('/api/stats');
        var d = await res.json();

        var statusNames = { Normal: 'НОРМА', Warning: 'ВНИМАНИЕ', Critical: 'КРИТИЧНО', Unknown: 'НЕТ ДАННЫХ' };
        var statusColors = { Normal: '#2ecc71', Warning: '#f39c12', Critical: '#e74c3c', Unknown: '#888' };
        var stEl = document.getElementById('overall-status');
        if (stEl) {
            stEl.textContent = 'Состояние системы: ' + (statusNames[d.status_overall] || d.status_overall);
            stEl.style.color = statusColors[d.status_overall] || '#888';
        }

        document.getElementById('clock').textContent = 'Время: ' + d.timestamp;

        var cpuEl = document.getElementById('cpu-total');
        cpuEl.textContent = d.cpu_total.toFixed(1) + '%';
        cpuEl.style.color = getColor(d.cpu_total);
        var cpuBar = document.getElementById('cpu-bar');
        cpuBar.style.width = d.cpu_total + '%';
        cpuBar.style.background = getColor(d.cpu_total);

        var ramEl = document.getElementById('ram-pct');
        ramEl.textContent = d.ram_used_pct.toFixed(1) + '%';
        ramEl.style.color = getColor(d.ram_used_pct);
        document.getElementById('ram-detail').textContent =
            d.ram_used_gb.toFixed(2) + ' / ' + d.ram_total_gb.toFixed(2) + ' GB';
        var ramBar = document.getElementById('ram-bar');
        ramBar.style.width = d.ram_used_pct + '%';
        ramBar.style.background = getColor(d.ram_used_pct);

        if (d.swap_total_gb > 0) {
            var swapEl = document.getElementById('swap-pct');
            swapEl.textContent = d.swap_used_pct.toFixed(1) + '%';
            swapEl.style.color = getColor(d.swap_used_pct);
            document.getElementById('swap-detail').textContent =
                d.swap_used_gb.toFixed(2) + ' / ' + d.swap_total_gb.toFixed(2) + ' GB';
            var swapBar = document.getElementById('swap-bar');
            swapBar.style.width = d.swap_used_pct + '%';
            swapBar.style.background = getColor(d.swap_used_pct);
        } else {
            document.getElementById('swap-pct').textContent = '—';
            document.getElementById('swap-detail').textContent = 'не используется';
        }

        if (d.cpu_temp > 0) {
            var tempEl = document.getElementById('temp');
            tempEl.textContent = d.cpu_temp.toFixed(0) + ' °C';
            tempEl.style.color = d.cpu_temp > 80 ? '#e74c3c' : d.cpu_temp > 60 ? '#f39c12' : '#2ecc71';
            document.getElementById('temp-sub').textContent = '';
            tempHistory.push(d.cpu_temp);
        }
        if (d.cpu_temp <= 0) tempHistory.push(null);
        if (tempHistory.length > MAX_HISTORY) tempHistory.shift();

        var coresHTML = '';
        for (var i = 0; i < d.cpu_cores.length; i++) {
            var pct = d.cpu_cores[i];
            var color = getColor(pct);
            coresHTML += '<div class="core-item">' +
                '<span class="core-label">Core ' + (i+1) + '</span>' +
                '<div class="core-bar"><div class="core-fill" style="width:' + pct + '%; background:' + color + ';"></div></div>' +
                '<span class="core-val">' + pct.toFixed(0) + '%</span>' +
                '</div>';
        }
        document.getElementById('cores').innerHTML = coresHTML;

        cpuHistory.push(d.cpu_total);
        ramHistory.push(d.ram_used_pct);
        if (cpuHistory.length > MAX_HISTORY) cpuHistory.shift();
        if (ramHistory.length > MAX_HISTORY) ramHistory.shift();
        drawChart();
    } catch(e) {
        console.error('Fetch error:', e);
    }
}

function drawChart() {
    var canvas = document.getElementById('chart');
    var ctx = canvas.getContext('2d');
    var w = canvas.width = canvas.offsetWidth;
    var h = canvas.height = 200;
    var pad = 35;

    ctx.clearRect(0, 0, w, h);

    ctx.strokeStyle = '#3a2c1a';
    ctx.lineWidth = 1;
    for (var i = 0; i <= 4; i++) {
        var y = (h / 4) * i;
        ctx.beginPath();
        ctx.moveTo(pad, y);
        ctx.lineTo(w, y);
        ctx.stroke();
    }

    ctx.fillStyle = '#b8a888';
    ctx.font = '10px Consolas, monospace';
    ctx.textAlign = 'right';
    for (var i = 0; i <= 4; i++) {
        var y = (h / 4) * i;
        ctx.fillText((100 - i * 25) + '%', pad - 5, y + 3);
    }

    drawLine(ctx, cpuHistory, w, h, '#3498db', pad);
    drawLine(ctx, ramHistory, w, h, '#e74c3c', pad);
    drawLine(ctx, tempHistory, w, h, '#f39c12', pad);
}

function drawLine(ctx, data, w, h, color, pad) {
    if (data.length < 2) return;
    var chartW = w - pad;
    var step = chartW / (MAX_HISTORY - 1);

    ctx.strokeStyle = color;
    ctx.lineWidth = 2;
    var pen = false;
    for (var i = 0; i < data.length; i++) {
        var x = pad + i * step;
        if (data[i] === null) { pen = false; continue; }
        var y = h - (data[i] / 100) * h;
        if (!pen) { ctx.beginPath(); ctx.moveTo(x, y); pen = true; }
        else { ctx.lineTo(x, y); }
    }
    if (pen) ctx.stroke();
}

</script>
</head>
<body>
<div class="top-bar">
<h1 class="plaque">&#9822; Мониторинг реального времени</h1>
<button class="btn-exit" onclick="doExit()">&#10006; Выход</button>
</div>
<p class="clock" id="clock">Загрузка...</p>
<div class="status-line" id="overall-status">Состояние системы: —</div>

<div class="nav-links" style="margin-bottom:15px;">
<a href="/">&#8592; Главная</a>
<a href="/diagnostic">&#9818; Диагностика</a>

</div>

<div class="card">
<div class="stats-grid">
    <div class="stat-card">
        <div class="stat-label">CPU</div>
        <div class="stat-value" id="cpu-total">0%</div>
        <div class="progress-bar"><div class="progress-fill" id="cpu-bar" style="width:0%; background:#3498db;"></div></div>
    </div>
    <div class="stat-card">
        <div class="stat-label">RAM</div>
        <div class="stat-value" id="ram-pct">0%</div>
        <div class="stat-sub" id="ram-detail">0 / 0 GB</div>
        <div class="progress-bar"><div class="progress-fill" id="ram-bar" style="width:0%; background:#e74c3c;"></div></div>
    </div>
    <div class="stat-card">
        <div class="stat-label">Файл подкачки</div>
        <div class="stat-value" id="swap-pct">0%</div>
        <div class="stat-sub" id="swap-detail">0 / 0 GB</div>
        <div class="progress-bar"><div class="progress-fill" id="swap-bar" style="width:0%; background:#f39c12;"></div></div>
    </div>
    <div class="stat-card">
        <div class="stat-label">Температура CPU</div>
        <div class="stat-value" id="temp">—</div>
        <div class="stat-sub" id="temp-sub">недоступно</div>
    </div>
</div>
</div>

<div class="card">
<h2>Загрузка по ядрам</h2>
<div class="cores-grid" id="cores">Загрузка данных...</div>
</div>

<div class="card">
<h2>График (последние 60 секунд)</h2>
<canvas id="chart"></canvas>
<div class="legend">
<div class="legend-item"><div class="legend-color" style="background:#3498db;"></div>CPU %</div>
<div class="legend-item"><div class="legend-color" style="background:#e74c3c;"></div>RAM %</div>
<div class="legend-item"><div class="legend-color" style="background:#f39c12;"></div>Температура °C</div>
</div>
</div>

<footer><hr><p>Диагностика ПК &copy; 2026</p></footer>
<script>
startHeartbeat();
fetchStats();
setInterval(fetchStats, 1000);
</script>
</body>
</html>`

	_, _ = w.Write([]byte(html))
}

func baselinePageHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/baseline" {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	html := `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="UTF-8">
<title>Baseline — Диагностика ПК</title>
<style>
` + baseCSS + `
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
.hint { color: #9a8660; font-size: 13px; }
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

function loadBaseline() {
    var box = document.getElementById('diff');
    box.textContent = 'Загрузка...';
    fetch('/api/baseline')
        .then(function(r) { return r.text(); })
        .then(function(text) {
            box.textContent = text;
            document.getElementById('updated').textContent =
                'Обновлено: ' + new Date().toLocaleTimeString();
        })
        .catch(function(e) {
            box.textContent = 'Ошибка загрузки: ' + e;
        });
}
</script>
</head>
<body>
<div class="top-bar">
<h1 class="plaque">&#9812; Baseline — эталонные показатели</h1>
<button class="btn-exit" onclick="doExit()">&#10006; Выход</button>
</div>
<div class="nav-links" style="margin-bottom:15px;">
<a href="/">&#8592; Главная</a>
<a href="/diagnostic">&#9818; Диагностика</a>
<a href="/monitor">&#9822; Мониторинг</a>
</div>

<div class="card">
<p class="hint">На странице показывается отклонение текущих метрик от последнего сохранённого
снимка-эталона. Снимок создаётся автоматически при скачивании отчёта (кнопки экспорта на
странице «Диагностика»), а также при сохранении отчёта из консольного меню.</p>
<p class="hint" id="updated" style="margin-top:6px;"></p>
<p><button onclick="loadBaseline()">&#8635; Обновить</button></p>
<div id="diff">Загрузка...</div>
</div>

<footer><hr><p>Диагностика ПК &copy; 2026</p></footer>
<script>
startHeartbeat();
loadBaseline();
</script>
</body>
</html>`

	_, _ = w.Write([]byte(html))
}

func aboutPageHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/about" {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	html := `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="UTF-8">
<title>Справка — Диагностика ПК</title>
<style>
` + baseCSS + `
.about-row { margin-bottom: 14px; }
.about-row h3 { margin-bottom: 6px; }
.about-row p { color: #d8c9a4; margin: 4px 0; font-size: 14px; }
code {
  background: #120b05;
  border: 1px solid #3a2410;
  border-radius: 3px;
  padding: 2px 6px;
  color: #e8c877;
  font-family: Consolas, 'Courier New', monospace;
  font-size: 12px;
}
.verline { color: #9a8660; font-size: 13px; margin-top: 18px; border-top: 1px solid #3a2410; padding-top: 12px; }
.nav-links a { color: #d9a94a; text-decoration: none; margin-right: 15px; }
.nav-links a:hover { text-decoration: underline; }
</style>
</head>
<body>
<div class="top-bar">
<h1 class="plaque">&#9817;&#xFE0E; Справка / О программе</h1>

<button class="btn-exit" onclick="doExit()">&#10006; Выход</button>
</div>
<div class="nav-links" style="margin-bottom:15px;">
<a href="/">&#8592; Главная</a>
</div>

<div class="card">
<div class="about-row">
<h3>Назначение</h3>
<p>Диагностика и мониторинг оборудования организации: сбор сведений об аппаратной части,
проверка состояния дисков (S.M.A.R.T.), наблюдение за загрузкой процессора, памяти и
температурой в реальном времени, нагрузочные тесты, сравнение отчётов между прогонами
и контроль отклонений от эталонного снимка (Baseline).</p>
</div>

<div class="about-row">
<h3>Режимы работы</h3>
<p>Веб-интерфейс (пункт меню «W» в консоли) и консольный режим с полным набором проверок.</p>
</div>

<div class="about-row">
<h3>Сбор журнала мониторинга</h3>
<p>Для накопления истории показателей запустите программу с ключом:
<code>pc-diagnostic.exe --schedule=60</code> — каждые 60 секунд метрики будут
дописываться в журнал <code>schedule_log.csv</code>. Сводка по журналу доступна
на странице «История мониторинга».</p>
</div>

<div class="about-row">
<h3>Дополнительные требования</h3>
<p>Проверка S.M.A.R.T. требует утилиты <code>smartctl</code> (пакет Smartmontools).</p>
<p>Для показа оборотов вентиляторов и напряжений установите LibreHardwareMonitor,
запустите его от имени администратора и включите Options &rarr; Enable WMI;
LibreHardwareMonitor должен оставаться запущенным на время диагностики.</p>
</div>

<div class="about-row">
<h3>Замечания о совместимости</h3>
<p>Веб-интерфейс работает в любом современном браузере независимо от операционной системы.
Набор диагностических модулей зависит от ОС: часть проверок ориентирована на Windows.</p>
</div>

<p class="verline">Версия 1.0 &middot; Автор: Шеврыгина О.Е. &middot; Год: 2026</p>
</div>

<footer><hr><p>Диагностика ПК &copy; 2026</p></footer>
<script>
startHeartbeat();
</script>
</body>
</html>`

	_, _ = w.Write([]byte(html))
}
