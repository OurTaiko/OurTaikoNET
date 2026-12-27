package httpapi

import (
	"ourtaiko.dev/net/internal/kit/audio"
	"ourtaiko.dev/net/internal/web/operations"
)

// replayPlayable tells of a score sc whether the files its recording was made on are there.
const replayPlayable = `(sc.replay_tja_file IS NOT NULL)`

// ReplayFiles are the files a recording was made on.
type ReplayFiles struct {
	TJA   *resourceLink "json:\"tja\" required:\"true\" doc:\"The TJA (`application/octet-stream`).\""
	Audio *resourceLink "json:\"audio\" required:\"true\" doc:\"The full audio (`audio/ogg` or `audio/mpeg`).\""
}

func init() {
	operations.Describe(ReplayFiles{}, "The files a recording was made on.")
}

// replayFileJoins finds the files the recording of a score sc was made on, as rt and ra. A score names
// them as it comes in and keeps them (trigger scores_name_replay_files, migration 0063).
// replayFileColumns are what replayFileRow reads of them.
const (
	replayFileJoins   = `LEFT JOIN chart_resources rt ON rt.id=sc.replay_tja_file LEFT JOIN chart_resources ra ON ra.id=sc.replay_audio_file`
	replayFileColumns = `rt.storage_key,rt.sha256,rt.byte_size,ra.storage_key,ra.original_filename,ra.sha256,ra.byte_size`
)

// replayFileRow is replayFileColumns; nil where there is no such file.
type replayFileRow struct {
	tjaKey, tjaHash                *string
	tjaSize                        *int64
	audioKey, audioName, audioHash *string
	audioSize                      *int64
}

func (f *replayFileRow) fields() []any {
	return []any{&f.tjaKey, &f.tjaHash, &f.tjaSize, &f.audioKey, &f.audioName, &f.audioHash, &f.audioSize}
}

// replayFiles is what a client is given of the row's files; nil unless both are there.
func (s *Server) replayFiles(f replayFileRow) *ReplayFiles {
	if f.tjaKey == nil || f.audioKey == nil {
		return nil
	}
	return &ReplayFiles{
		TJA:   &resourceLink{Path: s.filePath(*f.tjaKey), SHA256: *f.tjaHash, Size: *f.tjaSize, ContentType: "application/octet-stream"},
		Audio: &resourceLink{Path: s.filePath(*f.audioKey), SHA256: *f.audioHash, Size: *f.audioSize, ContentType: audio.MediaType(*f.audioName)},
	}
}
