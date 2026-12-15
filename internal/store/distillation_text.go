package store

import (
	"context"
	"database/sql"
)

type DistillationText struct {
	Text       string
	TotalBytes int
	MessageSeq int64
	Offset     int `gorm:"-"`
}

// ReadDistillationText returns a byte window from a still-owned source. The
// caller cuts on a UTF-8 boundary. For steering, the current human transcript
// caption is authoritative, and a missing or ambiguous caption is unavailable.
// Check the entire tool result on every read, including resumed windows.
func (s *Store) ReadDistillationText(ctx context.Context, reviewID string, position uint, offset, limit int) (DistillationText, error) {
	// NULL rejects a failed or uncheckable receipt. For plain output only
	// the prefix matters. Inspect malformed objects with the regular decoder
	// up to the same limit as excerpt mode so a truncated refusal still counts.
	var rows []struct {
		DistillationText `gorm:"embedded"`
		CheckText        sql.NullString
	}
	err := s.db.WithContext(ctx).Raw(`
		WITH source AS (
			SELECT CASE WHEN e.kind='steer' THEN
				CASE WHEN substr(m.content,1,8)='[steer] ' THEN CAST(m.content AS BLOB) END
				ELSE CAST(e.text AS BLOB) END AS body,
				CASE WHEN e.kind='steer' THEN 8 ELSE 0 END AS prefix,
				COALESCE(m.seq,0) AS message_seq,
				`+distillationToolCheck+` AS check_text
			`+distillationQueueJoins+`
			LEFT JOIN messages m ON e.kind='steer' AND m.thread_id=e.thread_id
				AND m.turn_id=e.turn_id AND m.event_seq=e.seq AND m.role='user'
			WHERE q.review_id=? AND q.event_id=? AND e.id IS NOT NULL
			LIMIT 2
		)
		SELECT substr(body,prefix+?+1,?) AS text, COALESCE(length(body),0)-prefix AS total_bytes, message_seq, check_text
		FROM source`, unfinishedToolStatuses, reviewID, position, offset, limit).Scan(&rows).Error
	if err != nil {
		return DistillationText{}, err
	}
	if len(rows) != 1 || rows[0].TotalBytes < 0 || !rows[0].CheckText.Valid || ToolResultCannotSettle(rows[0].CheckText.String) {
		return DistillationText{}, ErrHistorySourceUnavailable
	}
	part := rows[0].DistillationText
	part.Offset = offset
	return part, nil
}

// SQLite checks complete JSON objects without copying unrelated values to Go.
// The trim set matches unicode.IsSpace, including ideographic spaces.
const distillationSpace = `char(9,10,11,12,13,32,133,160,5760,8192,8193,8194,8195,8196,8197,8198,8199,8200,8201,8202,8232,8233,8239,8287,12288)`

// Keep the same field rules as refusalField and bind the shared status list.
// json_each sees repeated keys. A path lookup could hide an earlier refusal.
// For invalid objects too long to check, return NULL to skip the whole source.
const distillationToolCheck = `CASE
 WHEN e.kind<>'tool_result' THEN ''
 WHEN COALESCE(e.err,'')<>'' THEN NULL
 WHEN substr(ltrim(e.text,` + distillationSpace + `),1,1)<>'{' THEN substr(ltrim(e.text,` + distillationSpace + `),1,6)
 WHEN NOT json_valid(trim(e.text,` + distillationSpace + `)) THEN
  CASE
   WHEN length(CAST(e.text AS BLOB))<=65536 THEN e.text
   WHEN substr(ltrim(substr(ltrim(e.text,` + distillationSpace + `),2),` + distillationSpace + `),1,1)<>'"' THEN ''
  END
 WHEN EXISTS (
  SELECT 1 FROM json_each(trim(e.text,` + distillationSpace + `)) j
  WHERE (lower(j.key) IN ('ok','success','done','completed') AND j.type='false')
   OR (lower(j.key) IN ('failed','iserror','is_error') AND j.type='true')
   OR (lower(j.key) IN ('exit_code','exit_status') AND j.type='integer' AND typeof(j.atom)='integer' AND j.atom<>0)
   OR (lower(j.key)='status' AND j.type='text' AND
    lower(replace(replace(trim(j.atom,` + distillationSpace + `),'-','_'),' ','_')) IN ?)
   OR (lower(j.key)='error' AND j.type NOT IN ('null','false')
    AND NOT (j.type='text' AND j.atom='')
    AND NOT (j.type='integer' AND j.atom=0))
 ) THEN NULL
 ELSE '' END`
