package engine

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/gif"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestVisionAdmissionRejectsIncompleteOrConflictingImages(t *testing.T) {
	pixels := generatedPNG(t)
	encode := base64.StdEncoding.EncodeToString
	for name, raw := range map[string]RawImage{
		"header":     {Data: encode(pixels[:8])},
		"truncated":  {Data: encode(pixels[:len(pixels)-15])},
		"wrong URL":  {Data: "data:image/jpeg;base64," + encode(pixels), MIME: "image/png"},
		"wrong MIME": {Data: "data:image/png;base64," + encode(pixels), MIME: "image/gif"},
		"non-image":  {Data: "data:text/plain;base64," + encode(pixels)},
		"bad prefix": {Data: "notbase64," + encode(pixels)},
		"bad frame":  {Data: encode([]byte("GIF89a"))},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := DecodeImages([]RawImage{{Data: encode(pixels)}, raw})
			if err == nil || got != nil {
				t.Fatalf("invalid batch returned %d images: %v", len(got), err)
			}
		})
	}
	var animation bytes.Buffer
	if err := gif.Encode(&animation, image.NewRGBA(image.Rect(0, 0, 3, 2)), nil); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []RawImage{
		{Data: "data:;base64," + encode(pixels)},
		{Data: "data:image/png;charset=utf-8;base64," + encode(pixels)},
		{Data: encode(animation.Bytes()), MIME: "image/gif"},
		{Data: "UklGRiQAAABXRUJQVlA4IBgAAAAwAQCdASoDAAIAAgA0JaQAA3AA/vv9UAA=", MIME: "image/webp"},
	} {
		got, err := DecodeImages([]RawImage{raw})
		if err != nil || len(got) != 1 {
			t.Fatalf("valid image %q: %v", raw.MIME, err)
		}
		decoded, format, err := image.Decode(bytes.NewReader(got[0].Data))
		if err != nil || decoded.Bounds().Dx() != 3 || decoded.Bounds().Dy() != 2 || "image/"+format != got[0].MIME {
			t.Fatalf("decoded type or dimensions: %s, %v", format, err)
		}
	}
}

func TestVisionStorageRejectsTheWholeInvalidBatchBeforeWriting(t *testing.T) {
	engine := newTestEngine(t)
	thread, err := engine.CreateThread("Private", "", "")
	if err != nil {
		t.Fatal(err)
	}
	valid := ImageInput{MIME: "image/png", Data: generatedPNG(t)}
	changed, err := NewImageInput("changed.png", valid.MIME, generatedPNG(t))
	if err != nil {
		t.Fatal(err)
	}
	changed.Data[0] = 0
	for _, batch := range [][]ImageInput{
		{valid, changed},
		{valid, {MIME: "image/jpeg", Data: valid.Data}},
		{valid, {MIME: valid.MIME, Data: valid.Data[:8]}},
		append(make([]ImageInput, maxImages), valid),
	} {
		if refs, err := engine.saveInputImages(thread.ID, batch); err == nil || len(refs) != 0 {
			t.Errorf("bad batch produced %d references: %v", len(refs), err)
		}
	}
	if entries, err := os.ReadDir(engine.cfg.ThreadInputsDir(thread.ID)); len(entries) > 0 || err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected batch left %d entries, %v", len(entries), err)
	}
}

func TestVisionWriteConflictRollsBackOnlyNewFiles(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "img_2")
	if err := os.WriteFile(existing, tinyPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	input := ImageInput{MIME: "image/png", Data: generatedPNG(t)}
	refs := []store.ImageRef{{ID: "img_1"}, {ID: "img_2"}}
	if err := writeInputBatch(existing, refs, []ImageInput{input, input}); err == nil {
		t.Fatal("accepted a file as the image directory")
	}
	if err := writeInputBatch(dir, refs, []ImageInput{input, input}); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing filename did not fail the batch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, refs[0].ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial batch survived: %v", err)
	}
	if data, err := os.ReadFile(existing); err != nil || !bytes.Equal(data, tinyPNG) {
		t.Fatalf("collision changed an earlier paste: %v", err)
	}
}

