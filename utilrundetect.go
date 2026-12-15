package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"os/exec"
	"regexp"

	Log "github.com/zytzjx/anthenacmc/loggersys"
)

//var SASHDDMapData map[int]([]map[string]string)

func stringInSlice(a string, list []string) bool {
	for _, b := range list {
		if b == a {
			return true
		}
	}
	return false
}

var ingoreKeys = map[string]bool{
	"Device is":        true,
	"Local Time is":    true,
	"SMART support is": true,
	"Warning":          true,
}

// ReadDataFromSmartCtl Read Data From SmartCtl
func (sdd *SyncDataDetect) ReadDataFromSmartCtl(wg *sync.WaitGroup) {
	sdd.readDataFromSmartCtl(wg, GetProductType())
}

func (sdd *SyncDataDetect) readDataFromSmartCtl(wg *sync.WaitGroup, productType string) {
	Log.Log.Info("ReadDataFromSmartCtl++")
	defer wg.Done()
	sDevName := sdd.detectHDD.LinuxName
	hdinfo := sdd.detectHDD
	args := []string{sDevName, "-i", "-H"}
	if productType == "NVME" {
		sDevName = hdinfo.SGLibName
		args = []string{sDevName, "-i", "-H", "-T", "permissive"}
	}
	if !strings.HasPrefix(sDevName, `/dev/`) {
		Log.Log.Errorf("invalid smartctl device for product type %q: %q", productType, sDevName)
		return
	}
	bOKDisk := false

	if sdd.IsRunning {
		return
	}
	sdd.SetRunning()
	defer sdd.CleanRunning()

	sdd.lock.Lock()
	defer sdd.lock.Unlock()

	if productType == "NVME" {
		if strings.EqualFold(strings.TrimSpace(hdinfo.Manufacture), "NVMe") {
			sdd.inferVendorFromModel = true
		}
		defer sdd.updateNvmeVendor()
	}

	cmd := exec.Command("smartctl", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		Log.Log.Error(err)
		return
	}
	if err := cmd.Start(); err != nil {
		Log.Log.Error(err)
		return
	}

	timer := time.AfterFunc(300*time.Second, func() {
		cmd.Process.Kill()
	})

	scanner := bufio.NewScanner(stdout)
	done := make(chan bool)
	go func() {
		for scanner.Scan() {
			ss := scanner.Text()
			fmt.Println(ss)
			keyvalue := strings.Split(ss, ":")
			if len(keyvalue) == 2 {
				keyvalue[0] = strings.Trim(keyvalue[0], " ")
				keyvalue[1] = strings.Trim(keyvalue[1], " ")
				if _, ok := ingoreKeys[keyvalue[0]]; ok {
					continue
				}
				if strings.EqualFold("Vendor", keyvalue[0]) || strings.EqualFold("Model Family", keyvalue[0]) {
					hdinfo.Manufacture = keyvalue[1]
					if productType == "NVME" {
						sdd.inferVendorFromModel = strings.EqualFold(strings.TrimSpace(keyvalue[1]), "NVMe")
					}
				} else if strings.EqualFold("Device Model", keyvalue[0]) || strings.EqualFold("Product", keyvalue[0]) {
					if productType == "NVME" {
						hdinfo.Model = longerModel(hdinfo.Model, keyvalue[1])
					} else {
						hdinfo.Model = keyvalue[1]
					}
				} else if strings.EqualFold("Serial Number", keyvalue[0]) {
					hdinfo.Serialno = keyvalue[1]
				} else if strings.EqualFold("LU WWN Device Id", keyvalue[0]) {
					hdinfo.LuwwndevID = strings.Replace(keyvalue[1], " ", "", -1)
				} else if strings.EqualFold("Firmware Version", keyvalue[0]) || strings.EqualFold("Revision", keyvalue[0]) {
					hdinfo.Version = keyvalue[1]
				} else if strings.EqualFold("Logical Unit id", keyvalue[0]) {
					v := strings.Replace(keyvalue[1], "-", "", -1)
					v = strings.Replace(v, "0x", "", -1)
					hdinfo.Otherinfo["LogicalUnitID"] = v
					hdinfo.LuwwndevID = v
				} else if strings.EqualFold(hdinfo.Size, "-") && strings.EqualFold("User Capacity", keyvalue[0]) {
					match := regexp.MustCompile(`^.*?\[(.*?)\]$`)
					size := match.FindStringSubmatch(keyvalue[1])
					if len(size) > 1 {
						hdinfo.Size = strings.Replace(size[1], " ", "", -1)
					}
				} else {
					if strings.EqualFold(keyvalue[0], "SMART Status command failed") {
						hdinfo.Otherinfo["HD-health"] = keyvalue[1]
					} else if strings.EqualFold(keyvalue[0], "SMART overall-health self-assessment test result") ||
						strings.EqualFold(keyvalue[0], "SMART Health Status") ||
						strings.EqualFold(keyvalue[0], "Read SMART Data failed") {
						k := "HD-health"
						if _, ok := hdinfo.Otherinfo[k]; !ok {
							hdinfo.Otherinfo[k] = keyvalue[1]
						}
					} else {
						hdinfo.Otherinfo[keyvalue[0]] = keyvalue[1]
					}
				}
			}
		}
		if err := scanner.Err(); err != nil {
			Log.Log.Error(err)
		}
		done <- true
	}()
	<-done
	if err := cmd.Wait(); err != nil {
		fmt.Println("run smartctrl failed")
		Log.Log.Errorf("run smartctl failed (%v): %v", args, err)
	}

	timer.Stop()
	if v, ok := hdinfo.Otherinfo["HD-health"]; ok {
		if strings.EqualFold(v, "OK") || strings.EqualFold(v, "PASSED") {
			bOKDisk = true
		}
	}

	if bOKDisk {
		cmd = exec.Command("smartctl", sDevName, "-A")
		stdout, err = cmd.StdoutPipe()
		if err != nil {
			Log.Log.Error(err)
			return
		}
		if err := cmd.Start(); err != nil {
			Log.Log.Error(err)
			return
		}

		timer := time.AfterFunc(300*time.Second, func() {
			cmd.Process.Kill()
		})

		scanner := bufio.NewScanner(stdout)
		var badsectors int
		go func() {
			for scanner.Scan() {
				ss := scanner.Text()
				keyvalue := strings.Split(ss, ":")
				if len(keyvalue) == 2 {
					keyvalue[0] = strings.Trim(keyvalue[0], " ")
					keyvalue[1] = strings.Trim(keyvalue[1], " ")
					if _, ok := ingoreKeys[keyvalue[0]]; ok {
						continue
					}
					if strings.EqualFold("Elements in grown defect list", keyvalue[0]) {
						hdinfo.Otherinfo["badsectors"] = keyvalue[1]
					} else if strings.EqualFold("Non-medium error count", keyvalue[0]) {
						hdinfo.Otherinfo["Nonmediumerrorcnt"] = keyvalue[1]
					}
				} else {
					r := regexp.MustCompile(`^\s*(\d+)\s+(\S+)\s+(0x[0-9a-fA-F]{4})\s+(\d+)\s+(\d+)\s+(\d+)\s+(\S+)\s+(\S+)\s+(\S+)\s+(\S+)\s*`)
					fields := r.FindStringSubmatch(ss)
					if len(fields) == 11 {
						AttributeName := fields[2]
						RawValue := fields[10]
						hdinfo.Otherinfo[AttributeName] = RawValue

						if strings.EqualFold("Reallocated_Sector_Ct", AttributeName) ||
							strings.EqualFold("Current_Pending_Sector", AttributeName) {
							aa, err := strconv.Atoi(strings.Trim(RawValue, " "))
							if err == nil {
								badsectors += aa
							}
							hdinfo.Otherinfo["badsectors"] = strconv.Itoa(badsectors)
						}
					}
				}
			}
			if err := scanner.Err(); err != nil {
				Log.Log.Error(err)
			}
			done <- true
		}()
		<-done
		if cmd.Wait() != nil {
			fmt.Println("run smartctrl failed")
			Log.Log.Error(fmt.Sprintf("run smartctrl failed (%v) -A", sDevName))
		}

		timer.Stop()
	}
}

