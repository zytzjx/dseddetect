package main

import (
	"bufio"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type item struct {
	Key   string `xml:"key,attr"`
	Value string `xml:"value,attr"`
}

type config struct {
	CardList string `xml:"value,attr"`
	PortMap  []item `xml:"add"`
}

type configuration struct {
	Conf config `xml:"mapconf"`
}

// Split rune
func Split(r rune) bool {
	return r == ',' || r == ';' || r == ':'
}

func (cc config) GetCardListIndex() ([]int, error) {
	var myslice []int
	if len(cc.CardList) > 0 {
		patts := strings.FieldsFunc(cc.CardList, Split)
		myslice := make([]int, len(patts))
		var i int = 0

		for _, patt := range patts {
			index, err := strconv.Atoi(patt)
			if err == nil {
				myslice[i] = index
				i++
			}
		}
		return myslice[:i], nil
	}
	return myslice, errors.New("card list is empty")
}

// GetPortMap get map
func (cc config) GetPortMap() map[string]string {
	labmap := make(map[string]string)
	for _, vv := range cc.PortMap {
		labmap[vv.Key] = vv.Value
	}
	return labmap
}

var configxmldata *configuration
var calibrationports int = 48

// LoadConfigXML load xml
func LoadConfigXML() {
	dir, err := filepath.Abs(filepath.Dir(os.Args[0]))
	if err != nil {
		log.Fatal(err)
		return
	}

	appconfName := "appconf.xml"
	sType := GetProductType()
	if sType == "NVME" {
		appconfName = fmt.Sprintf("appconf_%s.xml", sType)
		calibrationports = 8
	} else if sType != "" && sType != "DSED" {
		appconfName = fmt.Sprintf("appconf_%s.xml", sType)
	}

	configxmlpath := path.Join(dir, appconfName)

	xmlFile, err := os.Open(configxmlpath)
	if err != nil {
		fmt.Println("Error opening file:", err)
		//xmlFile = []byte(xmlstr)
		return
	}
	defer xmlFile.Close()

	b, err := io.ReadAll(xmlFile)
	if err != nil {
		log.Fatal(err)
		return
	}
	configxmldata = &configuration{}
	err = xml.Unmarshal(b, configxmldata)
	if err != nil {
		fmt.Println(err)
	}
	fmt.Println(configxmldata)
	if sType == "NVME" {
		nvme, err := RunNvmeCardList()
		if err != nil {
			fmt.Println("Error running NVME card list:", err)
		} else {
			if len(nvme) > 0 {
				calibrationports = len(nvme) * 4
				configxmldata.Conf.CardList = ""
				for i := 0; i < len(nvme); i++ {
					if i > 0 {
						configxmldata.Conf.CardList += ";"
					}
					configxmldata.Conf.CardList += strconv.Itoa(i)
				}
				SetLabelCount(calibrationports)
				fmt.Println("NVME card list:", nvme)
			} else {
				fmt.Println("No NVME cards found")
			}
		}
		return
	}
	calibrationports = len(configxmldata.Conf.PortMap)
	RunCardList()
	SetLabelCount(calibrationports)
}

// RunCardList   get card count
func RunCardList() {
	cmd := exec.Command("./sas2ircu", "LIST")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		log.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		log.Fatal(err)
	}

	timer := time.AfterFunc(600*time.Second, func() {
		cmd.Process.Kill()
	})

	cnt := 0
	scanner := bufio.NewScanner(stdout)
	var re = regexp.MustCompile(`(?m)(\d)\s+\S+\s+[0-9a-f]{4}h\s+[0-9a-f]{2}h\s+\S+\s+[0-9a-f]{4}h\s+[0-9a-f]{4}h`)
	done := make(chan bool)
	go func() {
		for scanner.Scan() {
			ss := scanner.Text()
			fmt.Println(ss)
			if len(re.FindAllString(ss, -1)) > 0 {
				cnt++
			}
		}
		if err := scanner.Err(); err != nil {
			fmt.Println("scan sas2ircu output failed:", err)
		}
		done <- true
	}()
	<-done
	if cnt > 0 {
		if calibrationports > cnt*16 {
			calibrationports = cnt * 16
		}
	}
	if cmd.Wait() != nil {
		fmt.Println("run sas2ircu failed")
	}
	timer.Stop()

}

type NvmeController struct {
	Index       int
	Model       string
	AdapterType string
	VendorID    string
	DeviceID    string
	SubVendorID string
	SubDeviceID string
	PCIAddress  string
}

func parseNvmeCardList(output io.Reader) ([]NvmeController, error) {
	scanner := bufio.NewScanner(output)
	var controllers []NvmeController
	count, status := -1, -1
	inTable, tableFound, rowsStarted := false, false, false

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "Status Code ="):
			value := strings.TrimSpace(strings.TrimPrefix(line, "Status Code ="))
			var err error
			status, err = strconv.Atoi(value)
			if err != nil {
				return nil, fmt.Errorf("invalid status code %q: %w", value, err)
			}
		case strings.HasPrefix(line, "Number of Controllers ="):
			value := strings.TrimSpace(strings.TrimPrefix(line, "Number of Controllers ="))
			var err error
			count, err = strconv.Atoi(value)
			if err != nil || count < 0 {
				return nil, fmt.Errorf("invalid controller count %q", value)
			}
		case strings.Join(strings.Fields(line), " ") == "Ctl Model AdapterType VendId DevId SubVendId SubDevId PCI Address":
			inTable, tableFound = true, true
		case inTable && line != "" && strings.Trim(line, "-") == "":
			if rowsStarted {
				inTable = false
			}
		case inTable && line != "":
			fields := strings.Fields(line)
			if len(fields) < 8 {
				return nil, fmt.Errorf("invalid controller row %q", line)
			}
			index, err := strconv.Atoi(fields[0])
			if err != nil || index < 0 {
				return nil, fmt.Errorf("invalid controller index in row %q", line)
			}
			n := len(fields)
			controllers = append(controllers, NvmeController{
				Index:       index,
				Model:       strings.Join(fields[1:n-6], " "),
				AdapterType: fields[n-6],
				VendorID:    fields[n-5],
				DeviceID:    fields[n-4],
				SubVendorID: fields[n-3],
				SubDeviceID: fields[n-2],
				PCIAddress:  fields[n-1],
			})
			rowsStarted = true
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read controller list: %w", err)
	}
	if count < 0 {
		return nil, errors.New("missing controller count")
	}
	if count == 0 && len(controllers) == 0 {
		return controllers, nil
	}
	if status != 0 {
		return nil, fmt.Errorf("storcli status code: %d", status)
	}
	if count > 0 && !tableFound {
		return nil, errors.New("missing controller table")
	}
	if len(controllers) != count {
		return nil, fmt.Errorf("controller count mismatch: expected %d, got %d", count, len(controllers))
	}
	return controllers, nil
}

func RunNvmeCardList() ([]NvmeController, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sudo", "-S", "-p", "", "./storcli64", "show")
	cmd.Stdin = strings.NewReader("fd123\n")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("run storcli64 show: %w", err)
	}
	return parseNvmeCardList(strings.NewReader(string(output)))
}
