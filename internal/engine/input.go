package engine

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// Caps on pasted images. A screenshot is small; a raw dump of a disk image
// is not, and it would land in the data directory and in every later turn's
// prompt. Tests lower these so they do not have to allocate megabytes.
var (
	maxImageBytes = 8 << 20
	maxImages     = 8
)

// MaxUploadBytes is the largest single file a person can hand a conversation.
// The desktop upload and a phone put share it: a disk image is not a prompt.
const MaxUploadBytes = 256 << 20

// RawImage is one pasted image as the HTTP body carries it: base64 pixels
// plus the type the browser claimed. DecodeImages is what makes that safe.
type RawImage struct {
	Name string
	MIME string
	Data string
}

// ImageInput is decoded pixels ready to store and to send as vision input.
type ImageInput struct {
	Name     string
	MIME     string
	Data     []byte
	verified [sha256.Size]byte
}

// UserInput is one send from the composer: a caption, pasted images, files
// just attached to this message, or a mix.
type UserInput struct {
	Text   string
	Images []ImageInput
	// RequirePlanning carries a restriction already seen by the sender
	// or transport. False never overrides the conversation's current mode.
	RequirePlanning bool
	// ExpectedFollowupSeq binds a manual insertion to the version the
	// user selected. Zero is a valid queue position.
	ExpectedFollowupSeq *int64
	// HistoryReport explicitly requests a source-bound history answer. Its
	// durable turn event preserves this choice across restart and compaction.
	HistoryReport bool
	// Files are workspace-relative paths of uploads attached to THIS send.
	// They already live in uploads/; naming them here is what stops the
	// model treating an older leftover as "the" file.
	Files []string
	// ContinueGoal is an engine-started turn that keeps pursuing an open
	// standing objective. The transcript records goal_continued, not a
	// human user_message.
	ContinueGoal  bool
	goalAdmission *store.GoalTurnAdmission
	// ExtractGraph walks the conversation's completed rounds in order and
	// records each round's response. It does not re-run that work.
	ExtractGraph    bool
	graphReplayMode string
	// ExtractClear drops the working graph before the walk.
	ExtractClear bool
	// extractOwner binds a clear to the graph shown when the user confirmed it.
	extractOwner string
	// ContinueSchedule is an engine-started turn because a wait fired.
	// The transcript records schedule_fired, not a human user_message.
	// The ticker (later) is what sets this; tools still read the flag on
	// the stored turn.
	ContinueSchedule bool
	// ScheduleID is the wait that started this turn when ContinueSchedule
	// is set.
	ScheduleID string
	// ScheduleRunID is the claimed fire bound onto the stored turn so
	// report_schedule can finish the right row.
	ScheduleRunID      string
	scheduleRunNow     bool
	standaloneSchedule *store.Schedule // claimed settings for an independent check
	oneShotFire        *claimedFire
	newScheduleThread  *store.Thread // workspace prepared for a fresh independent one-shot
	// FromEventSeq, when set, truncates the conversation at that user_message
	// and starts again from there. It is a rewind, not a new turn on top.
	FromEventSeq   int64
	RemoveImageIDs []string
	// ComposerModel is the name the composer is showing for this send. It is
	// remembered only when the conversation has no model yet and that provider
	// has no user-configured default. A stored name and a settings default
	// both win over it.
	ComposerModel string
	// ImplementPlan is an engine-started turn that executes an accepted plan.
	// The transcript records plan_implemented, not a human user_message.
	ImplementPlan      bool
	planImplementation *store.PlanImplementation
	retryWorkers       bool // only the explicit human goal-resume path may reset watchdog recovery
	queuedFollowup     bool // explicit queue input cannot become an image command or a human answer
	queuedTurn         *queuedTurnInput
	planningOnly       bool // preserve the queue's first mode observation through the idle fallback
	storedImages       []store.ImageRef
	peerDelegation     *store.PeerRecord
	peerAttachments    []store.Attachment
}

// DecodeImages turns the wire payload into pixels. It refuses anything that
// is not a real image: a renamed HTML file must not become inline content
// the app then serves back from its own origin.
func DecodeImages(in []RawImage) ([]ImageInput, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if err := CheckImageCount(len(in)); err != nil {
		return nil, err
	}
	out := make([]ImageInput, 0, len(in))
	for _, raw := range in {
		img, err := decodeImage(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, img)
	}
	return out, nil
}

