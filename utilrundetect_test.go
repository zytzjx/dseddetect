package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sirupsen/logrus"
	Log "github.com/zytzjx/anthenacmc/loggersys"
)

func TestDiskEventAction(t *testing.T) {
	for _, tt := range []struct {
		line      string
		want      string
		wantFound bool
	}{
		{"KERNEL[123.456] add /devices/pci0000:00/block/sda (block)", "add", true},
		{"KERNEL[123.456] remove /devices/pci0000:00/block/sda (block)", "remove", true},
		{"KERNEL[123.456] change /devices/pci0000:00/block/sda (block)", "", false},
		{"UDEV[123.456] add /devices/pci0000:00/block/sda (block)", "", false},
		{"KERNEL[123.456] add /devices/pci0000:00/net/eth0 (net)", "", false},
		{"monitor will print the received events", "", false},
	} {
		got, found := diskEventAction(tt.line)
		if got != tt.want || found != tt.wantFound {
			t.Errorf("diskEventAction(%q) = (%q, %t), want (%q, %t)", tt.line, got, found, tt.want, tt.wantFound)
		}
	}
}

func TestReadDataFromSmartCtlProductTypes(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$SMARTCTL_CALLS"
if [ "$2" = "-A" ]; then
  echo 'Elements in grown defect list: 3'
else
  cat <<'EOF'
Vendor:               NVMe
Product:              SAMSUNG MZVL2512
Revision:             GXD7
User Capacity:        512,110,190,592 bytes [512 GB]
Logical Unit id:      0x7c09c131bb382500
Serial number:        S760NF0WB87566
SMART Health Status: OK
Percentage used endurance indicator: 8%
EOF
fi
`
	if err := os.WriteFile(filepath.Join(dir, "smartctl"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	oldPath, hadPath := os.LookupEnv("PATH")
	oldCalls, hadCalls := os.LookupEnv("SMARTCTL_CALLS")
	defer func() {
		if hadPath {
			os.Setenv("PATH", oldPath)
		} else {
			os.Unsetenv("PATH")
		}
		if hadCalls {
			os.Setenv("SMARTCTL_CALLS", oldCalls)
		} else {
			os.Unsetenv("SMARTCTL_CALLS")
		}
	}()
	os.Setenv("PATH", dir+string(os.PathListSeparator)+oldPath)
	calls := filepath.Join(dir, "calls")
	os.Setenv("SMARTCTL_CALLS", calls)
	oldLogger := Log.Log
	Log.Log = logrus.New()
	defer func() { Log.Log = oldLogger }()

	for _, tt := range []struct {
		productType  string
		wantCalls    string
		initialModel string
		wantModel    string
		wantMake     string
	}{
		{"NVME", "/dev/sg1 -i -H -T permissive\n/dev/sg1 -A\n", "  SAMSUNG MZVL2512HDJD-00BLL  ", "SAMSUNG MZVL2512HDJD-00BLL", "Samsung"},
		{"DSED", "/dev/sda -i -H\n/dev/sda -A\n", "  SAMSUNG MZVL2512HDJD-00BLL  ", "SAMSUNG MZVL2512", "NVMe"},
	} {
		t.Run(tt.productType, func(t *testing.T) {
			if err := os.WriteFile(calls, nil, 0600); err != nil {
				t.Fatal(err)
			}
			disk := NewSyncDataDetect()
			disk.detectHDD.LinuxName = "/dev/sda"
			disk.detectHDD.SGLibName = "/dev/sg1"
			disk.detectHDD.Size = "-"
			disk.detectHDD.Model = tt.initialModel
			var wg sync.WaitGroup
			wg.Add(1)
			disk.readDataFromSmartCtl(&wg, tt.productType)
			wg.Wait()
			gotCalls, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			if string(gotCalls) != tt.wantCalls {
				t.Fatalf("commands = %q, want %q", gotCalls, tt.wantCalls)
			}
			got := disk.detectHDD
			if got.Manufacture != tt.wantMake || got.Model != tt.wantModel ||
				got.Version != "GXD7" || got.Serialno != "S760NF0WB87566" ||
				got.Size != "512GB" || got.LuwwndevID != "7c09c131bb382500" ||
				got.Otherinfo["LogicalUnitID"] != got.LuwwndevID ||
				got.Otherinfo["HD-health"] != "OK" ||
				got.Otherinfo["Percentage used endurance indicator"] != "8%" ||
				got.Otherinfo["badsectors"] != "3" {
				t.Fatalf("unexpected disk data: %+v", got)
			}
		})
	}

	t.Run("NVME missing sg device", func(t *testing.T) {
		if err := os.WriteFile(calls, nil, 0600); err != nil {
			t.Fatal(err)
		}
		disk := NewSyncDataDetect()
		disk.detectHDD.LinuxName = "/dev/sda"
		var wg sync.WaitGroup
		wg.Add(1)
		disk.readDataFromSmartCtl(&wg, "NVME")
		wg.Wait()
		got, err := os.ReadFile(calls)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(string(got)) != "" {
			t.Fatalf("unexpected smartctl command: %s", got)
		}
	})

	t.Run("failed health with nonzero exit", func(t *testing.T) {
		failedScript := strings.Replace(script, "SMART Health Status: OK", "SMART Health Status: FAILED", 1) + "\nexit 8\n"
		if err := os.WriteFile(filepath.Join(dir, "smartctl"), []byte(failedScript), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(calls, nil, 0600); err != nil {
			t.Fatal(err)
		}
		disk := NewSyncDataDetect()
		disk.detectHDD.SGLibName = "/dev/sg1"
		var wg sync.WaitGroup
		wg.Add(1)
		disk.readDataFromSmartCtl(&wg, "NVME")
		wg.Wait()
		got, err := os.ReadFile(calls)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "/dev/sg1 -i -H -T permissive\n" {
			t.Fatalf("unexpected smartctl commands: %q", got)
		}
		if disk.detectHDD.Otherinfo["HD-health"] != "FAILED" || disk.detectHDD.Serialno != "S760NF0WB87566" {
			t.Fatalf("lost smartctl output after nonzero exit: %+v", disk.detectHDD)
		}
	})

	t.Run("smartctl unavailable", func(t *testing.T) {
		emptyDir := filepath.Join(dir, "empty")
		if err := os.Mkdir(emptyDir, 0700); err != nil {
			t.Fatal(err)
		}
		os.Setenv("PATH", emptyDir)
		defer os.Setenv("PATH", dir+string(os.PathListSeparator)+oldPath)
		disk := NewSyncDataDetect()
		disk.detectHDD.SGLibName = "/dev/sg1"
		var wg sync.WaitGroup
		wg.Add(1)
		disk.readDataFromSmartCtl(&wg, "NVME")
		wg.Wait()
	})
}

func TestReadNvmeCardInfo(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	executable := filepath.Join(dir, "storcli64")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$STORCLI_CALLS"
case "$1" in
  /c0)
    cat <<'EOF'
{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Physical Drives":2,"PD LIST":[
{"EID:Slt":"0:4","State":"JBOD","Size":"476.939 GB","Intf":"NVMe","Med":"SSD","Model":"SAMSUNG MZVL2512HDJD-00BLL"},
{"EID:Slt":"0:10","State":"JBOD","Size":"476.939 GB","Intf":"NVMe","Med":"SSD","Model":"PC SN530"}
]}}]}
EOF
    ;;
  /c0/e0/s4) echo '{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Drive /c0/e0/s4 - Detailed Information":{"Drive /c0/e0/s4 Device attributes":{"SN":" SERIAL-1 ","Manufacturer Id":"NVMe","Model Number":" SAMSUNG ","Firmware Revision":"GXD7"}}}}]}' ;;
  /c0/e0/s10) echo '{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Drive /c0/e0/s10 - Detailed Information":{"Drive /c0/e0/s10 Device attributes":{"SN":"SERIAL-2","Model Number":"PC SN530 NVMe WDC 512GB"}}}}]}' ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(executable, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	oldCalls, hadCalls := os.LookupEnv("STORCLI_CALLS")
	if err := os.Setenv("STORCLI_CALLS", calls); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if hadCalls {
			os.Setenv("STORCLI_CALLS", oldCalls)
		} else {
			os.Unsetenv("STORCLI_CALLS")
		}
	}()
	disks, err := readNvmeCardInfo(0, executable)
	if err != nil {
		t.Fatal(err)
	}
	if len(disks) != 2 || disks[0]["Slot"] != "0:4" || disks[0]["Serial"] != "SERIAL-1" ||
		disks[0]["Model"] != "SAMSUNG MZVL2512HDJD-00BLL" || disks[0]["Firmware"] != "GXD7" ||
		disks[1]["Slot"] != "0:10" || disks[1]["Serial"] != "SERIAL-2" ||
		disks[1]["Model"] != "PC SN530 NVMe WDC 512GB" {
		t.Fatalf("unexpected disks: %#v", disks)
	}
	got, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	want := "/c0 show J\n/c0/e0/s4 show all J\n/c0/e0/s10 show all J\n"
	if string(got) != want {
		t.Fatalf("commands = %q, want %q", got, want)
	}

	t.Run("controller dispatch", func(t *testing.T) {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(dir); err != nil {
			t.Fatal(err)
		}
		defer os.Chdir(cwd)
		oldLogger := Log.Log
		Log.Log = logrus.New()
		defer func() { Log.Log = oldLogger }()

		legacy := `#!/bin/sh
printf '%s\n' "$*" >> "$STORCLI_CALLS"
printf 'Device is a Hard disk\nSlot # : 4\nSerial No : LEGACY\nEnclosure information\n'
`
		if err := os.WriteFile("sas2ircu", []byte(legacy), 0755); err != nil {
			t.Fatal(err)
		}
		for _, tt := range []struct {
			productType string
			serial      string
			commands    string
		}{
			{"NVME", "SERIAL-1", want},
			{"DSED", "LEGACY", "0 DISPLAY\n"},
		} {
			if err := os.WriteFile(calls, nil, 0600); err != nil {
				t.Fatal(err)
			}
			cards := NewSyncSASHDDMap()
			var wg sync.WaitGroup
			wg.Add(1)
			cards.runCardInfo(0, &wg, tt.productType)
			wg.Wait()
			if !cards.ReadStatus[0] || len(cards.SASHDDMapData[0]) == 0 || cards.SASHDDMapData[0][0]["Serial"] != tt.serial {
				t.Fatalf("%s controller result: %#v", tt.productType, cards.SASHDDMapData[0])
			}
			got, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.commands {
				t.Fatalf("%s commands = %q, want %q", tt.productType, got, tt.commands)
			}
		}
		if err := os.WriteFile(executable, []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := os.WriteFile(executable, []byte(script), 0755); err != nil {
				t.Error(err)
			}
		}()
		cards := NewSyncSASHDDMap()
		cards.SASHDDMapData[0] = []map[string]string{{"Serial": "previous"}}
		cards.ReadStatus[0] = true
		var wg sync.WaitGroup
		wg.Add(1)
		cards.runCardInfo(0, &wg, "NVME")
		wg.Wait()
		if cards.ReadStatus[0] || cards.SASHDDMapData[0][0]["Serial"] != "previous" {
			t.Fatal("failed read must not publish stale or partial data")
		}
	})

	failedScript := strings.Replace(script, `"SN":"SERIAL-2"`, `"SN":""`, 1)
	if err := os.WriteFile(executable, []byte(failedScript), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := readNvmeCardInfo(0, executable); err == nil {
		t.Fatal("expected error when a drive has no serial number")
	}
	if err := os.WriteFile(executable, []byte("#!/bin/sh\necho 'controller unavailable' >&2\nexit 2\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := readNvmeCardInfo(0, executable); err == nil || !strings.Contains(err.Error(), "controller unavailable") {
		t.Fatalf("expected command error with diagnostic output, got %v", err)
	}
}

func TestParseNvmeSlotsInvalidOutput(t *testing.T) {
	const row = `{"EID:Slt":"0:4","State":"JBOD","Size":"476.939 GB","Intf":"NVMe","Med":"SSD","Model":"MODEL"}`
	for name, output := range map[string]string{
		"invalid JSON":       `{`,
		"missing controller": `{"Controllers":[]}`,
		"failed status":      `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Failure","Description":"error"}}]}`,
		"wrong controller":   `{"Controllers":[{"Command Status":{"Controller":1,"Status":"Success"},"Response Data":{"Physical Drives":0}}]}`,
		"missing data":       `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"}}]}`,
		"missing count":      `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{}}]}`,
		"bad count type":     `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Physical Drives":"1"}}]}`,
		"missing list":       `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Physical Drives":1}}]}`,
		"count mismatch":     `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Physical Drives":2,"PD LIST":[` + row + `]}}]}`,
		"duplicate slot":     `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Physical Drives":2,"PD LIST":[` + row + `,` + row + `]}}]}`,
		"invalid slot":       `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Physical Drives":1,"PD LIST":[{"EID:Slt":"0:x"}]}}]}`,
		"missing fields":     `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Physical Drives":1,"PD LIST":[{"EID:Slt":"0:4"}]}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseNvmeSlots(output, 0); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
	disks, err := parseNvmeSlots(`{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Physical Drives":0}}]}`, 0)
	if err != nil || len(disks) != 0 {
		t.Fatalf("empty controller: disks=%v err=%v", disks, err)
	}
}

func TestParseNvmeDriveDetailsErrors(t *testing.T) {
	for name, output := range map[string]string{
		"failed status":      `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Failure","Description":"not found"}}]}`,
		"missing details":    `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{}}]}`,
		"missing attributes": `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Drive /c0/e0/s4 - Detailed Information":{}}}]}`,
		"missing serial":     `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Drive /c0/e0/s4 - Detailed Information":{"Drive /c0/e0/s4 Device attributes":{}}}}]}`,
		"invalid serial":     `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{"Drive /c0/e0/s4 - Detailed Information":{"Drive /c0/e0/s4 Device attributes":{"SN":123}}}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := parseNvmeDriveDetails(output, 0, "/c0/e0/s4", make(map[string]string)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestMergeCalibrationNvmeSerialMatching(t *testing.T) {
	oldDetect, oldCards, oldConfig, oldLogger := DetectData, SASHDDinfo, configxmldata, Log.Log
	defer func() {
		DetectData, SASHDDinfo, configxmldata, Log.Log = oldDetect, oldCards, oldConfig, oldLogger
	}()
	Log.Log = logrus.New()
	DetectData, SASHDDinfo, configxmldata = NewSyncMap(), NewSyncSASHDDMap(), &configuration{}
	exact := NewSyncDataDetect()
	exact.detectHDD.Serialno = "SERIAL1"
	exact.detectHDD.Manufacture = "Unknown"
	exact.inferVendorFromModel = true
	exact.detectHDD.Model = " short model "
	prefix := NewSyncDataDetect()
	prefix.detectHDD.Serialno = "SERIAL"
	DetectData.AddValue("exact", exact)
	DetectData.AddValue("prefix", prefix)
	SASHDDinfo.SASHDDMapData[0] = []map[string]string{{"Slot": "0:4", "Serial": "SERIAL-1", "Protocol": "NVMe", "Model": " SAMSUNG MZVL2512HDJD-00BLL "}}
	SASHDDinfo.ReadStatus[0] = true
	MergeCalibration()
	if exact.detectHDD.Calibration != "0_0:4" || prefix.detectHDD.Calibration != "" {
		t.Fatalf("unexpected calibration: exact=%q prefix=%q", exact.detectHDD.Calibration, prefix.detectHDD.Calibration)
	}
	if exact.detectHDD.Model != "SAMSUNG MZVL2512HDJD-00BLL" || exact.detectHDD.Manufacture != "Samsung" {
		t.Fatalf("unexpected model or manufacturer: %+v", exact.detectHDD)
	}
}

func TestNvmeModelAndVendorSelection(t *testing.T) {
	oldLogger := Log.Log
	Log.Log = logrus.New()
	defer func() { Log.Log = oldLogger }()

	for _, tt := range []struct {
		name, current, candidate, make, wantModel, wantMake string
		infer                                               bool
	}{
		{"longer candidate", " short ", " SAMSUNG SSD ", "NVMe", "SAMSUNG SSD", "Samsung", true},
		{"longer current", " PC SN530 NVMe WDC 512GB ", " PC SN530 ", "NVMe", "PC SN530 NVMe WDC 512GB", "Western Digital", true},
		{"equal length", "  MZ123  ", " MZ456 ", "NVMe", "MZ123", "Samsung", true},
		{"unknown vendor", " mystery ", "", "NVMe", "mystery", "Unknown", true},
		{"existing manufacturer", " SAMSUNG ", " SAMSUNG SSD ", "Existing", "SAMSUNG SSD", "Existing", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			disk := NewSyncDataDetect()
			disk.detectHDD.Model = longerModel(tt.current, tt.candidate)
			disk.detectHDD.Manufacture = tt.make
			disk.inferVendorFromModel = tt.infer
			disk.updateNvmeVendor()
			if disk.detectHDD.Model != tt.wantModel || disk.detectHDD.Manufacture != tt.wantMake {
				t.Fatalf("model=%q make=%q, want %q and %q", disk.detectHDD.Model, disk.detectHDD.Manufacture, tt.wantModel, tt.wantMake)
			}
		})
	}
}

func TestParserdata(t *testing.T) {
	file, err := os.Open("saslist.txt")

	if err != nil {
		log.Fatalf("failed to open")

	}
	// The method os.File.Close() is called
	// on the os.File object to close the file
	defer file.Close()
	// The bufio.NewScanner() function is called in which the
	// object os.File passed as its parameter and this returns a
	// object bufio.Scanner which is further used on the
	// bufio.Scanner.Split() method.
	scanner := bufio.NewScanner(file)

	// The bufio.ScanLines is used as an
	// input to the method bufio.Scanner.Split()
	// and then the scanning forwards to each
	// new line using the bufio.Scanner.Scan()
	// method.
	scanner.Split(bufio.ScanLines)
	var lines []string

	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("failed to read saslist.txt: %v", err)
	}

	alldisks := parseLsiData(lines)
	for _, disk := range alldisks {
		for k, v := range disk {
			fmt.Printf("k=%s, v=%s\n", k, v)
		}
	}

}
