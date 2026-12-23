package hwagent

import (
	"encoding/json"
	"fmt"

	"omarchy/internal/hw"
)

// realBIOS reads the installed and latest published BIOS through the widget's own collector (cached there).
func realBIOS() BiosInfo {
	d := hw.CollectDrivers(false)
	b, _ := d["bios"].(hw.M)
	if b == nil {
		return BiosInfo{}
	}
	bd, _ := d["board"].(hw.M)
	newer, _ := b["newer"].(bool)
	beta, _ := b["beta"].(bool)
	return BiosInfo{Installed: fmt.Sprint(bd["bios"]), Latest: fmt.Sprint(b["version"]), Date: fmt.Sprint(b["date"]), Beta: beta, Newer: newer}
}

// realDisks reads the NVMe health the Storage tab already collects.
func realDisks() []DiskHealth {
	raw, _ := json.Marshal(hw.Overview()["disks"])
	var ds []struct {
		Name   string
		Health struct {
			CriticalWarning []any
			MediaErrors     int
			PercentUsed     int
			Spare           int
			SpareThreshold  int
		}
	}
	if json.Unmarshal(raw, &ds) != nil {
		return nil
	}
	var out []DiskHealth
	for _, d := range ds {
		cw := []string{}
		for _, x := range d.Health.CriticalWarning {
			cw = append(cw, fmt.Sprint(x))
		}
		out = append(out, DiskHealth{Name: d.Name, CriticalWarn: cw, MediaErrors: d.Health.MediaErrors, PercentUsed: d.Health.PercentUsed, Spare: d.Health.Spare, SpareT: d.Health.SpareThreshold})
	}
	return out
}