func decodeImage(raw RawImage) (ImageInput, error) {
	payload := strings.TrimSpace(raw.Data)
	var urlType string
	if header, body, found := strings.Cut(payload, ","); found {
		header = strings.ToLower(header)
		if !strings.HasPrefix(header, "data:") || !strings.HasSuffix(header, ";base64") {
			return ImageInput{}, fmt.Errorf("engine: invalid image data URL")
		}
		claim := strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
		if claim != "" {
			mediaType, _, err := mime.ParseMediaType(claim)
			urlType = normalizeImageMIME(mediaType)
			if err != nil || urlType == "" {
				return ImageInput{}, fmt.Errorf("engine: unsupported image data URL")
			}
		}
		payload = body
	}
	if payload == "" {
		return ImageInput{}, fmt.Errorf("engine: an image was attached with no data")
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return ImageInput{}, fmt.Errorf("engine: image data was not valid base64")
	}
	input, err := NewImageInput(raw.Name, raw.MIME, data)
	if err != nil {
		return ImageInput{}, err
	}
	if urlType != "" && input.MIME != urlType {
		return ImageInput{}, fmt.Errorf("engine: image data URL does not match the image")
	}
	return input, nil
}

func normalizeImageMIME(mime string) string {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png":
		return "image/png"
	case "image/jpeg", "image/jpg", "image/pjpeg":
		return "image/jpeg"
	case "image/gif":
		return "image/gif"
	case "image/webp":
		return "image/webp"
	default:
		return ""
	}
}

func sanitizeImageName(name, mime string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		if r == os.PathSeparator || r == '/' || r == '\\' || r == ':' {
			return -1
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		return "image" + extForMIME(mime)
	}
	return name
}

func extForMIME(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	default:
		return ".png"
	}
}

// BuildUserMessage is the multimodal user turn the model actually sees.
// OpenAI-compatible clients refuse to marshal Content and MultiContent on
// the same message, so a vision send keeps the caption in a text part only.
// Traces and the offline script read it via userMessageText. Image-only
// sends have no text part.
func BuildUserMessage(text string, images []ImageInput) *schema.Message {
	text = strings.TrimSpace(text)
	if len(images) == 0 {
		return schema.UserMessage(text)
	}
	parts := make([]schema.MessageInputPart, 0, len(images)+1)
	if text != "" {
		parts = append(parts, schema.MessageInputPart{
			Type: schema.ChatMessagePartTypeText,
			Text: text,
		})
	}
	for _, img := range images {
		b64 := base64.StdEncoding.EncodeToString(img.Data)
		mime := img.MIME
		parts = append(parts, schema.MessageInputPart{
			Type: schema.ChatMessagePartTypeImageURL,
			Image: &schema.MessageInputImage{
				MessagePartCommon: schema.MessagePartCommon{
					Base64Data: &b64,
					MIMEType:   mime,
				},
				Detail: schema.ImageURLDetailAuto,
			},
		})
	}
	return &schema.Message{Role: schema.User, UserInputMultiContent: parts}
}

func userMessageText(m *schema.Message) string {
	if m == nil {
		return ""
	}
	if t := strings.TrimSpace(m.Content); t != "" {
		return t
	}
	for _, p := range m.UserInputMultiContent {
		if p.Type == schema.ChatMessagePartTypeText {
			if t := strings.TrimSpace(p.Text); t != "" {
				return t
			}
		}
	}
	return ""
}

