package main

import (
	"bytes"
	pefile "debug/pe"
	"fmt"
	"image/png"
	"os"

	"github.com/tc-hib/winres"
)

func writeDesktopEXE(raw, exe, iconPath string) error {
	data, err := os.ReadFile(iconPath)
	if err != nil {
		return err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("windows desktop icon: %w", err)
	}
	icon, err := winres.NewIconFromResizedImage(img, nil)
	if err != nil {
		return err
	}
	var resources winres.ResourceSet
	if err := resources.SetIcon(winres.ID(1), icon); err != nil {
		return err
	}
	src, err := os.Open(raw)
	if err != nil {
		return err
	}
	defer src.Close()
	dest, err := os.OpenFile(exe, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	writeErr := resources.WriteToEXE(dest, src)
	closeErr := dest.Close()
	if writeErr != nil {
		return fmt.Errorf("embed windows desktop icon: %w", writeErr)
	}
	return closeErr
}

func validatePE(exe []byte, arch string) error {
	want, ok := map[string]uint16{"amd64": machineAMD64, "arm64": machineARM64}[arch]
	if !ok {
		return fmt.Errorf("windows release arch must be arm64 or amd64, got %q", arch)
	}
	file, err := pefile.NewFile(bytes.NewReader(exe))
	if err != nil || !bytes.HasPrefix(exe, []byte("MZ")) {
		return fmt.Errorf("windows installer is not a PE executable")
	}
	if file.Machine != want {
		return fmt.Errorf("windows %s executable has machine %#x", arch, file.Machine)
	}
	header, ok := file.OptionalHeader.(*pefile.OptionalHeader64)
	if !ok || header.Subsystem != pefile.IMAGE_SUBSYSTEM_WINDOWS_GUI {
		return fmt.Errorf("windows %s installer needs a GUI executable", arch)
	}
	resources, err := winres.LoadFromEXE(bytes.NewReader(exe))
	if err != nil {
		return fmt.Errorf("windows desktop icon resources: %w", err)
	}
	if _, err := resources.GetIcon(winres.ID(1)); err != nil {
		return fmt.Errorf("windows desktop icon group: %w", err)
	}
	// The first image of the generated group is the Explorer thumbnail.
	data := resources.Get(winres.RT_ICON, winres.ID(1), winres.LCIDNeutral)
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return fmt.Errorf("windows desktop icon image: %w", err)
	}
	return nil
}