// waitTimeout waits for the waitgroup for the specified max timeout.
// Returns true if waiting timed out.
func waitTimeout(wg *sync.WaitGroup, timeout time.Duration) bool {
	c := make(chan struct{})
	go func() {
		defer close(c)
		wg.Wait()
	}()
	select {
	case <-c:
		return false // completed normally
	case <-time.After(timeout):
		return true // timed out
	}
}

func diskEventAction(line string) (string, bool) {
	fields := strings.Fields(line)
	if len(fields) < 4 || !strings.HasPrefix(fields[0], "KERNEL[") || fields[len(fields)-1] != "(block)" {
		return "", false
	}
	action := strings.ToLower(fields[1])
	if action != "add" && action != "remove" {
		return "", false
	}
	return action, true
}

func detectDiskChanges() {
	RunListDisk()
	MergeCalibration()
	SetDisconnected()
}

func runDiskMonitor(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "udevadm", "monitor", "-k", "--subsystem-match=block")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("open udevadm monitor output: %w", err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start udevadm monitor: %w", err)
	}

	events := make(chan struct{}, 1)
	scanDone := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			if _, ok := diskEventAction(scanner.Text()); ok {
				select {
				case events <- struct{}{}:
				default:
				}
			}
		}
		scanDone <- scanner.Err()
	}()

	var debounceTimer *time.Timer
	var debounce <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			<-scanDone
			_ = cmd.Wait()
			return ctx.Err()
		case <-events:
			if debounceTimer == nil {
				debounceTimer = time.NewTimer(time.Second)
			} else {
				if !debounceTimer.Stop() {
					select {
					case <-debounceTimer.C:
					default:
					}
				}
				debounceTimer.Reset(time.Second)
			}
			debounce = debounceTimer.C
		case <-debounce:
			debounce = nil
			detectDiskChanges()
		case scanErr := <-scanDone:
			pendingEvent := debounce != nil
			select {
			case <-events:
				pendingEvent = true
			default:
			}
			if pendingEvent {
				if debounceTimer != nil {
					debounceTimer.Stop()
				}
				detectDiskChanges()
			}
			waitErr := cmd.Wait()
			if scanErr != nil {
				return fmt.Errorf("read udevadm monitor output: %w", scanErr)
			}
			if waitErr != nil {
				return fmt.Errorf("udevadm monitor failed: %w: %s", waitErr, strings.TrimSpace(stderr.String()))
			}
			return fmt.Errorf("udevadm monitor exited unexpectedly")
		}
	}
}

