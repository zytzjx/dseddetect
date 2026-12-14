package main

import (
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestLoadConfigXML(t *testing.T) {
	LoadConfigXML()
}

func TestLabel(t *testing.T) {
	reg, _ := regexp.Compile(`label(\d+)`)
	s := reg.FindStringSubmatch("label5")
	if len(s) == 2 {
		d, _ := strconv.Atoi(s[1])
		fmt.Println(d)
	}
}

func TestParseNvmeCardList(t *testing.T) {
	output := `CLI Version = 007.3909.0000 Oct 15, 2026
Operating system = Linux 7.0.0-48-generic
Status Code = 0
Status = Success
Description = None

Number of Controllers = 2
Host Name = fd-dsed-nvme-5860T

IT System Overview :
==================

---------------------------------------------------------------------------
Ctl Model        AdapterType   VendId DevId SubVendId SubDevId PCI Address
---------------------------------------------------------------------------
  0 HBA 9500-16i   SAS3816(A0) 0x1000  0xE6    0x1000   0x4050 00:04:00:00
  1 HBA 9500-16i   SAS3816(A0) 0x1000  0xE6    0x1000   0x4050 00:65:00:00
---------------------------------------------------------------------------
`
	got, err := parseNvmeCardList(strings.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	want := []NvmeController{
		{0, "HBA 9500-16i", "SAS3816(A0)", "0x1000", "0xE6", "0x1000", "0x4050", "00:04:00:00"},
		{1, "HBA 9500-16i", "SAS3816(A0)", "0x1000", "0xE6", "0x1000", "0x4050", "00:65:00:00"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestParseNvmeCardListErrors(t *testing.T) {
	const header = "Ctl Model AdapterType VendId DevId SubVendId SubDevId PCI Address\n---\n"
	tests := []struct {
		name   string
		output string
	}{
		{"failed status", "Status Code = 1\nNumber of Controllers = 1\n"},
		{"missing status", "Number of Controllers = 1\n"},
		{"missing count", "Status Code = 0\n"},
		{"invalid count", "Status Code = 0\nNumber of Controllers = -1\n"},
		{"missing table", "Status Code = 0\nNumber of Controllers = 1\n"},
		{"malformed row", "Status Code = 0\nNumber of Controllers = 1\n" + header + "0 incomplete\n"},
		{"count mismatch", "Status Code = 0\nNumber of Controllers = 2\n" + header + "0 HBA SAS 0x1000 0xE6 0x1000 0x4050 00:04:00:00\n---\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseNvmeCardList(strings.NewReader(tt.output)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestParseNvmeCardListNoControllers(t *testing.T) {
	for _, output := range []string{
		"Status Code = 0\nNumber of Controllers = 0\n",
		"Status Code = 1\nNumber of Controllers = 0\n",
		"Number of Controllers = 0\n",
	} {
		got, err := parseNvmeCardList(strings.NewReader(output))
		if err != nil {
			t.Fatalf("parseNvmeCardList(%q): %v", output, err)
		}
		if len(got) != 0 {
			t.Fatalf("got %d controllers for %q, want 0", len(got), output)
		}
	}
}
