package update

import (
	"archive/zip"
	"crypto/sha256"
	"debug/pe"
	"errors"
	"io"
	"os"

	"github.com/LubyRuffy/eino-swarm/internal/atomicfile"
	"github.com/LubyRuffy/eino-swarm/internal/lease"
)

var errWindowsArchive = errors.New("the Windows update must contain only a compatible zwai.exe")

type windowsStaged struct {
	file   *os.File
	build  lease.Build
	digest [sha256.Size]byte
}

func extractWindowsExecutable(archive *os.File, target, arch, version string) (_ *windowsStaged, err error) {
	info, err := archive.Stat()
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(archive, info.Size())
	if err != nil {
		return nil, err
	}
	if len(z.File) != 1 {
		return nil, errWindowsArchive
	}
	entry := z.File[0]
	if entry.Name != "zwai.exe" || !entry.Mode().IsRegular() || entry.UncompressedSize64 == 0 || entry.UncompressedSize64 > maxZipBytes {
		return nil, errWindowsArchive
	}
	src, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close()
	dest, err := atomicfile.CreateProtected(target)
	if err != nil {
		return nil, err
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(dest, sum), io.LimitReader(src, maxZipBytes+1))
	if err == nil && uint64(n) != entry.UncompressedSize64 {
		err = errWindowsArchive
	}
	if err == nil {
		err = dest.Sync()
	}
	build := windowsBuildAtFile(dest, version)
	if err := errors.Join(err, dest.Close()); err != nil {
		return nil, err
	}

	// A write handle prevents Windows from mapping the image. Recheck the
	// extracted bytes and identity after reopening without write access.
	file, err := atomicfile.OpenProtected(target)
	if err != nil {
		return nil, err
	}
	staged := &windowsStaged{file: file, build: build}
	copy(staged.digest[:], sum.Sum(nil))
	if err := staged.verify(); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := verifyWindowsPEFile(file, arch); err != nil {
		_ = file.Close()
		return nil, err
	}
	return staged, nil
}

func (s *windowsStaged) verify() error {
	if !matchesWindowsFile(s.file.Name(), s.build) || windowsBuildAtFile(s.file, s.build.Version) != s.build {
		return errors.New("the staged Windows executable identity changed")
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, io.NewSectionReader(s.file, 0, maxZipBytes+1)); err != nil {
		return err
	}
	if [sha256.Size]byte(sum.Sum(nil)) != s.digest {
		return errors.New("the staged Windows executable bytes changed")
	}
	return nil
}

func verifyWindowsPE(path, arch string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return verifyWindowsPEFile(f, arch)
}

func verifyWindowsPEFile(f *os.File, arch string) error {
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
