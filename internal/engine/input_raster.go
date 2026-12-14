package engine

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	_ "golang.org/x/image/webp"
)

const maxInputPixels = 32 << 20

func (e *Engine) openMediaRoot(dir string) (*os.Root, error) {
	if err := e.managedDirectory(dir, false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, store.ErrNotFound
		}
		return nil, fmt.Errorf("engine: open conversation media: %w", err)
	}
	return os.OpenRoot(dir)
}

func CheckImageCount(count int) error {
	if count > maxImages {
		return fmt.Errorf("engine: at most %d images can be sent with a message", maxImages)
	}
	return nil
}

func NewImageInput(name, declared string, data []byte) (ImageInput, error) {
	if len(data) > maxImageBytes {
		return ImageInput{}, fmt.Errorf("engine: an image is larger than the %d MiB limit", maxImageBytes>>20)
	}
	mediaType := inputRasterType(data, true)
	if mediaType == "" || strings.TrimSpace(declared) != "" && normalizeImageMIME(declared) != mediaType {
		return ImageInput{}, fmt.Errorf("engine: that file is not a supported image")
	}
	return ImageInput{
		Name: sanitizeImageName(name, mediaType), MIME: mediaType, Data: data,
		verified: inputFingerprint(mediaType, data),
	}, nil
}

func inputRasterType(data []byte, decode bool) string {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > maxInputPixels/config.Height {
		return ""
	}
	if decode {
		picture, decodedFormat, err := image.Decode(bytes.NewReader(data))
		if err != nil || decodedFormat != format {
			return ""
		}
		bounds := picture.Bounds()
		if bounds.Empty() || !bounds.In(image.Rect(0, 0, config.Width, config.Height)) {
			return ""
		}
	}
	return normalizeImageMIME("image/" + format)
}

func inputFingerprint(mediaType string, data []byte) [sha256.Size]byte {
	digest := sha256.New()
	digest.Write([]byte(mediaType))
	digest.Write([]byte{0})
	digest.Write(data)
	return [sha256.Size]byte(digest.Sum(nil))
}

func boundInputID(threadID, nonce string, data []byte) string {
	return nonce + fmt.Sprintf("%x", inputFingerprint(threadID+"\x00"+nonce, data))
}

func writeInputBatch(dir string, refs []store.ImageRef, inputs []ImageInput) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	created := 0
	defer func() {
		if err != nil {
			for _, ref := range refs[:created] {
				err = errors.Join(err, root.Remove(ref.ID))
			}
		}
	}()
	for index, input := range inputs {
		file, err := root.OpenFile(refs[index].ID, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		created++
		_, writeErr := file.Write(input.Data)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return err
		}
	}
	return nil
}

func verifiedInputBytes(file *os.File, info os.FileInfo, threadID, id string) ([]byte, string, error) {
	data := make([]byte, info.Size())
	if _, err := file.ReadAt(data, 0); err != nil {
		return nil, "", fmt.Errorf("engine: read image: %w", err)
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || opened.Size() != info.Size() {
		return nil, "", store.ErrNotFound
	}
	mediaType := storedInputType(threadID, id, data)
	if mediaType == "" {
		return nil, "", store.ErrNotFound
	}
	return data, mediaType, nil
}

func storedInputType(threadID, id string, data []byte) string {
	const legacyLength = len("img_") + 16
	if len(id) <= legacyLength {
		return inputRasterType(data, true)
	}
	if len(id) != legacyLength+sha256.Size*2 || boundInputID(threadID, id[:legacyLength], data) != id {
		return ""
	}
	return inputRasterType(data, false)
}

func (e *Engine) readInputRef(threadID string, ref store.ImageRef) (ImageInput, error) {
	data, mediaType, err := e.ReadInputImage(threadID, ref.ID)
	if err != nil {
		return ImageInput{}, err
	}
	if ref.MIME != "" && normalizeImageMIME(ref.MIME) != mediaType {
		return ImageInput{}, store.ErrNotFound
	}
	return ImageInput{Name: ref.Name, MIME: mediaType, Data: data}, nil
}