func TestVisionLegacyReadChecksDescriptorAndDeclaredType(t *testing.T) {
	engine := newTestEngine(t)
	thread, err := engine.CreateThread("Legacy", "", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := engine.cfg.ThreadInputsDir(thread.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ref := store.ImageRef{ID: store.NewID("img_"), MIME: "image/png"}
	path := filepath.Join(dir, ref.ID)
	pixels := generatedPNG(t)
	if err := os.WriteFile(path, pixels, 0o600); err != nil {
		t.Fatal(err)
	}
	if input, err := engine.readInputRef(thread.ID, ref); err != nil || input.MIME != ref.MIME || !bytes.Equal(input.Data, pixels) {
		t.Fatalf("legacy image unavailable: %v", err)
	}
	ref.MIME = "image/gif"
	if _, err := engine.readInputRef(thread.ID, ref); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("stale MIME replaced the actual image type: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".first"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, pixels, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, _, err := verifiedInputBytes(file, info, thread.ID, ref.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("descriptor switch accepted: %v", err)
	}
	if err := os.Truncate(path, 8); err != nil {
		t.Fatal(err)
	}
	if _, _, err := verifiedInputBytes(file, info, thread.ID, ref.ID); !errors.Is(err, io.EOF) {
		t.Fatalf("truncated read accepted: %v", err)
	}
	if _, _, err := engine.ReadInputImage(thread.ID, ref.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("legacy header accepted: %v", err)
	}
}

func substituteVisionPNG(t *testing.T, engine *Engine, threadID, imageID string) []byte {
	t.Helper()
	var replacement bytes.Buffer
	if err := png.Encode(&replacement, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(engine.cfg.ThreadInputsDir(threadID), imageID), replacement.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return replacement.Bytes()
}

func TestVisionReplacementCannotReachOCRPreviewOrLaterModelRequests(t *testing.T) {
	var lock sync.Mutex
	var requests [][]byte
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Error(err)
		}
		lock.Lock()
		requests = append(requests, body)
		lock.Unlock()
		writeCheckedCompletion(writer, body)
	}))
	t.Cleanup(server.Close)
	engine := imageInputAccount(t, server.URL+"/v1", true)
	thread, err := engine.CreateThread("Saved image", accountCatalogID, "")
	if err != nil {
		t.Fatal(err)
	}
	const caption = "caption-for-media-replay"
	turn, err := engine.StartTurnInput(thread.ID, UserInput{Text: caption, Images: []ImageInput{{MIME: "image/png", Data: generatedPNG(t)}}})
	if err != nil {
		t.Fatal(err)
	}
	waitTurn(t, engine, turn.ID)
	refs := userImages(t, engine, turn.ID)
	if len(refs) != 1 {
		t.Fatalf("saved references: %+v", refs)
	}
	replacement := substituteVisionPNG(t, engine, thread.ID, refs[0].ID)
	if _, _, err := engine.ReadInputImage(thread.ID, refs[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("preview returned substituted pixels: %v", err)
	}
	if _, err := engine.ExtractImageText(t.Context(), thread.ID, refs[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("OCR accepted substituted pixels: %v", err)
	}
	before := len(snapshotBodies(&lock, &requests))
	next, err := engine.StartTurn(thread.ID, "later")
	if err != nil {
		t.Fatal(err)
	}
	waitTurn(t, engine, next.ID)
	bodies := snapshotBodies(&lock, &requests)
	foundCaption := false
	for index, body := range bodies {
		if bytes.Contains(body, []byte(base64.StdEncoding.EncodeToString(replacement))) {
			t.Errorf("request %d exposed substituted pixels", index)
		}
		foundCaption = foundCaption || index >= before && bytes.Contains(body, []byte(caption))
	}
	if !foundCaption {
		t.Fatal("the missing media also erased the historical caption")
	}
}

func TestVisionReplacementLeavesQueueAndRewindOwnersIntact(t *testing.T) {
	engine := newTestEngine(t)
	thread, err := engine.CreateThread("Unchanged", "", "")
	if err != nil {
		t.Fatal(err)
	}
	input := UserInput{Text: "caption", Images: []ImageInput{{MIME: "image/png", Data: generatedPNG(t)}}}
	turn, err := engine.StartTurnInput(thread.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	waitForTurn(t, engine, turn.ID)
	seq := userMessageSeq(t, engine, thread.ID, turn.ID)
	refs := userImages(t, engine, turn.ID)
	substituteVisionPNG(t, engine, thread.ID, refs[0].ID)
	next, err := engine.StartTurnInput(thread.ID, UserInput{Text: "edit", FromEventSeq: seq})
	if next != nil {
		waitForTurn(t, engine, next.ID)
	}
	if err == nil {
		t.Error("an unverified edit replaced the original conversation")
	}
	if event, err := engine.store.GetEvent(thread.ID, seq); err != nil || event.TurnID != turn.ID {
		t.Errorf("old event disappeared: %+v %v", event, err)
	}
	release := holdTurn(t, engine, thread.ID)
	defer release()
	queued, err := engine.DeliverComposerInput(thread.ID, DeliveryQueue, "", "", input)
	if err != nil || queued.Followup == nil {
		t.Fatalf("queue: %v", err)
	}
	substituteVisionPNG(t, engine, thread.ID, queued.Followup.Images[0].ID)
	if _, err := engine.SteerFollowup(thread.ID, queued.Followup.ID); err == nil {
		t.Error("steer consumed a substituted image")
	}
	if _, err := engine.store.GetFollowup(thread.ID, queued.Followup.ID); err != nil {
		t.Fatalf("lost the rejected queue row: %v", err)
	}
}

func TestVisionDirectoriesCannotRedirectReadsWritesOrDeletion(t *testing.T) {
	for _, level := range []string{"inputs", "thread", "generated"} {
		t.Run(level, func(t *testing.T) {
			engine := newTestEngine(t)
			thread, err := engine.CreateThread("Images", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn := &store.Turn{ThreadID: thread.ID}
			if err := engine.store.CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			pixels := generatedPNG(t)
			inputs := []ImageInput{{MIME: "image/png", Data: pixels}}
			refs, err := engine.saveInputImages(thread.ID, inputs)
			if err != nil {
				t.Fatal(err)
			}
			stage := imageStage(turn, turn.ID, "running", "")
			generated := provider.GeneratedImage{MIME: "image/png", Width: 3, Height: 2, Data: pixels}
			ref, err := engine.commitGeneratedImage(t.Context(), stage, generated)
			if err != nil {
				t.Fatal(err)
			}
			anchor := engine.cfg.ThreadInputsDir(thread.ID)
			switch level {
			case "inputs":
				anchor = engine.cfg.InputsDir()
			case "generated":
				anchor = engine.generatedImagesDir(thread.ID)
			}
			outside := filepath.Join(t.TempDir(), "original")
			if err := os.Rename(anchor, outside); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, anchor); err != nil {
				t.Skipf("links unavailable: %v", err)
			}
			if file, _, err := engine.OpenGeneratedImage(thread.ID, ref.ID); err == nil {
				_ = file.Close()
				t.Error("linked directory supplied generated pixels")
			}
			if _, err := engine.commitGeneratedImage(t.Context(), stage, generated); err == nil {
				t.Error("generated pixels written through linked directory")
			}
			if level != "generated" {
				if _, _, err := engine.ReadInputImage(thread.ID, refs[0].ID); err == nil {
					t.Error("linked directory supplied vision input")
				}
				if _, err := engine.saveInputImages(thread.ID, inputs); err == nil {
					t.Error("input written through linked directory")
				}
				engine.discardInputImageRefs(thread.ID, refs)
			}
			engine.removeInputImages(thread.ID)
			files := make(map[string]bool)
			err = filepath.WalkDir(outside, func(path string, entry os.DirEntry, err error) error {
				if err == nil && !entry.IsDir() {
					data, readErr := os.ReadFile(path)
					if readErr != nil || !bytes.Equal(data, pixels) {
						t.Errorf("changed original media %q: %v", entry.Name(), readErr)
					}
					files[entry.Name()] = true
				}
				return err
			})
			want := 2
			if level == "generated" {
				want = 1
			}
			if err != nil || len(files) != want || !files[ref.ID] || level != "generated" && !files[refs[0].ID] {
				t.Fatalf("linked target has %v, want %d original files: %v", files, want, err)
			}
		})
	}
}