func (e *Engine) saveInputImages(threadID string, in []ImageInput) ([]store.ImageRef, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if err := CheckImageCount(len(in)); err != nil {
		return nil, err
	}
	refs := make([]store.ImageRef, 0, len(in))
	for _, img := range in {
		if img.verified == ([sha256.Size]byte{}) {
			checked, err := NewImageInput(img.Name, img.MIME, img.Data)
			if err != nil || checked.MIME != img.MIME {
				return nil, fmt.Errorf("engine: invalid image input")
			}
		} else if img.verified != inputFingerprint(img.MIME, img.Data) {
			return nil, fmt.Errorf("engine: image changed before storage")
		}
		id := boundInputID(threadID, store.NewID("img_"), img.Data)
		refs = append(refs, store.ImageRef{ID: id, Name: img.Name, MIME: img.MIME})
	}
	dir := e.cfg.ThreadInputsDir(threadID)
	if err := e.managedDirectory(dir, true); err != nil {
		return nil, fmt.Errorf("engine: store images: %w", err)
	}
	if err := writeInputBatch(dir, refs, in); err != nil {
		return nil, fmt.Errorf("engine: store image: %w", err)
	}
	return refs, nil
}

func safeImageID(id string) bool {
	if !strings.HasPrefix(id, "img_") {
		return false
	}
	rest := id[len("img_"):]
	if rest == "" {
		return false
	}
	for _, c := range rest {
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			continue
		}
		return false
	}
	return true
}

// ReadInputImage returns the pasted pixels so the transcript can render them
// and a later turn can send them again. The id is the only path component;
// anything else is not found rather than a traversal.
func (e *Engine) ReadInputImage(threadID, id string) ([]byte, string, error) {
	file, data, mediaType, err := e.readStoredInput(threadID, id)
	if err != nil {
		return nil, "", err
	}
	_ = file.Close()
	return data, mediaType, nil
}

// OpenInputImage opens the conversation's stored raster image for bounded
// reads. The caller owns the descriptor. ReadAt leaves it at the beginning.
func (e *Engine) OpenInputImage(threadID, id string) (*os.File, string, error) {
	file, _, mediaType, err := e.readStoredInput(threadID, id)
	return file, mediaType, err
}

func (e *Engine) readStoredInput(threadID, id string) (*os.File, []byte, string, error) {
	if _, err := e.store.GetThread(threadID); err != nil {
		return nil, nil, "", err
	}
	if !safeImageID(id) {
		return nil, nil, "", store.ErrNotFound
	}
	root, err := e.openMediaRoot(e.cfg.ThreadInputsDir(threadID))
	if err != nil {
		return nil, nil, "", err
	}
	defer root.Close()
	info, err := root.Lstat(id)
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(maxImageBytes) {
		return nil, nil, "", store.ErrNotFound
	}
	file, err := root.Open(id)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, "", store.ErrNotFound
		}
		return nil, nil, "", fmt.Errorf("engine: open image: %w", err)
	}
	data, mediaType, err := verifiedInputBytes(file, info, threadID, id)
	if err != nil {
		_ = file.Close()
		return nil, nil, "", err
	}
	return file, data, mediaType, nil
}

func (e *Engine) removeInputImages(threadID string) {
	dir := e.cfg.ThreadInputsDir(threadID)
	err := e.managedDirectory(dir, false)
	if err == nil {
		err = os.RemoveAll(dir)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		e.log.Warn("could not remove pasted images", "thread", threadID, "err", err)
	}
}

func (e *Engine) schemaUser(row store.Message) (message *schema.Message) {
	defer func() { withMessageSource(message, row.Source) }()
	if len(row.Images) == 0 {
		return schema.UserMessage(row.Content)
	}
	images := e.loadImageInputs(row.ThreadID, row.Images)
	if len(images) == 0 {
		return schema.UserMessage(row.Content)
	}
	return BuildUserMessage(row.Content, images)
}

func imagesFromMessage(m *schema.Message) []ImageInput {
	if m == nil {
		return nil
	}
	var out []ImageInput
	for _, p := range m.UserInputMultiContent {
		if p.Type != schema.ChatMessagePartTypeImageURL || p.Image == nil || p.Image.Base64Data == nil {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(*p.Image.Base64Data)
		if err != nil {
			continue
		}
		out = append(out, ImageInput{MIME: p.Image.MIMEType, Data: raw})
	}
	return out
}

func titleFromInput(text string, images []ImageInput, files []store.Attachment) string {
	if t := titleFrom(text); t != "" {
		return t
	}
	if len(images) > 0 {
		return titleFrom(images[0].Name)
	}
	if len(files) > 0 {
		return titleFrom(files[0].Name)
	}
	return ""
}
