package main

import (
	"bytes"
	pefile "debug/pe"
	"encoding/binary"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tc-hib/winres"
)

// A PE32+ with an empty .text section allows testing resource injection with
// the same writer as the release build, without compiling a second application.
func rawPE(machine uint16) []byte {
	var buf bytes.Buffer
	stub := make([]byte, 0x40)
	copy(stub, "MZ")
	binary.LittleEndian.PutUint32(stub[0x3c:], 0x40)
	buf.Write(stub)
	buf.WriteString("PE\x00\x00")
	header := pefile.OptionalHeader64{Magic: 0x20b, FileAlignment: 512, SectionAlignment: 4096,
		SizeOfHeaders: 512, SizeOfImage: 8192, Subsystem: pefile.IMAGE_SUBSYSTEM_WINDOWS_GUI, NumberOfRvaAndSizes: 16}
	for _, x := range []any{
		pefile.FileHeader{Machine: machine, NumberOfSections: 1, SizeOfOptionalHeader: uint16(binary.Size(header)), Characteristics: pefile.IMAGE_FILE_EXECUTABLE_IMAGE},
		header,
		pefile.SectionHeader32{Name: [8]byte{'.', 't', 'e', 'x', 't'}, VirtualSize: 512, VirtualAddress: 4096, SizeOfRawData: 512, PointerToRawData: 512},
	} {
		if err := binary.Write(&buf, binary.LittleEndian, x); err != nil {
			panic(err)
		}
	}
	return append(buf.Bytes(), make([]byte, 1024-buf.Len())...)
}

func pe(machine uint16) []byte {
	var out bytes.Buffer
	var set winres.ResourceSet
	icon, err := winres.NewIconFromImages([]image.Image{image.NewNRGBA(image.Rect(0, 0, 16, 16))})
	if err != nil {
		panic(err)
	}
	if err := set.SetIcon(winres.ID(1), icon); err != nil {
		panic(err)
	}
	if err := set.WriteToEXE(&out, bytes.NewReader(rawPE(machine))); err != nil {
		panic(err)
	}
	return out.Bytes()
}

func checkDesktopIcon(t *testing.T, exe string) {
	t.Helper()
	file, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rs, err := winres.LoadFromEXE(file)
	if err != nil {
		t.Fatal(err)
	}
	icon, err := rs.GetIcon(winres.ID(1))
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err := icon.SaveICO(&raw); err != nil {
		t.Fatal(err)
	}
	if _, err := winres.LoadICO(bytes.NewReader(raw.Bytes())); err != nil {
		t.Fatal(err)
	}
	// Explorer and the taskbar pick different dimensions. Both need real images.
	n := int(binary.LittleEndian.Uint16(raw.Bytes()[4:6]))
	sizes := map[byte]bool{}
	for i := 0; i < n; i++ {
		p := raw.Bytes()[6+16*i:]
		if p[0] != p[1] || binary.LittleEndian.Uint32(p[8:]) == 0 {
			t.Fatal("empty or non-square icon")
		}
		sizes[p[0]] = true
	}
	for _, size := range []byte{0, 64, 48, 32, 16} {
		if !sizes[size] {
			t.Fatalf("missing size %d in %v (0 denotes 256px)", size, sizes)
		}
	}
}

func TestWindowsZipsRequireAGUIProgramWithAnExplorerIcon(t *testing.T) {
	for _, machine := range []uint16{machineAMD64, machineARM64} {
		arch := map[uint16]string{machineAMD64: "amd64", machineARM64: "arm64"}[machine]
		console := pe(machine)
		binary.LittleEndian.PutUint16(console[0x40+24+68:], pefile.IMAGE_SUBSYSTEM_WINDOWS_CUI)
		missing := rawPE(machine)
		for _, tc := range []struct {
			name string
			exe  []byte
			want string
		}{
			{"console", console, "GUI"}, {"iconless", missing, "icon"}, {"truncated", missing[:92], "PE"},
			{"desktop", pe(machine), ""},
		} {
			p := filepath.Join(t.TempDir(), arch+".zip")
			writeZip(t, p, map[string][]byte{"zwai.exe": tc.exe})
			err := ValidateZip(p, arch)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("%s/%s: want %q, got %v", arch, tc.name, tc.want, err)
			}
		}
	}
}

func TestBrokenResourcesCannotProduceAnApparentlyValidDesktop(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "raw")
	picture := filepath.Join(dir, "icon.png")
	invalid := filepath.Join(dir, "invalid")
	if err := os.WriteFile(valid, rawPE(machineAMD64), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(invalid, []byte("unreadable"), 0o600); err != nil {
		t.Fatal(err)
	}
	iconPath := filepath.Join("..", "desktopicon.png")
	for _, tc := range []struct{ src, dest, icon string }{
		{valid, dir, picture}, {valid, dir, invalid}, {picture, dir, iconPath},
		{valid, dir, iconPath}, {invalid, filepath.Join(dir, "broken.exe"), iconPath},
	} {
		if err := writeDesktopEXE(tc.src, tc.dest, tc.icon); err == nil {
			t.Errorf("accepted broken input %+v", tc)
		}
	}
	raw := pe(machineAMD64)
	rs, err := winres.LoadFromEXE(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []winres.Identifier{winres.RT_ICON, winres.RT_GROUP_ICON} {
		data := rs.Get(kind, winres.ID(1), winres.LCIDNeutral)
		if len(data) == 0 || !bytes.Contains(raw, data) {
			t.Fatalf("missing resource %v", kind)
		}
		bad := bytes.Replace(raw, data, bytes.Repeat([]byte{0xff}, len(data)), 1)
		if err := validatePE(bad, "amd64"); err == nil || !strings.Contains(err.Error(), "icon") {
			t.Errorf("corrupt resource %v: %v", kind, err)
		}
	}
}
