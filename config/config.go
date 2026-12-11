package config

import (
	"encoding/json"
	"fmt"
	"os"
)

type ThresholdsConfig struct {
	CPUWarning    float64 `json:"cpu_warning"`
	CPUCritical   float64 `json:"cpu_critical"`
	RAMWarning    float64 `json:"ram_warning"`
	RAMCritical   float64 `json:"ram_critical"`
	TempWarning   float64 `json:"temp_warning"`
	TempCritical  float64 `json:"temp_critical"`
	SwapWarning   float64 `json:"swap_warning"`
}

type ScheduleConfig struct {
	IntervalSeconds int `json:"interval_seconds"`
}

type WebConfig struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type AppConfig struct {
	Thresholds ThresholdsConfig `json:"thresholds"`
	Schedule   ScheduleConfig   `json:"schedule"`
	Web        WebConfig        `json:"web"`
}

var Default = AppConfig{
	Thresholds: ThresholdsConfig{
		CPUWarning:   70,
		CPUCritical:  90,
		RAMWarning:   70,
		RAMCritical:  90,
		TempWarning:  70,
		TempCritical: 85,
		SwapWarning:  50,
	},
	Schedule: ScheduleConfig{
		IntervalSeconds: 60,
	},
}

func LoadFromFile(filename string) (AppConfig, error) {
	if _, err := os.Stat(filename); os.IsNotExist(err) {
		return Default, fmt.Errorf("файл конфигурации не найден: %s. Используется конфигурация по умолчанию", filename)
	}

	data, err := os.ReadFile(filename)
	if err != nil {
		return Default, fmt.Errorf("не удалось прочитать файл конфигурации %s: %w", filename, err)
	}

	var cfg AppConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default, fmt.Errorf("ошибка парсинга JSON в файле %s: %w", filename, err)
	}

	applyDefaults(&cfg)
	return cfg, nil
}

func applyDefaults(cfg *AppConfig) {
	t := &cfg.Thresholds
	d := Default.Thresholds
	if t.CPUWarning == 0 {
		t.CPUWarning = d.CPUWarning
	}
	if t.CPUCritical == 0 {
		t.CPUCritical = d.CPUCritical
	}
	if t.RAMWarning == 0 {
		t.RAMWarning = d.RAMWarning
	}
	if t.RAMCritical == 0 {
		t.RAMCritical = d.RAMCritical
	}
	if t.TempWarning == 0 {
		t.TempWarning = d.TempWarning
	}
	if t.TempCritical == 0 {
		t.TempCritical = d.TempCritical
	}
	if t.SwapWarning == 0 {
		t.SwapWarning = d.SwapWarning
	}
	if cfg.Schedule.IntervalSeconds == 0 {
		cfg.Schedule.IntervalSeconds = Default.Schedule.IntervalSeconds
	}
}