func watchDiskEvents(ctx context.Context) {
	detectDiskChanges()
	for ctx.Err() == nil {
		if err := runDiskMonitor(ctx); err != nil && ctx.Err() == nil {
			Log.Log.Errorf("disk event monitor failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

// RunListDisk run list disks
func RunListDisk() {
	Log.Log.Info("RunListDisk++")
	productType := GetProductType()
	lsscsipath := "lsscsi"
	cmd := exec.Command(lsscsipath, "-s", "-g", "-N")

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		//log.Fatal(err)
		Log.Log.Error(err)
	}
	if err := cmd.Start(); err != nil {
		//log.Fatal(err)
		Log.Log.Error(err)
	}

	timer := time.AfterFunc(10*time.Second, func() {
		cmd.Process.Kill()
	})

	scanner := bufio.NewScanner(stdout)
	var hddinfo []string
	var hddchanged bool
	var wg sync.WaitGroup
	done := make(chan bool)
	go func() {
		for scanner.Scan() {
			ss := scanner.Text()
			fmt.Println(ss)
			Log.Log.Info(ss)
			hddinfo = append(hddinfo, ss)
			if !DetectData.MatchKey(ss) {
				//hddchanged = true
				fmt.Println("Print log")
			}
			if !DetectData.ContainsKey(ss) {
				hddchanged = true
				//\s Matches any white-space character.
				r := regexp.MustCompile(`^([\s\S]{13})(disk[\s\S]{4})([\s\S]{9})([\s\S]{17})([\s\S]{6})([\s\S]{11})([\s\S]{11})([\s\S]+)$`)
				diskinfos := r.FindStringSubmatch(ss)
				if len(diskinfos) > 4 {
					//[11:0:0:0]   disk    Generic- SD/MMC CRW       1.00  /dev/sdd   /dev/sg3        -
					//USB MMC card, we will ignore
					if strings.Trim(diskinfos[4], " ") == "SD/MMC CRW" || strings.Trim(diskinfos[4], " ") == "Generic-" {
						continue
					}
				}
				if len(diskinfos) == 9 {
					var dddect = NewSyncDataDetect()
					dddect.detectHDD.Locpath = strings.Trim(diskinfos[1], " ")
					dddect.detectHDD.Type = strings.Trim(diskinfos[2], " ")
					dddect.detectHDD.Manufacture = strings.Trim(diskinfos[3], " ")
					dddect.detectHDD.Model = strings.Trim(diskinfos[4], " ")
					dddect.detectHDD.Version = strings.Trim(diskinfos[5], " ")
					dddect.detectHDD.LinuxName = strings.Trim(diskinfos[6], " ")
					dddect.detectHDD.SGLibName = strings.Trim(diskinfos[7], " ")
					dddect.detectHDD.Size = strings.Trim(diskinfos[8], " ")

					if !strings.Contains(dddect.detectHDD.LinuxName, `/dev/`) &&
						(productType != "NVME" || !strings.HasPrefix(dddect.detectHDD.SGLibName, `/dev/`)) {
						continue
					}
					//hddchanged = true
					DetectData.AddValue(ss, dddect)
					wg.Add(1)
					go dddect.readDataFromSmartCtl(&wg, productType)
				}
			} else {
				if vv, ok := DetectData.Get(ss); ok {
					if len(vv.detectHDD.UILabel) == 0 && len(vv.detectHDD.Otherinfo) == 0 {
						wg.Add(1)
						go vv.readDataFromSmartCtl(&wg, productType)
					}
				}
			}
		}
		if err := scanner.Err(); err != nil {
			fmt.Println("read lsscsi output error: " + err.Error())
			Log.Log.Error(err)
		}
		done <- true
	}()

	<-done
	err = cmd.Wait()
	if err != nil {
		fmt.Println("run lsscsi error: " + err.Error())
		Log.Log.Error(err)
	}

	timer.Stop()
	if DetectData.RemoveOld(hddinfo) > 0 {
		hddchanged = true
	}

	time.Sleep(4 * time.Second)

	if hddchanged {
		fmt.Print("changed!")
		Log.Log.Info("Changed!")
		cclist, err := configxmldata.Conf.GetCardListIndex()
		if err == nil {
			for _, i := range cclist {
				wg.Add(1)
				go SASHDDinfo.runCardInfo(i, &wg, productType)
			}
		}
		for i := 0; i < 30; i++ {
			if waitTimeout(&wg, 10*time.Second) {
				fmt.Println("Timed out waiting for wait group")
				Log.Log.Info("Timed out waiting for wait group")
				MergeCalibration()
			} else {
				fmt.Println("Wait group finished")
				Log.Log.Info("Wait group finished")
				MergeCalibration()
				break
			}
		}
	} else {
		waitTimeout(&wg, 300*time.Second)
	}

}

// SyncSASHDDMap sas hd map
type SyncSASHDDMap struct {
	lock          *sync.RWMutex
	SASHDDMapData map[int]([]map[string]string)
	ReadStatus    map[int]bool
}

// NewSyncSASHDDMap create structure
func NewSyncSASHDDMap() *SyncSASHDDMap {
	return &SyncSASHDDMap{lock: new(sync.RWMutex),
		SASHDDMapData: make(map[int]([]map[string]string)),
		ReadStatus:    make(map[int]bool)}
}

// ConDefine define disk info
var ConDefine = map[string]string{
	"Enclosure #":               "Enclosure",
	"Slot #":                    "Slot",
	"State":                     "State",
	"SAS Address":               "SASAddress",
	"Size (in MB)/(in sectors)": "Size",
	"Manufacturer":              "Manufacturer",
	"Model Number":              "Model",
	"Firmware Revision":         "Firmware",
	"Serial No":                 "Serial",
	"Unit Serial No(VPD)":       "SerialVPD",
	"GUID":                      "GUID",
	"Protocol":                  "Protocol",
	"Drive Type":                "DriveType",
}

func parseLsiData(lines []string) []map[string]string {
	//Log.Log.Info("parseLsiData++")
	var ret []map[string]string
	bFindDisk := false
	var item map[string]string
	for _, line := range lines {
		if strings.EqualFold(line, "Device is a Hard disk") {
			bFindDisk = true
			if len(item) > 0 {
				ret = append(ret, item)
			}
			item = make(map[string]string)
		} else if strings.EqualFold(line, "Enclosure information") {
			bFindDisk = false
			if len(item) > 0 {
				ret = append(ret, item)
			}
			break
		} else {
			if bFindDisk {
				pos := strings.Index(line, ":")
				if pos > 0 {
					k := strings.Trim(line[:pos], " ")
					v := strings.Trim(line[pos+1:], " ")

					if val, ok := ConDefine[k]; ok {
						if strings.EqualFold("Size", val) {
							pos = strings.Index(val, "/")
							if pos > 0 {
								item[val] = v[pos+1:]
							}
						} else {
							item[val] = v
						}

					}
				}
			}
		}
	}
	return ret
}

// ClearReadFlag read flag
func (sshm *SyncSASHDDMap) ClearReadFlag() {
	sshm.lock.Lock()
	defer sshm.lock.Unlock()
	for k := range sshm.ReadStatus {
		sshm.ReadStatus[k] = false
	}
}

// RunCardInfo   get card info
func (sshm *SyncSASHDDMap) RunCardInfo(index int, wg *sync.WaitGroup) {
	sshm.runCardInfo(index, wg, GetProductType())
}

func (sshm *SyncSASHDDMap) runCardInfo(index int, wg *sync.WaitGroup, productType string) {
	Log.Log.Info("RunCardInfo++")
	defer wg.Done()

	if productType == "NVME" {
		disks, err := readNvmeCardInfo(index, "./storcli64")
		if err != nil {
			sshm.lock.Lock()
			sshm.ReadStatus[index] = false
			sshm.lock.Unlock()
			Log.Log.Errorf("read NVME controller %d: %v", index, err)
			return
		}
		sshm.lock.Lock()
		sshm.SASHDDMapData[index] = disks
		sshm.ReadStatus[index] = true
		sshm.lock.Unlock()
		return
	}

	cmd := exec.Command("./sas2ircu", strconv.Itoa(index), "DISPLAY")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		Log.Log.Error(err)
		return
	}
	if err := cmd.Start(); err != nil {
		Log.Log.Error(err)
		return
	}

	timer := time.AfterFunc(600*time.Second, func() {
		cmd.Process.Kill()
	})

	scanner := bufio.NewScanner(stdout)
	var dynaArr []string
	done := make(chan bool)
	go func() {
		for scanner.Scan() {
			ss := scanner.Text()
			fmt.Println(ss)
			Log.Log.Info(ss)
			dynaArr = append(dynaArr, ss)
		}
		if err := scanner.Err(); err != nil {
			Log.Log.Errorf("failed to read sas2ircu output at index (%d): %v", index, err)
		}
		done <- true
	}()
	<-done
	if cmd.Wait() != nil {
		fmt.Println("run sas2ircu failed")
		Log.Log.Errorf("run sas2ircu failed at index (%d)", index)
	}
	timer.Stop()

	sshm.lock.Lock()
	defer sshm.lock.Unlock()
	if len(dynaArr) > 0 {
		sshm.SASHDDMapData[index] = parseLsiData(dynaArr)
		sshm.ReadStatus[index] = true
	}
}

func parseStorcliResponse(output string, index int) (json.RawMessage, error) {
	var result struct {
		Controllers []struct {
			Status struct {
				Controller  *int   `json:"Controller"`
				Status      string `json:"Status"`
				Description string `json:"Description"`
			} `json:"Command Status"`
			Data json.RawMessage `json:"Response Data"`
		} `json:"Controllers"`
	}
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		return nil, fmt.Errorf("invalid storcli JSON: %w", err)
	}
	if len(result.Controllers) != 1 {
		return nil, fmt.Errorf("expected one controller response, got %d", len(result.Controllers))
	}
	controller := result.Controllers[0]
	if controller.Status.Status != "Success" {
		return nil, fmt.Errorf("storcli status %q: %s", controller.Status.Status, controller.Status.Description)
	}
	if controller.Status.Controller == nil || *controller.Status.Controller != index {
		return nil, fmt.Errorf("missing or unexpected controller index, expected %d", index)
	}
	if len(controller.Data) == 0 || string(controller.Data) == "null" {
		return nil, errors.New("missing storcli response data")
	}
	return controller.Data, nil
}

func parseNvmeSlots(output string, index int) ([]map[string]string, error) {
	data, err := parseStorcliResponse(output, index)
	if err != nil {
		return nil, err
	}
	var response struct {
		Count *int `json:"Physical Drives"`
		Disks []struct {
			Slot      string `json:"EID:Slt"`
			State     string `json:"State"`
			Size      string `json:"Size"`
			Protocol  string `json:"Intf"`
			DriveType string `json:"Med"`
			Model     string `json:"Model"`
		} `json:"PD LIST"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("invalid physical drive data: %w", err)
	}
	if response.Count == nil || *response.Count < 0 {
		return nil, errors.New("missing or invalid physical drive count")
	}
	if len(response.Disks) != *response.Count {
		return nil, fmt.Errorf("physical drive count mismatch: reported %d, parsed %d", *response.Count, len(response.Disks))
	}
	disks := make([]map[string]string, 0, len(response.Disks))
	seen := make(map[string]bool)
	for _, entry := range response.Disks {
		slot := strings.Split(entry.Slot, ":")
		if len(slot) != 2 {
			return nil, fmt.Errorf("invalid enclosure and slot: %q", entry.Slot)
		}
		for _, number := range slot {
			n, err := strconv.Atoi(number)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("invalid enclosure and slot: %q", entry.Slot)
			}
		}
		if seen[entry.Slot] {
			return nil, fmt.Errorf("duplicate enclosure and slot: %q", entry.Slot)
		}
		seen[entry.Slot] = true
		if entry.State == "" || entry.Size == "" || entry.Protocol == "" || entry.DriveType == "" || entry.Model == "" {
			return nil, fmt.Errorf("missing physical drive fields for slot %q", entry.Slot)
		}
		disks = append(disks, map[string]string{
			"Enclosure": slot[0],
			"Slot":      entry.Slot,
			"State":     entry.State,
			"Size":      entry.Size,
			"Protocol":  entry.Protocol,
			"DriveType": entry.DriveType,
			"Model":     entry.Model,
		})
	}
	return disks, nil
}

func parseNvmeDriveDetails(output string, index int, target string, disk map[string]string) error {
	data, err := parseStorcliResponse(output, index)
	if err != nil {
		return err
	}
	var response map[string]json.RawMessage
	if err := json.Unmarshal(data, &response); err != nil {
		return fmt.Errorf("invalid drive response: %w", err)
	}
	detailsKey := "Drive " + target + " - Detailed Information"
	var details map[string]json.RawMessage
	if err := json.Unmarshal(response[detailsKey], &details); err != nil {
		return fmt.Errorf("missing or invalid %s: %w", detailsKey, err)
	}
	attributesKey := "Drive " + target + " Device attributes"
	var attributes struct {
		Serial       string `json:"SN"`
		Manufacturer string `json:"Manufacturer Id"`
		Model        string `json:"Model Number"`
		Firmware     string `json:"Firmware Revision"`
	}
	if err := json.Unmarshal(details[attributesKey], &attributes); err != nil {
		return fmt.Errorf("missing or invalid %s: %w", attributesKey, err)
	}
	serial := strings.TrimSpace(attributes.Serial)
	if serial == "" {
		return errors.New("missing drive serial number")
	}
	disk["Serial"] = serial
	if attributes.Manufacturer != "" {
		disk["Manufacturer"] = strings.TrimSpace(attributes.Manufacturer)
	}
	disk["Model"] = longerModel(disk["Model"], attributes.Model)
	if attributes.Firmware != "" {
		disk["Firmware"] = strings.TrimSpace(attributes.Firmware)
	}
	return nil
}

func readNvmeCardInfo(index int, executable string) ([]map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Second)
	defer cancel()
	run := func(target string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, executable, append([]string{target}, args...)...)
		output, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("storcli %s: %w: %s", target, err, strings.TrimSpace(string(output)))
		}
		return string(output), nil
	}
	controller := fmt.Sprintf("/c%d", index)
	output, err := run(controller, "show", "J")
	if err != nil {
		return nil, err
	}
	disks, err := parseNvmeSlots(output, index)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", controller, err)
	}
	serials := make(map[string]bool)
	for _, disk := range disks {
		slot := strings.Split(disk["Slot"], ":")
		target := fmt.Sprintf("%s/e%s/s%s", controller, slot[0], slot[1])
		output, err = run(target, "show", "all", "J")
		if err != nil {
			return nil, err
		}
		if err := parseNvmeDriveDetails(output, index, target, disk); err != nil {
			return nil, fmt.Errorf("parse %s: %w", target, err)
		}
		serial := strings.ToUpper(strings.ReplaceAll(disk["Serial"], "-", ""))
		if serials[serial] {
			return nil, fmt.Errorf("duplicate serial number for %s", target)
		}
		serials[serial] = true
	}
	return disks, nil
}
