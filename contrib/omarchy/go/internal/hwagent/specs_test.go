package hwagent

import (
	"strings"
	"testing"
)

func TestSpecsAreReadWithoutSerialsOrMACs(t *testing.T) {
	x := newFx(t, "")
	f := x.files
	f["/sys/class/dmi/id/board_vendor"], f["/sys/class/dmi/id/board_name"] = "ASUS", "ROG STRIX"
	f["/sys/class/dmi/id/bios_version"], f["/sys/class/dmi/id/bios_date"] = "1402", "11/12/2025"
	f["/sys/class/dmi/id/board_serial"] = "SERIAL-1"
	f["/proc/meminfo"] = "MemTotal: 31986688 kB\nSwapTotal: 8388604 kB\n"
	f["/sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq"] = "5500000"
	f["/sys/class/net/eno1/speed"] = "1000"
	f["/sys/class/net/eno1/address"] = "aa:bb:cc:dd:ee:ff"
	f["/sys/class/net/wlp7s0/wireless/x"] = "1"
	f["/sys/class/bluetooth/hci0/x"] = "1"
	f["/etc/os-release"] = `PRETTY_NAME="Omarchy"` + "\n"
	x.cmds["lscpu"] = "Thread(s) per core: 2\nCore(s) per socket: 6\nL3 cache: 32 MiB (1 instance)\n"
	x.cmds["lspci -nn"] = "01:00.0 VGA compatible controller [0300]: NVIDIA Corporation GA106 [GeForce RTX 3060] [10de:2504]\n02:00.0 Ethernet controller [0200]: Intel I226-V\n"
	x.cmds["lsblk -J -b -d -o NAME,MODEL,SIZE,ROTA,TRAN,TYPE"] = `{"blockdevices":[{"name":"nvme0n1","model":"WD_BLACK SN770","serial":"S1","size":500107862016,"rota":false,"tran":"nvme","type":"disk"},{"name":"zram0","type":"disk","size":1}]}`
	x.cmds["lsusb"] = "Bus 001 Device 002: ID 046d:c548 Logitech, Inc. Logi Bolt Receiver\nBus 001 Device 001: ID 1d6b:0002 Linux Foundation 2.0 root hub\n"
	x.cmds["hyprctl monitors -j"] = `[{"name":"DP-1","make":"Huawei","model":"XWU","width":2560,"height":1440,"refreshRate":164.8,"scale":1}]`
	x.cmds["uname -r"] = "7.3.6-arch1-2\n"
	sp := ReadSpecs(x.env)
	txt := sp.Text()
	for _, want := range []string{"ASUS ROG STRIX", "1402", "6 cores / 12 threads", "5.5 GHz", "L3 32 MiB", "microcode 0xb404035", "30.5 GiB RAM", "swap 8.0 GiB", "RTX 3060", "WD_BLACK SN770", "500 GB NVMe", "2560x1440", "eno1 (wired)", "link 1000 Mb/s", "Wi-Fi", "Bluetooth hci0", "Logi Bolt", "Omarchy", "need root"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in:\n%s", want, txt)
		}
	}
	for _, secret := range []string{"SERIAL-1", "aa:bb:cc", "S1\n"} {
		if strings.Contains(txt, secret) {
			t.Errorf("%q leaked", secret)
		}
	}
	if strings.Contains(txt, "root hub") || strings.Contains(txt, "zram") {
		t.Errorf("noise in specs:\n%s", txt)
	}
	for _, r := range x.ran {
		if strings.HasPrefix(r, "REFUSED") {
			t.Fatal(r)
		}
	}
}

func TestSpecsWithNothingReadableDoNotCrash(t *testing.T) {
	x := newFx(t, "")
	x.files, x.cmds = map[string]string{}, map[string]string{}
	if txt := ReadSpecs(x.env).Text(); !strings.Contains(txt, "ESPECIFICACIONES") {
		t.Fatal(txt)
	}
}
