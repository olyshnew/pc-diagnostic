// +build linux windows

package system

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

func getDMISysfsField(name string) string {
	data, err := os.ReadFile("/sys/class/dmi/id/" + name)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(data))
	if line == "Unknown" || line == "To Be Filled By O.E.M." || line == "System Product Name" {
		return ""
	}
	return line
}

func GetMainboardInfo() string {
	var result strings.Builder

	if runtime.GOOS == "linux" {
		vendor := getDMISysfsField("board_vendor")
		product := getDMISysfsField("board_name")
		version := getDMISysfsField("board_version")

		if vendor != "" || product != "" {
			result.WriteString("Информация о материнской плате (sysfs):\n")
			if vendor != "" {
				result.WriteString(fmt.Sprintf("  Производитель: %s\n", vendor))
			}
			if product != "" {
				result.WriteString(fmt.Sprintf("  Модель: %s\n", product))
			}
			if version != "" {
				result.WriteString(fmt.Sprintf("  Версия: %s\n", version))
			}
			return result.String()
		}

		cmdOut, cmdErr := exec.Command("dmidecode", "-t", "2").Output()
		if cmdErr != nil {
			return "Материнская плата: не удалось получить информацию (sysfs пуст, dmidecode требует sudo)"
		}
		result.WriteString("Информация о материнской плате (dmidecode):\n")
		result.WriteString(string(cmdOut))
		return result.String()
	}

	mbInfo, err := getMainboardViaWMI()
	if err == nil && mbInfo != "" {
		return mbInfo
	}
	return "Материнская плата: не удалось получить информацию"
}

func getMainboardViaWMI() (string, error) {
	err := ole.CoInitialize(0)
	if err != nil {
		return "", err
	}
	defer ole.CoUninitialize()

	unknown, err := oleutil.CreateObject("WbemScripting.SWbemLocator")
	if err != nil {
		return "", err
	}
	defer unknown.Release()

	locator, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return "", err
	}
	defer locator.Release()

	serviceRaw, err := oleutil.CallMethod(locator, "ConnectServer", ".", "root\\CIMV2")
	if err != nil {
		return "", fmt.Errorf("не удалось подключиться к WMI: %v", err)
	}

	service := serviceRaw.ToIDispatch()
	defer service.Release()

	query := "SELECT Manufacturer, Product, SerialNumber, Version FROM Win32_BaseBoard"
	resultsRaw, err := oleutil.CallMethod(service, "ExecQuery", query)
	if err != nil {
		return "", fmt.Errorf("WMI запрос не выполнен: %v", err)
	}

	results := resultsRaw.ToIDispatch()
	defer results.Release()

	countVar, err := oleutil.GetProperty(results, "Count")
	if err != nil || countVar.Val == 0 {
		return "", fmt.Errorf("материнская плата не найдена через WMI")
	}

	var mbInfo []string
	mbInfo = append(mbInfo, "Материнская плата (WMI):")

	for i := 0; i < int(countVar.Val); i++ {
		itemRaw, err := oleutil.CallMethod(results, "ItemIndex", i)
		if err != nil {
			continue
		}
		item := itemRaw.ToIDispatch()

		manufacturerRaw, err := oleutil.GetProperty(item, "Manufacturer")
		manufacturer := "Неизвестно"
		if err == nil {
			manufacturer = manufacturerRaw.ToString()
		}

		productRaw, err := oleutil.GetProperty(item, "Product")
		product := "Неизвестно"
		if err == nil {
			product = productRaw.ToString()
		}

		serialRaw, err := oleutil.GetProperty(item, "SerialNumber")
		serial := "Неизвестно"
		if err == nil {
			serial = serialRaw.ToString()
		}

		versionRaw, err := oleutil.GetProperty(item, "Version")
		version := "Неизвестно"
		if err == nil {
			version = versionRaw.ToString()
		}

		item.Release()

		mbInfo = append(mbInfo, fmt.Sprintf("  Производитель: %s", manufacturer))
		mbInfo = append(mbInfo, fmt.Sprintf("  Модель: %s", product))
		mbInfo = append(mbInfo, fmt.Sprintf("  Серийный номер: %s", serial))
		mbInfo = append(mbInfo, fmt.Sprintf("  Версия: %s", version))
	}

	return strings.Join(mbInfo, "\n"), nil
}
