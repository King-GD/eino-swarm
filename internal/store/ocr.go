package store

// Each OCR turn has a single runtime owner. The stage marker lets it recover
// completed writes even when an index update or event publication failed.
const (
	MessageSourceOCRText   = "ocr_text"
	MessageSourceOCRResult = "ocr_result"
)

func (s *Store) OCRHistory(threadID, turnID string) (textSaved bool, answer string, err error) {
	var rows []Message
	err = s.db.Select("source", "content").Where("thread_id = ? AND turn_id = ? AND role = ? AND source IN ?",
		threadID, turnID, "assistant", []string{MessageSourceOCRText, MessageSourceOCRResult}).Find(&rows).Error
	for _, row := range rows {
		if row.Source == MessageSourceOCRText {
			textSaved = true
		} else {
			answer = row.Content
		}
	}
	return
}
