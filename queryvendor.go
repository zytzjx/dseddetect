package main

import (
	"regexp"
	"strings"
)

type rule struct {
	re     *regexp.Regexp
	vendor string
}

// 顺序很重要：靠前的优先匹配。先写品牌关键字，再写型号前缀。
var rules = compile([]struct{ pattern, vendor string }{
	// ---- 1. 明确的品牌名 ----
	{`SAMSUNG`, "Samsung"},
	{`SK ?HYNIX|SKHYNIX|\bHYNIX`, "SK hynix"},
	{`SOLIDIGM`, "Solidigm"},
	{`KIOXIA|TOSHIBA`, "Kioxia"},
	{`MICRON|CRUCIAL`, "Micron"},
	{`SANDISK`, "SanDisk"},
	{`WESTERN ?DIGITAL|\bWDC\b|WD_BLACK|WD_RED|WD_BLUE|WD_GREEN|^WD\b|\bWD `, "Western Digital"},
	{`HGST|ULTRASTAR`, "HGST"},
	{`INTEL`, "Intel"},
	{`SEAGATE|FIRECUDA|IRONWOLF`, "Seagate"},
	{`KINGSTON`, "Kingston"},
	{`CORSAIR`, "Corsair"},
	{`ADATA|\bXPG\b`, "ADATA"},
	{`LEXAR`, "Lexar"},
	{`PNY`, "PNY"},
	{`PATRIOT`, "Patriot"},
	{`TRANSCEND`, "Transcend"},
	{`GIGABYTE|AORUS`, "Gigabyte"},
	{`\bMSI\b|SPATIUM`, "MSI"},
	{`TEAM ?GROUP|T-FORCE|^TEAM `, "TeamGroup"},
	{`NETAC`, "Netac"},
	{`ZHITAI|TIPLUS|TIPRO|YMTC`, "YMTC (ZhiTai)"},
	{`SABRENT`, "Sabrent"},
	{`BIWIN`, "Biwin"},
	{`FORESEE|LONGSYS`, "Longsys"},
	{`FANXIANG`, "Fanxiang"},
	{`MEMBLAZE|PBLAZE`, "Memblaze"},
	{`DAPUSTOR|\bDERA\b`, "DapuStor"},
	{`HUAWEI|^HWE|ES3000`, "Huawei"},
	{`INSPUR`, "Inspur"},
	{`LENOVO`, "Lenovo"},
	{`\bDELL\b`, "Dell"},
	{`\bHPE\b`, "HPE"},
	{`APPLE`, "Apple"},
	{`PHISON`, "Phison"},
	{`SSSTC`, "SSSTC"},

	// ---- 2. 型号前缀（没有品牌名时使用）----
	// Samsung: MZVL/MZVLB/MZVLW/MZVLQ/MZQL/MZ1L/MZWL/MZXL, PM9xx/PM1xx, SSD 9x0
	{`^MZ[A-Z0-9]{2,}|^PM(9\d\d|1[0-9]{2}|17|18)[A-Z0-9]*`, "Samsung"},
	{`^SSD ?(970|980|990)`, "Samsung"},
	// WD / SanDisk: WDS、PC SNxxx、SNxxx、WUS(Ultrastar DC)、SDBPN/SDDPN
	{`^WDS|^WUS|^PC SN\d{3}|^SN\d{3}|^SD[A-Z]PN`, "Western Digital"},
	// SK hynix: PCxxx、PE6/8/9xxx、HFS/HFM
	{`^PC[0-9]{3}|^PE[0-9]{4}|^HF[SM][0-9A-Z]+`, "SK hynix"},
	// Kioxia: KXG/KBG/KCD/KCM/KPM/KCMY/KIC、THNSN
	{`^K(XG|BG|CD|CM|PM|IC)[0-9A-Z]+|^THNS[A-Z0-9]+`, "Kioxia"},
	// Micron: MTFDxxx、Micron_xxxx、CTxxxP/T
	{`^MTFD[A-Z]{2,}|^CT[0-9]+(P|T|E)[0-9A-Z]*`, "Micron"},
	// Intel / Solidigm
	{`^SSDPE[A-Z0-9]+|^SSDPF[A-Z0-9]+`, "Intel/Solidigm"},
	// Seagate
	{`^ST[0-9]{3,}|^XM14[0-9]{2}|^ZP[0-9]+`, "Seagate"},
	// Kingston
	{`^SKC[0-9]+|^SNV[0-9A-Z]+|^SA2000|^SFYR[A-Z0-9]*|^SEDC[0-9A-Z]*|^OM[0-9A-Z]{4,}`, "Kingston"},
	// Transcend
	{`^TS[0-9]+G?M?TE[0-9A-Z]*`, "Transcend"},
	// Lexar
	{`^NM[0-9]{3}|^LNM[0-9A-Z]+`, "Lexar"},
	// ADATA
	{`^A?S[XU][0-9]{4}|^IM2P[0-9A-Z]+|^LEGEND`, "ADATA"},
	// PNY
	{`^CS[0-9]{4}`, "PNY"},
})

func compile(defs []struct{ pattern, vendor string }) []rule {
	out := make([]rule, 0, len(defs))
	for _, d := range defs {
		out = append(out, rule{regexp.MustCompile(d.pattern), d.vendor})
	}
	return out
}

// Model2Vendor 根据 NVMe 的 Model 字符串推断厂家。
// 第二个返回值表示是否匹配成功。
func Model2Vendor(model string) (string, bool) {
	m := strings.ToUpper(strings.TrimSpace(model))
	if m == "" {
		return "Unknown", false
	}
	// 统一空白和下划线，避免 "WD  PC" 之类的多空格影响匹配
	m = strings.Join(strings.Fields(m), " ")
	for _, r := range rules {
		if r.re.MatchString(m) {
			return r.vendor, true
		}
	}
	return "Unknown", false
}
