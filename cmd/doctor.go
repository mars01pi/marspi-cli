package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/mars/marspi-cli/internal/config"
	sessionstore "github.com/mars/marspi-cli/internal/session"
	"github.com/mars/marspi-cli/internal/ui"
)

// Doctor 运行环境诊断，返回失败项数量，对齐 mangopi 的 doctor。
func Doctor(cfg *config.Config) int {
	return DoctorWithPrinter(cfg, ui.Console)
}

// DoctorWithPrinter 使用指定输出流运行环境诊断。
func DoctorWithPrinter(cfg *config.Config, console *ui.Printer) int {
	if console == nil {
		console = ui.Console
	}
	type check struct {
		ok  bool
		msg string
	}
	var results []check

	if cfg.APIKey != "" {
		results = append(results, check{true, "MARS_KEY is set"})
	} else {
		results = append(results, check{false, "MARS_KEY: not set (required)"})
	}
	if cfg.Routing == "on" {
		if _, err := os.Stat(cfg.ProvidersFile); err != nil {
			results = append(results, check{false, "providers.json not found (required when MARS_ROUTING=on)"})
		}
	}
	if fi, err := os.Stat(cfg.SessionDir); err != nil || !fi.IsDir() {
		results = append(results, check{false, "session directory not found"})
	} else {
		entries, err := sessionstore.NewStore(cfg.SessionDir).List()
		if err != nil {
			results = append(results, check{false, "session listing failed: " + err.Error()})
		} else {
			results = append(results, check{true, "session: " + itoa(len(entries)) + " file(s)"})
			for _, entry := range entries {
				name := entry.ID
				if entry.Corrupt {
					results = append(results, check{false, "  " + name + ": corrupted"})
					continue
				}
				data, err := os.ReadFile(entry.Path)
				if err != nil {
					results = append(results, check{false, "  " + name + ": corrupted — " + err.Error()})
					continue
				}
				var msgs []map[string]any
				if err := json.Unmarshal(data, &msgs); err != nil {
					results = append(results, check{false, "  " + name + ": invalid schema (expected list)"})
					continue
				}
				bad := 0
				for _, m := range msgs {
					if _, ok := m["role"]; !ok {
						bad++
					}
				}
				if bad == 0 {
					results = append(results, check{true, fmt.Sprintf("  %s: %d message(s), valid", name, len(msgs))})
				} else {
					results = append(results, check{false, "  " + name + ": " + itoa(bad) + " malformed"})
				}
			}
		}
	}

	fails := 0
	for _, r := range results {
		if r.ok {
			console.Success(r.msg)
		} else {
			console.Error(r.msg)
			fails++
		}
	}

	return fails
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
