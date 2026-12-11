package monitor

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/guptarohit/asciigraph"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/mem"
	"golang.org/x/term"

	"pc-diagnostic/thresholds"
	"pc-diagnostic/utils"
)

const histLen = 60

var (
	histRAM   []float64
	histSwap  []float64
	histCPU   []float64
	histCores [][]float64
)

func push(hist []float64, v float64) []float64 {
	hist = append(hist, v)
	if len(hist) > histLen {
		hist = hist[len(hist)-histLen:]
	}
	return hist
}

func termRows() int {
	_, h, err := term.GetSize(int(os.Stdin.Fd()))
	if err != nil || h == 0 {
		return 30
	}
	return h
}

func StartMonitoring() {
	utils.Println(utils.Info("Режим МОНИТОРИНГА реального времени."))
	utils.Println(utils.Dim("Нажмите Enter для выхода и возврат в главное меню."))
	utils.Println("")

	oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		utils.Println(utils.ErrorText(fmt.Sprintf("Не удалось перевести терминал в сырой режим: %v", err)))
		return
	}
	defer term.Restore(int(os.Stdin.Fd()), oldState)

	renderStop := make(chan struct{})
	renderDone := make(chan struct{})
	go func() {
		defer close(renderDone)
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		printDashboard()
		for {
			select {
			case <-ticker.C:
				printDashboard()
			case <-renderStop:
				return
			}
		}
	}()

	buf := make([]byte, 1)
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			break
		}
		if n > 0 && (buf[0] == '\r' || buf[0] == '\n') {
			break
		}
	}

	close(renderStop)
	<-renderDone

	utils.Println("")
	utils.Println(utils.Warning("Остановка мониторинга..."))
}

func printDashboard() {
	clearScreen()

	rows := termRows()
	fullLayout := rows >= 40

	vm, _ := mem.VirtualMemory()
	swap, _ := mem.SwapMemory()

	histRAM = push(histRAM, vm.UsedPercent)

	utils.Println(utils.Header("=== ИСПОЛЬЗОВАНИЕ ПАМЯТИ ==="))
	ramH := 3
	if fullLayout {
		ramH = 4
	}
	fmt.Println(asciigraph.Plot(histRAM,
		asciigraph.Caption("RAM Usage (%)"),
		asciigraph.Height(ramH),
		asciigraph.SeriesColors(asciigraph.Red),
	))
	utils.Printf("Использовано: %s | Всего: %.1f GB",
		utils.ColorByPercent(vm.UsedPercent),
		float64(vm.Total)/1024/1024/1024)
	utils.Println("")

	if swap.Total > 0 {
		histSwap = push(histSwap, swap.UsedPercent)
		if fullLayout {
			fmt.Println(asciigraph.Plot(histSwap,
				asciigraph.Caption("Swap Usage (%)"),
				asciigraph.Height(3),
				asciigraph.Width(20),
			))
		}
		utils.Printf("Файл подкачки: %s", utils.ColorByPercent(swap.UsedPercent))
		utils.Println("")
	}

	cpuPercents, err := cpu.Percent(0, true)
	if err == nil && len(cpuPercents) > 0 {
		if len(histCores) != len(cpuPercents) {
			histCores = make([][]float64, len(cpuPercents))
		}
		utils.Println(utils.Header("=== ЗАГРУЗКА CPU ПО ЯДРАМ ==="))
		coreH := 2
		if fullLayout {
			coreH = 3
		}
		for i, p := range cpuPercents {
			histCores[i] = push(histCores[i], p)
			graph := asciigraph.Plot(histCores[i],
				asciigraph.Height(coreH),
				asciigraph.Width(20),
				asciigraph.Caption(fmt.Sprintf("CPU %d", i+1)),
			)
			utils.Printf("%s %s", graph, utils.ColorByPercent(p))
		}
		utils.Println("")
	}

	totalCpu, _ := cpu.Percent(0, false)
	if len(totalCpu) > 0 {
		histCPU = push(histCPU, totalCpu[0])
		utils.Printf("Общая загрузка CPU: %s", utils.ColorByPercent(totalCpu[0]))
		utils.Println("")
	}

	tempMu.Lock()
	temp, haveTemp := cachedTemp, tempInitialized
	tempMu.Unlock()

	if haveTemp && temp > 0 {
		utils.Printf("Температура CPU: %s", utils.ColorByTemp(temp))
		utils.Println("")
	} else {
		utils.Println(utils.Dim("Температура CPU: недоступна (требуются права админа/драйверы)"))
		utils.Println("")
	}

	stRAM := thresholds.ForRAM(vm.UsedPercent)

	stCPU := thresholds.StatusUnknown
	if len(totalCpu) > 0 {
		stCPU = thresholds.ForCPU(totalCpu[0])
	}

	stTemp := thresholds.ForTemp(temp)
	overall := thresholds.Worst(stCPU, stRAM, stTemp)

	utils.Println(utils.Header("=== СОСТОЯНИЕ СИСТЕМЫ ==="))
	utils.Printf("CPU: %s | RAM: %s | Температура: %s | Общий статус: %s",
		statusColored(stCPU), statusColored(stRAM), statusColored(stTemp), statusColored(overall))
	utils.Println("")

	utils.Println(utils.Bold("[Enter]") + utils.Dim(" - Выход в меню"))
}

func clearScreen() {
	switch runtime.GOOS {
	case "windows":
		cmd := exec.Command("cmd", "/c", "cls")
		cmd.Stdout = os.Stdout
		_ = cmd.Run()
	default:
		fmt.Print("\033[H\033[2J")
	}
}

func getCPUTempWindows() float64 {
	cmd := exec.Command("powershell", "-NoProfile", "-Command",
		`Get-WmiObject MSAcpi_ThermalZoneTemperature -Namespace root/wmi | Select-Object -ExpandProperty CurrentTemperature`)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	outStr := strings.TrimSpace(string(out))
	if outStr == "" {
		return 0
	}
	var tempK float64
	if _, err := fmt.Sscanf(outStr, "%f", &tempK); err != nil {
		return 0
	}
	return tempK/10 - 273.15
}

func statusColored(s thresholds.Status) string {
	colors := map[thresholds.Status]string{
		thresholds.StatusNormal:   "\033[32m",
		thresholds.StatusWarning:  "\033[33m",
		thresholds.StatusCritical: "\033[31m",
		thresholds.StatusUnknown:  "\033[90m",
	}
	return colors[s] + string(s) + "\033[0m"
}
