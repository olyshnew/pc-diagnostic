package utils

import (
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
)

func Ping(host string, count int) (string, error) {
	var cmd *exec.Cmd

	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("ping", host, "-n", strconv.Itoa(count))
	case "darwin", "linux":
		cmd = exec.Command("ping", host, "-c", strconv.Itoa(count))
	default:
		return "", fmt.Errorf("unsupported platform")
	}

	output, err := cmd.CombinedOutput()
	if err != nil {
	}

	reUnix := regexp.MustCompile(`rtt [\w/]* = [\d.]+/([\d.]+)/[\d.]+/[\d.]+`)
	matchesUnix := reUnix.FindStringSubmatch(string(output))
	if len(matchesUnix) > 1 {
		return "Успех. Среднее время: " + matchesUnix[1] + " мс", nil
	}

	reWin := regexp.MustCompile(`(?:Среднее|Average)\s*=\s*(\d+)\s*м?ms`)
	matchesWin := reWin.FindStringSubmatch(string(output))
	if len(matchesWin) > 1 {
		return "Успех. Среднее время: " + matchesWin[1] + " мс", nil
	}

	return "Не удалось распарсить результат:\n" + string(output), nil
}
