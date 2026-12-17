package update

import (
	"archive/zip"
	"debug/pe"
	"errors"
	"io"
	"os"
)

var errWindowsArchive = errors.New("the Windows update must contain only a compatible zwai.exe")

func extractWindowsExecutable(archive, target, arch string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	if len(z.File) != 1 {
		return errWindowsArchive
	}
	entry := z.File[0]
	if entry.Name != "zwai.exe" || !entry.Mode().IsRegular() || entry.UncompressedSize64 == 0 || entry.UncompressedSize64 > maxZipBytes {
		return errWindowsArchive
	}
	src, err := entry.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	dest, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	n, err := io.Copy(dest, io.LimitReader(src, maxZipBytes+1))
	if err == nil && uint64(n) != entry.UncompressedSize64 {
		err = errWindowsArchive
	}
	if err == nil {
		err = dest.Sync()
	}
	if err := errors.Join(err, dest.Close()); err != nil {
		return err
	}
	return verifyWindowsPE(target, arch)
}

func verifyWindowsPE(path, arch string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [2]byte
	if _, err := f.ReadAt(magic[:], 0); err != nil || string(magic[:]) != "MZ" {
		return errWindowsArchive
	}
	file, err := pe.NewFile(f)
	if err != nil {
		return errWindowsArchive
	}
	header, ok := file.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || header.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI ||
		file.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE == 0 || file.Characteristics&pe.IMAGE_FILE_DLL != 0 ||
		!(arch == "arm64" && file.Machine == pe.IMAGE_FILE_MACHINE_ARM64 || arch == "amd64" && file.Machine == pe.IMAGE_FILE_MACHINE_AMD64) {
		return errWindowsArchive
	}
	return nil
}
