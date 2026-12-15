
## Compile
```
# 用 UTC 时间，避免不同机器时区不一致
go build -ldflags "-X main.Version=$(date -u +%y.%m.%d.%H%M)" -o dseddetect .

# 同时去掉符号表和调试信息，减小体积
go build -ldflags "-s -w -X main.Version=$(date +%y.%m.%d.%H%M)" -o dseddetect .

# 设置多个变量
go build -ldflags "-X main.Version=$(date +%y.%m.%d.%H%M) -X main.Commit=$(git rev-parse --short HEAD)" -o dseddetect .

# 变量不在 main 包时，要写完整的 import 路径
# go build -ldflags "-X github.com/you/proj/internal/ver.Version=$(date +%y.%m.%d.%H%M)" -o dseddetect .
```
### Hard Drive Detect

The service scans disks once at startup, then runs detection only after a kernel
block-device add or remove event from
`udevadm monitor -k --subsystem-match=block`. The legacy `-interval` option is
accepted for compatibility but no longer causes periodic scans.

For Redis database 0 `producttype=NVME`, disk information is read with
`smartctl /dev/sgX -i -H -T permissive`; other product types retain the
existing `smartctl /dev/sdX -i -H` behavior. The same fields are populated,
including `HD-health` and `Percentage used endurance indicator` in `otherinfo`.
When health is OK or PASSED, the existing `-A` attribute read also runs on
the selected device.
NVME controllers are queried with `./storcli64 /cN show J` and per-slot
`./storcli64 /cN/eE/sS show all J`; drive serial numbers are used to match
smartctl disks to configured enclosure slots. The service must have permission
to access the controller and disks.
For NVME, the longest trimmed model from lsscsi, smartctl and storcli is used.
When the reported manufacturer is `NVMe`, the model is used to infer the
manufacturer; unrecognized models are reported as `Unknown`.

#### Database 0:
  This is common data. for settings.
  |key|default|detail|
  |:---|-----:|:---------|
  |labelcnt|0|max support Harddisk, it basic on cards|

  Transaction:
  |key|default|detail|
  |:---|-----:|:---------|
  |site||from cmc config|
  |company||from cmc config|
  |productid||from cmc config|
  |solutionid||from cmc config|
  |operator||from login|
  |workstationName||get pc name "hostname"|
  |windowsversion||get Linux version "uname -srio"|   
       
       


#### Databse 1~n:
  These are label1~n. for Detect, Run, Trascation etc.  
  Detect:  
   if disconnect == status then remove the table field except status field
  |key|default|detail|
  |:---|-----:|:---------|
  |status|connected/disconnected/running|port device status|
  |size||hd size|
  |make||manufacture|
  |model||model|
  |serialnumber|||
  |linuxname||linux device name, /dev/sda|
  |sglibName||sg device name, /dev/sg2|
  |badsectors|||
  |HD-health||PASSED,OK is GOOD, other unhealthy|
  |trasaction||it is HSET, all field will upload to cmc server|  
  ||||

 
  Runing:    
   if disconnect == status then remove all fields
  |key|default|detail|
  |:----|-----:|:---------|
  |speed|0 MB/s|write hd speed|
  |optime|00:01/00:01|write data time and ...|
  |progress|0.00%|write data progress|

  




